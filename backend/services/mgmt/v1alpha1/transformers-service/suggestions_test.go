package v1alpha1_transformersservice

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	db_queries "github.com/fishtre-compagnie/husonym/backend/gen/go/db"
	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/backend/internal/userdata"
	"github.com/fishtre-compagnie/husonym/backend/pkg/piidetect"
	pg_models "github.com/fishtre-compagnie/husonym/backend/sql/postgresql/models"
	"github.com/fishtre-compagnie/husonym/internal/husonymdb"
	"github.com/fishtre-compagnie/husonym/internal/rbac"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// fakeSchemas is a connection whose schema is given: the columns enriched as the connection
// data service enriches them, and the constraints of its tables. It records the tables it is
// asked to read.
type fakeSchemas struct {
	columns     []*mgmtv1alpha1.DatabaseColumn
	constraints *mgmtv1alpha1.GetConnectionTableConstraintsResponse
	connection  string
	read        []string
}

func (f *fakeSchemas) ReadTable(
	_ context.Context,
	connectionId, schema, table string,
) ([]*mgmtv1alpha1.DatabaseColumn, *mgmtv1alpha1.GetConnectionTableConstraintsResponse, error) {
	f.connection = connectionId
	f.read = append(f.read, schema+"."+table)
	var columns []*mgmtv1alpha1.DatabaseColumn
	for _, column := range f.columns {
		if column.GetSchema() == schema && column.GetTable() == table {
			columns = append(columns, column)
		}
	}
	piidetect.Enrich(columns)
	return columns, f.constraints, nil
}

func column(table, name, dataType, nullable string) *mgmtv1alpha1.DatabaseColumn {
	return &mgmtv1alpha1.DatabaseColumn{Schema: "public", Table: table, Column: name, DataType: dataType, IsNullable: nullable}
}

func Test_GetTransformerSuggestions(t *testing.T) {
	accountId := uuid.NewString()
	accountUuid, err := husonymdb.ToUuid(accountId)
	require.NoError(t, err)

	enforcer := userdata.NewMockEntityEnforcer(t)
	enforcer.On("EnforceJob", mock.Anything, mock.Anything, rbac.JobAction_View).Return(nil)
	users := userdata.NewMockInterface(t)
	users.On("GetUser", mock.Anything).Return(&userdata.User{EntityEnforcer: enforcer}, nil)

	// A user-defined transformer of French first names, written in JavaScript.
	udtId := uuid.New()
	config := &pg_models.TransformerConfig{}
	require.NoError(t, config.FromTransformerConfigDto(&mgmtv1alpha1.TransformerConfig{
		Config: &mgmtv1alpha1.TransformerConfig_TransformJavascriptConfig{
			TransformJavascriptConfig: &mgmtv1alpha1.TransformJavascript{Code: "return value;"},
		},
	}))
	querier := db_queries.NewMockQuerier(t)
	querier.On("GetUserDefinedTransformersByAccount", mock.Anything, mock.Anything, accountUuid).
		Return([]db_queries.HusonymApiTransformer{{
			ID:                pgtype.UUID{Bytes: udtId, Valid: true},
			AccountID:         accountUuid,
			Name:              "prenoms-fr",
			Source:            int32(mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_JAVASCRIPT),
			TransformerConfig: config,
			SuggestCategories: []string{"person_first_name"},
			SuggestLocale:     pgtype.Text{String: "fr", Valid: true},
		}}, nil)

	schemas := &fakeSchemas{
		columns: []*mgmtv1alpha1.DatabaseColumn{
			column("users", "id", "uuid", "NO"),
			column("users", "prenom", "character varying", "YES"),
			column("users", "email", "text", "NO"),
			column("orders", "email", "text", "YES"),
		},
		constraints: &mgmtv1alpha1.GetConnectionTableConstraintsResponse{
			PrimaryKeyConstraints: map[string]*mgmtv1alpha1.PrimaryConstraint{"public.users": {Columns: []string{"id"}}},
			UniqueConstraints: map[string]*mgmtv1alpha1.UniqueConstraints{
				"public.users": {Constraints: []*mgmtv1alpha1.UniqueConstraint{{Columns: []string{"email"}}}},
			},
		},
	}
	svc := New(&Config{}, husonymdb.New(husonymdb.NewMockDBTX(t), querier), nil, users, noLicense{})
	svc.UseSchemaSource(schemas)

	connectionId := uuid.NewString()
	language := "fr"
	resp, err := svc.GetTransformerSuggestions(context.Background(), connect.NewRequest(
		&mgmtv1alpha1.GetTransformerSuggestionsRequest{
			AccountId: accountId, ConnectionId: connectionId, Schema: "public", Table: "users", Language: &language,
		},
	))
	require.NoError(t, err)
	require.Equal(t, connectionId, schemas.connection)
	require.Equal(t, []string{"public.users"}, schemas.read, "only the table asked for is read")

	columns := resp.Msg.GetColumns()
	require.Len(t, columns, 3, "the columns of the table asked for, in its order")
	require.Equal(t, []string{"id", "prenom", "email"}, []string{columns[0].GetColumn(), columns[1].GetColumn(), columns[2].GetColumn()})

	// A first name in French: the declared transformer first, on the language.
	prenom := columns[1]
	require.Equal(t, "person_first_name", prenom.GetDataCategory())
	first := prenom.GetSuggestions()[0]
	require.Equal(t, udtId.String(), first.GetTransformer().GetUserDefinedTransformerId())
	require.Contains(t, first.GetReasons(), mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_LANGUAGE_MATCH)
	require.Equal(t, mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_UNSPECIFIED, first.GetLostOn())
	second := prenom.GetSuggestions()[1]
	require.Equal(t, mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_FIRST_NAME, second.GetTransformer().GetSystemSource())
	require.Equal(t, "Generate First Name", second.GetName())
	require.Equal(t, mgmtv1alpha1.TransformerSuggestionReason_TRANSFORMER_SUGGESTION_REASON_LANGUAGE_MATCH, second.GetLostOn())
	require.Equal(t, mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_PASSTHROUGH_ON_PERSONAL_DATA,
		excludedFor(prenom, mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_PASSTHROUGH))

	// A unique email takes only what does not repeat; the scramble repeats.
	email := columns[2]
	require.Equal(t, mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_EMAIL,
		email.GetSuggestions()[0].GetTransformer().GetSystemSource())
	require.Equal(t, mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_NOT_UNIQUE,
		excludedFor(email, mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_CHARACTER_SCRAMBLE))
	require.Equal(t, mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_NULL_ON_NOT_NULL,
		excludedFor(email, mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_NULL))

	// The primary key, which holds no personal data, keeps its values first.
	id := columns[0]
	require.Equal(t, mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_PASSTHROUGH,
		id.GetSuggestions()[0].GetTransformer().GetSystemSource())
}

