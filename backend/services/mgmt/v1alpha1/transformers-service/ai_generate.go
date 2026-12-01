package v1alpha1_transformersservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"connectrpc.com/connect"
	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/backend/internal/aiprovider"
	logger_interceptor "github.com/fishtre-compagnie/husonym/backend/internal/connect/interceptors/logger"
	"github.com/fishtre-compagnie/husonym/backend/internal/userdata"
	"github.com/fishtre-compagnie/husonym/backend/pkg/piidetect"
	husonymerrors "github.com/fishtre-compagnie/husonym/internal/errors"
	"github.com/fishtre-compagnie/husonym/internal/husonymdb"
	javascript_draft "github.com/fishtre-compagnie/husonym/internal/javascript/draft"
	"github.com/fishtre-compagnie/husonym/internal/license"
	"github.com/fishtre-compagnie/husonym/internal/rbac"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/text/unicode/norm"
)

// AiProviderSource reads the AI provider an account declared, with its key in clear: the
// account settings service. Nil, nil when the account declared none.
type AiProviderSource interface {
	AccountAiProvider(ctx context.Context, accountUuid pgtype.UUID) (*mgmtv1alpha1.AiProvider, error)
}

// AiCompleter calls a provider.
type AiCompleter interface {
	Complete(ctx context.Context, provider aiprovider.Provider, system, prompt string) (string, error)
}

// UseAiProvider gives the service what describing a transformer needs: where the account's
// provider is read from, and what calls it. Without it -- a deployment that cannot keep a
// secret holds no account settings -- describing a transformer is refused with a reason.
func (s *Service) UseAiProvider(source AiProviderSource, completer AiCompleter) {
	s.aiProviders = source
	s.aiCompleter = completer
}

// systemPrompt frames every request: the model writes code, and answers in JSON.
const systemPrompt = "You write JavaScript transformers that anonymize database values for Husonym. You answer with one JSON object, exactly as asked, and nothing else."

// GenerateJavascriptTransformer writes a TransformJavascript transformer from a
// description with the account's AI provider, then runs it on invented values.
//
// What leaves for the provider is built from the request alone, and the request has no
// field able to carry a value of a database (TestTheGenerationRequestCarriesNoValue). The
// key is read here, used here, and goes nowhere else.
func (s *Service) GenerateJavascriptTransformer(
	ctx context.Context,
	req *connect.Request[mgmtv1alpha1.GenerateJavascriptTransformerRequest],
) (*connect.Response[mgmtv1alpha1.GenerateJavascriptTransformerResponse], error) {
	logger := logger_interceptor.GetLoggerFromContextOrDefault(ctx)

	user, err := s.userdataclient.GetUser(ctx)
	if err != nil {
		return nil, err
	}
	// Describing a transformer is part of writing one: the right to create transformers.
	if err := user.EnforceJob(ctx, userdata.NewWildcardDomainEntity(req.Msg.GetAccountId()), rbac.JobAction_Edit); err != nil {
		return nil, err
	}
	if err := user.EnforceFeature(ctx, req.Msg.GetAccountId(), license.FeatureCustomTransformers); err != nil {
		return nil, err
	}

	provider, err := s.accountAiProvider(ctx, req.Msg.GetAccountId())
	if err != nil {
		return nil, err
	}

	categories := piidetect.Categories()
	draftReq := toTransformerRequest(req.Msg, categories)
	prompt := javascript_draft.BuildTransformerPrompt(draftReq)
	// The prompt holds the user's words and facts of a schema, and no secret: it may be
	// read when debugging. The key is never logged.
	logger.Debug("describing a transformer to the AI provider",
		"base_url", provider.BaseURL, "model", provider.Model, "prompt", prompt)

	facts := req.Msg.GetSchemaFacts()
	verify := func(ans *answer) (*mgmtv1alpha1.JavascriptTransformerVerification, error) {
		return verifyTransformer(ctx, &verifyInput{
			code:       ans.Code,
			samples:    samplesFor(ans.Categories, facts.GetDataCategory()),
			category:   firstCategory(ans.Categories, facts.GetDataCategory()),
			spread:     true,
			guarantees: ans.guaranteeSet(),
			nullable:   facts.GetIsNullable() || facts == nil || facts.IsNullable == nil,
			maxLength:  maxLengthOf(facts),
		})
	}

	answer, verification, err := s.writeAndVerify(ctx, provider, prompt, categories, verify)
	if err != nil {
		return nil, err
	}
	// A code that fails its checks goes back once to the model, with what failed: the checks
	// run on invented values, so what they say holds no value of a database either.
	if !verification.GetOk() {
		logger.Debug("the written transformer failed its checks, asking for a fix")
		retry, retryVerification, retryErr := s.writeAndVerify(
			ctx, provider, repairPrompt(prompt, answer.Code, verification), categories, verify,
		)
		if retryErr == nil {
			answer, verification = retry, retryVerification
		} else {
			logger.Debug("the fix could not be had, keeping the first answer", "error", retryErr)
		}
	}

	return connect.NewResponse(&mgmtv1alpha1.GenerateJavascriptTransformerResponse{
		Name:         answer.Name,
		Description:  answer.Description,
		Code:         answer.Code,
		SuggestFor:   answer.suggestFor(),
		Labels:       answer.Labels,
		Verification: verification,
	}), nil
}

