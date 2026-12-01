package v1alpha1_accountsettingservice

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	db_queries "github.com/fishtre-compagnie/husonym/backend/gen/go/db"
	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/backend/internal/aiprovider"
	"github.com/fishtre-compagnie/husonym/internal/encrypt/protosecret"
	"github.com/fishtre-compagnie/husonym/internal/husonymdb"
	"github.com/fishtre-compagnie/husonym/internal/safehttp"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func aiConfig(baseURL, key, model string) *mgmtv1alpha1.AccountSettingConfig {
	return &mgmtv1alpha1.AccountSettingConfig{
		Config: &mgmtv1alpha1.AccountSettingConfig_AiProvider{
			AiProvider: &mgmtv1alpha1.AiProvider{BaseUrl: baseURL, ApiKey: key, Model: model},
		},
	}
}

// aiRow is what the column holds for an AI provider: its key encrypted.
func (f *fixture) aiRow(t *testing.T, config *mgmtv1alpha1.AccountSettingConfig) db_queries.HusonymApiAccountSetting {
	t.Helper()
	encrypted, err := protosecret.Encrypt(f.encryptor, config)
	require.NoError(t, err)
	stored, err := json.Marshal(encrypted)
	require.NoError(t, err)
	accountUuid, err := husonymdb.ToUuid(anAccountId)
	require.NoError(t, err)
	return db_queries.HusonymApiAccountSetting{
		ID:          newPgUuid(t),
		AccountID:   accountUuid,
		Config:      stored,
		SettingType: pgtype.Text{String: settingTypeAiProvider, Valid: true},
		CreatedAt:   pgtype.Timestamptz{Time: time.Now(), Valid: true},
		UpdatedAt:   pgtype.Timestamptz{Time: time.Now(), Valid: true},
	}
}

// writtenConfig captures what an upsert writes, decrypted, and answers with it.
func (f *fixture) expectUpsert(t *testing.T) *mgmtv1alpha1.AccountSettingConfig {
	t.Helper()
	written := &mgmtv1alpha1.AccountSettingConfig{}
	f.querier.On("UpsertAccountSetting", mock.Anything, mock.Anything, mock.Anything).
		Once().
		Return(func(_ context.Context, _ db_queries.DBTX, params db_queries.UpsertAccountSettingParams) (db_queries.HusonymApiAccountSetting, error) {
			require.NotContains(t, string(params.Config), "sk-", "the key never lands in clear")
			stored := &mgmtv1alpha1.AccountSettingConfig{}
			require.NoError(t, json.Unmarshal(params.Config, stored))
			decrypted, err := protosecret.Decrypt(f.encryptor, stored)
			require.NoError(t, err)
			written.Config = decrypted.Config
			return f.aiRow(t, decrypted), nil
		})
	return written
}

func TestSetAccountSettingWritesAnAiProviderWithItsKeyEncrypted(t *testing.T) {
	f := newFixture(t, &Config{AiProviderPolicy: safehttp.Policy{AllowPrivate: true}})
	f.allowUser(t, true)
	written := f.expectUpsert(t)

	resp, err := f.svc.SetAccountSetting(context.Background(), connect.NewRequest(
		&mgmtv1alpha1.SetAccountSettingRequest{
			AccountId: anAccountId,
			Config:    aiConfig("", " sk-a-key ", " gpt-4o-mini "),
		},
	))
	require.NoError(t, err)

	require.Equal(t, aiprovider.DefaultBaseURL, written.GetAiProvider().GetBaseUrl(), "an empty base URL is the default one")
	require.Equal(t, "sk-a-key", written.GetAiProvider().GetApiKey())
	require.Equal(t, "gpt-4o-mini", written.GetAiProvider().GetModel())

	require.Empty(t, resp.Msg.GetSetting().GetConfig().GetAiProvider().GetApiKey(), "the key never comes back")
	require.Equal(
		t,
		protosecret.Fingerprint("sk-a-key"),
		resp.Msg.GetSetting().GetSecretFingerprints()["ai_provider.api_key"],
	)
}

