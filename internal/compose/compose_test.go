package compose

import (
	"context"
	"strings"
	"testing"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/stretchr/testify/require"
)

func col(name string) *mgmtv1alpha1.ComposePart {
	return &mgmtv1alpha1.ComposePart{Part: &mgmtv1alpha1.ComposePart_Column{Column: name}}
}

func txt(s string) *mgmtv1alpha1.ComposePart {
	return &mgmtv1alpha1.ComposePart{Part: &mgmtv1alpha1.ComposePart_Text{Text: s}}
}

func emailConfig(onEmpty mgmtv1alpha1.ComposeOnEmpty) *mgmtv1alpha1.ComposeColumns {
	return &mgmtv1alpha1.ComposeColumns{
		Parts:                  []*mgmtv1alpha1.ComposePart{col("prenom"), txt("."), col("nom"), txt("@zozo.fr")},
		Lowercase:              true,
		StripAccents:           true,
		StripSpecialCharacters: true,
		Unique:                 true,
		OnEmpty:                onEmpty,
	}
}

func row(values map[string]any) func(string) (any, bool) {
	return func(c string) (any, bool) { v, ok := values[c]; return v, ok }
}

func TestCompose_formats_the_columns_and_keeps_the_fixed_text(t *testing.T) {
	c, err := New(emailConfig(mgmtv1alpha1.ComposeOnEmpty_COMPOSE_ON_EMPTY_SKIP_PART))
	require.NoError(t, err)
	require.Equal(t, []string{"prenom", "nom"}, c.Columns())

	got, err := c.Compose(row(map[string]any{"prenom": "Marie-Ève", "nom": "O'Neil"}), []byte("k"))
	require.NoError(t, err)
	require.Equal(t, "marie-eve.oneil@zozo.fr", got)

	got, err = c.Compose(row(map[string]any{"prenom": "Hélène", "nom": []byte("Bérard")}), []byte("k"))
	require.NoError(t, err)
	require.Equal(t, "helene.berard@zozo.fr", got)
}

func TestCompose_skip_leaves_out_the_empty_column_and_its_separator(t *testing.T) {
	c, err := New(emailConfig(mgmtv1alpha1.ComposeOnEmpty_COMPOSE_ON_EMPTY_UNSPECIFIED))
	require.NoError(t, err)

	got, err := c.Compose(row(map[string]any{"prenom": "Hugo", "nom": nil}), nil)
	require.NoError(t, err)
	require.Equal(t, "hugo@zozo.fr", got)

	got, err = c.Compose(row(map[string]any{"prenom": "  ", "nom": "Garnier"}), nil)
	require.NoError(t, err)
	require.Equal(t, "garnier@zozo.fr", got)

	got, err = c.Compose(row(map[string]any{"prenom": nil, "nom": nil}), nil)
	require.NoError(t, err)
	require.Nil(t, got, "fixed text alone would be the same on every row")
}

func TestCompose_other_empty_rules(t *testing.T) {
	empty := row(map[string]any{"prenom": "Hugo"})

	c, _ := New(emailConfig(mgmtv1alpha1.ComposeOnEmpty_COMPOSE_ON_EMPTY_NULL))
	got, err := c.Compose(empty, nil)
	require.NoError(t, err)
	require.Nil(t, got)

	c, _ = New(emailConfig(mgmtv1alpha1.ComposeOnEmpty_COMPOSE_ON_EMPTY_FAIL))
	_, err = c.Compose(empty, nil)
	var emptyErr *EmptyColumnError
	require.ErrorAs(t, err, &emptyErr)
	require.Equal(t, "nom", emptyErr.Column)
	require.NotContains(t, err.Error(), "Hugo")

	c, _ = New(emailConfig(mgmtv1alpha1.ComposeOnEmpty_COMPOSE_ON_EMPTY_GENERATE_EMAIL))
	a, err := c.Compose(empty, []byte("row-1"))
	require.NoError(t, err)
	b, _ := c.Compose(empty, []byte("row-1"))
	other, _ := c.Compose(empty, []byte("row-2"))
	require.Equal(t, a, b, "the same row gets the same address")
	require.NotEqual(t, a, other)
	require.True(t, strings.HasSuffix(a.(string), "@zozo.fr"))
	require.NotContains(t, a, "hugo")
}

func TestNew_refuses_a_template_without_column(t *testing.T) {
	_, err := New(&mgmtv1alpha1.ComposeColumns{Parts: []*mgmtv1alpha1.ComposePart{txt("x@y")}})
	require.Error(t, err)
}

func TestDistinct_suffixes_the_rows_whose_value_is_taken(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	secret := []byte("s")
	values := []any{"paul.garnier@zozo.fr", "julie.lefevre@zozo.fr", "paul.garnier@zozo.fr", nil}
	keys := [][]byte{[]byte("1"), []byte("2"), []byte("3"), []byte("4")}
	require.NoError(t, Distinct(ctx, store, secret, values, keys))
	require.Equal(t, "paul.garnier@zozo.fr", values[0])
	require.Equal(t, "julie.lefevre@zozo.fr", values[1])
	require.Regexp(t, `^paul\.garnier\.[0-9a-z]{3}@zozo\.fr$`, values[2])
	require.Nil(t, values[3])

	// A later page: the value stays taken for another row, and stays its own for its row.
	next := []any{"paul.garnier@zozo.fr", "paul.garnier@zozo.fr"}
	require.NoError(t, Distinct(ctx, store, secret, next, [][]byte{[]byte("1"), []byte("5")}))
	require.Equal(t, "paul.garnier@zozo.fr", next[0], "a row written again keeps its value")
	require.NotEqual(t, "paul.garnier@zozo.fr", next[1])
	require.NotEqual(t, values[2], next[1])
}

func TestWithSuffix_without_at_sign(t *testing.T) {
	require.Regexp(t, `^abc\.[0-9a-z]{3}$`, WithSuffix("abc", []byte("k"), 0))
	require.Regexp(t, `^abc\.[0-9a-z]{5}$`, WithSuffix("abc", []byte("k"), 2))
}
