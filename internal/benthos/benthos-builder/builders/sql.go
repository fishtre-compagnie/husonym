package benthosbuilder_builders

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	te "github.com/fishtre-compagnie/husonym/worker/pkg/benthos/transformer_executor"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1/mgmtv1alpha1connect"
	dbconnectconfig "github.com/fishtre-compagnie/husonym/backend/pkg/dbconnect-config"
	"github.com/fishtre-compagnie/husonym/backend/pkg/metrics"
	"github.com/fishtre-compagnie/husonym/backend/pkg/sqlmanager"
	sqlmanager_mssql "github.com/fishtre-compagnie/husonym/backend/pkg/sqlmanager/mssql"
	sqlmanager_shared "github.com/fishtre-compagnie/husonym/backend/pkg/sqlmanager/shared"
	bb_internal "github.com/fishtre-compagnie/husonym/internal/benthos/benthos-builder/internal"
	bb_shared "github.com/fishtre-compagnie/husonym/internal/benthos/benthos-builder/shared"
	connectionmanager "github.com/fishtre-compagnie/husonym/internal/connection-manager"
	job_util "github.com/fishtre-compagnie/husonym/internal/job"
	rc "github.com/fishtre-compagnie/husonym/internal/runconfigs"
	"github.com/fishtre-compagnie/husonym/internal/tableplan"
	husonym_benthos "github.com/fishtre-compagnie/husonym/worker/pkg/benthos"
	"github.com/fishtre-compagnie/husonym/worker/pkg/workflows/datasync/activities/shared"
)

type sqlSyncBuilder struct {
	transformerclient  mgmtv1alpha1connect.TransformersServiceClient
	sqlmanagerclient   sqlmanager.SqlManagerClient
	driver             string
	selectQueryBuilder bb_shared.SelectQueryMapBuilder
	pageLimit          int // default page limit for queries

	// reverse of table dependency
	// map of foreign key to source table + column
	primaryKeyToForeignKeysMap   map[string]map[string][]*bb_internal.ReferenceKey          // schema.table -> column -> ForeignKey
	colTransformerMap            map[string]map[string]*mgmtv1alpha1.JobMappingTransformer  // schema.table -> column -> transformer
	sqlSourceSchemaColumnInfoMap map[string]map[string]*sqlmanager_shared.DatabaseSchemaRow // schema.table -> column -> column info struct
	// merged source and destination schema. with preference given to destination schema
	// per destination connection id: schema.table -> column -> column info struct
	mergedSchemaColumnMaps map[string]map[string]map[string]*sqlmanager_shared.DatabaseSchemaRow
	configQueryMap         map[string]*sqlmanager_shared.SelectQuery // config id -> query info
	tableDeferrableMap     map[string]bool                           // schema.table -> true if table has at least one deferrable constraint
	// transformerConfigs resolves the transformers of the job for the pre-flight findings.
	transformerConfigs *transformerConfigs
	// transformerConfigsAccountId is the account transformerConfigs resolves for.
	transformerConfigsAccountId string
}

func NewSqlSyncBuilder(
	transformerclient mgmtv1alpha1connect.TransformersServiceClient,
	sqlmanagerclient sqlmanager.SqlManagerClient,
	databaseDriver string,
	selectQueryBuilder bb_shared.SelectQueryMapBuilder,
	pageLimit int,
) bb_internal.BenthosBuilder {
	return &sqlSyncBuilder{
		transformerclient:  transformerclient,
		sqlmanagerclient:   sqlmanagerclient,
		driver:             databaseDriver,
		selectQueryBuilder: selectQueryBuilder,
		pageLimit:          pageLimit,
	}
}

