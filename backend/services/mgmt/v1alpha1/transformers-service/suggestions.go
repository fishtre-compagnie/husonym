package v1alpha1_transformersservice

import (
	"context"
	"fmt"
	"slices"

	"connectrpc.com/connect"
	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/backend/pkg/piidetect"
	"github.com/fishtre-compagnie/husonym/backend/pkg/transformercaps"
	husonymerrors "github.com/fishtre-compagnie/husonym/internal/errors"
	"github.com/fishtre-compagnie/husonym/internal/license"
)

// SchemaSource reads what a connection's tables are made of: their columns, enriched by the
// PII detection, and their constraints. It reads no value of any table. The connection data
// service is one; it checks the caller may use the connection.
type SchemaSource interface {
	GetConnectionSchema(
		ctx context.Context,
		req *connect.Request[mgmtv1alpha1.GetConnectionSchemaRequest],
	) (*connect.Response[mgmtv1alpha1.GetConnectionSchemaResponse], error)
	GetConnectionTableConstraints(
		ctx context.Context,
		req *connect.Request[mgmtv1alpha1.GetConnectionTableConstraintsRequest],
	) (*connect.Response[mgmtv1alpha1.GetConnectionTableConstraintsResponse], error)
}

// UseSchemaSource gives the service what it reads the schemas of tables from. It is given
// after both services are built: the connection data service calls this one for the
// account's transformers.
func (s *Service) UseSchemaSource(source SchemaSource) {
	s.schemas = source
}

// GetTransformerSuggestions ranks, for each column asked for, the system transformers and the
// account's user-defined ones, from what the column's name, type and constraints say.
func (s *Service) GetTransformerSuggestions(
	ctx context.Context,
	req *connect.Request[mgmtv1alpha1.GetTransformerSuggestionsRequest],
) (*connect.Response[mgmtv1alpha1.GetTransformerSuggestionsResponse], error) {
	if s.schemas == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, fmt.Errorf("this server reads no schema of a connection"))
	}
	// The account's user-defined transformers; their call checks the caller may see them.
	userDefined, err := s.GetUserDefinedTransformers(ctx, connect.NewRequest(&mgmtv1alpha1.GetUserDefinedTransformersRequest{
		AccountId: req.Msg.GetAccountId(),
	}))
	if err != nil {
		return nil, err
	}

	schema, err := s.schemas.GetConnectionSchema(ctx, connect.NewRequest(&mgmtv1alpha1.GetConnectionSchemaRequest{
		ConnectionId: req.Msg.GetConnectionId(),
	}))
	if err != nil {
		return nil, err
	}
	columns, err := tableColumns(schema.Msg.GetSchemas(), req.Msg.GetSchema(), req.Msg.GetTable(), req.Msg.GetColumns())
	if err != nil {
		return nil, err
	}
	constraints, err := s.schemas.GetConnectionTableConstraints(ctx, connect.NewRequest(&mgmtv1alpha1.GetConnectionTableConstraintsRequest{
		ConnectionId: req.Msg.GetConnectionId(),
	}))
	if err != nil {
		return nil, err
	}

	candidates := transformercaps.SystemCandidates(s.license.HasFeature(license.FeaturePiiText))
	for _, transformer := range userDefined.Msg.GetTransformers() {
		if candidate, ok := transformercaps.UserDefinedCandidate(transformer); ok {
			candidates = append(candidates, candidate)
		}
	}

	keyed := keyedConstraints(constraints.Msg, req.Msg.GetSchema()+"."+req.Msg.GetTable())
	out := make([]*mgmtv1alpha1.ColumnTransformerSuggestions, 0, len(columns))
	for _, column := range columns {
		profile := columnProfile(column, keyed, req.Msg.GetLanguage())
		out = append(out, columnSuggestions(column, transformercaps.Rank(profile, candidates)))
	}
	return connect.NewResponse(&mgmtv1alpha1.GetTransformerSuggestionsResponse{Columns: out}), nil
}

