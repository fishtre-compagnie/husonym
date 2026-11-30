package connectiondata

import (
	"bytes"
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"log/slog"

	"connectrpc.com/connect"
	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	dbconnectconfig "github.com/fishtre-compagnie/husonym/backend/pkg/dbconnect-config"
	"github.com/fishtre-compagnie/husonym/backend/pkg/sqlconnect"
	sql_manager "github.com/fishtre-compagnie/husonym/backend/pkg/sqlmanager"
	sqlmanager_mysql "github.com/fishtre-compagnie/husonym/backend/pkg/sqlmanager/mysql"
	sqlmanager_postgres "github.com/fishtre-compagnie/husonym/backend/pkg/sqlmanager/postgres"
	sqlmanager_shared "github.com/fishtre-compagnie/husonym/backend/pkg/sqlmanager/shared"
	connectionmanager "github.com/fishtre-compagnie/husonym/internal/connection-manager"
	database_record_mapper "github.com/fishtre-compagnie/husonym/internal/database-record-mapper"
	husonymerrors "github.com/fishtre-compagnie/husonym/internal/errors"
	"github.com/fishtre-compagnie/husonym/internal/husonymdb"
	querybuilder "github.com/fishtre-compagnie/husonym/worker/pkg/query-builder"
)

type SQLConnectionDataService struct {
	logger       *slog.Logger
	sqlconnector sqlconnect.SqlConnector
	sqlmanager   sql_manager.SqlManagerClient
	connection   *mgmtv1alpha1.Connection
	connconfig   *mgmtv1alpha1.ConnectionConfig
}

func NewSQLConnectionDataService(
	logger *slog.Logger,
	sqlconnector sqlconnect.SqlConnector,
	sqlmanager sql_manager.SqlManagerClient,
	connection *mgmtv1alpha1.Connection,
) *SQLConnectionDataService {
	return &SQLConnectionDataService{
		logger:       logger,
		sqlconnector: sqlconnector,
		sqlmanager:   sqlmanager,
		connection:   connection,
		connconfig:   connection.GetConnectionConfig(),
	}
}

func (s *SQLConnectionDataService) GetAllSchemas(ctx context.Context) ([]string, error) {
	db, err := s.sqlmanager.NewSqlConnection(
		ctx,
		connectionmanager.NewUniqueSession(),
		s.connection,
		s.logger,
	)
	if err != nil {
		return nil, err
	}
	defer db.Db().Close()

	dbschema, err := db.Db().GetAllSchemas(ctx)
	if err != nil {
		return nil, err
	}
	scope := dbconnectconfig.MysqlDatabaseScope(s.connection)
	schemas := make([]string, 0, len(dbschema))
	for _, row := range dbschema {
		if !dbconnectconfig.InMysqlDatabaseScope(scope, row.SchemaName) {
			continue
		}
		schemas = append(schemas, row.SchemaName)
	}
	return schemas, nil
}

func (s *SQLConnectionDataService) GetAllTables(ctx context.Context) ([]TableIdentifier, error) {
	db, err := s.sqlmanager.NewSqlConnection(
		ctx,
		connectionmanager.NewUniqueSession(),
		s.connection,
		s.logger,
	)
	if err != nil {
		return nil, err
	}
	defer db.Db().Close()

	dbschema, err := db.Db().GetAllTables(ctx)
	if err != nil {
		return nil, err
	}
	scope := dbconnectconfig.MysqlDatabaseScope(s.connection)
	uniqueTids := map[TableIdentifier]bool{}
	for _, row := range dbschema {
		if !dbconnectconfig.InMysqlDatabaseScope(scope, row.SchemaName) {
			continue
		}
		ti := TableIdentifier{
			Schema: row.SchemaName,
			Table:  row.TableName,
		}
		uniqueTids[ti] = true
	}

	identifiers := make([]TableIdentifier, 0, len(uniqueTids))
	for tid := range uniqueTids {
		identifiers = append(identifiers, tid)
	}
	return identifiers, nil
}

