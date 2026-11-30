package transformercaps

import (
	"slices"
	"testing"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/internal/transformers/catalog"
)

const (
	stringType = mgmtv1alpha1.TransformerDataType_TRANSFORMER_DATA_TYPE_STRING
	int64Type  = mgmtv1alpha1.TransformerDataType_TRANSFORMER_DATA_TYPE_INT64

	scramble       = mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_CHARACTER_SCRAMBLE
	firstName      = mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_FIRST_NAME
	passthrough    = mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_PASSTHROUGH
	null           = mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_NULL
	generateUuid   = mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_UUID
	sha256         = mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_SHA256HASH
	columnDefault  = mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_DEFAULT
	int64Phone     = mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_INT64_PHONE_NUMBER
	javascript     = mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_JAVASCRIPT
	generateEmail  = mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_EMAIL
	transformPhone = mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_PHONE_NUMBER
	scrambleIdent  = mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_SCRAMBLE_IDENTITY

	none = mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_UNSPECIFIED
)

var system = SystemCandidates(true)

func rankedSources(result Result) []mgmtv1alpha1.TransformerSource {
	var out []mgmtv1alpha1.TransformerSource
	for _, r := range result.Ranked {
		out = append(out, r.Source)
	}
	return out
}

func exclusionOf(result Result, source mgmtv1alpha1.TransformerSource) mgmtv1alpha1.TransformerExclusionReason {
	for _, e := range result.Excluded {
		if e.Source == source && e.IsSystem() {
			return e.Reason
		}
	}
	return none
}

func rankedOf(t *testing.T, result Result, match func(Ranked) bool) Ranked {
	t.Helper()
	for _, r := range result.Ranked {
		if match(r) {
			return r
		}
	}
	t.Fatalf("not ranked")
	return Ranked{}
}

func TestRank_StrictFilters(t *testing.T) {
	text := ColumnProfile{Category: "person_first_name", Sensitive: true, DataType: stringType}
	result := Rank(text, system)
	for source, want := range map[mgmtv1alpha1.TransformerSource]mgmtv1alpha1.TransformerExclusionReason{
		passthrough:   mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_PASSTHROUGH_ON_PERSONAL_DATA,
		int64Phone:    mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_WRONG_DATA_KIND,
		generateEmail: mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_CATEGORY_MISMATCH,
		javascript:    mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_NEEDS_CONFIGURATION,
		columnDefault: mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_NO_COLUMN_DEFAULT,
	} {
		if got := exclusionOf(result, source); got != want {
			t.Errorf("%v: excluded for %v, want %v", source, got, want)
		}
	}

	notNull := text
	notNull.NotNull = true
	if got := exclusionOf(Rank(notNull, system), null); got != mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_NULL_ON_NOT_NULL {
		t.Errorf("NULL on a NOT NULL column: %v", got)
	}

	narrow := ColumnProfile{Category: "phone_number", Sensitive: true, DataType: int64Type}
	if got := exclusionOf(Rank(narrow, system), int64Phone); got != mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_VALUE_OUT_OF_RANGE {
		t.Errorf("ten digits in a 32-bit integer: %v", got)
	}

	short := ColumnProfile{Category: "secret", Sensitive: true, DataType: stringType, MaxLength: 40}
	if got := exclusionOf(Rank(short, system), sha256); got != mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_MAX_LENGTH_EXCEEDED {
		t.Errorf("a hash of 64 characters in 40: %v", got)
	}
	if got := exclusionOf(Rank(short, system), generateUuid); got != none {
		t.Errorf("a UUID of 36 characters in 40: %v", got)
	}

	unique := ColumnProfile{Category: "secret", Sensitive: true, DataType: stringType, Unique: true}
	result = Rank(unique, system)
	if got := exclusionOf(result, scramble); got != mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_NOT_UNIQUE {
		t.Errorf("the scramble on a unique column: %v", got)
	}
	if got := exclusionOf(result, sha256); got != none {
		t.Errorf("a fresh hash on a unique column: %v", got)
	}

	foreignKey := ColumnProfile{DataType: int64Type, ForeignKey: true, HasDefault: true}
	got := rankedSources(Rank(foreignKey, system))
	want := []mgmtv1alpha1.TransformerSource{passthrough, null, columnDefault}
	if !slices.Equal(got, want) {
		t.Errorf("a foreign key takes %v, want %v", got, want)
	}
}