func TestSetAccountSettingKeepsTheHeldKeyWhenNoneIsTyped(t *testing.T) {
	f := newFixture(t, &Config{AiProviderPolicy: safehttp.Policy{AllowPrivate: true}})
	f.allowUser(t, true)
	f.querier.On("GetAccountSettingByType", mock.Anything, mock.Anything, mock.Anything).
		Once().
		Return(f.aiRow(t, aiConfig(aiprovider.DefaultBaseURL, "sk-held", "gpt-4o")), nil)
	written := f.expectUpsert(t)

	_, err := f.svc.SetAccountSetting(context.Background(), connect.NewRequest(
		&mgmtv1alpha1.SetAccountSettingRequest{
			AccountId: anAccountId,
			Config:    aiConfig("", "", "gpt-4o-mini"),
		},
	))
	require.NoError(t, err)
	require.Equal(t, "sk-held", written.GetAiProvider().GetApiKey())
	require.Equal(t, "gpt-4o-mini", written.GetAiProvider().GetModel())
}

func TestSetAccountSettingRefusesAnAiProviderWithoutAKey(t *testing.T) {
	f := newFixture(t, &Config{AiProviderPolicy: safehttp.Policy{AllowPrivate: true}})
	f.allowUser(t, true)
	f.querier.On("GetAccountSettingByType", mock.Anything, mock.Anything, mock.Anything).
		Once().
		Return(db_queries.HusonymApiAccountSetting{}, pgx.ErrNoRows)

	_, err := f.svc.SetAccountSetting(context.Background(), connect.NewRequest(
		&mgmtv1alpha1.SetAccountSettingRequest{
			AccountId: anAccountId,
			Config:    aiConfig("", "", "gpt-4o-mini"),
		},
	))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), err)
}

func TestSetAccountSettingRefusesAnAiProviderOutOfReach(t *testing.T) {
	for _, baseURL := range []string{
		"http://api.example.com/v1",
		"https://127.0.0.1/v1",
		"https://169.254.169.254/latest",
	} {
		t.Run(baseURL, func(t *testing.T) {
			f := newFixture(t, &Config{})
			f.allowUser(t, true)

			_, err := f.svc.SetAccountSetting(context.Background(), connect.NewRequest(
				&mgmtv1alpha1.SetAccountSettingRequest{
					AccountId: anAccountId,
					Config:    aiConfig(baseURL, "sk-a-key", "m"),
				},
			))
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), err)
		})
	}
}

func TestAccountAiProviderReadsTheKeyInClear(t *testing.T) {
	f := newFixture(t, &Config{})
	f.querier.On("GetAccountSettingByType", mock.Anything, mock.Anything, mock.Anything).
		Once().
		Return(f.aiRow(t, aiConfig(aiprovider.DefaultBaseURL, "sk-held", "gpt-4o")), nil)

	accountUuid, err := husonymdb.ToUuid(anAccountId)
	require.NoError(t, err)
	provider, err := f.svc.AccountAiProvider(context.Background(), accountUuid)
	require.NoError(t, err)
	require.Equal(t, "sk-held", provider.GetApiKey())
}

func TestAccountAiProviderIsNilWhenNoneIsDeclared(t *testing.T) {
	f := newFixture(t, &Config{})
	f.querier.On("GetAccountSettingByType", mock.Anything, mock.Anything, mock.Anything).
		Once().
		Return(db_queries.HusonymApiAccountSetting{}, pgx.ErrNoRows)

	provider, err := f.svc.AccountAiProvider(context.Background(), pgtype.UUID{})
	require.NoError(t, err)
	require.Nil(t, provider)
}