func (b *sqlSyncBuilder) BuildSourceConfigs(
	ctx context.Context,
	params *bb_internal.SourceParams,
) ([]*bb_internal.BenthosSourceConfig, error) {
	sourceConnection := params.SourceConnection
	job := params.Job
	logger := params.Logger

	sqlSourceOpts, err := job_util.GetSqlJobSourceOpts(job.Source)
	if err != nil {
		return nil, err
	}
	if err := checkMappingsInDatabaseScope(job.Mappings, dbconnectconfig.MysqlDatabaseScope(sourceConnection)); err != nil {
		return nil, err
	}
	var sourceTableOpts map[string]*sqlSourceTableOptions
	if sqlSourceOpts != nil {
		sourceTableOpts = groupSqlJobSourceOptionsByTable(sqlSourceOpts)
	}

	db, err := b.sqlmanagerclient.NewSqlConnection(
		ctx,
		connectionmanager.NewUniqueSession(connectionmanager.WithSessionGroup(params.JobRunId)),
		sourceConnection,
		logger,
	)
	if err != nil {
		return nil, fmt.Errorf("unable to create new sql db: %w", err)
	}
	defer db.Db().Close()

	groupedColumnInfo, err := db.Db().GetSchemaColumnMap(ctx)
	if err != nil {
		return nil, fmt.Errorf("unable to get database schema for connection: %w", err)
	}

	b.sqlSourceSchemaColumnInfoMap = groupedColumnInfo
	if sqlSourceOpts != nil && sqlSourceOpts.HaltOnNewColumnAddition {
		newColumns, shouldHalt := shouldHaltOnSchemaAddition(groupedColumnInfo, job.Mappings)
		if shouldHalt {
			return nil, fmt.Errorf(
				"%s: [%s]",
				haltOnSchemaAdditionErrMsg,
				strings.Join(newColumns, ", "),
			)
		}
	}

	if sqlSourceOpts != nil && sqlSourceOpts.HaltOnColumnRemoval {
		missing, shouldHalt := isSourceMissingColumnsFoundInMappings(
			groupedColumnInfo,
			job.Mappings,
		)
		if shouldHalt {
			return nil, fmt.Errorf(
				"%s: [%s]",
				haltOnSchemaAdditionErrMsg,
				strings.Join(missing, ", "),
			)
		}
	}

	// The mappings whose column the source no longer has leave the job: it mirrors its source.
	existingSourceMappings, removedMappings := removeMappingsNotFoundInSource(job.Mappings, groupedColumnInfo)
	if err := checkSourceShowsTheJob(job.Mappings, existingSourceMappings); err != nil {
		return nil, err
	}
	if len(removedMappings) > 0 {
		logger.Info(fmt.Sprintf(
			"%d mapped columns no longer in the source, removed from the job: [%s]",
			len(removedMappings),
			strings.Join(formatMappingColumns(removedMappings), ", "),
		))
	}
	params.MappingChanges.Removed = removedMappings

	// The new columns belong to tables the job already maps, so these are all the schemas the
	// run will touch; read their constraints once, before choosing how to map a new column.
	uniqueSchemas := shared.GetUniqueSchemasFromMappings(existingSourceMappings)
	tableConstraints, err := db.Db().GetTableConstraintsBySchema(ctx, uniqueSchemas)
	if err != nil {
		return nil, fmt.Errorf("unable to retrieve database table constraints: %w", err)
	}

	if sqlSourceOpts != nil && sqlSourceOpts.PassthroughOnNewColumnAddition {
		extraMappings, err := getAdditionalPassthroughJobMappings(
			groupedColumnInfo,
			existingSourceMappings,
			splitKeyToTablePieces,
			logger,
		)
		if err != nil {
			return nil, err
		}
		logger.Debug(
			fmt.Sprintf(
				"adding %d extra passthrough mappings due to unmapped columns",
				len(extraMappings),
			),
		)
		params.MappingChanges.Added = append(params.MappingChanges.Added, extraMappings...)
		existingSourceMappings = append(existingSourceMappings, extraMappings...)
	}

	if sqlSourceOpts != nil && sqlSourceOpts.AutoMapNewColumns {
		extraMappings, err := getAdditionalPassthroughJobMappings(
			groupedColumnInfo,
			existingSourceMappings,
			splitKeyToTablePieces,
			logger,
		)
		if err != nil {
			return nil, err
		}
		extraMappings, anonymized, passedThrough := autoMapNewColumns(
			extraMappings, groupedColumnInfo, tableConstraints, job.GetVirtualForeignKeys(), params.HasConsistencyKey,
		)
		if len(anonymized) > 0 {
			logger.Info(fmt.Sprintf(
				"%s mapped as suggested, awaiting review: [%s]",
				unmappedColumns(len(anonymized)),
				strings.Join(anonymized, ", "),
			))
		}
		if len(passedThrough.columns) > 0 {
			// At warning level: this is data leaving the source untransformed, and the log line is
			// the first place anybody looks.
			logger.Warn(passedThroughWarning(passedThrough))
		}
		params.MappingChanges.Added = append(params.MappingChanges.Added, extraMappings...)
		existingSourceMappings = append(existingSourceMappings, extraMappings...)
	}
	params.MappingChanges.Columns = sourceColumnsOf(existingSourceMappings, groupedColumnInfo)
	params.MappingChanges.RecordChanges = sqlSourceOpts != nil && sqlSourceOpts.AutoMapNewColumns

	schemaTablesMap := shared.GetSchemaTablesMapFromMappings(existingSourceMappings)
	tableDeferrableMap, err := getTableDeferrableMap(ctx, db, sourceConnection, schemaTablesMap)
	if err != nil {
		return nil, fmt.Errorf("unable to get table deferrable map: %w", err)
	}
	b.tableDeferrableMap = tableDeferrableMap

	foreignKeysMap, err := mergeVirtualForeignKeys(
		tableConstraints.ForeignKeyConstraints,
		job.GetVirtualForeignKeys(),
		groupedColumnInfo,
	)
	if err != nil {
		return nil, err
	}

	logger.Info(
		fmt.Sprintf(
			"found %d foreign key constraints for database",
			getMapValuesCount(tableConstraints.ForeignKeyConstraints),
		),
	)
	logger.Info(
		fmt.Sprintf(
			"found %d primary key constraints for database",
			getMapValuesCount(tableConstraints.PrimaryKeyConstraints),
		),
	)

	groupedMappings := groupMappingsByTable(existingSourceMappings)
	groupedTableMapping := getTableMappingsMap(groupedMappings)
	colTransformerMap := getColumnTransformerMap(
		groupedTableMapping,
	) // schema.table ->  column -> transformer
	b.colTransformerMap = colTransformerMap
	// include virtual foreign keys and removes fks that have null transformers
	filteredForeignKeysMap := filterForeignKeysMap(colTransformerMap, foreignKeysMap)

	tableSubsetMap := buildTableSubsetMap(sourceTableOpts, groupedTableMapping)
	tableColMap := getTableColMapFromMappings(groupedMappings)
	primaryKeyToForeignKeysMap := getPrimaryKeyDependencyMap(filteredForeignKeysMap)
	b.primaryKeyToForeignKeysMap = primaryKeyToForeignKeysMap

	runConfigs, err := rc.BuildRunConfigs(
		filteredForeignKeysMap,
		tableSubsetMap,
		tableConstraints.PrimaryKeyConstraints,
		tableColMap,
		withoutNullableColumns(tableConstraints.UniqueIndexes, groupedColumnInfo),
		withoutNullableColumns(tableConstraints.UniqueConstraints, groupedColumnInfo),
		rc.WithTransformedParentKeys(transformedParentKeys(primaryKeyToForeignKeysMap, colTransformerMap)),
	)
	if err != nil {
		return nil, err
	}

	configQueryMap, err := b.selectQueryBuilder.BuildSelectQueryMap(
		db.Driver(),
		runConfigs,
		sqlSourceOpts.SubsetByForeignKeyConstraints,
		b.pageLimit,
	)
	if err != nil {
		return nil, fmt.Errorf("unable to build select queries: %w", err)
	}
	b.configQueryMap = configQueryMap

	configs, err := buildBenthosSqlSourceConfigResponses(
		logger,
		ctx,
		b.configs(job.GetAccountId()).userDefinedTransformers,
		groupedTableMapping,
		runConfigs,
		sourceConnection.Id,
		configQueryMap,
		groupedColumnInfo,
		filteredForeignKeysMap,
		colTransformerMap,
		job.Id,
		params.JobRunId,
		primaryKeyToForeignKeysMap,
	)
	if err != nil {
		return nil, fmt.Errorf("unable to build benthos sql source config responses: %w", err)
	}

	keyStore := func(table, column string) string {
		if !shouldProcessStrict(colTransformerMap[table][column]) {
			return ""
		}
		return husonym_benthos.HashBenthosCacheKey(job.Id, params.JobRunId, table, column)
	}
	foreignKeys := planForeignKeys(
		db.Driver(), runConfigs, sqlSourceOpts.SubsetByForeignKeyConstraints,
		groupedColumnInfo, foreignKeysMap, keyStore)
	for _, config := range configs {
		config.ForeignKeys = foreignKeys[config.Name]
		tableKey := sqlmanager_shared.BuildTable(config.TableSchema, config.TableName)
		for column := range primaryKeyToForeignKeysMap[tableKey] {
			if store := keyStore(tableKey, column); store != "" {
				config.PublishedKeys = append(config.PublishedKeys, &tableplan.PublishedKey{Column: column, Store: store})
			}
		}
		slices.SortFunc(config.PublishedKeys, func(a, b *tableplan.PublishedKey) int {
			return strings.Compare(a.Column, b.Column)
		})
		addUniqueValueStores(config, tableKey, colTransformerMap[tableKey], job.GetId(), params.JobRunId)
		config.GeneratedColumns = generatedColumns(
			groupedColumnInfo[sqlmanager_shared.BuildTable(config.TableSchema, config.TableName)],
		)
	}

	if preflightDriver(b.driver) {
		findings, err := sourceFindings(ctx, b.configs(job.GetAccountId()), job, params.UsesAthanor,
			sqlSourceOpts.SubsetByForeignKeyConstraints, runConfigs, tableConstraints, groupedColumnInfo,
			colTransformerMap, foreignKeys)
		if err != nil {
			return nil, err
		}
		params.Findings = append(params.Findings, findings...)
	}

	return configs, nil
}