func (s *SQLConnectionDataService) SampleData(
	ctx context.Context,
	stream SampleDataStream,
	schema, table string,
	numRows uint,
) error {
	err := s.areSchemaAndTableValid(ctx, schema, table)
	if err != nil {
		return fmt.Errorf("invalid schema or table: %w", err)
	}
	return s.sample(ctx, stream, schema, table, numRows, nil)
}

// SampleColumn sends the filled values of one column of a table, numRows at most, each as
// a row with the name of the column for its only key. A value is filled when it is not
// NULL, and for a column of text when it is not the empty string either. The column must
// be one of the table: a name the catalogue does not know gives connect.CodeNotFound
// before any row is read.
func (s *SQLConnectionDataService) SampleColumn(
	ctx context.Context,
	stream SampleDataStream,
	schema, table, column string,
	numRows uint,
) error {
	columns, err := s.GetTableSchema(ctx, schema, table)
	if err != nil {
		return fmt.Errorf("invalid schema or table: %w", err)
	}
	if err := checkSchemaAndTable(schema, table, columns); err != nil {
		return fmt.Errorf("invalid schema or table: %w", err)
	}
	var found *mgmtv1alpha1.DatabaseColumn
	for _, c := range columns {
		if c.Column == column {
			found = c
			break
		}
	}
	if found == nil {
		return connect.NewError(connect.CodeNotFound, fmt.Errorf(
			"the table %s has no column %q", sqlmanager_shared.BuildTable(schema, table), column,
		))
	}
	goquDriver, err := querybuilder.GetGoquDriverFromConnection(s.connection)
	if err != nil {
		return err
	}
	filter := &querybuilder.ColumnFilter{Column: column, NonEmpty: holdsText(goquDriver, found.DataType)}
	return s.sample(ctx, stream, schema, table, numRows, filter)
}

// sample sends the rows of a sample of a table whose schema and name were checked: whole
// rows, or the filled values of one column when there is a filter.
func (s *SQLConnectionDataService) sample(
	ctx context.Context,
	stream SampleDataStream,
	schema, table string,
	numRows uint,
	filter *querybuilder.ColumnFilter,
) error {
	conn, err := s.sqlconnector.NewDbFromConnectionConfig(
		s.connconfig,
		s.logger,
		sqlconnect.WithConnectionTimeout(uint32(5)),
	)
	if err != nil {
		return fmt.Errorf("error creating connection: %w", err)
	}
	defer conn.Close()
	db, err := conn.Open()
	if err != nil {
		return fmt.Errorf("error opening connection: %w", err)
	}

	mapper, err := database_record_mapper.NewDatabaseRecordMapperFromConnection(s.connection)
	if err != nil {
		return err
	}
	goquDriver, err := querybuilder.GetGoquDriverFromConnection(s.connection)
	if err != nil {
		return err
	}

	schemaTable := sqlmanager_shared.BuildTable(schema, table)

	query, err := querybuilder.BuildSampledSelectLimitQuery(goquDriver, schema, table, numRows, filter)
	if err != nil {
		return err
	}
	logger := s.logger.With("table", schemaTable)
	spread, hasSpread := spreadSampleQuery(ctx, logger, db, goquDriver, schema, table, numRows, randomInRange, filter)
	send := func(row map[string]any) error {
		var rowbytes bytes.Buffer
		enc := gob.NewEncoder(&rowbytes)
		if err := enc.Encode(row); err != nil {
			return fmt.Errorf(
				"unable to encode row for table %s with database type %s: %w",
				schemaTable,
				goquDriver,
				err,
			)
		}
		return stream.Send(&mgmtv1alpha1.GetConnectionDataStreamResponse{RowBytes: rowbytes.Bytes()})
	}
	read := readSample
	if filter != nil {
		read = readColumnSample
	}
	if err := read(ctx, logger, db, mapper, spread, hasSpread, query, numRows, send); err != nil {
		return wrapSampleError(err, schemaTable, goquDriver)
	}
	return nil
}

