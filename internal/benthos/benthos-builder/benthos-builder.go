package benthosbuilder

import (
	"fmt"
	"log/slog"
	"sync"

	awsmanager "github.com/fishtre-compagnie/husonym/internal/aws"
	"github.com/fishtre-compagnie/husonym/internal/cloudidentity"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1/mgmtv1alpha1connect"
	"github.com/fishtre-compagnie/husonym/backend/pkg/sqlmanager"
	sqlmanager_shared "github.com/fishtre-compagnie/husonym/backend/pkg/sqlmanager/shared"
	bb_conns "github.com/fishtre-compagnie/husonym/internal/benthos/benthos-builder/builders"
	bb_internal "github.com/fishtre-compagnie/husonym/internal/benthos/benthos-builder/internal"
	bb_shared "github.com/fishtre-compagnie/husonym/internal/benthos/benthos-builder/shared"
	"github.com/fishtre-compagnie/husonym/internal/preflight"
	"github.com/fishtre-compagnie/husonym/internal/runconfigs"
	"github.com/fishtre-compagnie/husonym/internal/tableplan"
	husonym_benthos "github.com/fishtre-compagnie/husonym/worker/pkg/benthos"
	tablesync_shared "github.com/fishtre-compagnie/husonym/worker/pkg/workflows/tablesync/shared"
)

// BenthosConfigResponse represents a complete Benthos data pipeline configuration for a specific table,
type BenthosConfigResponse struct {
	Name      string
	DependsOn []*runconfigs.DependsOn

	// TODO refactor these out
	Config                  *husonym_benthos.BenthosConfig
	TableSchema             string
	TableName               string
	Columns                 []string
	RunType                 runconfigs.RunType
	ColumnDefaultProperties map[string]*husonym_benthos.ColumnDefaultProperties
	RedisDependsOn          map[string][]string
	BenthosDsns             []*bb_shared.BenthosDsn
	RedisConfig             []*bb_shared.BenthosRedisConfig
	ColumnIdentityCursors   map[string]*tablesync_shared.IdentityCursor
	// ForeignKeys are the foreign keys of the table, for the engine-neutral plan.
	ForeignKeys []*tableplan.ForeignKey
	// GeneratedColumns are the columns the destination computes itself.
	GeneratedColumns []string
	// PublishedKeys are the transformed columns other tables reference.
	PublishedKeys []*tableplan.PublishedKey
	// UniqueValueStores are the composed columns keeping their values distinct.
	UniqueValueStores []*tableplan.PublishedKey
	// PrimaryKeys identify a row of the table, which an update pass writes by.
	PrimaryKeys []string
}

// Combines a connection type and job type to uniquely identify a builder configuration
type BuilderKey struct {
	ConnType bb_shared.ConnectionType
	JobType  bb_internal.JobType
}

func (b *BuilderKey) String() string {
	return fmt.Sprintf("%s.%s", b.JobType, b.ConnType)
}

// Manages and provides access to different Benthos builders based on connection and job types
type BuilderProvider struct {
	mu       sync.RWMutex
	builders map[string]bb_internal.BenthosBuilder
	logger   *slog.Logger
}

// Creates a new BuilderProvider for managing builders
func NewBuilderProvider(logger *slog.Logger) *BuilderProvider {
	r := &BuilderProvider{
		builders: make(map[string]bb_internal.BenthosBuilder),
		logger:   logger,
	}
	return r
}

// Handles registering new builders
func (r *BuilderProvider) Register(
	jobType bb_internal.JobType,
	connType bb_shared.ConnectionType,
	builder bb_internal.BenthosBuilder,
) {
	key := BuilderKey{ConnType: connType, JobType: jobType}

	r.mu.Lock()
	defer r.mu.Unlock()

	_, exists := r.builders[key.String()]
	if !exists {
		r.logger.Debug(
			fmt.Sprintf(
				"registering benthos builder for job type %s and connection type %s",
				jobType,
				connType,
			),
		)
		r.builders[key.String()] = builder
	}
}

// Handles getting builder based on job and connection type
func (r *BuilderProvider) GetBuilder(
	job *mgmtv1alpha1.Job,
	connection *mgmtv1alpha1.Connection,
) (bb_internal.BenthosBuilder, error) {
	connectionType, err := bb_shared.GetConnectionType(connection)
	if err != nil {
		return nil, err
	}
	jobType := bb_internal.GetJobType(job)
	key := BuilderKey{ConnType: connectionType, JobType: jobType}

	r.mu.RLock()
	builder, exists := r.builders[key.String()]
	r.mu.RUnlock()
	if !exists {
		return nil, fmt.Errorf(
			"builder not registered for connection type (%s) and job type (%s)",
			connectionType,
			jobType,
		)
	}
	return builder, nil
}

