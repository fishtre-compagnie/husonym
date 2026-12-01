package v1alpha1_transformersservice

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	javascript_draft "github.com/fishtre-compagnie/husonym/internal/javascript/draft"
	"github.com/fishtre-compagnie/husonym/worker/pkg/athanor/runner"
)

// fakeSamples are the values a written transformer is tried on, by data category. Every
// one of them is invented here: a transformer the AI wrote is shown at work on these, never
// on a value of a database.
var fakeSamples = map[string][]any{
	"person_first_name": {"Claire", "Julien", "Inès", "Jean-Marc"},
	"person_last_name":  {"Moreau", "Girard", "Le Gall", "Dupont-Aignan"},
	"person_full_name":  {"Claire Moreau", "Julien Girard", "Inès Le Gall", "Jean-Marc Dupont"},
	"email": {
		"claire.moreau@exemple.test",
		"j.girard@exemple.test",
		"ines.legall+promo@exemple.test",
		"contact@societe-fictive.test",
	},
	"phone_number":   {"06 12 34 56 78", "+33 6 98 76 54 32", "01.23.45.67.89", "0712345678"},
	"city":           {"Nantes", "Lille", "Saint-Étienne", "Aix-en-Provence"},
	"country":        {"France", "Belgique", "Italie", "Canada"},
	"state":          {"Bretagne", "Occitanie", "Normandie", "Grand Est"},
	"postal_code":    {"44000", "59000", "13100", "75011"},
	"street_address": {"12 rue des Lilas", "3 bis avenue Foch", "45 boulevard Voltaire", "8 impasse du Moulin"},
	"username":       {"cmoreau", "julien_g", "ines.lg", "jm-dupont42"},
	"birth_date":     {"1985-03-14", "1992-11-02", "1978-07-30", "2001-01-09"},
	"age":            {int64(34), int64(52), int64(19), int64(71)},
	"salary":         {int64(32000), int64(45500), int64(28750), int64(61000)},
	"gender":         {"F", "M", "F", "M"},
	"marital_status": {"marié", "célibataire", "divorcé", "pacsé"},
	"iban": {
		"FR7630006000011234567890189",
		"FR1420041010050500013M02606",
		"DE89370400440532013000",
		"IT60X0542811101000000123456",
	},
	"bank_account": {"00012345678", "12345678901", "98765432100", "55566677788"},
	"credit_card":  {"4970 1012 3456 7890", "5130 1234 5678 9012", "4970101234567890", "3714 496353 98431"},
	"ip_address":   {"192.0.2.15", "198.51.100.42", "203.0.113.7", "2001:db8::1"},
	"mac_address":  {"00:1A:2B:3C:4D:5E", "02:42:ac:11:00:02", "3C-5A-B4-01-02-03", "00:00:5e:00:53:af"},
	"nir":          {"1 85 03 44 109 123 45", "2 92 11 59 350 456 78", "185034410912345", "292115935045678"},
	"ssn":          {"123-45-6789", "987-65-4321", "078-05-1120", "219-09-9999"},
	"national_id":  {"AB1234567", "123456789012", "X1234567Z", "CD9876543"},
	"siret":        {"73282932000074", "55210055400013", "44306184100047", "38012986600025"},
	"secret":       {"s3cr3t-Passw0rd", "hunter2", "correct horse battery staple", "Tr0ub4dor&3"},
	"password_hash": {
		"$2b$12$C6UzMDM.H6dfI/f/IKxGhuK1A4Z0bP1dDqo2ZcF0o5sEw1eZK2Dq.",
		"5f4dcc3b5aa765d61d8327deb882cf99",
		"e10adc3949ba59abbe56e057f20f883e",
		"$argon2id$v=19$m=65536,t=3,p=4$c29tZXNhbHQ$RdescudvJCsgt3ub+b+dWRWJTmaaJObG",
	},
}

// genericSamples are tried when no category says what the values look like.
var genericSamples = []any{"CLI-004512", "Texte libre 12", "AB12 cd34", "valeur-42"}

// samplesFor returns the invented values a transformer declared for these categories is
// tried on: the first category the table knows, the request's own otherwise, then generic.
func samplesFor(categories []string, requested string) []any {
	for _, category := range categories {
		if samples, ok := fakeSamples[category]; ok {
			return samples
		}
	}
	if samples, ok := fakeSamples[requested]; ok {
		return samples
	}
	return genericSamples
}

// The checks of a written transformer, as stable identifiers a screen translates.
const (
	checkRuns          = "runs"
	checkNoRandomness  = "no_randomness"
	checkChangesValue  = "changes_value"
	checkKeepsNull     = "keeps_null"
	checkDeterministic = "deterministic"
	checkKeepsFormat   = "keeps_format"
	checkKeepsLength   = "keeps_length"
	checkUnique        = "unique"
	checkMaxLength     = "max_length"
)