func (s *SQLConnectionDataService) StreamData(
	ctx context.Context,
	stream *connect.ServerStream[mgmtv1alpha1.GetConnectionDataStreamResponse],
	config *mgmtv1alpha1.ConnectionStreamConfig,
	schema, table string,
) error {
	err := s.areSchemaAndTableValid(ctx, schema, table)
	if err != nil {
		return err
	}

	conn, err := s.sqlconnector.NewDbFromConnectionConfig(
		s.connconfig,
		s.logger,
		sqlconnect.WithConnectionTimeout(uint32(5)),
	)
	if err != nil {
		return err
	}
	defer conn.Close()
	db, err := conn.Open()
	if err != nil {
		return err
	}

	mapper, err := database_record_mapper.NewDatabaseRecordMapperFromConnection(s.connection)
	if err != nil {
		return err
	}

	goquDriver, err := querybuilder.GetGoquDriverFromConnection(s.connection)
	if err != nil {
		return err
	}

	schemaTable := sqlmanager_shared.BuildTable(schema, table)
	// used to get column names
	query, err := querybuilder.BuildSelectLimitQuery(goquDriver, schema, table, 0)
	if err != nil {
		return err
	}
	r, err := db.QueryContext(ctx, query)
	if err != nil && !husonymdb.IsNoRows(err) {
		return fmt.Errorf(
			"error querying table %s with database type %s: %w",
			schemaTable,
			goquDriver,
			err,
		)
	}

	columnNames, err := r.Columns()
	if err != nil {
		return fmt.Errorf(
			"unable to get column names from table %s with database type %s: %w",
			schemaTable,
			goquDriver,
			err,
		)
	}

	selectQuery, err := querybuilder.BuildSelectQuery(goquDriver, schema, table, columnNames, nil)
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, selectQuery)
	if err != nil && !husonymdb.IsNoRows(err) {
		return fmt.Errorf(
			"error querying table %s with goqu driver %s: %w",
			schemaTable,
			goquDriver,
			err,
		)
	}

	// todo: rows.Close needs to be called here?
	for rows.Next() {
		r, err := mapper.MapRecord(rows)
		if err != nil {
			return fmt.Errorf(
				"unable to convert row to map for table %s with database type %s: %w",
				schemaTable,
				goquDriver,
				err,
			)
		}
		var rowbytes bytes.Buffer
		enc := gob.NewEncoder(&rowbytes)
		if err := enc.Encode(r); err != nil {
			return fmt.Errorf(
				"unable to encode row for table %s with database type %s: %w",
				schemaTable,
				goquDriver,
				err,
			)
		}
		if err := stream.Send(&mgmtv1alpha1.GetConnectionDataStreamResponse{RowBytes: rowbytes.Bytes()}); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLConnectionDataService) GetSchema(
	ctx context.Context,
	config *mgmtv1alpha1.ConnectionSchemaConfig,
) ([]*mgmtv1alpha1.DatabaseColumn, error) {
	db, err := s.sqlmanager.NewSqlConnection(
		ctx,
		connectionmanager.NewUniqueSession(),
		s.connection,
		s.logger,
	)
	if err != nil {
		return nil, err
	}
	defer db.Db().Close()

	dbschema, err := db.Db().GetDatabaseSchema(ctx)
	if err != nil {
		return nil, err
	}
	// A MySQL connection naming a database offers the jobs its objects only.
	scope := dbconnectconfig.MysqlDatabaseScope(s.connection)
	schemas := []*mgmtv1alpha1.DatabaseColumn{}
	for _, col := range dbschema {
		if !dbconnectconfig.InMysqlDatabaseScope(scope, col.TableSchema) {
			continue
		}
		schemas = append(schemas, toDatabaseColumn(col))
	}
	return schemas, nil
}

