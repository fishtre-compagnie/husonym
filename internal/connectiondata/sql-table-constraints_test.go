package connectiondata

import (
	"testing"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	sqlmanager_shared "github.com/fishtre-compagnie/husonym/backend/pkg/sqlmanager/shared"
	"github.com/stretchr/testify/require"
)

// The constraints of one MySQL table, read alone, come out as the schema reading of the MySQL
// manager writes them: the primary key's columns, each unique constraint, each foreign key to
// the table it references. A CHECK is not a key.
func Test_mysqlTableConstraints(t *testing.T) {
	got := toTableConstraintsResponse(mysqlTableConstraints(&sqlmanager_shared.AllTableConstraints{
		ForeignKeyConstraints: []*sqlmanager_shared.ForeignKeyConstraint{{
			ConstraintType:     "FOREIGN KEY",
			ReferencingSchema:  "shop",
			ReferencingTable:   "orders",
			ReferencingColumns: []string{"user_id"},
			ReferencedSchema:   "shop",
			ReferencedTable:    "users",
			ReferencedColumns:  []string{"id"},
			NotNullable:        []bool{true},
		}},
		NonForeignKeyConstraints: []*sqlmanager_shared.NonForeignKeyConstraint{
			{ConstraintType: "PRIMARY KEY", Columns: []string{"id", "id"}},
			{ConstraintType: "UNIQUE", Columns: []string{"ref"}},
			{ConstraintType: "UNIQUE", Columns: []string{"user_id", "ref"}},
			{ConstraintType: "CHECK", Columns: []string{"amount"}},
		},
	}, "shop.orders"))

	require.Equal(t, []string{"id"}, got.GetPrimaryKeyConstraints()["shop.orders"].GetColumns())
	unique := got.GetUniqueConstraints()["shop.orders"].GetConstraints()
	require.Len(t, unique, 2)
	require.Equal(t, []string{"ref"}, unique[0].GetColumns())
	require.Equal(t, []string{"user_id", "ref"}, unique[1].GetColumns())
	fks := got.GetForeignKeyConstraints()["shop.orders"].GetConstraints()
	require.Len(t, fks, 1)
	require.Equal(t, []string{"user_id"}, fks[0].GetColumns())
	require.Equal(t, []bool{true}, fks[0].GetNotNullable())
	require.Equal(t, "shop.users", fks[0].GetForeignKey().GetTable())
	require.Equal(t, []string{"id"}, fks[0].GetForeignKey().GetColumns())
	require.Empty(t, got.GetUniqueIndexes())

	// A table without a constraint has none.
	empty := toTableConstraintsResponse(mysqlTableConstraints(nil, "shop.orders"))
	require.Equal(t, &mgmtv1alpha1.GetConnectionTableConstraintsResponse{
		ForeignKeyConstraints: map[string]*mgmtv1alpha1.ForeignConstraintTables{},
		PrimaryKeyConstraints: map[string]*mgmtv1alpha1.PrimaryConstraint{},
		UniqueConstraints:     map[string]*mgmtv1alpha1.UniqueConstraints{},
		UniqueIndexes:         map[string]*mgmtv1alpha1.UniqueIndexes{},
	}, empty)
}

// Among the constraints of a schema, only the table's are kept, unique indexes included.
func Test_onlyTable(t *testing.T) {
	got := onlyTable(&sqlmanager_shared.TableConstraints{
		ForeignKeyConstraints: map[string][]*sqlmanager_shared.ForeignConstraint{
			"public.orders": {{Columns: []string{"user_id"}, ForeignKey: &sqlmanager_shared.ForeignKey{Table: "public.users"}}},
			"public.lines":  {{Columns: []string{"order_id"}, ForeignKey: &sqlmanager_shared.ForeignKey{Table: "public.orders"}}},
		},
		PrimaryKeyConstraints: map[string][]string{"public.orders": {"id"}, "public.users": {"id"}},
		UniqueConstraints:     map[string][][]string{"public.users": {{"email"}}},
		UniqueIndexes:         map[string][][]string{"public.orders": {{"ref"}}, "public.users": {{"login"}}},
	}, "public.orders")

	require.Equal(t, []string{"public.orders"}, keys(got.ForeignKeyConstraints))
	require.Equal(t, map[string][]string{"public.orders": {"id"}}, got.PrimaryKeyConstraints)
	require.Empty(t, got.UniqueConstraints)
	require.Equal(t, map[string][][]string{"public.orders": {{"ref"}}}, got.UniqueIndexes)
}

func keys[V any](m map[string]V) []string {
	var out []string
	for key := range m {
		out = append(out, key)
	}
	return out
}