func TestRank_Order(t *testing.T) {
	text := ColumnProfile{Category: "person_first_name", Sensitive: true, DataType: stringType}
	result := Rank(text, system)
	got := rankedSources(result)
	if got[0] != firstName {
		t.Fatalf("a first name ranks %v first", got)
	}
	first := result.Ranked[0]
	if first.LostOn != mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_UNSPECIFIED {
		t.Errorf("the first lost on %v", first.LostOn)
	}
	if !slices.Contains(first.Reasons, mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_CATEGORY_VALUE) {
		t.Errorf("the first wins on %v", first.Reasons)
	}
	// Its twin that transforms the source loses on the name alone.
	twin := rankedOf(t, result, func(r Ranked) bool {
		return r.Source == mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_FIRST_NAME
	})
	if twin.LostOn != mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_NAME {
		t.Errorf("Transform First Name lost on %v", twin.LostOn)
	}
	// The generic ones come after the ones of the category, the scramble first among them.
	scrambled := rankedOf(t, result, func(r Ranked) bool { return r.Source == scramble })
	if scrambled.LostOn != mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_CATEGORY_VALUE {
		t.Errorf("the scramble lost on %v", scrambled.LostOn)
	}
	if got[2] != scramble {
		t.Errorf("ranking %v", got)
	}
	// NULL comes last: it writes no value.
	if got[len(got)-1] != null {
		t.Errorf("ranking %v", got)
	}
	nulled := rankedOf(t, result, func(r Ranked) bool { return r.Source == null })
	if nulled.LostOn != mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_CATEGORY_VALUE {
		t.Errorf("NULL lost on %v", nulled.LostOn)
	}
}

func TestRank_KeepsFormatAndCheckDigit(t *testing.T) {
	phone := Rank(ColumnProfile{Category: "phone_number", Sensitive: true, DataType: stringType}, system)
	if phone.Ranked[0].Source != transformPhone {
		t.Fatalf("a phone number ranks %v", rankedSources(phone))
	}
	if !slices.Contains(phone.Ranked[0].Reasons, mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_KEEPS_FORMAT) {
		t.Errorf("TransformPhoneNumber wins on %v", phone.Ranked[0].Reasons)
	}
	generated := rankedOf(t, phone, func(r Ranked) bool {
		return r.Source == mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_STRING_PHONE_NUMBER
	})
	if generated.LostOn != mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_KEEPS_FORMAT {
		t.Errorf("the generator lost on %v", generated.LostOn)
	}

	card := Rank(ColumnProfile{Category: "credit_card", Sensitive: true, DataType: int64Type, WideInteger: true}, system)
	if card.Ranked[0].Source != mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_CARD_NUMBER ||
		!slices.Contains(card.Ranked[0].Reasons, mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_KEEPS_CHECK_DIGIT) {
		t.Errorf("a card number ranks %+v", card.Ranked[0])
	}
}

