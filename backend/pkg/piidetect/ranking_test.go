package piidetect

import (
	"slices"
	"testing"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
)

const (
	scrambleText    = mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_CHARACTER_SCRAMBLE
	generateInteger = mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_INT64
)

// The transformer each category was suggested for a column of text before the ranking,
// when every rule named its own. The ranking has to give the same.
var suggestedForText = map[string]mgmtv1alpha1.TransformerSource{
	"secret":            scrambleText,
	"email":             mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_EMAIL,
	"phone_number":      mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_PHONE_NUMBER,
	"username":          mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_USERNAME,
	"person_full_name":  mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_FULL_NAME,
	"person_first_name": mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_FIRST_NAME,
	"person_last_name":  mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_LAST_NAME,
	"ip_address":        mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_IP_ADDRESS,
	"mac_address":       scrambleText,
	"street_address":    mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_FULL_ADDRESS,
	"city":              mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_CITY,
	"marital_status":    scrambleText,
	"state":             mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_STATE,
	"postal_code":       mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_ZIPCODE,
	"country":           mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_COUNTRY,
	"ssn":               mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_SSN,
	"national_id":       scrambleText,
	"credit_card":       scrambleText,
	"iban":              scrambleText,
	"bank_account":      scrambleText,
	"salary":            scrambleText,
	"ethnicity":         scrambleText,
	"gender":            mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_GENDER,
	"birth_date":        scrambleText,
	"age":               scrambleText,
	// The categories only the content checks report.
	"password_hash": scrambleText,
	"nir":           mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_SSN,
	"siret":         scrambleText,
}

// The categories that had a transformer of their own for a 64-bit integer column: a number
// of ten digits and more, which a narrower integer does not hold.
var suggestedForWideInteger = map[string]mgmtv1alpha1.TransformerSource{
	"phone_number": mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_INT64_PHONE_NUMBER,
	"credit_card":  mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_CARD_NUMBER,
}

// suggestedBefore is the transformer a category was suggested for a column of a type before
// the ranking: the one of the datum for text and for a wide integer, else one that writes a
// value of the type, else none.
func suggestedBefore(category, dataType string) mgmtv1alpha1.TransformerSource {
	switch kindOf(dataType) {
	case kindText:
		return suggestedForText[category]
	case kindInteger:
		if name, _, _ := typeName(dataType); wideIntegerTypes[name] {
			if own, ok := suggestedForWideInteger[category]; ok {
				return own
			}
		}
		return generateInteger
	case kindDecimal:
		return mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_FLOAT64
	case kindMoment:
		return mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_UTCTIMESTAMP
	case kindBoolean:
		return mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_BOOL
	case kindReference:
		return mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_UUID
	default:
		if dataType == "" {
			return suggestedForText[category]
		}
		return unspecified
	}
}

// Every type a column of each kind is declared with in the tests, and the ones no
// transformer writes.
var rankedTypes = []string{
	"", "text", "character varying(255)", "varchar(64)", "nvarchar", "char(1)",
	"integer", "bigint", "smallint", "int", "tinyint", "int8", "bigserial", "mediumint",
	"numeric(10,2)", "decimal(12,0)", "double precision", "float", "money",
	"date", "timestamp without time zone", "datetime2", "interval",
	"boolean", "tinyint(1)", "bit",
	"uuid", "uniqueidentifier",
	"jsonb", "text[]", "bytea", "public.mood",
}

// detectedCategories are the categories every path of the detection reports: the name
// rules, the content checks and the Presidio entities.
func detectedCategories(t *testing.T) []string {
	t.Helper()
	categories := NameCategories()
	for i := range validators {
		categories = append(categories, validators[i].category)
	}
	for _, entity := range []string{
		"EMAIL_ADDRESS", "PHONE_NUMBER", "PERSON", "LOCATION", "CREDIT_CARD", "IP_ADDRESS", "US_SSN", "FR_NIR",
		"FR_PHONE_NUMBER", "FR_POSTAL_CODE", "IBAN_CODE", "FR_SIRET",
	} {
		category, ok := entityCategory(entity)
		if !ok {
			t.Fatalf("%s names no category", entity)
		}
		categories = append(categories, category)
	}
	slices.Sort(categories)
	return slices.Compact(categories)
}

// The categories a user-defined transformer may declare are the ones the detection reports.
func TestCategories(t *testing.T) {
	if got, want := Categories(), detectedCategories(t); !slices.Equal(got, want) {
		t.Errorf("Categories() = %v, want %v", got, want)
	}
	if !IsCategory("person_first_name") || !IsCategory("nir") || IsCategory("favourite_colour") || IsCategory("") {
		t.Error("IsCategory")
	}
}

// The ranking gives every category, for a column of every type, the transformer each rule
// named before it: text, integer, temporal and the others.
func TestSuggestionFor_TheRankingSuggestsWhatTheRulesDid(t *testing.T) {
	for _, category := range detectedCategories(t) {
		if _, ok := suggestedForText[category]; !ok {
			t.Errorf("%s is reported, and has no expected suggestion", category)
			continue
		}
		for _, dataType := range rankedTypes {
			if got, want := suggestionFor(dataType, category), suggestedBefore(category, dataType); got != want {
				t.Errorf("suggestionFor(%q, %q) = %v, want %v", dataType, category, got, want)
			}
		}
	}
}

// Every path of the detection suggests what the ranking gives its category.
func TestSuggestionFor_EveryPathSuggestsTheRanking(t *testing.T) {
	for i := range rules {
		ru := &rules[i]
		for _, dataType := range rankedTypes {
			c, ok := Classify(sampleName(ru), dataType)
			if !ok || c.Category != ru.category {
				continue
			}
			if want := suggestedBefore(ru.category, dataType); c.Suggested != want {
				t.Errorf("Classify(%q, %q) suggests %v, want %v", sampleName(ru), dataType, c.Suggested, want)
			}
		}
	}
	for _, entity := range []string{
		"EMAIL_ADDRESS", "PHONE_NUMBER", "PERSON", "LOCATION", "CREDIT_CARD", "IP_ADDRESS", "US_SSN", "FR_NIR",
		"FR_PHONE_NUMBER", "FR_POSTAL_CODE", "IBAN_CODE", "FR_SIRET",
	} {
		for _, dataType := range rankedTypes {
			c, ok := SuggestionForEntity(entity, dataType)
			if !ok {
				t.Fatalf("SuggestionForEntity(%q) finds nothing", entity)
			}
			// A phone number found in text by Presidio was suggested GenerateStringPhoneNumber
			// before the ranking, where its name or the content checks suggest
			// TransformPhoneNumber: it now gets the same as they do.
			if want := suggestedBefore(c.Category, dataType); c.Suggested != want {
				t.Errorf("SuggestionForEntity(%q, %q) suggests %v, want %v", entity, dataType, c.Suggested, want)
			}
		}
	}
	for _, dataType := range rankedTypes {
		if got, want := SuggestionForBirthDate(dataType), suggestedBefore("birth_date", dataType); got != want {
			t.Errorf("SuggestionForBirthDate(%q) = %v, want %v", dataType, got, want)
		}
	}
}