func (s *SQLConnectionDataService) GetInitStatements(
	ctx context.Context,
	options *mgmtv1alpha1.InitStatementOptions,
) (*mgmtv1alpha1.GetConnectionInitStatementsResponse, error) {
	// Init statements are given for MySQL and PostgreSQL: any other connection is told so
	// before its catalog is read.
	switch s.connconfig.GetConfig().(type) {
	case *mgmtv1alpha1.ConnectionConfig_MysqlConfig, *mgmtv1alpha1.ConnectionConfig_PgConfig:
	default:
		return nil, errors.New("unsupported connection config")
	}

	schemas, err := s.GetSchema(ctx, nil)
	if err != nil {
		return nil, err
	}

	schemaTableMap := map[string]*mgmtv1alpha1.DatabaseColumn{}
	for _, s := range schemas {
		schemaTableMap[sqlmanager_shared.BuildTable(s.Schema, s.Table)] = s
	}

	db, err := s.sqlmanager.NewSqlConnection(
		ctx,
		connectionmanager.NewUniqueSession(),
		s.connection,
		s.logger,
	)
	if err != nil {
		return nil, err
	}
	defer db.Db().Close()

	truncateStmtsMap := map[string]string{}
	initSchemaStmts := []*mgmtv1alpha1.SchemaInitStatements{}
	if options.GetInitSchema() {
		tables := []*sqlmanager_shared.SchemaTable{}
		for _, v := range schemaTableMap {
			tables = append(
				tables,
				&sqlmanager_shared.SchemaTable{Schema: v.Schema, Table: v.Table},
			)
		}
		initBlocks, err := db.Db().GetSchemaInitStatements(ctx, tables)
		if err != nil {
			return nil, err
		}
		for _, b := range initBlocks {
			initSchemaStmts = append(initSchemaStmts, &mgmtv1alpha1.SchemaInitStatements{
				Label:      b.Label,
				Statements: b.Statements,
			})
		}
	}

	switch s.connconfig.Config.(type) {
	case *mgmtv1alpha1.ConnectionConfig_MysqlConfig:
		if options.GetTruncateBeforeInsert() {
			for k, v := range schemaTableMap {
				stmt, err := sqlmanager_mysql.BuildMysqlTruncateStatement(v.Schema, v.Table)
				if err != nil {
					return nil, err
				}
				truncateStmtsMap[k] = stmt
			}
		}

	case *mgmtv1alpha1.ConnectionConfig_PgConfig:
		if options.GetTruncateCascade() {
			for k, v := range schemaTableMap {
				stmt, err := sqlmanager_postgres.BuildPgTruncateCascadeStatement(v.Schema, v.Table)
				if err != nil {
					return nil, err
				}
				truncateStmtsMap[k] = stmt
			}
		} else if options.GetTruncateBeforeInsert() {
			return nil, husonymerrors.NewNotImplemented(
				"postgres truncate unsupported. table foreig keys required to build truncate statement.",
			)
		}
	}

	return &mgmtv1alpha1.GetConnectionInitStatementsResponse{
		TableTruncateStatements: truncateStmtsMap,
		SchemaInitStatements:    initSchemaStmts,
	}, nil
}

func (s *SQLConnectionDataService) GetTableConstraints(
	ctx context.Context,
) (*mgmtv1alpha1.GetConnectionTableConstraintsResponse, error) {
	// Only the schema names are needed here. This used to read every column of every table to
	// derive them, which is the most expensive way to ask a database what its schemas are —
	// and it ran on every call, for every caller of GetConnectionTableConstraints. GetAllSchemas
	// asks the catalogue directly, and already excludes information_schema and pg_*.
	//
	// It also returns schemas holding no table, which the column walk could not see. Asking for
	// the constraints of an empty schema returns none, so the extra names cost a filter, not a
	// wrong answer.
	schemas, err := s.GetAllSchemas(ctx)
	if err != nil {
		return nil, err
	}

	db, err := s.sqlmanager.NewSqlConnection(
		ctx,
		connectionmanager.NewUniqueSession(),
		s.connection,
		s.logger,
	)
	if err != nil {
		return nil, err
	}
	defer db.Db().Close()
	tableConstraints, err := db.Db().GetTableConstraintsBySchema(ctx, schemas)
	if err != nil {
		return nil, err
	}
	return toTableConstraintsResponse(tableConstraints), nil
}

