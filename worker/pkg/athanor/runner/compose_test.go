package runner

import (
	"context"
	"testing"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/internal/compose"
	"github.com/fishtre-compagnie/husonym/worker/pkg/athanor/consistency"
	"github.com/fishtre-compagnie/husonym/worker/pkg/athanor/engine"
	"github.com/fishtre-compagnie/husonym/worker/pkg/athanor/transform"
	"github.com/stretchr/testify/require"
)

func composeEmail(unique bool) *mgmtv1alpha1.JobMappingTransformer {
	part := func(column, text string) *mgmtv1alpha1.ComposePart {
		if column != "" {
			return &mgmtv1alpha1.ComposePart{Part: &mgmtv1alpha1.ComposePart_Column{Column: column}}
		}
		return &mgmtv1alpha1.ComposePart{Part: &mgmtv1alpha1.ComposePart_Text{Text: text}}
	}
	return &mgmtv1alpha1.JobMappingTransformer{Config: &mgmtv1alpha1.TransformerConfig{
		Config: &mgmtv1alpha1.TransformerConfig_ComposeColumnsConfig{ComposeColumnsConfig: &mgmtv1alpha1.ComposeColumns{
			Parts:        []*mgmtv1alpha1.ComposePart{part("prenom", ""), part("", "."), part("nom", ""), part("", "@zozo.fr")},
			Lowercase:    true,
			StripAccents: true,
			Unique:       unique,
		}},
	}}
}

func runBatch(t *testing.T, mappings []*mgmtv1alpha1.JobMapping, env *TransformEnv, rows []map[string]any) *engine.Batch {
	t.Helper()
	d := consistency.New([]byte("clé-test"), "run:1")
	cols, spec, err := SpecForTable(context.Background(), mappings, "public", "clients", d, env)
	require.NoError(t, err)
	plan, err := engine.Compile(cols, spec)
	require.NoError(t, err)
	b := engine.NewBatch(cols, len(rows))
	for i, r := range rows {
		for _, c := range cols {
			b.Cols[c][i] = r[c]
		}
	}
	b.N = len(rows)
	require.NoError(t, plan.Execute(transform.Background(), b))
	return b
}

// The email is made of the names as they are written, never as the source holds them, and two
// rows with the same names get two addresses.
func TestCompose_reads_the_transformed_columns(t *testing.T) {
	mappings := []*mgmtv1alpha1.JobMapping{
		{Schema: "public", Table: "clients", Column: "id", Transformer: passthrough()},
		{Schema: "public", Table: "clients", Column: "email", Transformer: composeEmail(true)},
		{Schema: "public", Table: "clients", Column: "prenom", Transformer: generateFirstName()},
		{Schema: "public", Table: "clients", Column: "nom", Transformer: passthrough()},
	}
	env := &TransformEnv{KeyColumns: []string{"id"}}
	b := runBatch(t, mappings, env, []map[string]any{
		{"id": 1, "prenom": "Jean", "nom": "Martin", "email": "jean.martin@vrai.fr"},
		{"id": 2, "prenom": "Jean", "nom": "Martin", "email": "jean.martin2@vrai.fr"},
	})
	first, second := b.Cols["email"][0].(string), b.Cols["email"][1].(string)
	prenom := b.Cols["prenom"][0].(string)
	require.NotEqual(t, "Jean", prenom)
	require.Contains(t, first, ".martin@zozo.fr", "nom is passthrough: its source value is read")
	require.NotContains(t, first, "jean")
	require.NotEqual(t, first, second)
	require.Regexp(t, `\.martin\.[0-9a-z]{3}@zozo\.fr$`, second)
}

// Without a store from the run, values stay distinct across the batches of a page.
func TestCompose_unique_across_batches(t *testing.T) {
	store := compose.NewMemoryStore()
	env := &TransformEnv{KeyColumns: []string{"id"}, UniqueValues: func(string) compose.Store { return store }}
	mappings := []*mgmtv1alpha1.JobMapping{
		{Schema: "public", Table: "clients", Column: "id", Transformer: passthrough()},
		{Schema: "public", Table: "clients", Column: "prenom", Transformer: passthrough()},
		{Schema: "public", Table: "clients", Column: "nom", Transformer: passthrough()},
		{Schema: "public", Table: "clients", Column: "email", Transformer: composeEmail(true)},
	}
	a := runBatch(t, mappings, env, []map[string]any{{"id": 1, "prenom": "Paul", "nom": "Garnier"}})
	b := runBatch(t, mappings, env, []map[string]any{{"id": 2, "prenom": "Paul", "nom": "Garnier"}})
	require.Equal(t, "paul.garnier@zozo.fr", a.Cols["email"][0])
	require.NotEqual(t, a.Cols["email"][0], b.Cols["email"][0])
}

func TestCompose_refuses_a_column_the_job_does_not_write(t *testing.T) {
	mappings := []*mgmtv1alpha1.JobMapping{
		{Schema: "public", Table: "clients", Column: "prenom", Transformer: passthrough()},
		{Schema: "public", Table: "clients", Column: "email", Transformer: composeEmail(false)},
	}
	_, _, err := SpecForTable(context.Background(), mappings, "public", "clients", nil, nil)
	require.ErrorContains(t, err, `"nom"`)
}

// A composed column reading a column the JavaScript writes runs after it, without a cycle.
func TestCompose_after_javascript(t *testing.T) {
	js := &mgmtv1alpha1.JobMappingTransformer{Config: &mgmtv1alpha1.TransformerConfig{
		Config: &mgmtv1alpha1.TransformerConfig_TransformJavascriptConfig{
			TransformJavascriptConfig: &mgmtv1alpha1.TransformJavascript{Code: `return "Durand";`},
		},
	}}
	mappings := []*mgmtv1alpha1.JobMapping{
		{Schema: "public", Table: "clients", Column: "id", Transformer: passthrough()},
		{Schema: "public", Table: "clients", Column: "prenom", Transformer: passthrough()},
		{Schema: "public", Table: "clients", Column: "nom", Transformer: js},
		{Schema: "public", Table: "clients", Column: "email", Transformer: composeEmail(false)},
	}
	b := runBatch(t, mappings, &TransformEnv{}, []map[string]any{{"id": 1, "prenom": "Léa", "nom": "Martin"}})
	require.Equal(t, "lea.durand@zozo.fr", b.Cols["email"][0])
}