// A user-defined transformer inherits the capability of its system transformer, with what it
// declares it is made for in place of its categories and locale.
func TestRank_UserDefined(t *testing.T) {
	javascriptTypes := catalog.BySource(true)[javascript].GetDataTypes()
	french := &mgmtv1alpha1.UserDefinedTransformer{
		Id:        "11111111-1111-1111-1111-111111111111",
		Name:      "prenoms-fr",
		Source:    javascript,
		DataTypes: javascriptTypes,
		Config: &mgmtv1alpha1.TransformerConfig{Config: &mgmtv1alpha1.TransformerConfig_TransformJavascriptConfig{
			TransformJavascriptConfig: &mgmtv1alpha1.TransformJavascript{Code: "return value;"},
		}},
		SuggestFor: &mgmtv1alpha1.TransformerSuggestFor{
			Categories: []string{"person_first_name"},
			Locale:     strPtr("fr-FR"),
			Guarantees: []mgmtv1alpha1.TransformerGuarantee{mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_DETERMINISTIC},
		},
	}
	undeclared := &mgmtv1alpha1.UserDefinedTransformer{
		Id: "22222222-2222-2222-2222-222222222222", Name: "my-js", Source: javascript, DataTypes: javascriptTypes,
		Config: french.GetConfig(),
	}
	frenchCandidate, ok := UserDefinedCandidate(french)
	if !ok {
		t.Fatal("no candidate")
	}
	undeclaredCandidate, _ := UserDefinedCandidate(undeclared)
	candidates := append(slices.Clone(system), frenchCandidate, undeclaredCandidate)

	// Without a language, the declared transformer still wins: it declares equal outputs
	// for equal inputs, which no system first name provides on every engine.
	result := Rank(ColumnProfile{Category: "person_first_name", Sensitive: true, DataType: stringType}, candidates)
	if result.Ranked[0].UserDefinedID != french.GetId() {
		t.Fatalf("ranking %+v", result.Ranked[0])
	}
	if !slices.Contains(result.Ranked[0].Reasons, mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_DETERMINISTIC) {
		t.Errorf("the declared transformer wins on %v", result.Ranked[0].Reasons)
	}

	// In French, it wins on the language.
	result = Rank(ColumnProfile{Category: "person_first_name", Sensitive: true, DataType: stringType, Language: "fr"}, candidates)
	if result.Ranked[0].UserDefinedID != french.GetId() ||
		!slices.Contains(result.Ranked[0].Reasons, mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_LANGUAGE_MATCH) {
		t.Errorf("in French: %+v", result.Ranked[0])
	}
	system := rankedOf(t, result, func(r Ranked) bool { return r.Source == firstName && r.IsSystem() })
	if system.LostOn != mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_LANGUAGE_MATCH {
		t.Errorf("Generate First Name lost on %v", system.LostOn)
	}

	// Without a declaration, code is never suggested on its own.
	var reason mgmtv1alpha1.TransformerExclusionReason
	for _, e := range result.Excluded {
		if e.UserDefinedID == undeclared.GetId() {
			reason = e.Reason
		}
	}
	if reason != mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_NEEDS_CONFIGURATION {
		t.Errorf("the undeclared transformer is excluded for %v", reason)
	}

	// On another category, the declared one is excluded.
	result = Rank(ColumnProfile{Category: "email", Sensitive: true, DataType: stringType}, candidates)
	for _, r := range result.Ranked {
		if r.UserDefinedID == french.GetId() {
			t.Errorf("a first name suggested for an email")
		}
	}
}

// At equality, a system transformer comes before a user-defined one made from it.
func TestRank_SystemBeforeUserDefined(t *testing.T) {
	copyOfScramble := &mgmtv1alpha1.UserDefinedTransformer{
		Id: "33333333-3333-3333-3333-333333333333", Name: "aaa-scramble", Source: scramble,
		DataTypes: catalog.BySource(true)[scramble].GetDataTypes(),
		Config:    catalog.BySource(true)[scramble].GetConfig(),
	}
	candidate, _ := UserDefinedCandidate(copyOfScramble)
	result := Rank(ColumnProfile{Category: "secret", Sensitive: true, DataType: stringType}, append(slices.Clone(system), candidate))
	if result.Ranked[0].Source != scramble || !result.Ranked[0].IsSystem() {
		t.Fatalf("ranking %+v", result.Ranked[0])
	}
	if result.Ranked[1].UserDefinedID != copyOfScramble.GetId() ||
		result.Ranked[1].LostOn != mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_SYSTEM_TRANSFORMER {
		t.Errorf("the copy ranks %+v", result.Ranked[1])
	}
}

// A column that is not personal data takes its own values first.
func TestRank_NotPersonalData(t *testing.T) {
	result := Rank(ColumnProfile{DataType: int64Type, PrimaryKey: true}, system)
	got := rankedSources(result)
	want := []mgmtv1alpha1.TransformerSource{passthrough, scrambleIdent}
	if !slices.Equal(got, want) {
		t.Errorf("an integer key takes %v, want %v", got, want)
	}
}

// No transformer writes a value into a column of a type none takes: none is suggested.
func TestResult_SuggestedWritesAValue(t *testing.T) {
	result := Rank(ColumnProfile{Category: "secret", Sensitive: true}, system)
	if _, ok := result.Suggested(); ok {
		t.Errorf("suggested %v", rankedSources(result))
	}
	result = Rank(ColumnProfile{Category: "secret", Sensitive: true, DataType: stringType}, system)
	if suggested, ok := result.Suggested(); !ok || suggested.Source != scramble {
		t.Errorf("suggested %v", suggested.Source)
	}
}

// The ranking is a pure function of its input.
func TestRank_IsStable(t *testing.T) {
	profile := ColumnProfile{Category: "street_address", Sensitive: true, DataType: stringType}
	first := rankedSources(Rank(profile, system))
	reversed := slices.Clone(system)
	slices.Reverse(reversed)
	if again := rankedSources(Rank(profile, reversed)); !slices.Equal(first, again) {
		t.Errorf("%v, then %v", first, again)
	}
}

func strPtr(s string) *string { return &s }