// GetTableConstraintsOfTable reads the constraints of one table, keyed <schema>.<table> as
// GetTableConstraints keys them, and gives the same answer for that table.
//
// On MySQL the constraints are read for the table alone: the catalogue query walks
// information_schema, and across a schema of hundreds of tables it takes seconds where one
// table takes milliseconds. MySQL keeps its unique indexes as UNIQUE constraints, so the
// per-table reading misses none. PostgreSQL keeps unique indexes apart from its constraints,
// which only the schema reading gathers, and SQL Server reads no table alone: both read the
// table's schema, whose catalogues answer fast, and keep the table.
func (s *SQLConnectionDataService) GetTableConstraintsOfTable(
	ctx context.Context,
	schema, table string,
) (*mgmtv1alpha1.GetConnectionTableConstraintsResponse, error) {
	db, err := s.sqlmanager.NewSqlConnection(
		ctx,
		connectionmanager.NewUniqueSession(),
		s.connection,
		s.logger,
	)
	if err != nil {
		return nil, err
	}
	defer db.Db().Close()

	key := sqlmanager_shared.BuildTable(schema, table)
	var tableConstraints *sqlmanager_shared.TableConstraints
	if s.connconfig.GetMysqlConfig() != nil {
		byTable, err := db.Db().GetTableConstraintsByTables(ctx, schema, []string{table})
		if err != nil {
			return nil, err
		}
		tableConstraints = mysqlTableConstraints(byTable[key], key)
	} else {
		bySchema, err := db.Db().GetTableConstraintsBySchema(ctx, []string{schema})
		if err != nil {
			return nil, err
		}
		tableConstraints = onlyTable(bySchema, key)
	}
	return toTableConstraintsResponse(tableConstraints), nil
}

// mysqlTableConstraints sorts the constraints of a MySQL table the way the schema reading of
// the MySQL manager does (GetTableConstraintsBySchema): the columns of the primary key, each
// unique constraint, each foreign key to the table it references.
func mysqlTableConstraints(all *sqlmanager_shared.AllTableConstraints, key string) *sqlmanager_shared.TableConstraints {
	out := &sqlmanager_shared.TableConstraints{
		ForeignKeyConstraints: map[string][]*sqlmanager_shared.ForeignConstraint{},
		PrimaryKeyConstraints: map[string][]string{},
		UniqueConstraints:     map[string][][]string{},
		UniqueIndexes:         map[string][][]string{},
	}
	if all == nil {
		return out
	}
	for _, fk := range all.ForeignKeyConstraints {
		out.ForeignKeyConstraints[key] = append(out.ForeignKeyConstraints[key], &sqlmanager_shared.ForeignConstraint{
			Columns:     fk.ReferencingColumns,
			NotNullable: fk.NotNullable,
			ForeignKey: &sqlmanager_shared.ForeignKey{
				Table:   sqlmanager_shared.BuildTable(fk.ReferencedSchema, fk.ReferencedTable),
				Columns: fk.ReferencedColumns,
			},
		})
	}
	for _, constraint := range all.NonForeignKeyConstraints {
		switch constraint.ConstraintType {
		case "PRIMARY KEY":
			out.PrimaryKeyConstraints[key] = append(out.PrimaryKeyConstraints[key],
				sqlmanager_shared.DedupeSlice(constraint.Columns)...)
		case "UNIQUE":
			out.UniqueConstraints[key] = append(out.UniqueConstraints[key],
				sqlmanager_shared.DedupeSlice(constraint.Columns))
		}
	}
	return out
}