// fakeProvider answers the list of models and a completion, each with its status and body.
func fakeProvider(t *testing.T, modelsStatus int, modelsBody string, chatStatus int, chatBody string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.WriteHeader(modelsStatus)
			_, _ = w.Write([]byte(modelsBody))
		case "/v1/chat/completions":
			w.WriteHeader(chatStatus)
			_, _ = w.Write([]byte(chatBody))
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestTestAccountSettingTriesTheAiProvider(t *testing.T) {
	const answer = `{"choices":[{"message":{"content":"ok"}}]}`
	cases := []struct {
		name         string
		modelsStatus int
		modelsBody   string
		chatStatus   int
		chatBody     string
		ok           bool
		lastCheck    string
		lastLevel    mgmtv1alpha1.SettingCheckLevel
		detailHas    string
	}{
		{
			name:         "a model that answers",
			modelsStatus: 200, modelsBody: `{"data":[{"id":"gpt-4o-mini"}]}`,
			chatStatus: 200, chatBody: answer,
			ok: true, lastCheck: checkAiModel, lastLevel: mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_INFO,
		},
		{
			// A provider lists the models of every plan and refuses the others when called:
			// Mistral answers 402, with its explanation at the top level of the body.
			name:         "a model the plan does not include",
			modelsStatus: 200, modelsBody: `{"data":[{"id":"gpt-4o-mini"}]}`,
			chatStatus: 402, chatBody: `{"object":"error","message":"model not included in your plan"}`,
			ok: false, lastCheck: checkAiModel, lastLevel: mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_BLOCKING,
			detailHas: "model not included in your plan",
		},
		{
			name:         "a model it does not know",
			modelsStatus: 200, modelsBody: `{"data":[{"id":"gpt-4o"}]}`,
			chatStatus: 404, chatBody: `{"error":{"message":"no such model"}}`,
			ok: false, lastCheck: checkAiModel, lastLevel: mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_BLOCKING,
			detailHas: "no such model",
		},
		{
			name:         "a quota reached",
			modelsStatus: 200, modelsBody: `{"data":[{"id":"gpt-4o-mini"}]}`,
			chatStatus: 429, chatBody: `{"error":{"message":"slow down"}}`,
			ok: true, lastCheck: checkAiModel, lastLevel: mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_WARNING,
		},
		{
			name:         "a refused key",
			modelsStatus: 401, modelsBody: `{"error":{"message":"bad key"}}`,
			ok: false, lastCheck: checkAiKey, lastLevel: mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_BLOCKING,
		},
		{
			name:         "not a provider",
			modelsStatus: 404, modelsBody: `not found`,
			ok: false, lastCheck: checkAiReachable, lastLevel: mgmtv1alpha1.SettingCheckLevel_SETTING_CHECK_LEVEL_BLOCKING,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := fakeProvider(t, tc.modelsStatus, tc.modelsBody, tc.chatStatus, tc.chatBody)
			f := newFixture(t, &Config{
				AiProviderPolicy: safehttp.Policy{AllowPrivate: true},
				AiClient:         aiprovider.NewWithHTTPClient(server.Client()),
			})
			f.allowUser(t, true)

			resp, err := f.svc.TestAccountSetting(context.Background(), connect.NewRequest(
				&mgmtv1alpha1.TestAccountSettingRequest{
					AccountId: anAccountId,
					Config:    aiConfig(server.URL+"/v1", "sk-a-key", "gpt-4o-mini"),
				},
			))
			require.NoError(t, err)
			require.Equal(t, tc.ok, resp.Msg.GetOk())
			checks := resp.Msg.GetChecks()
			require.NotEmpty(t, checks)
			last := checks[len(checks)-1]
			require.Equal(t, tc.lastCheck, last.GetCheck())
			require.Equal(t, tc.lastLevel, last.GetLevel())
			if tc.detailHas != "" {
				require.Contains(t, last.GetDetail(), tc.detailHas)
			}
			for _, check := range checks {
				require.NotContains(t, check.GetDetail(), "sk-a-key")
			}
		})
	}
}

func TestTestAccountSettingRefusesAnAiProviderOutOfReach(t *testing.T) {
	f := newFixture(t, &Config{AiClient: aiprovider.NewWithHTTPClient(http.DefaultClient)})
	f.allowUser(t, true)

	resp, err := f.svc.TestAccountSetting(context.Background(), connect.NewRequest(
		&mgmtv1alpha1.TestAccountSettingRequest{
			AccountId: anAccountId,
			Config:    aiConfig("http://127.0.0.1:11434/v1", "sk-a-key", "llama3"),
		},
	))
	require.NoError(t, err)
	require.False(t, resp.Msg.GetOk())
}