// configs returns what resolves the transformers of the job, the user-defined ones of the job's
// account: made on first use, and made again for another account.
func (b *sqlSyncBuilder) configs(accountId string) *transformerConfigs {
	if b.transformerConfigs == nil || b.transformerConfigsAccountId != accountId {
		b.transformerConfigs = newTransformerConfigs(te.NewUserDefinedTransformerResolver(b.transformerclient, accountId))
		b.transformerConfigsAccountId = accountId
	}
	return b.transformerConfigs
}

func splitKeyToTablePieces(key string) (schema, table string, err error) {
	pieces := strings.SplitN(key, ".", 2)
	if len(pieces) != 2 {
		return "", "", errors.New("unable to split key to get schema and table, not 2 pieces")
	}
	return pieces[0], pieces[1], nil
}

// TODO: remove tableDependencies and use runconfig's foreign keys
func buildBenthosSqlSourceConfigResponses(
	slogger *slog.Logger,
	ctx context.Context,
	userDefinedTransformers te.UserDefinedTransformerResolver,
	groupedTableMapping map[string]*tableMapping,
	runconfigs []*rc.RunConfig,
	dsnConnectionId string,
	configQueryMap map[string]*sqlmanager_shared.SelectQuery,
	groupedColumnInfo map[string]map[string]*sqlmanager_shared.DatabaseSchemaRow,
	tableDependencies map[string][]*sqlmanager_shared.ForeignConstraint,
	colTransformerMap map[string]map[string]*mgmtv1alpha1.JobMappingTransformer,
	jobId, runId string,
	primaryKeyToForeignKeysMap map[string]map[string][]*bb_internal.ReferenceKey,
) ([]*bb_internal.BenthosSourceConfig, error) {
	configs := []*bb_internal.BenthosSourceConfig{}

	// map of table constraints that have transformers
	transformedForeignKeyToSourceMap := getTransformedFksMap(tableDependencies, colTransformerMap)

	for _, config := range runconfigs {
		mappings, ok := groupedTableMapping[config.Table()]
		if !ok {
			return nil, fmt.Errorf("missing column mappings for table: %s", config.Table())
		}
		query, ok := configQueryMap[config.Id()]
		if !ok {
			return nil, fmt.Errorf("query info not found for id: %s", config.Id())
		}

		bc := &husonym_benthos.BenthosConfig{
			StreamConfig: husonym_benthos.StreamConfig{
				Input: &husonym_benthos.InputConfig{
					Inputs: husonym_benthos.Inputs{
						PooledSqlRaw: &husonym_benthos.InputPooledSqlRaw{
							ConnectionId: dsnConnectionId,

							Query:             query.Query,
							PagedQuery:        query.PageQuery,
							OrderByColumns:    config.OrderByColumns(),
							ExpectedTotalRows: &query.PageLimit,
						},
					},
				},
				Pipeline: &husonym_benthos.PipelineConfig{
					Threads:    -1,
					Processors: []husonym_benthos.ProcessorConfig{},
				},
				Output: &husonym_benthos.OutputConfig{
					Outputs: husonym_benthos.Outputs{
						Broker: &husonym_benthos.OutputBrokerConfig{
							Pattern: "fan_out",
							Outputs: []husonym_benthos.Outputs{},
						},
					},
				},
			},
		}

		columnForeignKeysMap := primaryKeyToForeignKeysMap[config.Table()]
		transformedFktoPkMap := transformedForeignKeyToSourceMap[config.Table()]
		colInfoMap := groupedColumnInfo[config.Table()]

		slogger.Debug("building processors")
		processorConfigs, err := buildProcessorConfigsByRunType(
			ctx,
			userDefinedTransformers,
			config,
			columnForeignKeysMap,
			transformedFktoPkMap,
			jobId,
			runId,
			mappings.Mappings,
			colInfoMap,
			nil,
			[]string{},
		)
		if err != nil {
			return nil, err
		}
		for _, pc := range processorConfigs {
			bc.Pipeline.Processors = append(bc.Pipeline.Processors, *pc)
		}

		cursors, err := buildIdentityCursors(ctx, userDefinedTransformers, mappings.Mappings)
		if err != nil {
			return nil, fmt.Errorf("unable to build identity cursors: %w", err)
		}

		configs = append(configs, &bb_internal.BenthosSourceConfig{
			Name:      config.Id(),
			Config:    bc,
			DependsOn: config.DependsOn(),
			RunType:   config.RunType(),

			BenthosDsns: []*bb_shared.BenthosDsn{{ConnectionId: dsnConnectionId}},

			TableSchema: mappings.Schema,
			TableName:   mappings.Table,
			Columns:     config.InsertColumns(),
			PrimaryKeys: config.PrimaryKeys(),

			ColumnIdentityCursors: cursors,

			Metriclabels: metrics.MetricLabels{
				metrics.NewEqLabel(metrics.TableSchemaLabel, mappings.Schema),
				metrics.NewEqLabel(metrics.TableNameLabel, mappings.Table),
				metrics.NewEqLabel(metrics.JobTypeLabel, "sync"),
			},
		})
	}
	return configs, nil
}