// onlyTable keeps the constraints of one table among those of a schema.
func onlyTable(all *sqlmanager_shared.TableConstraints, key string) *sqlmanager_shared.TableConstraints {
	out := &sqlmanager_shared.TableConstraints{
		ForeignKeyConstraints: map[string][]*sqlmanager_shared.ForeignConstraint{},
		PrimaryKeyConstraints: map[string][]string{},
		UniqueConstraints:     map[string][][]string{},
		UniqueIndexes:         map[string][][]string{},
	}
	if fks, ok := all.ForeignKeyConstraints[key]; ok {
		out.ForeignKeyConstraints[key] = fks
	}
	if pk, ok := all.PrimaryKeyConstraints[key]; ok {
		out.PrimaryKeyConstraints[key] = pk
	}
	if unique, ok := all.UniqueConstraints[key]; ok {
		out.UniqueConstraints[key] = unique
	}
	if indexes, ok := all.UniqueIndexes[key]; ok {
		out.UniqueIndexes[key] = indexes
	}
	return out
}

// toTableConstraintsResponse writes the constraints of tables the way the API returns them.
func toTableConstraintsResponse(
	tableConstraints *sqlmanager_shared.TableConstraints,
) *mgmtv1alpha1.GetConnectionTableConstraintsResponse {
	fkConstraintsMap := map[string]*mgmtv1alpha1.ForeignConstraintTables{}
	for tableName, d := range tableConstraints.ForeignKeyConstraints {
		fkConstraintsMap[tableName] = &mgmtv1alpha1.ForeignConstraintTables{
			Constraints: []*mgmtv1alpha1.ForeignConstraint{},
		}
		for _, constraint := range d {
			fkConstraintsMap[tableName].Constraints = append(
				fkConstraintsMap[tableName].Constraints,
				&mgmtv1alpha1.ForeignConstraint{
					Columns: constraint.Columns, NotNullable: constraint.NotNullable, ForeignKey: &mgmtv1alpha1.ForeignKey{
						Table:   constraint.ForeignKey.Table,
						Columns: constraint.ForeignKey.Columns,
					},
				},
			)
		}
	}

	pkConstraintsMap := map[string]*mgmtv1alpha1.PrimaryConstraint{}
	for table, pks := range tableConstraints.PrimaryKeyConstraints {
		pkConstraintsMap[table] = &mgmtv1alpha1.PrimaryConstraint{
			Columns: pks,
		}
	}

	uniqueConstraintsMap := map[string]*mgmtv1alpha1.UniqueConstraints{}
	for table, uniqueConstraints := range tableConstraints.UniqueConstraints {
		uniqueConstraintsMap[table] = &mgmtv1alpha1.UniqueConstraints{
			Constraints: []*mgmtv1alpha1.UniqueConstraint{},
		}
		for _, uc := range uniqueConstraints {
			uniqueConstraintsMap[table].Constraints = append(
				uniqueConstraintsMap[table].Constraints,
				&mgmtv1alpha1.UniqueConstraint{
					Columns: uc,
				},
			)
		}
	}

	uniqueIndexesMap := map[string]*mgmtv1alpha1.UniqueIndexes{}
	for table, uniqueIndexes := range tableConstraints.UniqueIndexes {
		uniqueIndexesMap[table] = &mgmtv1alpha1.UniqueIndexes{
			Indexes: []*mgmtv1alpha1.UniqueIndex{},
		}
		for _, ui := range uniqueIndexes {
			uniqueIndexesMap[table].Indexes = append(
				uniqueIndexesMap[table].Indexes,
				&mgmtv1alpha1.UniqueIndex{
					Columns: ui,
				},
			)
		}
	}

	return &mgmtv1alpha1.GetConnectionTableConstraintsResponse{
		ForeignKeyConstraints: fkConstraintsMap,
		PrimaryKeyConstraints: pkConstraintsMap,
		UniqueConstraints:     uniqueConstraintsMap,
		UniqueIndexes:         uniqueIndexesMap,
	}
}

func (s *SQLConnectionDataService) GetTableSchema(
	ctx context.Context,
	schema, table string,
) ([]*mgmtv1alpha1.DatabaseColumn, error) {
	return s.GetTablesSchema(ctx, []TableIdentifier{{Schema: schema, Table: table}})
}

