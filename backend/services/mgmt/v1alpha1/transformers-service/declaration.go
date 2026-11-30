package v1alpha1_transformersservice

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/backend/pkg/piidetect"
	husonymerrors "github.com/fishtre-compagnie/husonym/internal/errors"
	"github.com/jackc/pgx/v5/pgtype"
)

// The bounds of the labels of a transformer, as the API declares them.
const (
	maxLabels      = 20
	maxLabelLength = 50
)

// declaration is how the labels of a user-defined transformer and what it declares it is
// made for are stored. Every slice is non-nil: the columns refuse NULL.
type declaration struct {
	labels     []string
	categories []string
	locale     pgtype.Text
	guarantees []string
}

// declarationOf checks the labels and the suggest-for declaration of a request and returns
// them as they are stored. The API validates their shape before; this checks what it cannot
// say, and again what it says, for a caller that skipped it: each category is one the PII
// detection reports.
func declarationOf(labels []string, suggestFor *mgmtv1alpha1.TransformerSuggestFor) (declaration, error) {
	out := declaration{labels: []string{}, categories: []string{}, guarantees: []string{}}

	if len(labels) > maxLabels {
		return declaration{}, husonymerrors.NewBadRequest(fmt.Sprintf("a transformer has at most %d labels", maxLabels))
	}
	for _, label := range labels {
		switch {
		case label == "" || strings.TrimSpace(label) != label:
			return declaration{}, husonymerrors.NewBadRequest("a label is not empty, and starts and ends with no space")
		case utf8.RuneCountInString(label) > maxLabelLength:
			return declaration{}, husonymerrors.NewBadRequest(
				fmt.Sprintf("a label is at most %d characters", maxLabelLength))
		case slices.Contains(out.labels, label):
			return declaration{}, husonymerrors.NewBadRequest(fmt.Sprintf("the label %q is given twice", label))
		}
		out.labels = append(out.labels, label)
	}

	if suggestFor == nil {
		return out, nil
	}
	if len(suggestFor.GetCategories()) == 0 {
		return declaration{}, husonymerrors.NewBadRequest("a transformer declares at least one category it is made for")
	}
	for _, category := range suggestFor.GetCategories() {
		if !piidetect.IsCategory(category) {
			return declaration{}, husonymerrors.NewBadRequest(
				fmt.Sprintf("%q is not a category the PII detection reports", category))
		}
		if slices.Contains(out.categories, category) {
			return declaration{}, husonymerrors.NewBadRequest(fmt.Sprintf("the category %q is given twice", category))
		}
		out.categories = append(out.categories, category)
	}
	if suggestFor.Locale != nil {
		out.locale = pgtype.Text{String: suggestFor.GetLocale(), Valid: true}
	}
	for _, guarantee := range suggestFor.GetGuarantees() {
		name, known := mgmtv1alpha1.TransformerGuarantee_name[int32(guarantee)]
		if !known || guarantee == mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_UNSPECIFIED {
			return declaration{}, husonymerrors.NewBadRequest(fmt.Sprintf("%d is not a guarantee", guarantee))
		}
		if !slices.Contains(out.guarantees, name) {
			out.guarantees = append(out.guarantees, name)
		}
	}
	return out, nil
}