func (b *sqlSyncBuilder) BuildDestinationConfig(
	ctx context.Context,
	params *bb_internal.DestinationParams,
) (*bb_internal.BenthosDestinationConfig, error) {
	logger := params.Logger
	benthosConfig := params.SourceConfig
	tableKey := husonym_benthos.BuildBenthosTable(
		benthosConfig.TableSchema,
		benthosConfig.TableName,
	)

	config := &bb_internal.BenthosDestinationConfig{}

	// lazy load, once per destination: each has a schema of its own
	mergedSchemaColumnMap, loaded := b.mergedSchemaColumnMaps[params.DestConnection.GetId()]
	if !loaded {
		mergedSchemaColumnMap = getSqlSchemaColumnMap(
			ctx,
			connectionmanager.NewUniqueSession(connectionmanager.WithSessionGroup(params.JobRunId)),
			params.DestConnection,
			b.sqlSourceSchemaColumnInfoMap,
			b.sqlmanagerclient,
			params.Logger,
		)
		if b.mergedSchemaColumnMaps == nil {
			b.mergedSchemaColumnMaps = map[string]map[string]map[string]*sqlmanager_shared.DatabaseSchemaRow{}
		}
		b.mergedSchemaColumnMaps[params.DestConnection.GetId()] = mergedSchemaColumnMap
	}
	if len(mergedSchemaColumnMap) == 0 {
		return nil, fmt.Errorf(
			"unable to retrieve schema columns for either source or destination: %s",
			params.DestConnection.Name,
		)
	}

	var colInfoMap map[string]*sqlmanager_shared.DatabaseSchemaRow
	colMap, ok := mergedSchemaColumnMap[tableKey]
	if ok {
		colInfoMap = colMap
	}

	if len(colInfoMap) == 0 {
		return nil, fmt.Errorf(
			"unable to retrieve schema columns for destination: %s table: %s",
			params.DestConnection.Name,
			tableKey,
		)
	}

	colTransformerMap := b.colTransformerMap
	// lazy load
	if len(colTransformerMap) == 0 {
		groupedMappings := groupMappingsByTable(params.Job.Mappings)
		groupedTableMapping := getTableMappingsMap(groupedMappings)
		colTMap := getColumnTransformerMap(
			groupedTableMapping,
		) // schema.table ->  column -> transformer
		b.colTransformerMap = colTMap
		colTransformerMap = colTMap
	}

	tableColTransformers := colTransformerMap[tableKey]
	if len(tableColTransformers) == 0 {
		return nil, fmt.Errorf("column transformer mappings not found for table: %s", tableKey)
	}

	columnDefaultProperties, err := getColumnDefaultProperties(
		logger,
		b.driver,
		benthosConfig.Columns,
		colInfoMap,
		tableColTransformers,
	)
	if err != nil {
		return nil, err
	}
	params.SourceConfig.ColumnDefaultProperties = columnDefaultProperties

	if preflightDriver(b.driver) {
		findings, err := destinationFindings(ctx, b.configs(params.Job.GetAccountId()), params.UsesAthanor,
			params.DestConnection.GetId(), benthosConfig, colInfoMap,
			b.sqlSourceSchemaColumnInfoMap[tableKey], tableColTransformers)
		if err != nil {
			return nil, err
		}
		params.Findings = append(params.Findings, findings...)
	}

	destOpts, err := getDestinationOptions(params.DestinationOpts)
	if err != nil {
		return nil, fmt.Errorf("unable to parse destination options: %w", err)
	}

	columnUpdatesDisallowed := []string{}
	for _, col := range colInfoMap {
		if !col.UpdateAllowed {
			columnUpdatesDisallowed = append(columnUpdatesDisallowed, col.ColumnName)
		}
	}

	// this will be nil if coming from CLI sync
	query := b.configQueryMap[benthosConfig.Name]

	// skip foreign key violations if the query could return rows that violate foreign key constraints
	skipForeignKeyViolations := destOpts.SkipForeignKeyViolations ||
		(query != nil && query.IsNotForeignKeySafeSubset)

	config.BenthosDsns = append(
		config.BenthosDsns,
		&bb_shared.BenthosDsn{ConnectionId: params.DestConnection.Id},
	)
	if benthosConfig.RunType == rc.RunTypeUpdate {
		processorColumns := benthosConfig.Columns
		processorColumns = append(processorColumns, benthosConfig.PrimaryKeys...)
		sqlProcessor, err := getProcessors(
			b.driver,
			processorColumns,
			colInfoMap,
			columnDefaultProperties,
		)
		if err != nil {
			return nil, err
		}
		config.Outputs = append(config.Outputs, husonym_benthos.Outputs{
			Fallback: []husonym_benthos.Outputs{
				{
					PooledSqlUpdate: &husonym_benthos.PooledSqlUpdate{
						ConnectionId: params.DestConnection.GetId(),

						Schema:                   benthosConfig.TableSchema,
						Table:                    benthosConfig.TableName,
						Columns:                  benthosConfig.Columns,
						SkipForeignKeyViolations: skipForeignKeyViolations,
						MaxInFlight:              int(destOpts.MaxInFlight),
						WhereColumns:             benthosConfig.PrimaryKeys,

						Batching: &husonym_benthos.Batching{
							Period: destOpts.BatchPeriod,
							Count:  destOpts.BatchCount,
							// The last row of a page flushes the batch it lands in, instead of
							// waiting for the period: see husonym_benthos.LastRowOfPageMetaKey.
							Check:      husonym_benthos.LastRowOfPageCheck,
							Processors: []*husonym_benthos.BatchProcessor{sqlProcessor},
						},
					},
				},
				// kills activity depending on error
				{Error: &husonym_benthos.ErrorOutputConfig{
					ErrorMsg: `${! meta("fallback_error")}`,
					Batching: &husonym_benthos.Batching{
						Period: destOpts.BatchPeriod,
						Count:  destOpts.BatchCount,
					},
				}},
			},
		})
	} else {
		// adds redis hash output for transformed primary keys
		constraints := b.primaryKeyToForeignKeysMap[tableKey]
		for col := range constraints {
			transformer := b.colTransformerMap[tableKey][col]
			if shouldProcessStrict(transformer) {
				hashedKey := husonym_benthos.HashBenthosCacheKey(params.Job.GetId(), params.JobRunId, tableKey, col)
				config.Outputs = append(config.Outputs, husonym_benthos.Outputs{
					Fallback: []husonym_benthos.Outputs{
						{
							RedisHashOutput: &husonym_benthos.RedisHashOutputConfig{
								Key: hashedKey,
								FieldsMapping: fmt.Sprintf(
									`root = {meta(%q): json(%q)}`,
									hashPrimaryKeyMetaKey(benthosConfig.TableSchema, benthosConfig.TableName, col),
									col,
								), // map of original value to transformed value
								WalkMetadata:   false,
								WalkJsonObject: false,
							},
						},
						// kills activity depending on error
						{Error: &husonym_benthos.ErrorOutputConfig{
							ErrorMsg: `${! meta("fallback_error")}`,
						}},
					},
				})
				benthosConfig.RedisConfig = append(benthosConfig.RedisConfig, &bb_shared.BenthosRedisConfig{
					Key:    hashedKey,
					Table:  tableKey,
					Column: col,
				})
			}
		}
		sqlProcessor, err := getProcessors(b.driver, benthosConfig.Columns, colInfoMap, columnDefaultProperties)
		if err != nil {
			return nil, err
		}

		hasDeferrableConstraint := b.tableDeferrableMap[tableKey]
		prefix, suffix := getInsertPrefixAndSuffix(b.driver, benthosConfig.TableSchema, benthosConfig.TableName, columnDefaultProperties)
		config.Outputs = append(config.Outputs, husonym_benthos.Outputs{
			Fallback: []husonym_benthos.Outputs{
				{
					PooledSqlInsert: &husonym_benthos.PooledSqlInsert{
						ConnectionId: params.DestConnection.GetId(),

						Schema:                      benthosConfig.TableSchema,
						Table:                       benthosConfig.TableName,
						PrimaryKeyColumns:           benthosConfig.PrimaryKeys,
						ColumnUpdatesDisallowed:     columnUpdatesDisallowed,
						OnConflictDoNothing:         destOpts.OnConflictDoNothing,
						OnConflictDoUpdate:          destOpts.OnConflictDoUpdate,
						HasDeferrableConstraint:     hasDeferrableConstraint, // postgres only
						SkipForeignKeyViolations:    skipForeignKeyViolations,
						ShouldOverrideColumnDefault: shouldOverrideColumnDefault(columnDefaultProperties),
						TruncateOnRetry:             destOpts.Truncate,
						Prefix:                      prefix,
						Suffix:                      suffix,

						Batching: &husonym_benthos.Batching{
							Period: destOpts.BatchPeriod,
							Count:  destOpts.BatchCount,
							// The last row of a page flushes the batch it lands in, instead of
							// waiting for the period: see husonym_benthos.LastRowOfPageMetaKey.
							Check:      husonym_benthos.LastRowOfPageCheck,
							Processors: []*husonym_benthos.BatchProcessor{sqlProcessor},
						},
						MaxInFlight: int(destOpts.MaxInFlight),
					},
				},
				// kills activity depending on error
				{Error: &husonym_benthos.ErrorOutputConfig{
					ErrorMsg: `${! meta("fallback_error")}`,
					Batching: &husonym_benthos.Batching{
						Period: destOpts.BatchPeriod,
						Count:  destOpts.BatchCount,
					},
				}},
			},
		})
	}

	return config, nil
}