// verifyInput is what the code is checked against: what it declares, and what the schema
// says when the transformer is made for a column.
type verifyInput struct {
	code    string
	samples []any
	// category is the data category the samples are of, when known.
	category string
	// spread asks for the spread of the outputs to be measured.
	spread     bool
	guarantees map[javascript_draft.Guarantee]bool
	nullable   bool
	maxLength  *int32
}

// trialColumn is the column the code is tried as: its name is not seen by the code, which
// receives the value.
const trialColumn = "value"

// verifyTransformer runs the code on the invented values, each twice in the same trial so
// that the deterministic functions derive from the same key, then a null, and checks what
// came out against what was declared.
//
// It returns an error only when the trial itself could not run; a code that fails is a
// verification that does not pass.
func verifyTransformer(
	ctx context.Context,
	in *verifyInput,
) (*mgmtv1alpha1.JavascriptTransformerVerification, error) {
	rules := []runner.JavascriptRule{{
		Column: trialColumn,
		Config: &mgmtv1alpha1.TransformerConfig{
			Config: &mgmtv1alpha1.TransformerConfig_TransformJavascriptConfig{
				TransformJavascriptConfig: &mgmtv1alpha1.TransformJavascript{Code: in.code},
			},
		},
	}}

	rows := make([]map[string]any, 0, 2*len(in.samples)+1)
	for _, sample := range in.samples {
		rows = append(rows, map[string]any{trialColumn: sample})
	}
	for _, sample := range in.samples {
		rows = append(rows, map[string]any{trialColumn: sample})
	}
	rows = append(rows, map[string]any{trialColumn: nil})

	out, failure, err := runTrial(ctx, rules, rows, tryMemoryLimit)
	if err != nil {
		return nil, err
	}
	if failure != nil {
		return verifyEachAlone(ctx, rules, in, failure)
	}

	n := len(in.samples)
	first := make([]any, n)
	second := make([]any, n)
	for i := range n {
		first[i] = out[i][trialColumn]
		second[i] = out[n+i][trialColumn]
	}
	nullOut := out[2*n][trialColumn]

	verification := &mgmtv1alpha1.JavascriptTransformerVerification{}
	for i, sample := range in.samples {
		verification.Samples = append(verification.Samples, &mgmtv1alpha1.JavascriptTransformerSample{
			Input:  displayPtr(sample),
			Output: displayPtr(first[i]),
		})
	}
	verification.Samples = append(verification.Samples, &mgmtv1alpha1.JavascriptTransformerSample{
		Output: displayPtr(nullOut),
	})

	verification.Checks = append(verification.Checks,
		checkRandomness(in.code),
		passed(checkRuns),
		checkChanges(in.samples, first),
		checkNull(nullOut, in.nullable),
	)
	if in.guarantees[javascript_draft.GuaranteeDeterministic] {
		verification.Checks = append(verification.Checks, checkSame(in.samples, first, second))
	}
	if in.guarantees[javascript_draft.GuaranteeKeepsFormat] {
		verification.Checks = append(verification.Checks, checkShape(in.samples, first))
	}
	if in.guarantees[javascript_draft.GuaranteeKeepsLength] {
		verification.Checks = append(verification.Checks, checkLength(in.samples, first))
	}
	if in.guarantees[javascript_draft.GuaranteeUnique] {
		verification.Checks = append(verification.Checks, checkDistinct(in.samples, first))
	}
	if in.maxLength != nil {
		verification.Checks = append(verification.Checks, checkBound(first, *in.maxLength))
	}
	if in.spread {
		if check := checkSpreadOf(ctx, rules, in); check != nil {
			verification.Checks = append(verification.Checks, check)
		}
	}

	verification.Ok = true
	for _, check := range verification.GetChecks() {
		verification.Ok = verification.Ok && check.GetPassed()
	}
	return verification, nil
}

// verifyEachAlone tries every value alone once the trial of all of them failed, so that the
// preview shows which values the code fails on and what it made of the others.
func verifyEachAlone(
	ctx context.Context,
	rules []runner.JavascriptRule,
	in *verifyInput,
	firstFailure *runner.RuleFailure,
) (*mgmtv1alpha1.JavascriptTransformerVerification, error) {
	verification := &mgmtv1alpha1.JavascriptTransformerVerification{}
	values := append(append([]any{}, in.samples...), nil)
	for _, value := range values {
		sample := &mgmtv1alpha1.JavascriptTransformerSample{Input: displayPtr(value)}
		out, failure, err := runTrial(ctx, rules, []map[string]any{{trialColumn: value}}, tryMemoryLimit)
		switch {
		case err != nil:
			return nil, err
		case failure != nil:
			message := failure.Message
			sample.Error = &message
		default:
			sample.Output = displayPtr(out[0][trialColumn])
		}
		verification.Samples = append(verification.Samples, sample)
	}
	verification.Checks = []*mgmtv1alpha1.JavascriptTransformerCheck{{
		Check:  checkRuns,
		Passed: false,
		Detail: firstFailure.Message,
	}}
	return verification, nil
}

