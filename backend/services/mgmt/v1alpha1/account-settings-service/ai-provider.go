package v1alpha1_accountsettingservice

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	db_queries "github.com/fishtre-compagnie/husonym/backend/gen/go/db"
	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/backend/internal/aiprovider"
	husonymerrors "github.com/fishtre-compagnie/husonym/internal/errors"
	"github.com/fishtre-compagnie/husonym/internal/husonymdb"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/proto"
)

// settingTypeAiProvider is what the generated column of account_settings derives from a
// config holding that variant. Held in step with the proto by
// TestTheNameThisServiceQueriesIsTheVariantsOwn.
const settingTypeAiProvider = "ai_provider"

// AiModelLister is what trying a provider asks of it: listing its models, which proves the
// base URL answers and the key is accepted, then a one-token answer of the model, which
// proves the key may run it.
type AiModelLister interface {
	ListModels(ctx context.Context, provider aiprovider.Provider) ([]string, error)
	TryModel(ctx context.Context, provider aiprovider.Provider) error
}

// AccountAiProvider returns the account's AI provider with its key in clear, or nil when the
// account has declared none. For the API's own calls only: it is not an RPC, and nothing it
// returns is meant to leave the process.
func (s *Service) AccountAiProvider(
	ctx context.Context,
	accountUuid pgtype.UUID,
) (*mgmtv1alpha1.AiProvider, error) {
	row, err := s.db.Q.GetAccountSettingByType(ctx, s.db.Db, db_queries.GetAccountSettingByTypeParams{
		AccountID:   accountUuid,
		SettingType: pgtype.Text{String: settingTypeAiProvider, Valid: true},
	})
	if husonymdb.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	config, err := s.storedConfig(row.Config)
	if err != nil {
		return nil, err
	}
	return config.GetAiProvider(), nil
}

// completeAiProvider returns the config to write or to try, with what a human leaves out
// filled in: the default base URL, and the key the account already holds when none is
// typed -- so that changing the model does not take retyping a key nobody can read back.
// Any other variant comes back as it was.
func (s *Service) completeAiProvider(
	ctx context.Context,
	accountUuid pgtype.UUID,
	config *mgmtv1alpha1.AccountSettingConfig,
) (*mgmtv1alpha1.AccountSettingConfig, error) {
	provider := config.GetAiProvider()
	if provider == nil {
		return config, nil
	}
	completed := proto.CloneOf(provider)
	completed.BaseUrl = aiprovider.ResolveBaseURL(completed.GetBaseUrl())
	completed.Model = strings.TrimSpace(completed.GetModel())
	completed.ApiKey = strings.TrimSpace(completed.GetApiKey())

	if completed.GetApiKey() == "" {
		held, err := s.AccountAiProvider(ctx, accountUuid)
		if err != nil {
			return nil, err
		}
		if held.GetApiKey() == "" {
			return nil, husonymerrors.NewBadRequest("the API key of the AI provider is required")
		}
		completed.ApiKey = held.GetApiKey()
	}
	if completed.GetModel() == "" {
		return nil, husonymerrors.NewBadRequest("the model of the AI provider is required")
	}

	return &mgmtv1alpha1.AccountSettingConfig{
		Config: &mgmtv1alpha1.AccountSettingConfig_AiProvider{AiProvider: completed},
	}, nil
}

// refuseAiProviderOutOfReach stops an account from pointing its provider where this
// deployment must not be made to send requests: the same rule as an identity provider's
// issuer, under its own switch (AI_PROVIDER_ALLOW_PRIVATE), since a model served on the
// deployment's own network -- Ollama, vLLM -- is a common, legitimate choice.
func (s *Service) refuseAiProviderOutOfReach(
	ctx context.Context,
	config *mgmtv1alpha1.AccountSettingConfig,
) error {
	provider := config.GetAiProvider()
	if provider == nil {
		return nil
	}
	if err := s.cfg.AiProviderPolicy.CheckIssuer(ctx, provider.GetBaseUrl()); err != nil {
		return husonymerrors.NewBadRequest(fmt.Sprintf(
			"this AI provider cannot be used (%s): it is reached over https, at an address on the internet, unless the deployment allows otherwise",
			err,
		))
	}
	return nil
}

// AI provider checks, as stable identifiers a screen translates.
const (
	checkAiReachable = "ai_provider_reachable"
	checkAiKey       = "ai_provider_key"
	checkAiModel     = "ai_provider_model"
)