func excludedFor(column *mgmtv1alpha1.ColumnTransformerSuggestions, source mgmtv1alpha1.TransformerSource) mgmtv1alpha1.TransformerExclusionReason {
	for _, excluded := range column.GetExcluded() {
		if excluded.GetTransformer().GetSystemSource() == source {
			return excluded.GetReason()
		}
	}
	return mgmtv1alpha1.TransformerExclusionReason_TRANSFORMER_EXCLUSION_REASON_UNSPECIFIED
}

func Test_tableColumns(t *testing.T) {
	all := []*mgmtv1alpha1.DatabaseColumn{
		column("users", "id", "uuid", "NO"), column("users", "email", "text", "NO"), column("orders", "id", "uuid", "NO"),
	}
	columns, err := tableColumns(all, "public", "users", []string{"email"})
	require.NoError(t, err)
	require.Len(t, columns, 1)

	_, err = tableColumns(all, "public", "users", []string{"phone"})
	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), "phone"))

	_, err = tableColumns(all, "public", "nowhere", nil)
	require.Error(t, err)
}

// A unique constraint of several columns makes none of them unique; a primary key of
// several makes none of them a key, and all of them NOT NULL.
func Test_keyedConstraints(t *testing.T) {
	keyed := keyedConstraints(&mgmtv1alpha1.GetConnectionTableConstraintsResponse{
		PrimaryKeyConstraints: map[string]*mgmtv1alpha1.PrimaryConstraint{"public.lines": {Columns: []string{"order_id", "n"}}},
		UniqueConstraints: map[string]*mgmtv1alpha1.UniqueConstraints{"public.lines": {Constraints: []*mgmtv1alpha1.UniqueConstraint{
			{Columns: []string{"sku", "order_id"}}, {Columns: []string{"code"}},
		}}},
		UniqueIndexes: map[string]*mgmtv1alpha1.UniqueIndexes{"public.lines": {Indexes: []*mgmtv1alpha1.UniqueIndex{
			{Columns: []string{"ref"}},
		}}},
		ForeignKeyConstraints: map[string]*mgmtv1alpha1.ForeignConstraintTables{"public.lines": {Constraints: []*mgmtv1alpha1.ForeignConstraint{
			{Columns: []string{"order_id"}},
		}}},
	}, "public.lines")
	require.Empty(t, keyed.primaryKey)
	require.True(t, keyed.inPrimaryKey["n"])
	require.True(t, keyed.unique["code"])
	require.True(t, keyed.unique["ref"])
	require.False(t, keyed.unique["sku"])
	require.True(t, keyed.foreignKey["order_id"])

	profile := columnProfile(column("lines", "n", "integer", "YES"), keyed, "")
	require.True(t, profile.NotNull)
	require.False(t, profile.PrimaryKey)
}

func Test_GetTransformerSuggestions_WithoutSchemaSource(t *testing.T) {
	svc := New(&Config{}, nil, nil, nil, noLicense{})
	_, err := svc.GetTransformerSuggestions(context.Background(), connect.NewRequest(
		&mgmtv1alpha1.GetTransformerSuggestionsRequest{AccountId: uuid.NewString()},
	))
	require.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
}