// Handles registering what is considered standard builders
func (b *BuilderProvider) registerStandardBuilders(
	job *mgmtv1alpha1.Job,
	sourceConnection *mgmtv1alpha1.Connection,
	destinationConnections []*mgmtv1alpha1.Connection,
	sqlmanagerclient sqlmanager.SqlManagerClient,
	transformerclient mgmtv1alpha1connect.TransformersServiceClient,
	connectionclient mgmtv1alpha1connect.ConnectionServiceClient,
	selectQueryBuilder bb_shared.SelectQueryMapBuilder,
	pageLimit *int,
	identity cloudidentity.Policy,
) error {
	defaultPageLimit := 100_000
	if pageLimit != nil && *pageLimit > 0 {
		defaultPageLimit = *pageLimit
	}
	sourceConnectionType, err := bb_shared.GetConnectionType(sourceConnection)
	if err != nil {
		return err
	}
	jobType := bb_internal.GetJobType(job)
	connectionTypes := []bb_shared.ConnectionType{sourceConnectionType}
	for _, dest := range destinationConnections {
		destConnType, err := bb_shared.GetConnectionType(dest)
		if err != nil {
			return err
		}
		connectionTypes = append(connectionTypes, destConnType)
	}

	if jobType == bb_internal.JobTypeSync {
		for _, connectionType := range connectionTypes {
			switch connectionType {
			case bb_shared.ConnectionTypePostgres:
				sqlbuilder := bb_conns.NewSqlSyncBuilder(
					transformerclient,
					sqlmanagerclient,
					sqlmanager_shared.PostgresDriver,
					selectQueryBuilder,
					defaultPageLimit,
				)
				b.Register(bb_internal.JobTypeSync, connectionType, sqlbuilder)
			case bb_shared.ConnectionTypeMysql:
				sqlbuilder := bb_conns.NewSqlSyncBuilder(
					transformerclient,
					sqlmanagerclient,
					sqlmanager_shared.MysqlDriver,
					selectQueryBuilder,
					defaultPageLimit,
				)
				b.Register(bb_internal.JobTypeSync, connectionType, sqlbuilder)
			case bb_shared.ConnectionTypeMssql:
				sqlbuilder := bb_conns.NewSqlSyncBuilder(
					transformerclient,
					sqlmanagerclient,
					sqlmanager_shared.MssqlDriver,
					selectQueryBuilder,
					defaultPageLimit,
				)
				b.Register(bb_internal.JobTypeSync, connectionType, sqlbuilder)
			case bb_shared.ConnectionTypeAwsS3:
				b.Register(
					bb_internal.JobTypeSync,
					bb_shared.ConnectionTypeAwsS3,
					bb_conns.NewAwsS3SyncBuilder(),
				)
			case bb_shared.ConnectionTypeDynamodb:
				b.Register(
					bb_internal.JobTypeSync,
					bb_shared.ConnectionTypeDynamodb,
					bb_conns.NewDynamoDbSyncBuilder(transformerclient, awsmanager.New(identity)),
				)
			case bb_shared.ConnectionTypeMongo:
				b.Register(
					bb_internal.JobTypeSync,
					bb_shared.ConnectionTypeMongo,
					bb_conns.NewMongoDbSyncBuilder(transformerclient),
				)
			case bb_shared.ConnectionTypeGCP:
				b.Register(
					bb_internal.JobTypeSync,
					bb_shared.ConnectionTypeGCP,
					bb_conns.NewGcpCloudStorageSyncBuilder(),
				)
			default:
				return fmt.Errorf("unsupport connection type for sync job: %s", connectionType)
			}
		}
	}

	if jobType == bb_internal.JobTypeAIGenerate {
		if len(destinationConnections) != 1 {
			return fmt.Errorf(
				"unsupported destination count for AI generate job: %d",
				len(destinationConnections),
			)
		}
		destConnType, err := bb_shared.GetConnectionType(destinationConnections[0])
		if err != nil {
			return err
		}
		driver, err := bb_internal.GetSqlDriverByConnectionType(destConnType)
		if err != nil {
			return err
		}
		builder := bb_conns.NewGenerateAIBuilder(
			transformerclient,
			sqlmanagerclient,
			connectionclient,
			driver,
		)
		b.Register(bb_internal.JobTypeAIGenerate, bb_shared.ConnectionTypeOpenAI, builder)
		b.Register(bb_internal.JobTypeAIGenerate, destConnType, builder)
	}
	if jobType == bb_internal.JobTypeGenerate {
		for _, connectionType := range connectionTypes {
			b.Register(
				bb_internal.JobTypeGenerate,
				connectionType,
				bb_conns.NewGenerateBuilder(transformerclient, sqlmanagerclient, connectionclient),
			)
		}
	}
	return nil
}

