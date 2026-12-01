package v1alpha1_transformersservice

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/backend/internal/aiprovider"
	"github.com/fishtre-compagnie/husonym/backend/internal/userdata"
	"github.com/fishtre-compagnie/husonym/backend/internal/userdata/userdatatest"
	javascript_draft "github.com/fishtre-compagnie/husonym/internal/javascript/draft"
	"github.com/fishtre-compagnie/husonym/internal/rbac"
	"github.com/fishtre-compagnie/husonym/internal/testutil"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// The request of GenerateJavascriptTransformer is everything that leaves for the account's
// AI provider. This is the list of what it may hold: the user's two sentences and facts of a
// schema. A field added to the request, or to the messages it carries, fails this test until
// it is added here -- knowingly, after checking that it cannot carry a value of a database.
func TestTheGenerationRequestCarriesNoValue(t *testing.T) {
	allowed := map[string]protoreflect.Kind{
		"account_id":                 protoreflect.StringKind,
		"have":                       protoreflect.StringKind,
		"want":                       protoreflect.StringKind,
		"schema_facts":               protoreflect.MessageKind,
		"schema_facts.data_category": protoreflect.StringKind,
		"schema_facts.sql_type":      protoreflect.StringKind,
		"schema_facts.is_unique":     protoreflect.BoolKind,
		"schema_facts.is_nullable":   protoreflect.BoolKind,
		"schema_facts.max_length":    protoreflect.Int32Kind,
	}

	got := map[string]protoreflect.Kind{}
	var walk func(desc protoreflect.MessageDescriptor, prefix string)
	walk = func(desc protoreflect.MessageDescriptor, prefix string) {
		fields := desc.Fields()
		for i := range fields.Len() {
			field := fields.Get(i)
			path := prefix + string(field.Name())
			require.Falsef(t, field.IsList() || field.IsMap(), "%s is a list or a map: a way to carry rows", path)
			got[path] = field.Kind()
			if field.Kind() == protoreflect.MessageKind {
				walk(field.Message(), path+".")
			}
		}
	}
	walk((&mgmtv1alpha1.GenerateJavascriptTransformerRequest{}).ProtoReflect().Descriptor(), "")
	require.Equal(t, allowed, got)
}

func TestParseAnswerKeepsOnlyWhatTheCatalogueTakes(t *testing.T) {
	raw := "Voici le transformer :\n```json\n" + `{
  "name": "Prénom italien !",
  "description": "  Remplace chaque prénom par un prénom italien.  ",
  "code": "return pseudo.pick(['Giulia','Marco'], value, 'prenom');",
  "categories": ["person_first_name", "person.name.first", "person_first_name"],
  "locale": "it",
  "guarantees": ["deterministic", "magic", "deterministic"],
  "labels": ["italien", " italien ", "", "` + strings.Repeat("x", 60) + `", "prénom"]
}` + "\n```"
	got, err := parseAnswer(raw, []string{"email", "person_first_name"})
	require.NoError(t, err)
	require.Equal(t, "prenom-italien", got.Name)
	require.Equal(t, "Remplace chaque prénom par un prénom italien.", got.Description)
	require.Equal(t, []string{"person_first_name"}, got.Categories, "unknown and repeated categories are dropped")
	require.Equal(t, []string{"deterministic"}, got.Guarantees)
	require.Equal(t, []string{"italien", "prénom"}, got.Labels)

	suggestFor := got.suggestFor()
	require.Equal(t, []string{"person_first_name"}, suggestFor.GetCategories())
	require.Equal(t, "it", suggestFor.GetLocale())
	require.Equal(t, []mgmtv1alpha1.TransformerGuarantee{
		mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_DETERMINISTIC,
	}, suggestFor.GetGuarantees())
}

func TestParseAnswerRefusesWhatIsNotATransformer(t *testing.T) {
	for _, raw := range []string{
		"I cannot help with that.",
		`{"name": "x"`,
		`{"name": "x", "code": "   "}`,
	} {
		_, err := parseAnswer(raw, nil)
		require.Error(t, err, raw)
	}
}

func TestParseAnswerWithoutCategoryDeclaresNothing(t *testing.T) {
	got, err := parseAnswer(`{"name":"ab","code":"return 'x';","locale":"not a tag"}`, nil)
	require.NoError(t, err)
	require.Equal(t, "transformer-ia", got.Name, "a name too short to be taken is replaced")
	require.Empty(t, got.Locale)
	require.Nil(t, got.suggestFor())
}