func getProcessors(
	driver string,
	columns []string,
	colInfoMap map[string]*sqlmanager_shared.DatabaseSchemaRow,
	columnDefaultProperties map[string]*husonym_benthos.ColumnDefaultProperties,
) (*husonym_benthos.BatchProcessor, error) {
	columnDataTypes := map[string]string{}
	for _, c := range columns {
		colType, ok := colInfoMap[c]
		if ok {
			columnDataTypes[c] = colType.DataType
		}
	}

	return getSqlBatchProcessors(driver, columns, columnDataTypes, columnDefaultProperties)
}

func getInsertPrefixAndSuffix(
	driver, schema, table string,
	columnDefaultProperties map[string]*husonym_benthos.ColumnDefaultProperties,
) (prefix, suffix *string) {
	var pre, suff *string
	if len(columnDefaultProperties) == 0 {
		return pre, suff
	}
	switch driver {
	case sqlmanager_shared.MssqlDriver:
		if hasPassthroughIdentityColumn(columnDefaultProperties) {
			enableIdentityInsert := true
			p := sqlmanager_mssql.BuildMssqlSetIdentityInsertStatement(
				schema,
				table,
				enableIdentityInsert,
			)
			pre = &p
			s := sqlmanager_mssql.BuildMssqlSetIdentityInsertStatement(
				schema,
				table,
				!enableIdentityInsert,
			)
			suff = &s
		}
		return pre, suff
	default:
		return pre, suff
	}
}