// probeAiProvider tries a provider: listing its models, which spends no token, proves the
// base URL answers and the key is accepted; a one-token answer of the model proves the key
// may run it, which the list does not -- a provider lists the models of every plan and
// refuses the others with 402 when they are called.
func (s *Service) probeAiProvider(
	ctx context.Context,
	provider *mgmtv1alpha1.AiProvider,
) []*mgmtv1alpha1.SettingCheck {
	if err := s.cfg.AiProviderPolicy.CheckIssuer(ctx, provider.GetBaseUrl()); err != nil {
		return []*mgmtv1alpha1.SettingCheck{
			{
				Check:  checkAiReachable,
				Level:  mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_BLOCKING,
				Detail: fmt.Sprintf("This deployment does not call this address: %s.", err),
				Remedy: "Use the https address of the provider, on the internet. A model served on the deployment's own network takes AI_PROVIDER_ALLOW_PRIVATE.",
			},
		}
	}
	if s.aiClient == nil {
		return []*mgmtv1alpha1.SettingCheck{{
			Check:  checkAiReachable,
			Level:  mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_BLOCKING,
			Detail: "This deployment cannot call an AI provider.",
		}}
	}

	models, err := s.aiClient.ListModels(ctx, aiprovider.Provider{
		BaseURL: provider.GetBaseUrl(),
		APIKey:  provider.GetApiKey(),
		Model:   provider.GetModel(),
	})
	var status *aiprovider.StatusError
	switch {
	case errors.As(err, &status) &&
		(status.StatusCode == http.StatusUnauthorized || status.StatusCode == http.StatusForbidden):
		return []*mgmtv1alpha1.SettingCheck{
			{
				Check:  checkAiReachable,
				Level:  mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_INFO,
				Detail: "The provider answers at this address.",
			},
			{
				Check:  checkAiKey,
				Level:  mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_BLOCKING,
				Detail: status.Error(),
				Remedy: "Check the API key, and that it may call this provider.",
			},
		}
	case err != nil:
		return []*mgmtv1alpha1.SettingCheck{{
			Check:  checkAiReachable,
			Level:  mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_BLOCKING,
			Detail: err.Error(),
			Remedy: "Check the base URL: it ends with the version of the API, such as https://api.openai.com/v1.",
		}}
	}

	checks := []*mgmtv1alpha1.SettingCheck{
		{
			Check:  checkAiReachable,
			Level:  mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_INFO,
			Detail: "The provider answers at this address.",
		},
		{
			Check:  checkAiKey,
			Level:  mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_INFO,
			Detail: "The provider accepts the key.",
		},
	}
	checks = append(checks, s.modelCheck(ctx, provider, models))
	return checks
}

// modelCheck runs the model for one token and says what came of it.
func (s *Service) modelCheck(
	ctx context.Context,
	provider *mgmtv1alpha1.AiProvider,
	models []string,
) *mgmtv1alpha1.SettingCheck {
	model := provider.GetModel()
	err := s.aiClient.TryModel(ctx, aiprovider.Provider{
		BaseURL: provider.GetBaseUrl(),
		APIKey:  provider.GetApiKey(),
		Model:   model,
	})
	if err == nil {
		return &mgmtv1alpha1.SettingCheck{
			Check:  checkAiModel,
			Level:  mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_INFO,
			Detail: fmt.Sprintf("The model %q answers with this key.", model),
		}
	}
	listed := len(models) == 0 || slices.Contains(models, model) || slices.Contains(models, "models/"+model)
	var status *aiprovider.StatusError
	if errors.As(err, &status) {
		switch {
		case status.StatusCode == http.StatusTooManyRequests:
			return &mgmtv1alpha1.SettingCheck{
				Check:  checkAiModel,
				Level:  mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_WARNING,
				Detail: status.Error(),
				Remedy: "The provider's quota for this key is reached for now: try again in a while.",
			}
		case status.IsClientError():
			remedy := "Choose a model the provider's plan for this key includes, or change the plan at the provider."
			if !listed {
				remedy = "Check the spelling of the model, as the provider names it."
			}
			// A provider may list a model it no longer runs for this key: the others are named
			// either way.
			remedy += modelsHint(slices.DeleteFunc(slices.Clone(models), func(m string) bool {
				return m == model || m == "models/"+model
			}), model)
			return &mgmtv1alpha1.SettingCheck{
				Check:  checkAiModel,
				Level:  mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_BLOCKING,
				Detail: fmt.Sprintf("The provider refuses to run the model %q with this key: %s", model, status.Error()),
				Remedy: remedy,
			}
		}
	}
	return &mgmtv1alpha1.SettingCheck{
		Check:  checkAiModel,
		Level:  mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_WARNING,
		Detail: fmt.Sprintf("The model %q could not be tried: %s", model, err),
	}
}

// modelsHint names models the key may call, the ones closest to the name typed first, so
// that a wrong name can be fixed without leaving the page.
func modelsHint(models []string, typed string) string {
	if len(models) == 0 {
		return ""
	}
	stem := strings.ToLower(typed)
	if i := strings.IndexAny(stem, "-_:./"); i > 0 {
		stem = stem[:i]
	}
	near, others := []string{}, []string{}
	for _, m := range models {
		if strings.Contains(strings.ToLower(m), stem) {
			near = append(near, m)
		} else {
			others = append(others, m)
		}
	}
	const shown = 8
	names := slices.Concat(near, others)
	if len(names) > shown {
		names = names[:shown]
	}
	return fmt.Sprintf(" Models this key may call include: %s.", strings.Join(names, ", "))
}

func hasBlocking(checks []*mgmtv1alpha1.SettingCheck) bool {
	for _, check := range checks {
		if check.GetLevel() == mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_BLOCKING {
			return true
		}
	}
	return false
}
