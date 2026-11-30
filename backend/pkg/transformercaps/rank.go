package transformercaps

import (
	"slices"
	"strings"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/internal/transformers/catalog"
)

// ColumnProfile is what is known of a column without reading any of its values: what the
// PII detection finds from its name and type, its type, and its constraints.
type ColumnProfile struct {
	// Category is the data category piidetect finds for the column; empty when none.
	Category string
	// Sensitive is a column of personal data.
	Sensitive bool
	// DataType is the type a transformer has to write into the column. UNSPECIFIED for a
	// type no transformer writes, which only a transformer that takes any type fits.
	DataType mgmtv1alpha1.TransformerDataType
	// WideInteger is an integer column of 64 bits, which holds ten digits and more.
	WideInteger bool
	// Language is the language the column is written in, as an ISO 639-1 code; empty when
	// it is not known.
	Language string

	PrimaryKey bool
	Unique     bool
	NotNull    bool
	ForeignKey bool
	HasDefault bool
	// MaxLength is the number of characters the column accepts; 0 when it bounds none.
	MaxLength int32
}

// Candidate is a transformer the ranking may suggest: a system transformer, or a
// user-defined one.
type Candidate struct {
	// Source is the system transformer, or the one a user-defined transformer is made from.
	Source mgmtv1alpha1.TransformerSource
	// UserDefinedID is the id of a user-defined transformer; empty for a system one.
	UserDefinedID string
	Name          string
	// DataTypes are the types it writes, as the catalogue declares them.
	DataTypes  []mgmtv1alpha1.TransformerDataType
	Capability Capability
}

// IsSystem says whether the candidate is a system transformer.
func (c *Candidate) IsSystem() bool {
	return c.UserDefinedID == ""
}

// Ref names the candidate the way the API does.
func (c *Candidate) Ref() *mgmtv1alpha1.TransformerRef {
	if c.IsSystem() {
		return &mgmtv1alpha1.TransformerRef{
			Transformer: &mgmtv1alpha1.TransformerRef_SystemSource{SystemSource: c.Source},
		}
	}
	return &mgmtv1alpha1.TransformerRef{
		Transformer: &mgmtv1alpha1.TransformerRef_UserDefinedTransformerId{UserDefinedTransformerId: c.UserDefinedID},
	}
}

// SystemCandidates are the system transformers of the catalogue that have a capability, the
// enterprise ones too when licensed.
func SystemCandidates(licensed bool) []Candidate {
	var out []Candidate
	for _, transformer := range catalog.Transformers(licensed) {
		capability, ok := ForConfig(transformer.GetSource(), transformer.GetConfig())
		if !ok {
			continue
		}
		out = append(out, Candidate{
			Source:     transformer.GetSource(),
			Name:       transformer.GetName(),
			DataTypes:  transformer.GetDataTypes(),
			Capability: capability,
		})
	}
	return out
}

// UserDefinedCandidate is a user-defined transformer as the ranking sees it: the capability
// of its system transformer under its own config, with what it declares it is made for in
// place of the categories and the locale, and the guarantees it declares on top. False when
// its system transformer has no capability.
func UserDefinedCandidate(transformer *mgmtv1alpha1.UserDefinedTransformer) (Candidate, bool) {
	capability, ok := ForConfig(transformer.GetSource(), transformer.GetConfig())
	if !ok {
		return Candidate{}, false
	}
	if declared := transformer.GetSuggestFor(); len(declared.GetCategories()) > 0 {
		capability.Categories = slices.Clone(declared.GetCategories())
		if declared.Locale != nil {
			capability.Locale = declared.GetLocale()
		}
		// What it declares it is made for is the config the system transformer waited for.
		capability.Manual = false
		for _, guarantee := range declared.GetGuarantees() {
			switch guarantee {
			case mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_KEEPS_FORMAT:
				capability.KeepsFormat, capability.KeepsLength = true, true
			case mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_KEEPS_LENGTH:
				capability.KeepsLength = true
			case mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_UNIQUE:
				capability.Unique = true
			case mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_DETERMINISTIC:
				capability.Deterministic = true
			case mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_VALID_CHECK_DIGIT:
				capability.ValidCheckDigit = true
			}
		}
	}
	return Candidate{
		Source:        transformer.GetSource(),
		UserDefinedID: transformer.GetId(),
		Name:          transformer.GetName(),
		DataTypes:     transformer.GetDataTypes(),
		Capability:    capability,
	}, true
}