func hasPassthroughIdentityColumn(
	columnDefaultProperties map[string]*husonym_benthos.ColumnDefaultProperties,
) bool {
	for _, d := range columnDefaultProperties {
		if d.NeedsOverride && d.NeedsReset && !d.HasDefaultTransformer {
			return true
		}
	}
	return false
}

// tries to get destination schema column info map
// if not uses source destination schema column info map
func getSqlSchemaColumnMap(
	ctx context.Context,
	session connectionmanager.SessionInterface,
	destinationConnection *mgmtv1alpha1.Connection,
	sourceSchemaColumnInfoMap map[string]map[string]*sqlmanager_shared.DatabaseSchemaRow,
	sqlmanagerclient sqlmanager.SqlManagerClient,
	slogger *slog.Logger,
) map[string]map[string]*sqlmanager_shared.DatabaseSchemaRow {
	schemaColMap := sourceSchemaColumnInfoMap
	switch destinationConnection.ConnectionConfig.Config.(type) {
	case *mgmtv1alpha1.ConnectionConfig_PgConfig, *mgmtv1alpha1.ConnectionConfig_MysqlConfig, *mgmtv1alpha1.ConnectionConfig_MssqlConfig:
		destDb, err := sqlmanagerclient.NewSqlConnection(ctx, session, destinationConnection, slogger)
		defer destDb.Db().Close()
		if err != nil {
			return schemaColMap
		}
		destColMap, err := destDb.Db().GetSchemaColumnMap(ctx)
		if err != nil {
			return schemaColMap
		}
		if len(destColMap) != 0 {
			return mergeSourceDestinationColumnInfo(sourceSchemaColumnInfoMap, destColMap)
		}
	}
	return schemaColMap
}