// writeAndVerify asks the model for a transformer and runs its checks.
func (s *Service) writeAndVerify(
	ctx context.Context,
	provider aiprovider.Provider,
	prompt string,
	categories []string,
	verify func(*answer) (*mgmtv1alpha1.JavascriptTransformerVerification, error),
) (*answer, *mgmtv1alpha1.JavascriptTransformerVerification, error) {
	raw, err := s.aiCompleter.Complete(ctx, provider, systemPrompt, prompt)
	if err != nil {
		return nil, nil, providerError(err)
	}
	ans, err := parseAnswer(raw, categories)
	if err != nil {
		return nil, nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf(
			"the AI provider's answer could not be read as a transformer (%w): try again, or describe it differently", err,
		))
	}
	verification, err := verify(ans)
	if err != nil {
		return nil, nil, err
	}
	return ans, verification, nil
}

// repairPrompt is the first prompt followed by the code it got and the checks that code
// failed, asking for the whole answer again.
func repairPrompt(prompt, code string, verification *mgmtv1alpha1.JavascriptTransformerVerification) string {
	var b strings.Builder
	b.WriteString(prompt)
	b.WriteString("\n## Your previous answer failed\n\nIts code:\n\n```js\n")
	b.WriteString(code)
	b.WriteString("\n```\n\nRun on invented values, it failed these checks:\n\n")
	for _, check := range verification.GetChecks() {
		if !check.GetPassed() {
			fmt.Fprintf(&b, "- %s: %s\n", check.GetCheck(), check.GetDetail())
		}
	}
	b.WriteString("\nFix the code and answer again with the whole JSON object, as asked above.\n")
	return b.String()
}

// accountAiProvider reads the account's provider, or says why there is none to call.
func (s *Service) accountAiProvider(ctx context.Context, accountId string) (aiprovider.Provider, error) {
	if s.aiProviders == nil || s.aiCompleter == nil {
		return aiprovider.Provider{}, husonymerrors.NewFailedPrecondition(
			"this deployment holds no account settings (HUSONYM_SYM_ENCRYPTION_PASSWORD is not set), so an account cannot declare an AI provider",
		)
	}
	accountUuid, err := husonymdb.ToUuid(accountId)
	if err != nil {
		return aiprovider.Provider{}, err
	}
	setting, err := s.aiProviders.AccountAiProvider(ctx, accountUuid)
	if err != nil {
		return aiprovider.Provider{}, err
	}
	if setting == nil || setting.GetApiKey() == "" {
		return aiprovider.Provider{}, husonymerrors.NewFailedPrecondition(
			"this account has no AI provider: an administrator of the account sets one in the settings, under AI",
		)
	}
	return aiprovider.Provider{
		BaseURL: setting.GetBaseUrl(),
		APIKey:  setting.GetApiKey(),
		Model:   setting.GetModel(),
	}, nil
}