// tableColumns are the columns of a table among a connection's, in the order of the table,
// all of them or the ones asked for. A column asked for that the table does not have is not
// found.
func tableColumns(
	all []*mgmtv1alpha1.DatabaseColumn,
	schema, table string,
	wanted []string,
) ([]*mgmtv1alpha1.DatabaseColumn, error) {
	var columns []*mgmtv1alpha1.DatabaseColumn
	found := map[string]bool{}
	for _, column := range all {
		if column.GetSchema() != schema || column.GetTable() != table {
			continue
		}
		if len(wanted) > 0 && !slices.Contains(wanted, column.GetColumn()) {
			continue
		}
		columns = append(columns, column)
		found[column.GetColumn()] = true
	}
	if len(columns) == 0 && len(wanted) == 0 {
		return nil, husonymerrors.NewNotFound(fmt.Sprintf("the connection has no table %s.%s", schema, table))
	}
	for _, name := range wanted {
		if !found[name] {
			return nil, husonymerrors.NewNotFound(fmt.Sprintf("the table %s.%s has no column %s", schema, table, name))
		}
	}
	return columns, nil
}

// constraintsOf are the constraints of one table, by column.
type constraintsOf struct {
	primaryKey map[string]bool
	// inPrimaryKey are the columns of a primary key of several columns: none of them is
	// unique alone, and none takes NULL.
	inPrimaryKey map[string]bool
	unique       map[string]bool
	foreignKey   map[string]bool
}

// keyedConstraints reads the constraints of a table, keyed <schema>.<table>, from the ones of
// a connection. A unique constraint or index makes a column unique when it is the only
// column of it.
func keyedConstraints(all *mgmtv1alpha1.GetConnectionTableConstraintsResponse, key string) constraintsOf {
	out := constraintsOf{
		primaryKey: map[string]bool{}, inPrimaryKey: map[string]bool{}, unique: map[string]bool{}, foreignKey: map[string]bool{},
	}
	if primary := all.GetPrimaryKeyConstraints()[key].GetColumns(); len(primary) == 1 {
		out.primaryKey[primary[0]] = true
	} else {
		for _, column := range primary {
			out.inPrimaryKey[column] = true
		}
	}
	for _, constraint := range all.GetUniqueConstraints()[key].GetConstraints() {
		if len(constraint.GetColumns()) == 1 {
			out.unique[constraint.GetColumns()[0]] = true
		}
	}
	for _, index := range all.GetUniqueIndexes()[key].GetIndexes() {
		if len(index.GetColumns()) == 1 {
			out.unique[index.GetColumns()[0]] = true
		}
	}
	for _, constraint := range all.GetForeignKeyConstraints()[key].GetConstraints() {
		for _, column := range constraint.GetColumns() {
			out.foreignKey[column] = true
		}
	}
	return out
}

// columnProfile is what is known of a column without reading any of its values: the
// category the PII detection finds from its name and type, its type, and its constraints.
func columnProfile(column *mgmtv1alpha1.DatabaseColumn, constraints constraintsOf, language string) transformercaps.ColumnProfile {
	name := column.GetColumn()
	profile := piidetect.ProfileOf(column.GetDataCategory(), column.GetDataType())
	profile.Sensitive = column.GetIsSensitive() || column.GetDataCategory() != ""
	profile.Language = language
	profile.PrimaryKey = constraints.primaryKey[name]
	profile.Unique = constraints.unique[name]
	profile.ForeignKey = constraints.foreignKey[name]
	profile.NotNull = column.GetIsNullable() == "NO" || constraints.inPrimaryKey[name]
	profile.HasDefault = column.GetColumnDefault() != "" || column.GetIdentityGeneration() != ""
	profile.MaxLength = column.GetCharacterMaximumLength()
	return profile
}

// columnSuggestions writes the ranking of a column the way the API returns it.
func columnSuggestions(column *mgmtv1alpha1.DatabaseColumn, result transformercaps.Result) *mgmtv1alpha1.ColumnTransformerSuggestions {
	out := &mgmtv1alpha1.ColumnTransformerSuggestions{
		Schema:       column.GetSchema(),
		Table:        column.GetTable(),
		Column:       column.GetColumn(),
		DataType:     column.GetDataType(),
		DataCategory: column.GetDataCategory(),
		IsSensitive:  column.GetIsSensitive(),
	}
	for i := range result.Ranked {
		ranked := &result.Ranked[i]
		out.Suggestions = append(out.Suggestions, &mgmtv1alpha1.TransformerSuggestion{
			Transformer: ranked.Ref(),
			Name:        ranked.Name,
			Reasons:     ranked.Reasons,
			LostOn:      ranked.LostOn,
		})
	}
	for i := range result.Excluded {
		excluded := &result.Excluded[i]
		out.Excluded = append(out.Excluded, &mgmtv1alpha1.ExcludedTransformer{
			Transformer: excluded.Ref(),
			Name:        excluded.Name,
			Reason:      excluded.Reason,
		})
	}
	return out
}