// Merges source db column info with destination db col info
// Destination db col info take precedence
func mergeSourceDestinationColumnInfo(
	sourceCols map[string]map[string]*sqlmanager_shared.DatabaseSchemaRow,
	destCols map[string]map[string]*sqlmanager_shared.DatabaseSchemaRow,
) map[string]map[string]*sqlmanager_shared.DatabaseSchemaRow {
	mergedCols := map[string]map[string]*sqlmanager_shared.DatabaseSchemaRow{}

	// Copied, not shared: the columns of the destination must not overwrite what the builder
	// keeps of the source.
	for schemaTable, tableCols := range sourceCols {
		mergedCols[schemaTable] = maps.Clone(tableCols)
	}

	for schemaTable, tableCols := range destCols {
		if _, ok := mergedCols[schemaTable]; !ok {
			mergedCols[schemaTable] = make(map[string]*sqlmanager_shared.DatabaseSchemaRow)
		}
		for colName, colInfo := range tableCols {
			mergedCols[schemaTable][colName] = colInfo
		}
	}

	return mergedCols
}

// transformedParentKeys lists, per table, the referenced columns a transformer changes.
// A foreign key to one of them holds a value the writer can only know once that table has
// been written, so it is not a column an update pass can fill from the source.
func transformedParentKeys(
	referencedColumns map[string]map[string][]*bb_internal.ReferenceKey,
	colTransformerMap map[string]map[string]*mgmtv1alpha1.JobMappingTransformer,
) map[string][]string {
	byTable := map[string][]string{}
	for table, columns := range referencedColumns {
		for column := range columns {
			if shouldProcessStrict(colTransformerMap[table][column]) {
				byTable[table] = append(byTable[table], column)
			}
		}
		slices.Sort(byTable[table])
	}
	return byTable
}

// addUniqueValueStores names, for each column of a table composed from others under the promise
// of distinct values, where the run records the values it gave. The store is a Redis hash, named
// like the ones of transformed keys and registered with them, so that the clean-up at the end of
// the run deletes it whichever engine wrote it.
func addUniqueValueStores(
	config *bb_internal.BenthosSourceConfig,
	tableKey string,
	transformers map[string]*mgmtv1alpha1.JobMappingTransformer,
	jobId, runId string,
) {
	if config.RunType == rc.RunTypeUpdate {
		return // an update pass does not write the composed columns again
	}
	for _, column := range slices.Sorted(maps.Keys(transformers)) {
		if !transformers[column].GetConfig().GetComposeColumnsConfig().GetUnique() {
			continue
		}
		store := husonym_benthos.HashBenthosCacheKey(jobId, runId, tableKey, "compose:"+column)
		config.UniqueValueStores = append(config.UniqueValueStores, &tableplan.PublishedKey{Column: column, Store: store})
		config.RedisConfig = append(config.RedisConfig, &bb_shared.BenthosRedisConfig{
			Key: store, Table: tableKey, Column: column,
		})
	}
}