// providerError says what went wrong with the provider in the terms of the caller: a
// refusal is the setting's to fix, anything else is the provider being unavailable.
func providerError(err error) error {
	var status *aiprovider.StatusError
	if errors.As(err, &status) && status.IsClientError() {
		return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf(
			"%w. Check the AI provider in the settings of the account", status,
		))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return connect.NewError(connect.CodeDeadlineExceeded, errors.New("the AI provider did not answer in time"))
	}
	return connect.NewError(connect.CodeUnavailable, err)
}

func toTransformerRequest(
	msg *mgmtv1alpha1.GenerateJavascriptTransformerRequest,
	categories []string,
) *javascript_draft.TransformerRequest {
	facts := msg.GetSchemaFacts()
	req := &javascript_draft.TransformerRequest{
		Have:       msg.GetHave(),
		Want:       msg.GetWant(),
		Category:   facts.GetDataCategory(),
		DataType:   facts.GetSqlType(),
		MaxLength:  maxLengthOf(facts),
		Categories: categories,
	}
	if facts != nil && facts.IsNullable != nil {
		nullable := facts.GetIsNullable()
		req.IsNullable = &nullable
	}
	if facts != nil && facts.IsUnique != nil {
		unique := facts.GetIsUnique()
		req.IsUnique = &unique
	}
	return req
}

func maxLengthOf(facts *mgmtv1alpha1.TransformerSchemaFacts) *int32 {
	if facts == nil || facts.MaxLength == nil {
		return nil
	}
	length := facts.GetMaxLength()
	return &length
}

// answer is what the model is asked to answer with.
type answer struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Code        string   `json:"code"`
	Categories  []string `json:"categories"`
	Locale      string   `json:"locale"`
	Guarantees  []string `json:"guarantees"`
	Labels      []string `json:"labels"`
}

var (
	localePattern = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)
	// codeFence is a markdown fence a model wraps its answer in, though asked not to.
	codeFence = regexp.MustCompile("(?s)^```[a-zA-Z]*\\s*(.*?)\\s*```$")
)

// parseAnswer reads the model's answer into what the catalogue takes, and keeps only what
// it may take: categories the detection reports, guarantees that exist, a locale that is a
// tag, labels the create RPC accepts and a name it accepts. A model is asked for all of
// that and does not always comply; what it got wrong is dropped, not trusted.
func parseAnswer(raw string, categories []string) (*answer, error) {
	text := strings.TrimSpace(raw)
	if match := codeFence.FindStringSubmatch(text); match != nil {
		text = match[1]
	}
	// Some models write a sentence before the object: read from its first brace to its last.
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return nil, errors.New("no JSON object in the answer")
	}

	parsed := &answer{}
	if err := json.Unmarshal([]byte(text[start:end+1]), parsed); err != nil {
		return nil, fmt.Errorf("the answer is not the JSON asked for: %w", err)
	}

	parsed.Code = strings.TrimSpace(parsed.Code)
	if match := codeFence.FindStringSubmatch(parsed.Code); match != nil {
		parsed.Code = match[1]
	}
	if parsed.Code == "" {
		return nil, errors.New("the answer has no code")
	}

	parsed.Name = slugify(parsed.Name)
	parsed.Description = strings.TrimSpace(parsed.Description)

	known := []string{}
	for _, category := range parsed.Categories {
		category = strings.TrimSpace(category)
		if slices.Contains(categories, category) && !slices.Contains(known, category) {
			known = append(known, category)
		}
	}
	parsed.Categories = known

	parsed.Locale = strings.TrimSpace(parsed.Locale)
	if !localePattern.MatchString(parsed.Locale) {
		parsed.Locale = ""
	}

	guarantees := []string{}
	for _, guarantee := range parsed.Guarantees {
		guarantee = strings.TrimSpace(guarantee)
		if slices.Contains(javascript_draft.Guarantees, javascript_draft.Guarantee(guarantee)) &&
			!slices.Contains(guarantees, guarantee) {
			guarantees = append(guarantees, guarantee)
		}
	}
	// A transformer the AI writes is deterministic, whatever the answer declares: the same
	// value must come out the same on every run, or the joins of the destination break. It
	// is declared, so that the verification checks it on every answer.
	if !slices.Contains(guarantees, string(javascript_draft.GuaranteeDeterministic)) {
		guarantees = append([]string{string(javascript_draft.GuaranteeDeterministic)}, guarantees...)
	}
	// Keeping a format or a length means something for a value with a fixed layout -- a postal
	// code, a phone number, an IBAN -- and nothing for a name or a city, whose replacement
	// has its own length. Declared for those, it is dropped rather than failed.
	if len(parsed.Categories) > 0 && !slices.ContainsFunc(parsed.Categories, hasFixedLayout) {
		guarantees = slices.DeleteFunc(guarantees, func(g string) bool {
			return g == string(javascript_draft.GuaranteeKeepsFormat) || g == string(javascript_draft.GuaranteeKeepsLength)
		})
	}
	parsed.Guarantees = guarantees

	labels := []string{}
	for _, label := range parsed.Labels {
		label = strings.Join(strings.Fields(label), " ")
		if label == "" || len([]rune(label)) > 50 || slices.Contains(labels, label) {
			continue
		}
		labels = append(labels, label)
		if len(labels) == 5 {
			break
		}
	}
	parsed.Labels = labels

	return parsed, nil
}

