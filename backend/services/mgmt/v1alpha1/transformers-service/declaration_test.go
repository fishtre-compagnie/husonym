package v1alpha1_transformersservice

import (
	"strings"
	"testing"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/stretchr/testify/require"
)

func Test_declarationOf(t *testing.T) {
	locale := "fr-FR"
	declared, err := declarationOf([]string{"rgpd", "équipe data"}, &mgmtv1alpha1.TransformerSuggestFor{
		Categories: []string{"person_first_name", "person_full_name"},
		Locale:     &locale,
		Guarantees: []mgmtv1alpha1.TransformerGuarantee{
			mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_DETERMINISTIC,
			mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_DETERMINISTIC,
		},
	})
	require.NoError(t, err)
	require.Equal(t, []string{"rgpd", "équipe data"}, declared.labels)
	require.Equal(t, []string{"person_first_name", "person_full_name"}, declared.categories)
	require.Equal(t, "fr-FR", declared.locale.String)
	require.True(t, declared.locale.Valid)
	require.Equal(t, []string{"TRANSFORMER_GUARANTEE_DETERMINISTIC"}, declared.guarantees)
}

// Nothing declared is stored as empty arrays, never NULL: the columns refuse it.
func Test_declarationOf_Nothing(t *testing.T) {
	declared, err := declarationOf(nil, nil)
	require.NoError(t, err)
	require.NotNil(t, declared.labels)
	require.NotNil(t, declared.categories)
	require.NotNil(t, declared.guarantees)
	require.False(t, declared.locale.Valid)
}

func Test_declarationOf_Refused(t *testing.T) {
	tooMany := make([]string, maxLabels+1)
	for i := range tooMany {
		tooMany[i] = strings.Repeat("a", i+1)
	}
	for name, tc := range map[string]struct {
		labels     []string
		suggestFor *mgmtv1alpha1.TransformerSuggestFor
	}{
		"an empty label":           {labels: []string{""}},
		"a label not trimmed":      {labels: []string{" rgpd"}},
		"a label too long":         {labels: []string{strings.Repeat("é", maxLabelLength+1)}},
		"a label twice":            {labels: []string{"rgpd", "rgpd"}},
		"too many labels":          {labels: tooMany},
		"a declaration of nothing": {suggestFor: &mgmtv1alpha1.TransformerSuggestFor{}},
		"an unknown category":      {suggestFor: &mgmtv1alpha1.TransformerSuggestFor{Categories: []string{"favourite_colour"}}},
		"a category twice":         {suggestFor: &mgmtv1alpha1.TransformerSuggestFor{Categories: []string{"email", "email"}}},
		"an unspecified guarantee": {suggestFor: &mgmtv1alpha1.TransformerSuggestFor{
			Categories: []string{"email"},
			Guarantees: []mgmtv1alpha1.TransformerGuarantee{mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_UNSPECIFIED},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := declarationOf(tc.labels, tc.suggestFor)
			require.Error(t, err)
		})
	}

	// A label of fifty characters, accents included, is not too long.
	_, err := declarationOf([]string{strings.Repeat("é", maxLabelLength)}, nil)
	require.NoError(t, err)
}