func (s *SQLConnectionDataService) GetTablesSchema(
	ctx context.Context,
	tables []TableIdentifier,
) ([]*mgmtv1alpha1.DatabaseColumn, error) {
	if len(tables) == 0 {
		return []*mgmtv1alpha1.DatabaseColumn{}, nil
	}
	db, err := s.sqlmanager.NewSqlConnection(
		ctx,
		connectionmanager.NewUniqueSession(),
		s.connection,
		s.logger,
	)
	if err != nil {
		return nil, err
	}
	defer db.Db().Close()
	schematables := make([]*sqlmanager_shared.SchemaTable, 0, len(tables))
	for _, t := range tables {
		schematables = append(schematables, &sqlmanager_shared.SchemaTable{Schema: t.Schema, Table: t.Table})
	}
	dbschema, err := db.Db().GetDatabaseTableSchemasBySchemasAndTables(ctx, schematables)
	if err != nil {
		return nil, err
	}
	schemas := []*mgmtv1alpha1.DatabaseColumn{}
	for _, col := range dbschema {
		schemas = append(schemas, toDatabaseColumn(col))
	}
	return schemas, nil
}

// toDatabaseColumn converts a schema row the one way both readers use.
//
// They used to convert separately, and they disagreed: the whole-database reader carried the
// default, the generated and identity markers and the length, the single-table one carried none
// of them. Two functions returning the same type from the same source is an invitation for a
// caller to switch to the cheaper one and silently lose half the column — which is exactly what
// a prompt builder reaching for one table would have done.
func toDatabaseColumn(col *sqlmanager_shared.DatabaseSchemaRow) *mgmtv1alpha1.DatabaseColumn {
	var defaultColumn *string
	if col.ColumnDefault != "" {
		defaultColumn = &col.ColumnDefault
	}
	// The drivers write -1 when the type bounds nothing, which is why the rest of the repository
	// tests for > 0 (see sql-util.go). Absent rather than zero, so a consumer can tell "no bound"
	// from "a bound of nothing".
	var charMaxLength *int32
	if col.CharacterMaximumLength > 0 {
		//nolint:gosec // a column length reported by information_schema, orders below 2^31
		bounded := int32(col.CharacterMaximumLength)
		charMaxLength = &bounded
	}
	return &mgmtv1alpha1.DatabaseColumn{
		Schema:                 col.TableSchema,
		Table:                  col.TableName,
		Column:                 col.ColumnName,
		DataType:               col.DataType,
		IsNullable:             col.NullableString(),
		ColumnDefault:          defaultColumn,
		GeneratedType:          col.GeneratedType,
		IdentityGeneration:     col.IdentityGeneration,
		CharacterMaximumLength: charMaxLength,
	}
}

func (s *SQLConnectionDataService) GetTableRowCount(
	ctx context.Context,
	schema, table string,
	whereClause *string,
) (int64, error) {
	db, err := s.sqlmanager.NewSqlConnection(
		ctx,
		connectionmanager.NewUniqueSession(),
		s.connection,
		s.logger,
	)
	if err != nil {
		return 0, err
	}
	defer db.Db().Close()
	return db.Db().GetTableRowCount(ctx, schema, table, whereClause)
}

func (s *SQLConnectionDataService) areSchemaAndTableValid(
	ctx context.Context,
	schema, table string,
) error {
	schemas, err := s.GetTableSchema(ctx, schema, table)
	if err != nil {
		return err
	}
	return checkSchemaAndTable(schema, table, schemas)
}

// checkSchemaAndTable refuses a schema or a table that the catalogue columns of the table
// do not show.
func checkSchemaAndTable(schema, table string, columns []*mgmtv1alpha1.DatabaseColumn) error {
	if !isValidSchema(schema, columns) || !isValidTable(table, columns) {
		return husonymerrors.NewBadRequest("must provide valid schema and table")
	}
	return nil
}

func isValidTable(table string, columns []*mgmtv1alpha1.DatabaseColumn) bool {
	for _, c := range columns {
		if c.Table == table {
			return true
		}
	}
	return false
}

func isValidSchema(schema string, columns []*mgmtv1alpha1.DatabaseColumn) bool {
	for _, c := range columns {
		if c.Schema == schema {
			return true
		}
	}
	return false
}