func checkChanges(samples, outputs []any) *mgmtv1alpha1.JavascriptTransformerCheck {
	for i, sample := range samples {
		if outputs[i] != nil && display(outputs[i]) == display(sample) {
			return failed(checkChangesValue, fmt.Sprintf("%s comes out unchanged: it would be left in clear", display(sample)))
		}
	}
	return passed(checkChangesValue)
}

func checkNull(output any, nullable bool) *mgmtv1alpha1.JavascriptTransformerCheck {
	if nullable && output != nil {
		return failed(checkKeepsNull, fmt.Sprintf("null comes out as %s", display(output)))
	}
	if !nullable && output == nil {
		return failed(checkKeepsNull, "null comes out as null, which the column rejects")
	}
	return passed(checkKeepsNull)
}

// randomness finds what makes a code give another output for the same input on another
// run: the clock and the random generators. Running a value twice catches them within a
// trial; this names them before, and catches a code that would only differ across runs.
var randomness = regexp.MustCompile(
	`\bMath\s*\.\s*random\b|\bnew\s+Date\b|\bDate\s*\.\s*now\b|\bDate\s*\(|\bperformance\s*\.\s*now\b|\bcrypto\s*\.`,
)

func checkRandomness(code string) *mgmtv1alpha1.JavascriptTransformerCheck {
	if found := randomness.FindString(code); found != "" {
		return failed(checkNoRandomness, fmt.Sprintf(
			"the code calls %s: a value would not come out the same from one run to the next", found,
		))
	}
	return passed(checkNoRandomness)
}

func checkSame(samples, first, second []any) *mgmtv1alpha1.JavascriptTransformerCheck {
	for i, sample := range samples {
		if display(first[i]) != display(second[i]) {
			return failed(checkDeterministic, fmt.Sprintf(
				"%s comes out as %s, then as %s", display(sample), display(first[i]), display(second[i]),
			))
		}
	}
	return passed(checkDeterministic)
}

func checkShape(samples, outputs []any) *mgmtv1alpha1.JavascriptTransformerCheck {
	for i, sample := range samples {
		if shape(display(sample)) != shape(display(outputs[i])) {
			return failed(checkKeepsFormat, fmt.Sprintf(
				"%s comes out as %s, which has another shape", display(sample), display(outputs[i]),
			))
		}
	}
	return passed(checkKeepsFormat)
}

func checkLength(samples, outputs []any) *mgmtv1alpha1.JavascriptTransformerCheck {
	for i, sample := range samples {
		if utf8.RuneCountInString(display(sample)) != utf8.RuneCountInString(display(outputs[i])) {
			return failed(checkKeepsLength, fmt.Sprintf(
				"%s comes out as %s, which has another length", display(sample), display(outputs[i]),
			))
		}
	}
	return passed(checkKeepsLength)
}

func checkDistinct(samples, outputs []any) *mgmtv1alpha1.JavascriptTransformerCheck {
	seen := map[string]string{}
	for i, sample := range samples {
		out := display(outputs[i])
		if other, ok := seen[out]; ok && other != display(sample) {
			return failed(checkUnique, fmt.Sprintf(
				"%s and %s both come out as %s", other, display(sample), out,
			))
		}
		seen[out] = display(sample)
	}
	return passed(checkUnique)
}

func checkBound(outputs []any, maxLength int32) *mgmtv1alpha1.JavascriptTransformerCheck {
	for _, output := range outputs {
		if output == nil {
			continue
		}
		if utf8.RuneCountInString(display(output)) > int(maxLength) {
			return failed(checkMaxLength, fmt.Sprintf(
				"%s is longer than %d characters", display(output), maxLength,
			))
		}
	}
	return passed(checkMaxLength)
}

// shape is what keeping the format means: every digit a 9, every letter an a, every other
// character itself. "06 12-34" and "07 98-76" have the same shape.
func shape(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch {
		case unicode.IsDigit(r):
			b.WriteRune('9')
		case unicode.IsLetter(r):
			b.WriteRune('a')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func passed(check string) *mgmtv1alpha1.JavascriptTransformerCheck {
	return &mgmtv1alpha1.JavascriptTransformerCheck{Check: check, Passed: true}
}

func failed(check, detail string) *mgmtv1alpha1.JavascriptTransformerCheck {
	return &mgmtv1alpha1.JavascriptTransformerCheck{Check: check, Passed: false, Detail: detail}
}

// display is how a value reads in the preview: a string as it is, anything else as the
// trial shows it.
func display(value any) string {
	switch v := displayable(value).(type) {
	case nil:
		return "null"
	case string:
		return v
	default:
		return fmt.Sprint(v)
	}
}

// displayPtr is display for a field that tells null from a value: unset for null.
func displayPtr(value any) *string {
	if value == nil {
		return nil
	}
	s := display(value)
	return &s
}