// Ranked is a candidate a column takes, with the criteria it scores the best on and, below
// the first, the first criterion it scores worse on than the first.
type Ranked struct {
	Candidate
	Reasons []mgmtv1alpha1.TransformerSuggestionReason
	LostOn  mgmtv1alpha1.TransformerSuggestionReason
}

// Excluded is a candidate a column does not take, with the first reason it does not.
type Excluded struct {
	Candidate
	Reason mgmtv1alpha1.TransformerExclusionReason
}

// Result is the ranking of the candidates of a column.
type Result struct {
	// Ranked are the candidates the column takes, best first.
	Ranked []Ranked
	// Excluded are the others, in the order they were given.
	Excluded []Excluded
}

// Suggested is the first candidate, when it writes a value: a column is not suggested a
// transformer that writes NULL or leaves its default — that is a choice left to a person.
func (r *Result) Suggested() (Candidate, bool) {
	if len(r.Ranked) == 0 || !r.Ranked[0].Capability.WritesValue() {
		return Candidate{}, false
	}
	return r.Ranked[0].Candidate, true
}

// Rank filters the candidates a column cannot take, then orders the others by criteria in a
// fixed order, each deciding only between candidates the ones before it leave equal:
//
//  1. a realistic value of the column's category before any value of its type;
//  2. a value before NULL or the column's default;
//  3. values in the column's language, then values of no language, then of another;
//  4. a valid check digit, for a category that has one;
//  5. the shape of the source value kept;
//  6. equal outputs for equal inputs;
//  7. a system transformer before a user-defined one;
//  8. the name, in alphabetical order.
//
// The function is pure: the same profile and candidates always give the same result.
func Rank(profile ColumnProfile, candidates []Candidate) Result {
	var result Result
	var kept []scored
	for _, candidate := range candidates {
		if reason := exclusion(profile, &candidate); reason != mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_UNSPECIFIED {
			result.Excluded = append(result.Excluded, Excluded{Candidate: candidate, Reason: reason})
			continue
		}
		kept = append(kept, scored{candidate: candidate, scores: scoresOf(profile, &candidate)})
	}
	slices.SortStableFunc(kept, func(a, b scored) int {
		return compareScored(a, b)
	})
	for i := range kept {
		ranked := Ranked{Candidate: kept[i].candidate, Reasons: winsOn(kept[i].scores)}
		if i > 0 {
			ranked.LostOn = lostOn(kept[0], kept[i])
		}
		result.Ranked = append(result.Ranked, ranked)
	}
	return result
}

// exclusion is the first reason a column does not take a candidate, UNSPECIFIED when it
// takes it.
func exclusion(profile ColumnProfile, candidate *Candidate) mgmtv1alpha1.TransformerExclusionReason {
	c := &candidate.Capability
	switch {
	case c.Manual:
		return mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_NEEDS_CONFIGURATION
	case !writesType(candidate, profile.DataType):
		return mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_WRONG_DATA_KIND
	case len(c.Categories) > 0 && !slices.Contains(c.Categories, profile.Category):
		return mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_CATEGORY_MISMATCH
	case c.Passthrough && (profile.Sensitive || profile.Category != ""):
		return mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_PASSTHROUGH_ON_PERSONAL_DATA
	// The rule the product applies to a foreign key (see foreignKeyTransformers in
	// internal/job): its value is kept, or left to NULL or the default.
	case profile.ForeignKey && !c.Passthrough && c.WritesValue():
		return mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_FOREIGN_KEY
	case c.WritesNull && (profile.NotNull || profile.PrimaryKey):
		return mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_NULL_ON_NOT_NULL
	case c.WritesDefault && !profile.HasDefault:
		return mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_NO_COLUMN_DEFAULT
	case c.WideInteger && profile.DataType == mgmtv1alpha1.TransformerDataType_TRANSFORMER_DATA_TYPE_INT64 && !profile.WideInteger:
		return mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_VALUE_OUT_OF_RANGE
	case c.FixedLength > 0 && profile.MaxLength > 0 && c.FixedLength > profile.MaxLength &&
		profile.DataType == mgmtv1alpha1.TransformerDataType_TRANSFORMER_DATA_TYPE_STRING:
		return mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_MAX_LENGTH_EXCEEDED
	case (profile.Unique || profile.PrimaryKey) && c.WritesValue() && !c.Unique:
		return mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_NOT_UNIQUE
	}
	return mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_UNSPECIFIED
}