// Adds builder logger tags
func withBenthosConfigLoggerTags(
	job *mgmtv1alpha1.Job,
	sourceConnection *mgmtv1alpha1.Connection,
) []any {
	keyvals := []any{}

	sourceConnectionType, err := bb_shared.GetConnectionType(sourceConnection)
	if err != nil {
		sourceConnectionType = "unknown"
	}
	jobType := bb_internal.GetJobType(job)

	if sourceConnectionType != "" {
		keyvals = append(keyvals, "sourceConnectionType", sourceConnectionType)
	}
	if jobType != "" {
		keyvals = append(keyvals, "jobType", jobType)
	}

	return keyvals
}

// Manages the creation and management of Benthos configurations
type BenthosConfigManager struct {
	sourceProvider         *BuilderProvider
	destinationProvider    *BuilderProvider
	metricsEnabled         bool
	metricLabelKeyVals     map[string]string
	logger                 *slog.Logger
	job                    *mgmtv1alpha1.Job
	sourceConnection       *mgmtv1alpha1.Connection
	destinationConnections []*mgmtv1alpha1.Connection
	jobRunId               string

	// Filled by GenerateBenthosConfigs from what the source builder reported.
	hasConsistencyKey bool
	usesAthanor       bool

	mappingChanges bb_internal.MappingChanges
	findings       []*preflight.Finding
}

// Findings returns what the last GenerateBenthosConfigs call found the plan tells of the run,
// in the order they are read.
func (b *BenthosConfigManager) Findings() []*preflight.Finding {
	return b.findings
}

// MappingChanges returns how the last GenerateBenthosConfigs call found the job's mappings to
// differ from its source: the configs it built already follow them, and the job is to be
// brought in step.
func (b *BenthosConfigManager) MappingChanges() bb_internal.MappingChanges {
	return b.mappingChanges
}

// Manages all necessary configuration parameters for creating
// a worker-based Benthos configuration manager
type WorkerBenthosConfig struct {
	Job                    *mgmtv1alpha1.Job
	SourceConnection       *mgmtv1alpha1.Connection
	DestinationConnections []*mgmtv1alpha1.Connection
	JobRunId               string
	MetricLabelKeyVals     map[string]string
	Logger                 *slog.Logger
	Sqlmanagerclient       sqlmanager.SqlManagerClient
	Transformerclient      mgmtv1alpha1connect.TransformersServiceClient
	Connectionclient       mgmtv1alpha1connect.ConnectionServiceClient
	MetricsEnabled         bool
	SelectQueryBuilder     bb_shared.SelectQueryMapBuilder
	PageLimit              *int
	// HasConsistencyKey says whether the deployment can derive a key for deterministic
	// pseudonymization (ANONYMIZATION_CONSISTENCY_KEY).
	HasConsistencyKey bool
	// UsesAthanor says which engine runs the job, as the worker resolves it.
	UsesAthanor bool
	// CloudIdentity says whether a cloud connection may act with the worker's own identity.
	CloudIdentity cloudidentity.Policy
}

// Creates a new BenthosConfigManager configured for worker
func NewWorkerBenthosConfigManager(
	config *WorkerBenthosConfig,
) (*BenthosConfigManager, error) {
	provider := NewBuilderProvider(config.Logger)
	err := validateBenthosConfig(
		config.Job,
		config.SourceConnection,
		config.DestinationConnections,
	)
	if err != nil {
		return nil, err
	}
	err = provider.registerStandardBuilders(
		config.Job,
		config.SourceConnection,
		config.DestinationConnections,
		config.Sqlmanagerclient,
		config.Transformerclient,
		config.Connectionclient,
		config.SelectQueryBuilder,
		config.PageLimit,
		config.CloudIdentity,
	)
	if err != nil {
		return nil, err
	}
	logger := config.Logger.With(
		withBenthosConfigLoggerTags(config.Job, config.SourceConnection)...)
	return &BenthosConfigManager{
		sourceProvider:         provider,
		destinationProvider:    provider,
		metricsEnabled:         config.MetricsEnabled,
		metricLabelKeyVals:     config.MetricLabelKeyVals,
		logger:                 logger,
		job:                    config.Job,
		sourceConnection:       config.SourceConnection,
		destinationConnections: config.DestinationConnections,
		jobRunId:               config.JobRunId,
		hasConsistencyKey:      config.HasConsistencyKey,
		usesAthanor:            config.UsesAthanor,
	}, nil
}