func verify(t *testing.T, code string, guarantees ...javascript_draft.Guarantee) *mgmtv1alpha1.JavascriptTransformerVerification {
	t.Helper()
	set := map[javascript_draft.Guarantee]bool{}
	for _, guarantee := range guarantees {
		set[guarantee] = true
	}
	verification, err := verifyTransformer(context.Background(), &verifyInput{
		code:       code,
		samples:    []any{"06 12 34 56 78", "+33 6 98 76 54 32"},
		guarantees: set,
		nullable:   true,
	})
	require.NoError(t, err)
	return verification
}

func checkOf(t *testing.T, v *mgmtv1alpha1.JavascriptTransformerVerification, name string) *mgmtv1alpha1.JavascriptTransformerCheck {
	t.Helper()
	for _, check := range v.GetChecks() {
		if check.GetCheck() == name {
			return check
		}
	}
	t.Fatalf("no check %s", name)
	return nil
}

func TestVerifyPassesACodeThatDoesWhatItDeclares(t *testing.T) {
	v := verify(t,
		`if (value === null) return null;
		 const digits = pseudo.hash(value, 'phone').replace(/[^0-9]/g, '') + '0123456789012345678901234567890';
		 let i = 0;
		 return String(value).replace(/[0-9]/g, () => digits[i++]);`,
		javascript_draft.GuaranteeDeterministic, javascript_draft.GuaranteeKeepsFormat, javascript_draft.GuaranteeKeepsLength,
	)
	require.True(t, v.GetOk(), v.GetChecks())
	require.Len(t, v.GetSamples(), 3, "each value, then null")
	require.Equal(t, "06 12 34 56 78", v.GetSamples()[0].GetInput())
	require.Nil(t, v.GetSamples()[2].Input)
	require.Nil(t, v.GetSamples()[2].Output)
}

func TestVerifyCatchesAValueLeftInClear(t *testing.T) {
	v := verify(t, `return value;`)
	require.False(t, v.GetOk())
	require.False(t, checkOf(t, v, checkChangesValue).GetPassed())
}

func TestVerifyCatchesAFalseDeterminism(t *testing.T) {
	v := verify(t, `return value === null ? null : String(Math.random());`, javascript_draft.GuaranteeDeterministic)
	require.False(t, v.GetOk())
	require.False(t, checkOf(t, v, checkDeterministic).GetPassed())
}

func TestVerifyCatchesAFormatNotKept(t *testing.T) {
	v := verify(t, `return value === null ? null : 'masqué';`, javascript_draft.GuaranteeKeepsFormat)
	require.False(t, v.GetOk())
	require.False(t, checkOf(t, v, checkKeepsFormat).GetPassed())
}

func TestVerifyCatchesANullNotKept(t *testing.T) {
	v := verify(t, `return 'x' + value;`)
	require.False(t, checkOf(t, v, checkKeepsNull).GetPassed())
}

func TestVerifyShowsWhichValuesTheCodeFailsOn(t *testing.T) {
	v := verify(t, `if (String(value).startsWith('+')) throw new Error('boom'); return value === null ? null : 'x';`)
	require.False(t, v.GetOk())
	require.False(t, checkOf(t, v, checkRuns).GetPassed())
	require.Len(t, v.GetSamples(), 3)
	require.Equal(t, "x", v.GetSamples()[0].GetOutput())
	require.Contains(t, v.GetSamples()[1].GetError(), "boom")
}

func TestShape(t *testing.T) {
	require.Equal(t, "99 99-aa", shape("06 12-Ab"))
	require.Equal(t, shape("Inès"), shape("Luca"))
}

func TestSamplesForTakesTheDeclaredCategoryFirst(t *testing.T) {
	require.Equal(t, fakeSamples["email"], samplesFor([]string{"unknown", "email"}, "city"))
	require.Equal(t, fakeSamples["city"], samplesFor(nil, "city"))
	require.Equal(t, genericSamples, samplesFor(nil, ""))
}

// heldProvider is an account that declared a provider.
type heldProvider struct{ provider *mgmtv1alpha1.AiProvider }

func (h heldProvider) AccountAiProvider(context.Context, pgtype.UUID) (*mgmtv1alpha1.AiProvider, error) {
	return h.provider, nil
}

func generationService(t *testing.T) *Service {
	t.Helper()
	enforcer := userdata.NewMockEntityEnforcer(t)
	enforcer.On("EnforceJob", mock.Anything, mock.Anything, rbac.JobAction_Edit).Return(nil)
	users := userdata.NewMockInterface(t)
	users.On("GetUser", mock.Anything).Return(
		userdatatest.NewUser(t, testutil.NewFakeEELicense(testutil.WithIsValid()), enforcer), nil,
	)
	return New(&Config{}, nil, nil, users, nil)
}