// writesType says whether a candidate writes into a column of that type: a transformer that
// takes any type fits every column, one that writes NULL as well, any other one the types it
// declares.
func writesType(candidate *Candidate, dataType mgmtv1alpha1.TransformerDataType) bool {
	if candidate.Capability.WritesNull {
		return true
	}
	declared := candidate.DataTypes
	if len(candidate.Capability.DataTypes) > 0 {
		declared = candidate.Capability.DataTypes
	}
	if slices.Contains(declared, mgmtv1alpha1.TransformerDataType_TRANSFORMER_DATA_TYPE_ANY) {
		return true
	}
	return dataType != mgmtv1alpha1.TransformerDataType_TRANSFORMER_DATA_TYPE_UNSPECIFIED &&
		dataType != mgmtv1alpha1.TransformerDataType_TRANSFORMER_DATA_TYPE_NULL &&
		slices.Contains(declared, dataType)
}

// The criteria, in the order they decide.
var criteria = []mgmtv1alpha1.TransformerSuggestionReason{
	mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_CATEGORY_VALUE,
	mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_WRITES_VALUE,
	mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_LANGUAGE_MATCH,
	mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_KEEPS_CHECK_DIGIT,
	mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_KEEPS_FORMAT,
	mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_DETERMINISTIC,
	mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_SYSTEM_TRANSFORMER,
}

// best is the score of a candidate on a criterion it fully meets.
const best = 2

type scored struct {
	candidate Candidate
	// scores holds a score per criterion, in their order; higher is better.
	scores []int
}

func scoresOf(profile ColumnProfile, candidate *Candidate) []int {
	c := &candidate.Capability
	scores := make([]int, len(criteria))
	scores[0] = flag(len(c.Categories) > 0)
	scores[1] = flag(c.WritesValue())
	scores[2] = languageScore(profile.Language, c.Locale)
	if HasCheckDigit(profile.Category) {
		scores[3] = flag(c.ValidCheckDigit)
	}
	scores[4] = flag(c.KeepsFormat)
	scores[5] = flag(c.Deterministic)
	scores[6] = flag(candidate.IsSystem())
	return scores
}

func flag(b bool) int {
	if b {
		return best
	}
	return 0
}

// languageScore is best for values in the column's language, half for values of no
// language, none for values of another. Without a language for the column, every candidate
// scores the same.
func languageScore(language, locale string) int {
	switch {
	case language == "":
		return 1
	case locale == "":
		return 1
	case strings.EqualFold(language, languageOf(locale)):
		return best
	default:
		return 0
	}
}

// languageOf is the language of a BCP 47 tag: fr of fr-FR.
func languageOf(locale string) string {
	language, _, _ := strings.Cut(locale, "-")
	return language
}

func compareScored(a, b scored) int {
	for i := range a.scores {
		if a.scores[i] != b.scores[i] {
			return b.scores[i] - a.scores[i]
		}
	}
	return strings.Compare(a.candidate.Name, b.candidate.Name)
}

// winsOn are the criteria a candidate scores the best on. A criterion that says nothing of
// the column — no language given, a category without a check digit — gives no candidate its
// best score.
func winsOn(scores []int) []mgmtv1alpha1.TransformerSuggestionReason {
	var reasons []mgmtv1alpha1.TransformerSuggestionReason
	for i, criterion := range criteria {
		if scores[i] == best {
			reasons = append(reasons, criterion)
		}
	}
	return reasons
}

// lostOn is the first criterion a candidate scores worse on than the first; the name when it
// scores as well on every one.
func lostOn(first, other scored) mgmtv1alpha1.TransformerSuggestionReason {
	for i, criterion := range criteria {
		if other.scores[i] < first.scores[i] {
			return criterion
		}
	}
	return mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_NAME
}
