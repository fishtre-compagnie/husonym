package piidetect

import (
	"slices"
	"strings"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/backend/pkg/transformercaps"
)

const unspecified = mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_UNSPECIFIED

// systemCandidates are the system transformers the suggestions are ranked among. The
// enterprise ones are there too: what a license allows is the caller's business, and the
// only one, PII text, needs a config of its own and is never suggested.
var systemCandidates = transformercaps.SystemCandidates(true)

// TransformerDataTypeOf is the type a transformer has to write into a column of a SQL type,
// as the detection reads that type, and whether the column is an integer of 64 bits. A type
// that is not given is read as text, as the name rules read it; a type no transformer writes
// — JSON, binary, an array, a type of the schema — is UNSPECIFIED.
func TransformerDataTypeOf(dataType string) (mgmtv1alpha1.TransformerDataType, bool) {
	switch kindOf(dataType) {
	case kindText:
		return mgmtv1alpha1.TransformerDataType_TRANSFORMER_DATA_TYPE_STRING, false
	case kindInteger:
		name, _, _ := typeName(dataType)
		return mgmtv1alpha1.TransformerDataType_TRANSFORMER_DATA_TYPE_INT64, wideIntegerTypes[name]
	case kindDecimal:
		return mgmtv1alpha1.TransformerDataType_TRANSFORMER_DATA_TYPE_FLOAT64, false
	case kindMoment:
		return mgmtv1alpha1.TransformerDataType_TRANSFORMER_DATA_TYPE_TIME, false
	case kindBoolean:
		return mgmtv1alpha1.TransformerDataType_TRANSFORMER_DATA_TYPE_BOOLEAN, false
	case kindReference:
		return mgmtv1alpha1.TransformerDataType_TRANSFORMER_DATA_TYPE_UUID, false
	default:
		if strings.TrimSpace(dataType) == "" {
			return mgmtv1alpha1.TransformerDataType_TRANSFORMER_DATA_TYPE_STRING, false
		}
		return mgmtv1alpha1.TransformerDataType_TRANSFORMER_DATA_TYPE_UNSPECIFIED, false
	}
}

// ProfileOf is what the detection knows of a column of a category and a SQL type, before
// its constraints: the profile its suggestion is ranked for. A column of a category holds
// personal data: every category the detection reports does.
func ProfileOf(category, dataType string) transformercaps.ColumnProfile {
	transformerType, wide := TransformerDataTypeOf(dataType)
	return transformercaps.ColumnProfile{
		Category:    category,
		Sensitive:   category != "",
		DataType:    transformerType,
		WideInteger: wide,
	}
}

// suggestionFor is the transformer suggested for a column of a SQL type and a category: the
// first system transformer of the ranking, when it writes a value.
//
// A realistic value of the category comes first: a first name for a first name. A column
// whose type no transformer of the category writes — a card number in text, a phone number
// in a narrow integer, a birth date in a date — gets one that writes any value of its type,
// the scramble first for text, since it keeps the length and the shape of what it replaces.
// A column of a type no transformer writes gets none.
func suggestionFor(dataType, category string) mgmtv1alpha1.TransformerSource {
	result := transformercaps.Rank(ProfileOf(category, dataType), systemCandidates)
	suggested, ok := result.Suggested()
	if !ok {
		return unspecified
	}
	return suggested.Source
}

// presidioEntities are the Presidio entities the content scan reports (see entityCategory).
var presidioEntities = []string{
	"EMAIL_ADDRESS", "PHONE_NUMBER", "PERSON", "LOCATION", "CREDIT_CARD", "IP_ADDRESS", "US_SSN", "FR_NIR",
	"FR_PHONE_NUMBER", "FR_POSTAL_CODE", "IBAN_CODE", "FR_SIRET",
}

// Categories are the categories every path of the detection reports — the name rules, the
// content checks and the Presidio entities — each once, sorted: the ones a user-defined
// transformer may declare it is made for.
func Categories() []string {
	categories := NameCategories()
	for i := range validators {
		categories = append(categories, validators[i].category)
	}
	for _, entity := range presidioEntities {
		if category, ok := entityCategory(entity); ok {
			categories = append(categories, category)
		}
	}
	slices.Sort(categories)
	return slices.Compact(categories)
}

// IsCategory says whether the detection reports a category.
func IsCategory(category string) bool {
	_, found := slices.BinarySearch(Categories(), category)
	return found
}

// SuggestionForBirthDate is the transformer suggested for a column whose values are
// birth dates, as the rule of that name suggests it.
func SuggestionForBirthDate(dataType string) mgmtv1alpha1.TransformerSource {
	return suggestionFor(dataType, "birth_date")
}
