package runner

// compose.go — the columns composed from other columns of the row (ComposeColumns).
//
// A composed column is a row transformer: it reads the columns of its template once their own
// transformers ran, so the value is made of what they are written as. The engine orders it
// after the row transformers writing what it reads (the JavaScript of the table, another
// composed column). Keeping the values distinct needs every row at once, and what earlier pages
// gave: it is a pass on the whole batch, after the rows, recording the values it gives in a
// store that outlives the page.

import (
	"context"
	"fmt"
	"slices"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/internal/compose"
	"github.com/fishtre-compagnie/husonym/worker/pkg/athanor/consistency"
	"github.com/fishtre-compagnie/husonym/worker/pkg/athanor/engine"
	"github.com/fishtre-compagnie/husonym/worker/pkg/athanor/transform"
)

// semanticTypeComposeRow is the semantic type the keys of rows derive under: suffixes and
// invented addresses are the same for the same row in every run of the consistency scope.
const semanticTypeComposeRow = "compose.row"

// composedColumn is one column computed by a ComposeColumns transformer.
type composedColumn struct {
	column   string
	composer *compose.Composer
}

func composedColumnOf(column string, cfg *mgmtv1alpha1.TransformerConfig) (composedColumn, bool, error) {
	c := cfg.GetComposeColumnsConfig()
	if c == nil {
		return composedColumn{}, false, nil
	}
	composer, err := compose.New(c)
	if err != nil {
		return composedColumn{}, true, err
	}
	if slices.Contains(composer.Columns(), column) {
		return composedColumn{}, true, fmt.Errorf("compose: la colonne %q se lit elle-même", column)
	}
	return composedColumn{column: column, composer: composer}, true, nil
}

// rowKeyOf returns how the key of a row is read: from its key columns when the table has some
// among the columns the job reads, from every other column it reads otherwise.
func rowKeyOf(secret []byte, keyColumns, tableColumns, composed []string) func(transform.Row) []byte {
	key := slices.DeleteFunc(slices.Clone(keyColumns), func(c string) bool { return !slices.Contains(tableColumns, c) })
	if len(key) == 0 || len(key) != len(keyColumns) {
		key = slices.DeleteFunc(slices.Clone(tableColumns), func(c string) bool { return slices.Contains(composed, c) })
	}
	return func(row transform.Row) []byte {
		values := make([]any, len(key))
		for i, c := range key {
			values[i], _ = row.Get(c)
		}
		return compose.RowKey(secret, values)
	}
}

// composeRow computes one composed column, row by row.
type composeRow struct {
	composedColumn
	rowKey func(transform.Row) []byte
}

func (c *composeRow) Reads() []string  { return c.composer.Columns() }
func (c *composeRow) Writes() []string { return []string{c.column} }

func (c *composeRow) TransformRow(_ transform.Ctx, row transform.Row) error {
	value, err := c.composer.Compose(row.Get, c.rowKey(row))
	if err != nil {
		return fmt.Errorf("runner: colonne %q : %w", c.column, err)
	}
	return row.Set(c.column, value)
}

// distinctValues keeps the values of a composed column distinct across the batch and what the
// store recorded.
type distinctValues struct {
	column string
	store  compose.Store
	secret []byte
	rowKey func(transform.Row) []byte
}

func (d *distinctValues) TransformBatch(ctx transform.Ctx, b *engine.Batch) error {
	values := b.Cols[d.column]
	keys := make([][]byte, b.N)
	for i := 0; i < b.N; i++ {
		keys[i] = d.rowKey(b.Row(i))
	}
	runCtx := ctx.Context
	if runCtx == nil {
		runCtx = context.Background()
	}
	if err := compose.Distinct(runCtx, d.store, d.secret, values[:b.N], keys); err != nil {
		return fmt.Errorf("runner: colonne %q : %w", d.column, err)
	}
	return nil
}

// composeSecret is the key rows and values are hashed under for a composed column.
func composeSecret(deriver *consistency.Deriver) []byte {
	if deriver == nil {
		return nil
	}
	key := deriver.HashKey(semanticTypeComposeRow)
	return key[:]
}

// keyStoreValues is a compose.Store kept in one hash of the run's key store.
type keyStoreValues struct {
	store KeyStore
	name  string
}

func (k keyStoreValues) Lookup(ctx context.Context, fingerprints []string) ([][]byte, error) {
	return k.store.Lookup(ctx, k.name, fingerprints)
}

func (k keyStoreValues) Publish(ctx context.Context, owners map[string][]byte) error {
	return k.store.Publish(ctx, k.name, owners)
}

// composeSpec adds the composed columns of a table to its spec.
func composeSpec(
	spec *engine.Spec,
	columns []composedColumn,
	tableColumns []string,
	env *TransformEnv,
	deriver *consistency.Deriver,
) error {
	if len(columns) == 0 {
		return nil
	}
	secret := composeSecret(deriver)
	composed := make([]string, len(columns))
	for i, c := range columns {
		composed[i] = c.column
	}
	rowKey := rowKeyOf(secret, env.KeyColumns, tableColumns, composed)
	for _, c := range columns {
		for _, read := range c.composer.Columns() {
			if !slices.Contains(tableColumns, read) {
				return fmt.Errorf("runner: colonne %q composée à partir de %q, que le job n'écrit pas", c.column, read)
			}
		}
		spec.Rows = append(spec.Rows, &composeRow{composedColumn: c, rowKey: rowKey})
		if !c.composer.Unique() {
			continue
		}
		var store compose.Store
		if env.UniqueValues != nil {
			store = env.UniqueValues(c.column)
		}
		if store == nil {
			store = compose.NewMemoryStore()
		}
		spec.Batches = append(spec.Batches, &distinctValues{column: c.column, store: store, secret: secret, rowKey: rowKey})
	}
	return nil
}

var (
	_ transform.RowTransformer = (*composeRow)(nil)
	_ engine.BatchTransformer  = (*distinctValues)(nil)
)
