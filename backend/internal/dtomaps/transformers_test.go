package dtomaps

import (
	"testing"

	db_queries "github.com/fishtre-compagnie/husonym/backend/gen/go/db"
	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	pg_models "github.com/fishtre-compagnie/husonym/backend/sql/postgresql/models"
	"github.com/fishtre-compagnie/husonym/internal/transformers/catalog"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func Test_ToUserDefinedTransformerDto_LabelsAndSuggestFor(t *testing.T) {
	row := &db_queries.HusonymApiTransformer{
		Name:              "prenoms-fr",
		Source:            int32(mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_FIRST_NAME),
		TransformerConfig: &pg_models.TransformerConfig{GenerateFirstName: &pg_models.GenerateFirstNameConfig{}},
		Labels:            []string{"rgpd"},
		SuggestCategories: []string{"person_first_name"},
		SuggestLocale:     pgtype.Text{String: "fr", Valid: true},
		// A guarantee a later version names is left out.
		SuggestGuarantees: []string{"TRANSFORMER_GUARANTEE_DETERMINISTIC", "TRANSFORMER_GUARANTEE_FROM_THE_FUTURE"},
	}
	dto, err := ToUserDefinedTransformerDto(row, catalog.BySource(false))
	require.NoError(t, err)
	require.Equal(t, []string{"rgpd"}, dto.GetLabels())
	require.Equal(t, []string{"person_first_name"}, dto.GetSuggestFor().GetCategories())
	require.Equal(t, "fr", dto.GetSuggestFor().GetLocale())
	require.Equal(t, []mgmtv1alpha1.TransformerGuarantee{
		mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_DETERMINISTIC,
	}, dto.GetSuggestFor().GetGuarantees())
	// Its capabilities are the ones the suggestions rank it with: what it declares in place of
	// the American first names of its system transformer.
	require.Equal(t, []string{"person_first_name"}, dto.GetCapabilities().GetCategories())
	require.Equal(t, "fr", dto.GetCapabilities().GetLocale())
	require.Equal(t, []mgmtv1alpha1.TransformerGuarantee{
		mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_DETERMINISTIC,
	}, dto.GetCapabilities().GetGuarantees())

	// A transformer that names no category declares nothing.
	row.SuggestCategories = []string{}
	dto, err = ToUserDefinedTransformerDto(row, catalog.BySource(false))
	require.NoError(t, err)
	require.Nil(t, dto.GetSuggestFor())
	require.NotNil(t, dto.GetLabels())
	// It has the capabilities of its system transformer.
	require.Equal(t, []string{"person_first_name"}, dto.GetCapabilities().GetCategories())
	require.Equal(t, "en-US", dto.GetCapabilities().GetLocale())
	require.Empty(t, dto.GetCapabilities().GetGuarantees())
}
