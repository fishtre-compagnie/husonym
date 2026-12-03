package v1alpha1_connectiondataservice

import (
	"context"
	"testing"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/stretchr/testify/require"
)

func TestPreviewComposed_reads_columns_left_out_as_the_source_holds_them(t *testing.T) {
	part := func(column, text string) *mgmtv1alpha1.ComposePart {
		if column != "" {
			return &mgmtv1alpha1.ComposePart{Part: &mgmtv1alpha1.ComposePart_Column{Column: column}}
		}
		return &mgmtv1alpha1.ComposePart{Part: &mgmtv1alpha1.ComposePart_Text{Text: text}}
	}
	config := &mgmtv1alpha1.ComposeColumns{
		Parts:        []*mgmtv1alpha1.ComposePart{part("prenom", ""), part("", "."), part("nom", ""), part("", "@zozo.fr")},
		Lowercase:    true,
		StripAccents: true,
		Unique:       true,
	}
	sampled := &sampledTable{rows: []map[string]any{
		{"id": 1, "prenom": "Jean", "nom": "Martin", "email": "a@b.c"},
		{"id": 2, "prenom": "Jean", "nom": "Martin", "email": "d@e.f"},
		{"id": 3, "prenom": "Hélène", "nom": nil, "email": nil},
	}}
	s := &Service{}
	resp, err := s.previewComposed(context.Background(), sampled, "email", config, nil, nil, nil)
	require.NoError(t, err)
	require.Len(t, resp.GetValues(), 3)
	require.Equal(t, "a@b.c", resp.GetValues()[0].GetInput().GetValue())
	require.Equal(t, "jean.martin@zozo.fr", resp.GetValues()[0].GetOutput().GetValue())
	require.Regexp(t, `^jean\.martin\.[0-9a-z]{3}@zozo\.fr$`, resp.GetValues()[1].GetOutput().GetValue())
	require.Equal(t, "helene@zozo.fr", resp.GetValues()[2].GetOutput().GetValue())
	reads := resp.GetValues()[2].GetReads()
	require.Len(t, reads, 2)
	require.Equal(t, "nom", reads[1].GetColumn())
	require.True(t, reads[1].GetInput().GetIsNull())
	require.EqualValues(t, 3, resp.GetDistinctOutputs())
}

func TestPreviewComposed_refuses_a_missing_column(t *testing.T) {
	config := &mgmtv1alpha1.ComposeColumns{Parts: []*mgmtv1alpha1.ComposePart{
		{Part: &mgmtv1alpha1.ComposePart_Column{Column: "nom"}},
	}}
	sampled := &sampledTable{rows: []map[string]any{{"prenom": "Jean"}}}
	_, err := (&Service{}).previewComposed(context.Background(), sampled, "email", config, nil, nil, nil)
	require.ErrorContains(t, err, `"nom"`)
}