func TestGenerateJavascriptTransformerSendsOnlyTheRequestAndVerifiesTheAnswer(t *testing.T) {
	var sent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer sk-account", r.Header.Get("Authorization"))
		var body struct {
			Model    string `json:"model"`
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Equal(t, "a-model", body.Model)
		for _, message := range body.Messages {
			sent += message.Content
		}
		answer, err := json.Marshal(map[string]any{
			"name":        "prenom-italien",
			"description": "Un prénom italien.",
			"code":        "if (value === null) return null; return pseudo.pick(" + jsList("Giulia", 200) + ", value, 'prenom');",
			"categories":  []string{"person_first_name"},
			"locale":      "it",
			"guarantees":  []string{"deterministic"},
			"labels":      []string{"italien"},
		})
		require.NoError(t, err)
		resp, err := json.Marshal(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"content": string(answer)}}},
		})
		require.NoError(t, err)
		_, _ = w.Write(resp)
	}))
	defer server.Close()

	svc := generationService(t)
	svc.UseAiProvider(
		heldProvider{&mgmtv1alpha1.AiProvider{BaseUrl: server.URL, ApiKey: "sk-account", Model: "a-model"}},
		aiprovider.NewWithHTTPClient(server.Client()),
	)
	resp, err := svc.GenerateJavascriptTransformer(context.Background(), connect.NewRequest(
		&mgmtv1alpha1.GenerateJavascriptTransformerRequest{
			AccountId: uuid.NewString(),
			Have:      "un prénom",
			Want:      "un autre prénom, en italien",
		},
	))
	require.NoError(t, err)

	require.Contains(t, sent, `"un prénom"`)
	require.Contains(t, sent, `"un autre prénom, en italien"`)
	require.NotContains(t, sent, "sk-account", "the key goes in the header, never in the prompt")

	require.Equal(t, "prenom-italien", resp.Msg.GetName())
	require.Equal(t, []string{"person_first_name"}, resp.Msg.GetSuggestFor().GetCategories())
	require.True(t, resp.Msg.GetVerification().GetOk(), resp.Msg.GetVerification().GetChecks())
	require.Equal(t, "Claire", resp.Msg.GetVerification().GetSamples()[0].GetInput(), "tried on invented first names")
}

func TestGenerateJavascriptTransformerWithoutAProviderSaysWhy(t *testing.T) {
	svc := generationService(t)
	svc.UseAiProvider(heldProvider{nil}, aiprovider.NewWithHTTPClient(http.DefaultClient))
	_, err := svc.GenerateJavascriptTransformer(context.Background(), connect.NewRequest(
		&mgmtv1alpha1.GenerateJavascriptTransformerRequest{AccountId: uuid.NewString(), Have: "a", Want: "b"},
	))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), err)
}

func TestGenerateJavascriptTransformerReportsARefusalAsTheSettingsToFix(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"message":"The model does not exist"}}`))
	}))
	defer server.Close()

	svc := generationService(t)
	svc.UseAiProvider(
		heldProvider{&mgmtv1alpha1.AiProvider{BaseUrl: server.URL, ApiKey: "k", Model: "nope"}},
		aiprovider.NewWithHTTPClient(server.Client()),
	)
	_, err := svc.GenerateJavascriptTransformer(context.Background(), connect.NewRequest(
		&mgmtv1alpha1.GenerateJavascriptTransformerRequest{AccountId: uuid.NewString(), Have: "a", Want: "b"},
	))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), err)
	require.Contains(t, err.Error(), "The model does not exist")
}

func TestGenerateJavascriptTransformerSendsAFailingCodeBackOnce(t *testing.T) {
	var prompts []string
	codes := []string{
		// The mistake a model made: a domain given to a function that takes the value alone.
		"return pseudo.firstName(value, 'prenom');",
		"if (value === null) return null; return pseudo.pick(" + jsList("Lucía", 200) + ", value, 'prenom');",
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		prompts = append(prompts, body.Messages[len(body.Messages)-1].Content)
		answer, err := json.Marshal(map[string]any{
			"name": "prenom-espagnol", "description": "Un prénom espagnol.", "code": codes[len(prompts)-1],
			"categories": []string{"person_first_name"}, "locale": "es", "guarantees": []string{"deterministic"},
		})
		require.NoError(t, err)
		resp, err := json.Marshal(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"content": string(answer)}}},
		})
		require.NoError(t, err)
		_, _ = w.Write(resp)
	}))
	defer server.Close()

	svc := generationService(t)
	svc.UseAiProvider(
		heldProvider{&mgmtv1alpha1.AiProvider{BaseUrl: server.URL, ApiKey: "k", Model: "m"}},
		aiprovider.NewWithHTTPClient(server.Client()),
	)
	resp, err := svc.GenerateJavascriptTransformer(context.Background(), connect.NewRequest(
		&mgmtv1alpha1.GenerateJavascriptTransformerRequest{AccountId: uuid.NewString(), Have: "des prénoms", Want: "un prénom espagnol"},
	))
	require.NoError(t, err)
	require.Len(t, prompts, 2, "one fix asked, no more")
	require.Contains(t, prompts[1], "Your previous answer failed")
	require.Contains(t, prompts[1], "pseudo.firstName(value, 'prenom')")
	require.True(t, resp.Msg.GetVerification().GetOk(), resp.Msg.GetVerification().GetChecks())
	require.Contains(t, resp.Msg.GetCode(), "pseudo.pick")
}

func TestVerifyRefusesAClockOrARandomGenerator(t *testing.T) {
	for _, code := range []string{
		`return pseudo.pick(['a','b'], value + Math.random(), 'x');`,
		`return value + new Date().getTime();`,
		`return value + Date.now();`,
	} {
		v := verify(t, code)
		require.False(t, v.GetOk(), code)
		require.False(t, checkOf(t, v, checkNoRandomness).GetPassed(), code)
	}
	v := verify(t, `// the Date of birth is shifted elsewhere