func validateBenthosConfig(
	job *mgmtv1alpha1.Job,
	sourceConnection *mgmtv1alpha1.Connection,
	destinationConnections []*mgmtv1alpha1.Connection,
) error {
	if sourceConnection == nil {
		return fmt.Errorf("data sync job must have a source connection")
	}
	if len(destinationConnections) == 0 {
		return fmt.Errorf("data sync job must have at least one destination connection")
	}
	if len(job.GetDestinations()) == 0 {
		return fmt.Errorf("data sync job must have at least one destination")
	}
	if job.GetSource() == nil {
		return fmt.Errorf("data sync job must have a source")
	}
	return nil
}

// Manages all necessary configuration parameters for creating
// a CLI-based Benthos configuration manager
type CliBenthosConfig struct {
	Job                   *mgmtv1alpha1.Job
	SourceConnection      *mgmtv1alpha1.Connection
	DestinationConnection *mgmtv1alpha1.Connection
	SourceJobRunId        *string // for use when AWS S3 is the source
	SyncConfigs           []*runconfigs.RunConfig
	JobRunId              string
	MetricLabelKeyVals    map[string]string
	Logger                *slog.Logger
	Sqlmanagerclient      sqlmanager.SqlManagerClient
	Transformerclient     mgmtv1alpha1connect.TransformersServiceClient
	Connectiondataclient  mgmtv1alpha1connect.ConnectionDataServiceClient
	MetricsEnabled        bool
	PageLimit             *int
}

// Creates a new BenthosConfigManager configured for CLI
func NewCliBenthosConfigManager(
	config *CliBenthosConfig,
) (*BenthosConfigManager, error) {
	err := validateBenthosConfig(
		config.Job,
		config.SourceConnection,
		[]*mgmtv1alpha1.Connection{config.DestinationConnection},
	)
	if err != nil {
		return nil, err
	}
	destinationProvider := NewBuilderProvider(config.Logger)
	err = destinationProvider.registerStandardBuilders(
		config.Job,
		config.SourceConnection,
		[]*mgmtv1alpha1.Connection{config.DestinationConnection},
		config.Sqlmanagerclient,
		config.Transformerclient,
		nil,
		nil,
		config.PageLimit,
		// The CLI runs on the machine of its user, with that user's own cloud identity.
		cloudidentity.Policy{AllowServerIdentity: true},
	)
	if err != nil {
		return nil, err
	}

	sourceProvider, err := NewCliSourceBuilderProvider(config)
	if err != nil {
		return nil, err
	}

	logger := config.Logger.With(
		withBenthosConfigLoggerTags(config.Job, config.SourceConnection)...)
	return &BenthosConfigManager{
		sourceProvider:         sourceProvider,
		destinationProvider:    destinationProvider,
		metricsEnabled:         config.MetricsEnabled,
		logger:                 logger,
		job:                    config.Job,
		sourceConnection:       config.SourceConnection,
		destinationConnections: []*mgmtv1alpha1.Connection{config.DestinationConnection},
		jobRunId:               config.JobRunId,
	}, nil
}

// NewCliSourceBuilderProvider creates a specialized provider for CLI source operations
func NewCliSourceBuilderProvider(
	config *CliBenthosConfig,
) (*BuilderProvider, error) {
	provider := NewBuilderProvider(config.Logger)

	sourceConnectionType, err := bb_shared.GetConnectionType(config.SourceConnection)
	if err != nil {
		return nil, err
	}
	jobType := bb_internal.GetJobType(config.Job)

	builder := bb_conns.NewHusonymConnectionDataSyncBuilder(
		config.Connectiondataclient,
		config.Sqlmanagerclient,
		config.SourceJobRunId,
		config.SyncConfigs,
		config.DestinationConnection,
		sourceConnectionType,
	)

	if jobType == bb_internal.JobTypeSync {
		switch sourceConnectionType {
		case bb_shared.ConnectionTypePostgres, bb_shared.ConnectionTypeMysql,
			bb_shared.ConnectionTypeMssql, bb_shared.ConnectionTypeAwsS3, bb_shared.ConnectionTypeDynamodb:
			provider.Register(bb_internal.JobTypeSync, sourceConnectionType, builder)
		}
	}

	return provider, nil
}