// firstCategory is the category the samples are taken for, as samplesFor chooses it.
func firstCategory(categories []string, requested string) string {
	for _, category := range categories {
		if _, ok := fakeSamples[category]; ok {
			return category
		}
	}
	return requested
}

// fixedLayout are the categories whose values have a layout of their own: digits and
// separators at their place, a length the format sets.
var fixedLayout = []string{
	"bank_account", "birth_date", "credit_card", "iban", "ip_address", "mac_address",
	"national_id", "nir", "phone_number", "postal_code", "siret", "ssn",
}

func hasFixedLayout(category string) bool {
	return slices.Contains(fixedLayout, category)
}

func (a *answer) guaranteeSet() map[javascript_draft.Guarantee]bool {
	set := map[javascript_draft.Guarantee]bool{}
	for _, guarantee := range a.Guarantees {
		set[javascript_draft.Guarantee(guarantee)] = true
	}
	return set
}

var guaranteeDtos = map[javascript_draft.Guarantee]mgmtv1alpha1.TransformerGuarantee{
	javascript_draft.GuaranteeDeterministic:   mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_DETERMINISTIC,
	javascript_draft.GuaranteeKeepsFormat:     mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_KEEPS_FORMAT,
	javascript_draft.GuaranteeKeepsLength:     mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_KEEPS_LENGTH,
	javascript_draft.GuaranteeUnique:          mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_UNIQUE,
	javascript_draft.GuaranteeValidCheckDigit: mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_VALID_CHECK_DIGIT,
}

// suggestFor is the declaration the transformer is created with: none without a category,
// since a declaration names at least one.
func (a *answer) suggestFor() *mgmtv1alpha1.TransformerSuggestFor {
	if len(a.Categories) == 0 {
		return nil
	}
	suggestFor := &mgmtv1alpha1.TransformerSuggestFor{Categories: a.Categories}
	if a.Locale != "" {
		locale := a.Locale
		suggestFor.Locale = &locale
	}
	for _, guarantee := range a.Guarantees {
		suggestFor.Guarantees = append(suggestFor.Guarantees, guaranteeDtos[javascript_draft.Guarantee(guarantee)])
	}
	return suggestFor
}

// slugify turns a name into one CreateUserDefinedTransformer takes: lowercase letters,
// digits and hyphens, 3 to 100 of them. Accents are dropped rather than the letters
// carrying them: "prénom-italien" becomes "prenom-italien".
func slugify(name string) string {
	decomposed := norm.NFD.String(strings.ToLower(name))
	var b strings.Builder
	hyphen := false
	for _, r := range decomposed {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			hyphen = false
		default:
			if !hyphen && b.Len() > 0 {
				b.WriteByte('-')
				hyphen = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-")
	if len(slug) > 100 {
		slug = strings.Trim(slug[:100], "-")
	}
	if len(slug) < 3 {
		return "transformer-ia"
	}
	return slug
}