return pseudo.pick(['Nîmes','Alès','Uzès'], value, 'ville');`)
	require.True(t, checkOf(t, v, checkNoRandomness).GetPassed(), "a word in a comment is not a call")
}

func TestParseAnswerDeclaresDeterminismAlways(t *testing.T) {
	got, err := parseAnswer(`{"name":"ville-gard","code":"return pseudo.pick(['Nîmes'], value, 'ville');",
"categories":["city"],"guarantees":["keeps_format","keeps_length"]}`, []string{"city", "postal_code"})
	require.NoError(t, err)
	require.Equal(t, []string{"deterministic"}, got.Guarantees,
		"deterministic is added, and a city has no format nor length to keep")

	got, err = parseAnswer(`{"name":"cp-gard","code":"return pseudo.pick(['30000'], value, 'cp');",
"categories":["postal_code"],"guarantees":["keeps_format"]}`, []string{"city", "postal_code"})
	require.NoError(t, err)
	require.Equal(t, []string{"deterministic", "keeps_format"}, got.Guarantees, "a postal code keeps its format")
}

// jsList writes a JavaScript array of n distinct names.
func jsList(stem string, n int) string {
	names := make([]string, 0, n)
	for i := range n {
		names = append(names, fmt.Sprintf("'%s%d'", stem, i))
	}
	return "[" + strings.Join(names, ",") + "]"
}

func TestVerifySpreadCatchesAShortList(t *testing.T) {
	code := `if (value === null) return null; return pseudo.pick(['Nîmes','Alès','Uzès','Vauvert'], value, 'ville');`
	v, err := verifyTransformer(context.Background(), &verifyInput{
		code: code, samples: fakeSamples["city"], category: "city", spread: true, nullable: true,
		guarantees: map[javascript_draft.Guarantee]bool{},
	})
	require.NoError(t, err)
	require.False(t, v.GetOk())
	spread := checkOf(t, v, checkSpread)
	require.False(t, spread.GetPassed())
	require.Contains(t, spread.GetDetail(), "4 distinct results")

	code = "if (value === null) return null; return pseudo.pick(" + jsList("Ville", 400) + ", value, 'ville');"
	v, err = verifyTransformer(context.Background(), &verifyInput{
		code: code, samples: fakeSamples["city"], category: "city", spread: true, nullable: true,
		guarantees: map[javascript_draft.Guarantee]bool{},
	})
	require.NoError(t, err)
	require.True(t, checkOf(t, v, checkSpread).GetPassed(), checkOf(t, v, checkSpread).GetDetail())
}

func TestVerifySpreadLeavesFewValuedCategoriesAlone(t *testing.T) {
	v, err := verifyTransformer(context.Background(), &verifyInput{
		code: `if (value === null) return null; return value === 'F' ? 'M' : 'F';`, samples: fakeSamples["gender"],
		category: "gender", spread: true, nullable: true, guarantees: map[javascript_draft.Guarantee]bool{},
	})
	require.NoError(t, err)
	for _, check := range v.GetChecks() {
		require.NotEqual(t, checkSpread, check.GetCheck())
	}
}
