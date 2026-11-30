package serve_connect

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"github.com/fishtre-compagnie/husonym/internal/cloudidentity"

	"connectrpc.com/connect"
	"connectrpc.com/grpchealth"
	"connectrpc.com/grpcreflect"
	"connectrpc.com/otelconnect"
	"connectrpc.com/validate"
	"github.com/auth0/go-jwt-middleware/v3/validator"
	db_queries "github.com/fishtre-compagnie/husonym/backend/gen/go/db"
	"github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1/mgmtv1alpha1connect"
	connectionmanager "github.com/fishtre-compagnie/husonym/internal/connection-manager"
	sym_encrypt "github.com/fishtre-compagnie/husonym/internal/encrypt/sym"
	husonymtypes "github.com/fishtre-compagnie/husonym/internal/husonym-types"
	pyroscope_env "github.com/fishtre-compagnie/husonym/internal/pyroscope"
	"github.com/go-logr/logr"
	"github.com/grafana/pyroscope-go"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/stdout/stdoutmetric"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	"go.opentelemetry.io/otel/metric"

	mysql_queries "github.com/fishtre-compagnie/husonym/backend/gen/go/db/dbschemas/mysql"
	pg_queries "github.com/fishtre-compagnie/husonym/backend/gen/go/db/dbschemas/postgresql"
	"github.com/fishtre-compagnie/husonym/backend/internal/aiprovider"
	auth_apikey "github.com/fishtre-compagnie/husonym/backend/internal/auth/apikey"
	"github.com/fishtre-compagnie/husonym/backend/internal/auth/authmw"
	auth_client "github.com/fishtre-compagnie/husonym/backend/internal/auth/client"
	clientcredtokenprovider "github.com/fishtre-compagnie/husonym/backend/internal/auth/clientcred_token_provider"
	"github.com/fishtre-compagnie/husonym/backend/internal/auth/issuers"
	auth_jwt "github.com/fishtre-compagnie/husonym/backend/internal/auth/jwt"
	accountid_interceptor "github.com/fishtre-compagnie/husonym/backend/internal/connect/interceptors/accountid"
	auth_interceptor "github.com/fishtre-compagnie/husonym/backend/internal/connect/interceptors/auth"
	authlogging_interceptor "github.com/fishtre-compagnie/husonym/backend/internal/connect/interceptors/auth_logging"
	bookend_logging_interceptor "github.com/fishtre-compagnie/husonym/backend/internal/connect/interceptors/bookend"
	"github.com/fishtre-compagnie/husonym/backend/internal/connect/interceptors/licenserefusal"
	logger_interceptor "github.com/fishtre-compagnie/husonym/backend/internal/connect/interceptors/logger"
	"github.com/fishtre-compagnie/husonym/backend/internal/hooks"
	"github.com/fishtre-compagnie/husonym/backend/internal/licensegate"
	"github.com/fishtre-compagnie/husonym/backend/internal/licensestore"
	"github.com/fishtre-compagnie/husonym/backend/internal/usagereport"
	"github.com/fishtre-compagnie/husonym/backend/internal/usagesettle"
	"github.com/fishtre-compagnie/husonym/backend/internal/usagestore"
	"github.com/fishtre-compagnie/husonym/backend/internal/useractivity"
	"github.com/fishtre-compagnie/husonym/backend/internal/userdata"
	"github.com/fishtre-compagnie/husonym/backend/internal/version"
	husonymlogger "github.com/fishtre-compagnie/husonym/backend/pkg/logger"
	"github.com/fishtre-compagnie/husonym/backend/pkg/mongoconnect"
	mssql_queries "github.com/fishtre-compagnie/husonym/backend/pkg/mssql-querier"
	"github.com/fishtre-compagnie/husonym/backend/pkg/sqlconnect"
	sql_manager "github.com/fishtre-compagnie/husonym/backend/pkg/sqlmanager"
	v1alpha1_accounthookservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/account-hooks-service"
	v1alpha1_accountsettingservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/account-settings-service"
	v1alpha1_anonymizationservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/anonymization-service"
	v1alpha1_apikeyservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/api-key-service"
	v1alpha1_authservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/auth-service"
	v1alpha1_connectiondataservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/connection-data-service"
	v1alpha1_connectionservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/connection-service"
	v1alpha1_jobservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/job-service"
	v1alpha1_metricsservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/metrics-service"
	v1alpha1_transformerservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/transformers-service"
	v1alpha1_usageservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/usage-service"
	v1alpha1_useraccountservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/user-account-service"
	"github.com/fishtre-compagnie/husonym/internal/apikey"
	"github.com/fishtre-compagnie/husonym/internal/authmgmt"
	"github.com/fishtre-compagnie/husonym/internal/authmgmt/auth0"
	"github.com/fishtre-compagnie/husonym/internal/authmgmt/keycloak"
	awsmanager "github.com/fishtre-compagnie/husonym/internal/aws"
	"github.com/fishtre-compagnie/husonym/internal/connectiondata"
	husonym_gcp "github.com/fishtre-compagnie/husonym/internal/gcp"
	"github.com/fishtre-compagnie/husonym/internal/husonymdb"
	"github.com/fishtre-compagnie/husonym/internal/license"
	neomigrate "github.com/fishtre-compagnie/husonym/internal/migrate"
	husonymotel "github.com/fishtre-compagnie/husonym/internal/otel"
	"github.com/fishtre-compagnie/husonym/internal/rbac"
	"github.com/fishtre-compagnie/husonym/internal/safehttp"
	"github.com/fishtre-compagnie/husonym/internal/temporal/clientmanager"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	promapi "github.com/prometheus/client_golang/api"
	promv1 "github.com/prometheus/client_golang/api/prometheus/v1"
	promconfig "github.com/prometheus/common/config"
)

// licenseRefreshInterval is how often an instance reads the license key in force again, and
// how often it looks at the license file for a new one.
const licenseRefreshInterval = time.Minute

// usageSettleInterval is how often the runs left open without an end are looked at.
const usageSettleInterval = time.Hour

// usageReportInterval is how often the usage report of the day before is looked for, and
// prepared when it is not there yet, and how often the reports that are due are sent.
const usageReportInterval = time.Hour

// licenseLoadTimeout bounds one read of the key in force. It is shorter than the interval,
// so that a read that hangs has ended before the next one is due.
const licenseLoadTimeout = 10 * time.Second

func NewCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "connect",
		Short: "serves up connect",
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			return serve(cmd.Context())
		},
	}
}

func serve(ctx context.Context) error {
	port := viper.GetInt32("PORT")
	if port == 0 {
		port = 8080
	}
	host := viper.GetString("HOST")
	if host == "" {
		host = "127.0.0.1"
	}

	slogger, loglogger := husonymlogger.NewLoggers()

	neoEnv := viper.GetString("HUSONYM_ENV")
	if neoEnv != "" {
		slogger = slogger.With("husonymEnv", neoEnv)
	}

	slog.SetDefault(
		slogger,
	) // set default logger for methods that can't easily access the configured logger

	cloudIdentity := cloudidentity.FromEnvironment()

	pyroscopeConfig, isPyroscopeEnabled, err := pyroscope_env.NewFromEnv("husonym-api", slogger)
	if err != nil {
		return fmt.Errorf("unable to initialize pyroscope from env: %w", err)
	}
	if isPyroscopeEnabled {
		profiler, err := pyroscope.Start(*pyroscopeConfig)
		if err != nil {
			return fmt.Errorf("unable to start pyroscope profiler: %w", err)
		}
		defer profiler.Stop() //nolint:errcheck
	}

	mux := http.NewServeMux()

	services := []string{
		mgmtv1alpha1connect.UserAccountServiceName,
		mgmtv1alpha1connect.AuthServiceName,
		mgmtv1alpha1connect.ConnectionServiceName,
		mgmtv1alpha1connect.JobServiceName,
		mgmtv1alpha1connect.TransformersServiceName,
		mgmtv1alpha1connect.ApiKeyServiceName,
		mgmtv1alpha1connect.ConnectionDataServiceName,
		mgmtv1alpha1connect.AnonymizationServiceName,
	}

	if shouldEnableMetricsService() {
		services = append(services, mgmtv1alpha1connect.MetricsServiceName)
	}

	services = append(services, mgmtv1alpha1connect.AccountHookServiceName, mgmtv1alpha1connect.UsageServiceName)

	// The settings of an account carry secrets, so they are only held where the deployment
	// can encrypt one. Without a password the handler answers Unimplemented, and health and
	// reflection must say the same: a run reads that as "no account settings here" and keeps
	// to its own variable, which is what a deployment that never set one does today.
	settingsEncryptor, err := getSymEncryptor()
	if err != nil {
		return err
	}
	if settingsEncryptor != nil {
		services = append(services, mgmtv1alpha1connect.AccountSettingServiceName)
	}

	checker := grpchealth.NewStaticChecker(services...)
	mux.Handle(grpchealth.NewHandler(checker))

	reflectorServices := append([]string{
		grpchealth.HealthV1ServiceName,
	}, services...)
	reflector := grpcreflect.NewStaticReflector(reflectorServices...)
	mux.Handle(grpcreflect.NewHandlerV1(reflector))
	mux.Handle(grpcreflect.NewHandlerV1Alpha(reflector))

	// prevents the server from crashing on panics and returns a valid error response to the user
	recoverHandler := func(_ context.Context, _ connect.Spec, _ http.Header, r any) error {
		slogger.Error(fmt.Sprintf("panic recovered: %v", r), "stack", string(debug.Stack()))
		return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("panic: %v", r))
	}

	dbconfig, err := getDbConfig()
	if err != nil {
		return err
	}

	pool, err := husonymdb.NewPool(dbconfig)
	if err != nil {
		return err
	}

	querier := db_queries.New()
	db := husonymdb.New(pool, querier)
	usageStore := usagestore.New(db)

	if viper.GetBool("DB_AUTO_MIGRATE") {
		schemaDir := viper.GetString("DB_SCHEMA_DIR")
		if schemaDir == "" {
			return errors.New("must provide DB_SCHEMA_DIR env var to run auto db migrationssss")
		}
		dbMigConfig, err := getDbMigrationConfig()
		if err != nil {
			return err
		}
		slogger.Debug(
			"DB_AUTO_MIGRATE is enabled, running migrations...",
			"migrationDir",
			schemaDir,
		)
		if err := neomigrate.Up(
			ctx,
			husonymdb.GetDbUrl(dbMigConfig),
			schemaDir,
			slogger,
		); err != nil {
			return fmt.Errorf("unable to complete database migrationss: %w", err)
		}
	}

	// The license key in force is the one the database holds, which every instance of the API
	// reads. It comes after the migrations, which create its table.
	licenseRing, err := license.EmbeddedKeyring()
	if err != nil {
		// The embedded keys are part of the binary; a failure here is a build defect.
		// Verification then fails for every key, which leaves the instance without one.
		licenseRing = nil
		slogger.Error("unable to load the embedded license public keys", "error", err)
	}
	licenseStore := licensestore.New(db, licenseRing)
	// The variables no longer hold the key in force: what they name is offered to the
	// database, which keeps it when it is newer than the one it holds.
	environmentAnswered := licensestore.OfferFromEnvironment(ctx, licenseStore, slogger)

	// The license never stops the start: a key that cannot be read is logged by the
	// refresh and leaves the instance without one. The key is then read again in the
	// background, so that a key stored by another instance is picked up without a restart.
	// Every load is bound in time: a database that accepts the connection and says nothing
	// hangs neither the start nor a refresh, behind which a key just installed would wait.
	eelicense := license.NewProviderWithKeyring(
		license.LoadWithin(licenseStore.Current, licenseLoadTimeout), licenseRing, slogger,
	)
	_ = eelicense.Refresh(ctx)
	// The context of the command never ends, so the background work gets its own,
	// which ends when serve returns.
	licenseCtx, stopLicenseRefresh := context.WithCancel(ctx)
	defer stopLicenseRefresh()
	go eelicense.RefreshEvery(licenseCtx, licenseRefreshInterval)
	if !environmentAnswered {
		// EE_LICENSE is read once. A database that did not answer for it at the start would
		// leave an instance that had a license without one until its next restart, so the
		// value is offered until the database has answered.
		go licensestore.OfferEnvironmentUntilAnswered(
			licenseCtx,
			licenseStore,
			licenseRefreshInterval,
			func() { _ = eelicense.Refresh(licenseCtx) },
			slogger,
		)
	}
	if licenseFile := viper.GetString("EE_LICENSE_FILE"); licenseFile != "" {
		// A key written to the file is offered without a restart, and is in force in this
		// instance as soon as the database took it.
		go licensestore.WatchFile(
			licenseCtx,
			licenseStore,
			licenseFile,
			licenseRefreshInterval,
			func() { _ = eelicense.Refresh(licenseCtx) },
			slogger,
		)
	}

	rbacclient, err := newRbacClient(ctx, pool, querier, db, slogger)
	if err != nil {
		return err
	}

	stdInterceptors := []connect.Interceptor{}

	var anonymizerMeter metric.Meter
	otelconfig := husonymotel.GetOtelConfigFromViperEnv()
	if otelconfig.IsEnabled {
		slogger.Debug("otel is enabled")
		tmPropagator := husonymotel.NewDefaultPropagator()
		otelconnopts := []otelconnect.Option{
			otelconnect.WithoutServerPeerAttributes(),
			otelconnect.WithPropagator(tmPropagator),
		}
		traceProviders := []husonymotel.TracerProvider{}
		meterProviders := []husonymotel.MeterProvider{}

		meterprovider, err := husonymotel.NewMeterProvider(ctx, &husonymotel.MeterProviderConfig{
			Exporter:   otelconfig.MeterExporter,
			AppVersion: otelconfig.ServiceVersion,
			Opts: husonymotel.MeterExporterOpts{
				Otlp:    []otlpmetricgrpc.Option{},
				Console: []stdoutmetric.Option{stdoutmetric.WithPrettyPrint()},
			},
		})
		if err != nil {
			return err
		}
		if meterprovider != nil {
			slogger.Debug("otel metering has been configured")
			otelconnopts = append(otelconnopts, otelconnect.WithMeterProvider(meterprovider))
			meterProviders = append(meterProviders, meterprovider)
		} else {
			otelconnopts = append(otelconnopts, otelconnect.WithoutMetrics())
		}

		anonymizeMeterProvider, err := husonymotel.NewMeterProvider(
			ctx,
			&husonymotel.MeterProviderConfig{
				Exporter:   otelconfig.MeterExporter,
				AppVersion: otelconfig.ServiceVersion,
				Opts: husonymotel.MeterExporterOpts{
					Otlp: []otlpmetricgrpc.Option{
						husonymotel.WithDefaultDeltaTemporalitySelector(),
					},
					Console: []stdoutmetric.Option{stdoutmetric.WithPrettyPrint()},
				},
			},
		)
		if err != nil {
			return err
		}
		if anonymizeMeterProvider != nil {
			slogger.Debug("otel metering for anonymize service has been configured")
			meterProviders = append(meterProviders, anonymizeMeterProvider)
			anonymizerMeter = anonymizeMeterProvider.Meter("anonymizer")
		}

		traceprovider, err := husonymotel.NewTraceProvider(ctx, &husonymotel.TraceProviderConfig{
			Exporter: otelconfig.TraceExporter,
			Opts: husonymotel.TraceExporterOpts{
				Otlp:    []otlptracegrpc.Option{},
				Console: []stdouttrace.Option{stdouttrace.WithPrettyPrint()},
			},
		})
		if err != nil {
			return err
		}
		if traceprovider != nil {
			slogger.Debug("otel tracing has been configured")
			otelconnopts = append(otelconnopts, otelconnect.WithTracerProvider(traceprovider))
			traceProviders = append(traceProviders, traceprovider)
		} else {
			otelconnopts = append(otelconnopts, otelconnect.WithoutTracing(), otelconnect.WithoutTraceEvents())
		}

		otelInterceptor, err := otelconnect.NewInterceptor(otelconnopts...)
		if err != nil {
			return err
		}
		stdInterceptors = append(stdInterceptors, otelInterceptor)

		otelshutdown := husonymotel.SetupOtelSdk(&husonymotel.SetupConfig{
			TraceProviders:    traceProviders,
			MeterProviders:    meterProviders,
			Logger:            logr.FromSlogHandler(slogger.Handler()),
			TextMapPropagator: tmPropagator,
		})
		defer func() {
			if err := otelshutdown(context.Background()); err != nil {
				slogger.Error(
					fmt.Errorf("unable to gracefully shutdown otel providers: %w", err).Error(),
				)
			}
		}()
	}

	validateInterceptor := validate.NewInterceptor()
	loggerInterceptor := logger_interceptor.NewInterceptor(slogger)
	loggerAccountIdInterceptor := accountid_interceptor.NewInterceptor()
	handlerBookendInterceptor := bookend_logging_interceptor.NewInterceptor(
		bookend_logging_interceptor.WithLogLevel(slog.LevelInfo),
	)

	stdInterceptors = append(
		stdInterceptors,
		loggerInterceptor,
		validateInterceptor,
		loggerAccountIdInterceptor,
		// Last of the standard ones, so that it sees what the services and the auth interceptors
		// below it answer.
		licenserefusal.NewInterceptor(usageStore),
	)

	// standard auth interceptors that should be applied to most services
	stdAuthInterceptors := []connect.Interceptor{}
	// this will only authenticate jwts, not api keys. Mostly used by just the api key service
	jwtOnlyAuthInterceptors := []connect.Interceptor{}

	// interceptors for auth service.
	authSvcInterceptors := []connect.Interceptor{}
	authSvcInterceptors = append(authSvcInterceptors, stdAuthInterceptors...)

	isAuthEnabled := viper.GetBool("AUTH_ENABLED")
	workerApiKeys, err := getAllowedWorkerApiKeys()
	if err != nil {
		return err
	}
	workerOnly := userdata.WorkerOnly{
		IsAuthEnabled: isAuthEnabled,
	}
	if isAuthEnabled {
		slogger.Debug("auth is enabled")
		if err := requireWorkerApiKeys(workerApiKeys); err != nil {
			return err
		}
		// The issuers to accept: the deployment's own, always, plus whatever the accounts
		// have declared. Resolved per request behind a short cache -- see the package.
		issuerResolver := issuers.NewResolver(
			getDeploymentIssuer(),
			func(ctx context.Context) ([]string, error) {
				return db.Q.GetDeclaredIssuers(ctx, db.Db)
			},
			issuers.DefaultTTL,
			slogger,
		)

		jwtcfg, err := getJwtClientConfig(issuerResolver.Resolve)
		if err != nil {
			return err
		}
		jwtclient, err := auth_jwt.New(jwtcfg)
		if err != nil {
			return err
		}
		apikeyClient := auth_apikey.New(
			db.Q,
			db.Db,
			workerApiKeys,
			apikey.WorkerProcedures,
		)
		// Notes the day a signed-in user was seen, off the request path (JWT callers only).
		noteUserSeen := authlogging_interceptor.WithOnUser(useractivity.NewRecorder(usageStore).Seen)
		stdAuthInterceptors = append(
			stdAuthInterceptors,
			auth_interceptor.NewInterceptor(
				authmw.New(
					jwtclient,
					apikeyClient,
				).InjectTokenCtx,
			),
			authlogging_interceptor.NewInterceptor(db, noteUserSeen),
		)
		jwtOnlyAuthInterceptors = append(
			jwtOnlyAuthInterceptors,
			auth_interceptor.NewInterceptor(
				jwtclient.InjectTokenCtx,
			),
			authlogging_interceptor.NewInterceptor(db, noteUserSeen),
		)
		authSvcInterceptors = append(
			authSvcInterceptors,
			auth_interceptor.NewInterceptorWithExclude(
				jwtclient.InjectTokenCtx,
				[]string{
					mgmtv1alpha1connect.AuthServiceGetAuthStatusProcedure,
					mgmtv1alpha1connect.AuthServiceGetAuthorizeUrlProcedure,
					mgmtv1alpha1connect.AuthServiceLoginCliProcedure,
					mgmtv1alpha1connect.AuthServiceRefreshCliProcedure,
					// Unauthenticated of necessity: which provider to sign in against has
					// to be known before anybody can sign in. It answers about an account,
					// never about a person -- see the handler.
					mgmtv1alpha1connect.AuthServiceGetAccountLoginMethodProcedure,
				},
			),
			authlogging_interceptor.NewInterceptor(db, noteUserSeen),
		)
	}

	api := http.NewServeMux()

	authBaseUrl := getAuthBaseUrl()
	clientIdSecretMap := getAuthClientIdSecretMap()

	authclient := auth_client.New(authBaseUrl, clientIdSecretMap)

	var issuerStr string
	issuerUrl, err := url.Parse(authBaseUrl + "/")
	if err != nil {
		if isAuthEnabled {
			return err
		}
	} else {
		issuerStr = issuerUrl.String()
	}

	authService := v1alpha1_authservice.New(&v1alpha1_authservice.Config{
		IsAuthEnabled: isAuthEnabled,
		CliClientId:   viper.GetString("AUTH_CLI_CLIENT_ID"),
		CliAudience:   getAuthCliAudience(),
		IssuerUrl:     issuerStr,
	}, authclient, db)
	api.Handle(
		mgmtv1alpha1connect.NewAuthServiceHandler(
			authService,
			connect.WithInterceptors(authSvcInterceptors...),
			connect.WithInterceptors(handlerBookendInterceptor),
			connect.WithRecover(recoverHandler),
		),
	)

	authcerts, err := getTemporalAuthCertificate()
	if err != nil {
		return err
	}

	var temporalTlsConfig *tls.Config
	if len(authcerts) > 0 {
		temporalTlsConfig = &tls.Config{
			Certificates: authcerts,
			MinVersion:   tls.VersionTLS13,
		}
	}
	temporalConfigProvider := clientmanager.NewDBConfigProvider(&clientmanager.TemporalConfig{
		Url:              getDefaultTemporalUrl(),
		Namespace:        getDefaultTemporalNamespace(),
		SyncJobQueueName: getDefaultTemporalSyncJobQueue(),
		TLSConfig:        temporalTlsConfig,
	}, db.Q, db.Db)
	tfwfmgr := clientmanager.NewClientManager(
		temporalConfigProvider,
		clientmanager.NewTemporalClientFactory(),
	)
	go usagesettle.New(
		usageStore,
		usagesettle.TemporalFate(tfwfmgr.DescribeWorklowExecution, slogger),
		slogger,
	).Every(licenseCtx, usageSettleInterval)

	authadminclient, err := getAuthAdminClient(ctx, authclient, slogger)
	if err != nil {
		return err
	}
	promclient, err := getPromClientFromEnvironment()
	if err != nil {
		return err
	}

	// One gate for the two ways a run starts: asked of the API, and fired by its schedule.
	jobGate := licensegate.NewJobGate(db, eelicense)
	licenseUsage := licensegate.NewUsageReader(db, rbacclient)

	useraccountService := v1alpha1_useraccountservice.New(&v1alpha1_useraccountservice.Config{
		IsAuthEnabled:            isAuthEnabled,
		DefaultMaxAllowedRecords: getDefaultMaxAllowedRecords(),
		DeploymentIssuer:         getDeploymentIssuer(),
		WorkerOnly:               workerOnly,
	}, db, temporalConfigProvider, authclient, authadminclient, rbacclient, eelicense, eelicense, licenseStore, eelicense.Refresh, jobGate, licenseUsage, usageStore)
	api.Handle(
		mgmtv1alpha1connect.NewUserAccountServiceHandler(
			useraccountService,
			connect.WithInterceptors(stdInterceptors...),
			connect.WithInterceptors(stdAuthInterceptors...),
			connect.WithInterceptors(handlerBookendInterceptor),
			connect.WithRecover(recoverHandler),
		),
	)
	userdataclient := userdata.NewClient(useraccountService, rbacclient, eelicense)

	// The account's AI provider is called from the API alone, through the deployment's
	// policy: its key reaches neither the browser nor the worker.
	aiClient := aiprovider.New(getAiProviderPolicy())
	var accountSettingHandler mgmtv1alpha1connect.AccountSettingServiceHandler = mgmtv1alpha1connect.UnimplementedAccountSettingServiceHandler{}
	var aiProviders v1alpha1_transformerservice.AiProviderSource
	if settingsEncryptor != nil {
		accountSettingService := v1alpha1_accountsettingservice.New(
			&v1alpha1_accountsettingservice.Config{
				WorkerOnly:                  workerOnly,
				AcceptedSignatureAlgorithms: getAcceptedSignatureAlgorithms(),
				IssuerPolicy:                getIssuerPolicy(),
				AiProviderPolicy:            getAiProviderPolicy(),
				AiClient:                    aiClient,
			},
			db,
			userdataclient,
			settingsEncryptor,
		)
		accountSettingHandler = accountSettingService
		aiProviders = accountSettingService
	} else {
		slogger.Warn(
			"HUSONYM_SYM_ENCRYPTION_PASSWORD is not set: an account cannot hold settings of " +
				"its own, so a run derives its deterministic outputs from " +
				"ANONYMIZATION_CONSISTENCY_KEY, shared by every account of the deployment",
		)
	}
	api.Handle(
		mgmtv1alpha1connect.NewAccountSettingServiceHandler(
			accountSettingHandler,
			connect.WithInterceptors(stdInterceptors...),
			connect.WithInterceptors(stdAuthInterceptors...),
			connect.WithInterceptors(handlerBookendInterceptor),
			connect.WithRecover(recoverHandler),
		),
	)

	slogger.Debug("enabling account hooks service")

	accountHookService := v1alpha1_accounthookservice.New(
		hooks.NewAccountService(db, userdataclient, workerOnly),
	)

	api.Handle(
		mgmtv1alpha1connect.NewAccountHookServiceHandler(
			accountHookService,
			connect.WithInterceptors(stdInterceptors...),
			connect.WithInterceptors(stdAuthInterceptors...),
			connect.WithInterceptors(handlerBookendInterceptor),
			connect.WithRecover(recoverHandler),
		),
	)

	apiKeyService := v1alpha1_apikeyservice.New(&v1alpha1_apikeyservice.Config{
		IsAuthEnabled: isAuthEnabled,
	}, db, userdataclient)
	api.Handle(
		mgmtv1alpha1connect.NewApiKeyServiceHandler(
			apiKeyService,
			connect.WithInterceptors(stdInterceptors...),
			connect.WithInterceptors(jwtOnlyAuthInterceptors...),
			connect.WithInterceptors(handlerBookendInterceptor),
			connect.WithRecover(recoverHandler),
		),
	)

	awsManager := awsmanager.New(cloudIdentity)
	pgquerier := pg_queries.New()
	mysqlquerier := mysql_queries.New()
	sqlConnector := &sqlconnect.SqlOpenConnector{}
	mssqlquerier := mssql_queries.New()

	sqlmanager := sql_manager.NewSqlManager(
		sql_manager.WithPostgresQuerier(pgquerier),
		sql_manager.WithMysqlQuerier(mysqlquerier),
		sql_manager.WithMssqlQuerier(mssqlquerier),
		sql_manager.WithConnectionManagerOpts(connectionmanager.WithCloseOnRelease()),
	)
	mongoconnector := mongoconnect.NewConnector()
	husonymtyperegistry := husonymtypes.NewTypeRegistry(slogger)
	gcpmanager := husonym_gcp.NewManager(cloudIdentity)
	connectiondatabuilder := connectiondata.NewConnectionDataBuilder(
		sqlConnector,
		sqlmanager,
		pgquerier,
		mysqlquerier,
		awsManager,
		gcpmanager,
		mongoconnector,
		husonymtyperegistry,
	)

	connectionService := v1alpha1_connectionservice.New(
		&v1alpha1_connectionservice.Config{CloudIdentity: cloudIdentity},
		db,
		userdataclient,
		mongoconnector,
		awsManager,
		sqlmanager,
		&sqlconnect.SqlOpenConnector{},
	)
	api.Handle(
		mgmtv1alpha1connect.NewConnectionServiceHandler(
			connectionService,
			connect.WithInterceptors(stdInterceptors...),
			connect.WithInterceptors(stdAuthInterceptors...),
			connect.WithInterceptors(handlerBookendInterceptor),
			connect.WithRecover(recoverHandler),
		),
	)

	jobhookService := hooks.NewJobService(db, userdataclient)

	runLogConfig, err := getRunLogConfig()
	if err != nil {
		return err
	}

	jobServiceConfig := &v1alpha1_jobservice.Config{
		IsAuthEnabled: isAuthEnabled,
		WorkerOnly:    workerOnly,
		RunLogConfig:  runLogConfig,
	}
	jobService := v1alpha1_jobservice.New(
		jobServiceConfig,
		db,
		tfwfmgr,
		connectionService,
		sqlmanager,
		jobhookService,
		userdataclient,
		connectiondatabuilder,
		jobGate,
	)
	api.Handle(
		mgmtv1alpha1connect.NewJobServiceHandler(
			jobService,
			connect.WithInterceptors(stdInterceptors...),
			connect.WithInterceptors(stdAuthInterceptors...),
			connect.WithInterceptors(handlerBookendInterceptor),
			connect.WithRecover(recoverHandler),
		),
	)

	presidioClients, err := getPresidioClients()
	if err != nil {
		return fmt.Errorf("unable to initialize the presidio clients: %w", err)
	}
	slogger.Info(presidioClients.summary())
	if notice, ok := unusedPresidioSettings(); ok {
		slogger.Info(notice)
	}

	// The usage report of the instance is assembled from what the usage store counted, what
	// the instance holds and what this start resolved. The one of the day before is prepared once a
	// day, whichever replica gets to it first.
	usageFacts := getUsageFacts(isAuthEnabled, presidioClients, runLogConfig)
	usageKey := usagereport.NewInstanceKey(licenseStore, licenseRing)
	usageModeSetting := usagereport.ModeSettingFromEnvironment()

	usageReports := usagereport.NewBuilder(
		usageStore,
		usagereport.NewInventoryReader(db, licenseUsage, rbacclient, usageStore, isAuthEnabled),
		usagereport.NewInstanceReader(db, tfwfmgr),
		eelicense,
		licenseStore,
		licenseRing,
		usageFacts,
	)
	// Each pass then sends the reports that are due, when the license provides for it and the
	// operator did not set otherwise. It runs apart from every request and every run, and the
	// API starts whatever becomes of it: without a transport the report is prepared and not sent.
	var usageSender *usagereport.Sender
	usageReportURL := usagereport.ReportURLFromEnvironment(slogger)
	usageReportTransport, err := usagereport.NewHTTPTransport(usageReportURL, version.Get().GitVersion)
	if err != nil {
		slogger.Error("the usage report of the instance is prepared and not sent", "error", err)
	} else {
		usageSender = usagereport.NewSender(
			usageStore, eelicense, usageKey, usageModeSetting, usageFacts.Diagnostics, usageReportTransport, slogger,
		)
	}
	// An instance that sends its report also asks, at the same origin, for the license that
	// succeeds its own. What it receives goes through the rule every key goes through, and a
	// key that is accepted is in force in this process at once, like one installed by hand.
	var licenseRenewer *usagereport.Renewer
	licenseRenewalTransport, err := usagereport.NewHTTPRenewalTransport(usageReportURL, version.Get().GitVersion)
	if err != nil {
		slogger.Error("the license of the instance is not asked for and is installed by hand", "error", err)
	} else {
		licenseRenewer = usagereport.NewRenewer(
			usageKey, usageStore, licenseRenewalTransport,
			func(ctx context.Context, value string) (*licensestore.Result, error) {
				result, err := licenseStore.Offer(ctx, value, licensestore.OriginRenewal, nil)
				if err == nil && result.Outcome == licensestore.Accepted {
					_ = eelicense.Refresh(licenseCtx)
				}
				return result, err
			},
			usageModeSetting, time.Now, slogger,
		)
	}
	go usagereport.NewDaily(
		usagereport.NewPreparer(usageReports, usageStore, slogger), usageSender, licenseRenewer, slogger,
	).Every(licenseCtx, usageReportInterval)

	// The interface and the CLI read the mode the report is sent under from the same key, setting
	// and facts the daily pass works from, and the report for a period is made by the builder of
	// the report of the day.
	usageService := v1alpha1_usageservice.New(
		&v1alpha1_usageservice.Config{
			WorkerOnly:  workerOnly,
			ModeSetting: usageModeSetting,
			Diagnostics: usageFacts.Diagnostics,
		},
		db,
		userdataclient,
		usageStore,
		usageKey,
		usageReports,
	)
	api.Handle(
		mgmtv1alpha1connect.NewUsageServiceHandler(
			usageService,
			connect.WithInterceptors(stdInterceptors...),
			connect.WithInterceptors(stdAuthInterceptors...),
			connect.WithInterceptors(handlerBookendInterceptor),
			connect.WithRecover(recoverHandler),
		),
	)

	transformerService := v1alpha1_transformerservice.New(
		presidioClients.transformerServiceConfig(), db, presidioClients.entities, userdataclient, eelicense,
	)
	if aiProviders != nil {
		transformerService.UseAiProvider(aiProviders, aiClient)
	}
	api.Handle(
		mgmtv1alpha1connect.NewTransformersServiceHandler(
			transformerService,
			connect.WithInterceptors(stdInterceptors...),
			connect.WithInterceptors(stdAuthInterceptors...),
			connect.WithInterceptors(handlerBookendInterceptor),
			connect.WithRecover(recoverHandler),
		),
	)

	anonymizationService := v1alpha1_anonymizationservice.New(&v1alpha1_anonymizationservice.Config{
		IsAuthEnabled: isAuthEnabled,
		WorkerOnly:    workerOnly,
	}, anonymizerMeter, userdataclient, useraccountService, transformerService, presidioClients.piiText, db, eelicense, usageStore)
	api.Handle(
		mgmtv1alpha1connect.NewAnonymizationServiceHandler(
			anonymizationService,
			connect.WithInterceptors(stdInterceptors...),
			connect.WithInterceptors(stdAuthInterceptors...),
			connect.WithInterceptors(handlerBookendInterceptor),
			connect.WithRecover(recoverHandler),
		),
	)

	// The PII content scan (ConnectionDataService) is not an Enterprise feature: it only
	// needs PRESIDIO_ANALYZER_URL to be set.
	connectionDataService := v1alpha1_connectiondataservice.New(
		&v1alpha1_connectiondataservice.Config{
			IsPresidioEnabled:       presidioClients.analyzer != nil,
			PresidioDefaultLanguage: getPresidioDefaultLanguage(),
		},
		connectionService,
		connectiondatabuilder,
		presidioClients.analyzer,
		v1alpha1_connectiondataservice.Transformers{
			Client:  transformerService,
			PiiText: presidioClients.piiText,
			License: eelicense,
		},
		v1alpha1_connectiondataservice.NewScanResults(db),
	)
	// The suggestions read the schemas of tables through the connection data service, which
	// is built after the transformers service it calls.
	transformerService.UseSchemaSource(connectionDataService)
	api.Handle(
		mgmtv1alpha1connect.NewConnectionDataServiceHandler(
			connectionDataService,
			connect.WithInterceptors(stdInterceptors...),
			connect.WithInterceptors(stdAuthInterceptors...),
			connect.WithInterceptors(handlerBookendInterceptor),
			connect.WithRecover(recoverHandler),
		),
	)

	if shouldEnableMetricsService() {
		metricsService := v1alpha1_metricsservice.New(
			&v1alpha1_metricsservice.Config{},
			userdataclient,
			jobService,
			promv1.NewAPI(promclient),
		)
		api.Handle(
			mgmtv1alpha1connect.NewMetricsServiceHandler(
				metricsService,
				connect.WithInterceptors(stdInterceptors...),
				connect.WithInterceptors(stdAuthInterceptors...),
				connect.WithInterceptors(handlerBookendInterceptor),
				connect.WithRecover(recoverHandler),
			),
		)
	}
	mux.Handle("/", api)

	// Protocols enables HTTP/1 and cleartext (h2c) HTTP/2, replacing the
	// deprecated golang.org/x/net/http2/h2c handler wrapper.
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)

	httpServer := http.Server{
		Addr:              fmt.Sprintf("%s:%d", host, port),
		Handler:           mux,
		Protocols:         protocols,
		ErrorLog:          loglogger,
		ReadHeaderTimeout: 10 * time.Second,
	}

	slogger.Info(fmt.Sprintf("listening on %s", httpServer.Addr))

	if err = httpServer.ListenAndServe(); err != nil {
		slogger.Error(err.Error())
	}
	return nil
}

func getPromClientFromEnvironment() (promapi.Client, error) {
	roundTripper := promapi.DefaultRoundTripper
	promApiKey := getPromApiKey()
	if promApiKey != nil {
		roundTripper = promconfig.NewAuthorizationCredentialsRoundTripper(
			"Bearer",
			promconfig.NewInlineSecret(*promApiKey),
			promapi.DefaultRoundTripper,
		)
	}
	return promapi.NewClient(promapi.Config{
		Address:      getPromApiUrl(),
		RoundTripper: roundTripper,
	})
}

// The access rules apply on every instance, licensed or not: what they allow is a matter
// of roles, not of the license.
func newRbacClient(
	ctx context.Context,
	pool *pgxpool.Pool,
	querier db_queries.Querier,
	db *husonymdb.HusonymDb,
	logger *slog.Logger,
) (rbac.Interface, error) {
	client, err := rbac.New(ctx, pool, logger)
	if err != nil {
		return nil, fmt.Errorf("unable to load the role assignments: %w", err)
	}
	grantAdminWhereNoRole(ctx, client, rbac.NewAccounts(querier, db.Db), logger)
	return client, nil
}

// adminGranter gives an admin to the accounts where nobody holds a role.
type adminGranter interface {
	GrantAdminWhereNoRole(ctx context.Context, accounts rbac.Accounts) (int, error)
}

// grantAdminWhereNoRole gives its admins to an account whose members have no role. The API
// starts whether or not it succeeds: should it fail, those accounts stay as they are until the
// next start, and every other one is served.
func grantAdminWhereNoRole(ctx context.Context, granter adminGranter, accounts rbac.Accounts, logger *slog.Logger) {
	granted, err := granter.GrantAdminWhereNoRole(ctx, accounts)
	if err != nil {
		logger.ErrorContext(ctx, "unable to give an admin to the accounts where nobody has a role", "error", err)
	} else if granted > 0 {
		logger.InfoContext(ctx, "made admin the members of the accounts where nobody had a role", "members", granted)
	}
}

func getDbConfig() (*husonymdb.ConnectConfig, error) {
	dbHost := viper.GetString("DB_HOST")
	if dbHost == "" {
		return nil, fmt.Errorf("must provide DB_HOST in environment")
	}

	dbPort := viper.GetInt("DB_PORT")
	if dbPort == 0 {
		return nil, fmt.Errorf("must provide DB_PORT in environment")
	}

	dbName := viper.GetString("DB_NAME")
	if dbName == "" {
		return nil, fmt.Errorf("must provide DB_NAME in environment")
	}

	dbUser := viper.GetString("DB_USER")
	if dbUser == "" {
		return nil, fmt.Errorf("must provide DB_USER in environment")
	}

	dbPass := viper.GetString("DB_PASS")
	if dbPass == "" {
		return nil, fmt.Errorf("must provide DB_PASS in environment")
	}

	sslMode := "require"
	if viper.IsSet("DB_SSL_DISABLE") && viper.GetBool("DB_SSL_DISABLE") {
		sslMode = "disable"
	}

	var dbOptions *string
	if viper.IsSet("DB_OPTIONS") {
		val := viper.GetString("DB_OPTIONS")
		dbOptions = &val
	}

	return &husonymdb.ConnectConfig{
		Host:     dbHost,
		Port:     dbPort,
		Database: dbName,
		User:     dbUser,
		Pass:     dbPass,
		SslMode:  &sslMode,
		Options:  dbOptions,
	}, nil
}

func getDbMigrationConfig() (*husonymdb.ConnectConfig, error) {
	dbHost := viper.GetString("DB_HOST")
	if dbHost == "" {
		return nil, fmt.Errorf("must provide DB_HOST in environment")
	}

	dbPort := viper.GetInt("DB_PORT")
	if dbPort == 0 {
		return nil, fmt.Errorf("must provide DB_PORT in environment")
	}

	dbName := viper.GetString("DB_NAME")
	if dbName == "" {
		return nil, fmt.Errorf("must provide DB_NAME in environment")
	}

	dbUser := viper.GetString("DB_USER")
	if dbUser == "" {
		return nil, fmt.Errorf("must provide DB_USER in environment")
	}

	dbPass := viper.GetString("DB_PASS")
	if dbPass == "" {
		return nil, fmt.Errorf("must provide DB_PASS in environment")
	}

	sslMode := "require"
	if viper.IsSet("DB_SSL_DISABLE") && viper.GetBool("DB_SSL_DISABLE") {
		sslMode = "disable"
	}

	var migrationsTable *string
	if viper.IsSet("DB_MIGRATIONS_TABLE") {
		table := viper.GetString("DB_MIGRATIONS_TABLE")
		migrationsTable = &table
	}

	var tableQuoted *bool
	if viper.IsSet("DB_MIGRATIONS_TABLE_QUOTED") {
		isQuoted := viper.GetBool("DB_MIGRATIONS_TABLE_QUOTED")
		tableQuoted = &isQuoted
	}

	var dbOptions *string
	if viper.IsSet("DB_MIGRATIONS_OPTIONS") {
		val := viper.GetString("DB_MIGRATIONS_OPTIONS")
		dbOptions = &val
	}

	return &husonymdb.ConnectConfig{
		Host:                  dbHost,
		Port:                  dbPort,
		Database:              dbName,
		User:                  dbUser,
		Pass:                  dbPass,
		SslMode:               &sslMode,
		MigrationsTableName:   migrationsTable,
		MigrationsTableQuoted: tableQuoted,
		Options:               dbOptions,
	}, nil
}

func getTemporalAuthCertificate() ([]tls.Certificate, error) {
	keyPath := viper.GetString("TEMPORAL_CERT_KEY_PATH")
	certPath := viper.GetString("TEMPORAL_CERT_PATH")

	if keyPath != "" && certPath != "" {
		cert, err := tls.LoadX509KeyPair(certPath, keyPath)
		if err != nil {
			return nil, err
		}
		return []tls.Certificate{cert}, nil
	}

	key := viper.GetString("TEMPORAL_CERT_KEY")
	cert := viper.GetString("TEMPORAL_CERT")
	if key != "" && cert != "" {
		cert, err := tls.X509KeyPair([]byte(cert), []byte(key))
		if err != nil {
			return nil, err
		}
		return []tls.Certificate{cert}, nil
	}
	return []tls.Certificate{}, nil
}

func getDefaultTemporalUrl() string {
	temporalUrl := viper.GetString("TEMPORAL_URL")
	if temporalUrl == "" {
		return "localhost:7233"
	}
	return temporalUrl
}
func getDefaultTemporalNamespace() string {
	ns := viper.GetString("TEMPORAL_DEFAULT_NAMESPACE")
	if ns == "" {
		return "default"
	}
	return ns
}

func getDefaultTemporalSyncJobQueue() string {
	name := viper.GetString("TEMPORAL_DEFAULT_SYNCJOB_QUEUE")
	if name == "" {
		return "sync-job"
	}
	return name
}

func getJwtClientConfig(
	resolver func(ctx context.Context) ([]string, error),
) (*auth_jwt.ClientConfig, error) {
	algorithms, err := getAuthSignatureAlgorithms()
	if err != nil {
		return nil, err
	}

	return &auth_jwt.ClientConfig{
		BackendIssuerUrl:  getAuthBaseUrl(),
		FrontendIssuerUrl: getAuthExpectedIssUrl(),
		ApiAudiences:      getAuthAudiences(),
		Algorithms:        algorithms,
		IssuerResolver:    resolver,
		// Keys are fetched from each issuer a token names, an account's included: they go
		// through the same bound as trying or saving a provider.
		HTTPClient: &http.Client{
			Timeout:   30 * time.Second,
			Transport: getIssuerPolicy().Transport(10*time.Second, true),
		},
	}, nil
}

// getIssuerPolicy says where an account's identity provider may be, and so where this
// deployment may be made to send requests on its behalf: over https, to an address on the
// internet. The deployment's own provider, which the operator configured, is let through;
// AUTH_ACCOUNT_ISSUER_ALLOW_PRIVATE lets through any provider, for a deployment whose
// providers live on its own network, or a development environment.
func getIssuerPolicy() safehttp.Policy {
	return safehttp.NewPolicy(
		viper.GetBool("AUTH_ACCOUNT_ISSUER_ALLOW_PRIVATE"),
		getAuthBaseUrl(),
		getDeploymentIssuer(),
	)
}

// getAiProviderPolicy says where an account's AI provider may be: over https, to an address
// on the internet. AI_PROVIDER_ALLOW_PRIVATE lets through any address, for a deployment that
// serves its model on its own network (Ollama, vLLM), or a development environment.
func getAiProviderPolicy() safehttp.Policy {
	return safehttp.NewPolicy(viper.GetBool("AI_PROVIDER_ALLOW_PRIVATE"))
}

// getAuthSignatureAlgorithms returns what signatures may be validated with: the one the
// deployment names, or every asymmetric one when it names none. A deployment whose
// accounts bring their own providers cannot name a single algorithm for all of them.
func getAuthSignatureAlgorithms() ([]validator.SignatureAlgorithm, error) {
	named := viper.GetString("AUTH_SIGNATURE_ALGORITHM")
	if named == "" {
		return auth_jwt.DefaultAsymmetricAlgorithms, nil
	}
	algorithm := validator.SignatureAlgorithm(named)
	if !allowedSigningAlgorithms[algorithm] {
		return nil, errors.New("unsupported signature algorithm")
	}
	return []validator.SignatureAlgorithm{algorithm}, nil
}

var allowedSigningAlgorithms = map[validator.SignatureAlgorithm]bool{
	validator.EdDSA: true,
	validator.HS256: true,
	validator.HS384: true,
	validator.HS512: true,
	validator.RS256: true,
	validator.RS384: true,
	validator.RS512: true,
	validator.ES256: true,
	validator.ES384: true,
	validator.ES512: true,
	validator.PS256: true,
	validator.PS384: true,
	validator.PS512: true,
}

func getAuthCliAudience() string {
	aud := viper.GetString("AUTH_CLI_AUDIENCE")
	if aud == "" {
		auds := getAuthAudiences()
		if len(auds) > 0 {
			return auds[0]
		}
	}
	return aud
}

func getAuthAudiences() []string {
	return viper.GetStringSlice("AUTH_AUDIENCE")
}

func getAuthBaseUrl() string {
	authBaseUrl := viper.GetString("AUTH_BASEURL")
	return authBaseUrl
}

func getAuthExpectedIssUrl() *string {
	iss := viper.GetString("AUTH_EXPECTED_ISS")
	if iss == "" {
		return nil
	}
	return &iss
}

// getDeploymentIssuer returns the issuer tokens of this deployment are expected to carry:
// what the validator is configured with, which is AUTH_EXPECTED_ISS where it is set and
// AUTH_BASEURL otherwise -- the same fallback auth_jwt.New applies.
// getAcceptedSignatureAlgorithms returns the algorithms token signatures are validated
// with. A deployment that names one accepts that one; a deployment that names none
// accepts the asymmetric set, which is what "any compliant provider" needs -- and never
// a symmetric one, which would be a signing key both parties hold.
func getAcceptedSignatureAlgorithms() []string {
	if named := viper.GetString("AUTH_SIGNATURE_ALGORITHM"); named != "" {
		return []string{named}
	}
	algorithms := make([]string, 0, len(auth_jwt.DefaultAsymmetricAlgorithms))
	for _, algorithm := range auth_jwt.DefaultAsymmetricAlgorithms {
		algorithms = append(algorithms, string(algorithm))
	}
	return algorithms
}

func getDeploymentIssuer() string {
	if iss := getAuthExpectedIssUrl(); iss != nil {
		return *iss
	}
	return getAuthBaseUrl()
}

func getAuthClientIdSecretMap() map[string]string {
	return viper.GetStringMapString("AUTH_CLIENTID_SECRET")
}

func getAuthApiBaseUrl() string {
	return viper.GetString("AUTH_API_BASEURL")
}

func getAuthApiClientId() string {
	return viper.GetString("AUTH_API_CLIENT_ID")
}

func getAuthApiClientSecret() string {
	return viper.GetString("AUTH_API_CLIENT_SECRET")
}

func getAuthApiProvider() string {
	return viper.GetString("AUTH_API_PROVIDER")
}

// getAllowedWorkerApiKeys are the keys a worker authenticates with. A worker key opens only
// what the worker calls, passes no RBAC, and is the only caller allowed to call what only the
// worker calls. With authentication on, one is required.
func getAllowedWorkerApiKeys() ([]string, error) {
	const variable = "HUSONYM_ALLOWED_WORKER_API_KEYS"
	keys, err := parseWorkerApiKeys(viper.GetString(variable))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", variable, err)
	}
	return keys, nil
}

// requireWorkerApiKeys refuses an authenticated deployment whose worker has no key of its own.
// An account key cannot be told from another one: were the worker to use one, any account key
// allowed to edit jobs could write what a run executes.
func requireWorkerApiKeys(keys []string) error {
	if len(keys) == 0 {
		return fmt.Errorf(
			"auth is enabled but no worker key is set (HUSONYM_ALLOWED_WORKER_API_KEYS): give the worker a worker key of its own",
		)
	}
	return nil
}

// parseWorkerApiKeys reads keys separated by commas, as the chart joins them — a list read
// from the environment would split on spaces only. A value that is not a worker key is
// refused: it would authenticate nothing, and once set, only the worker's key is let through.
func parseWorkerApiKeys(raw string) ([]string, error) {
	var keys []string
	for _, key := range strings.Split(raw, ",") {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if !apikey.IsValidV1WorkerKey(key) {
			return nil, errors.New("a value is not a worker key, of the form neo_wt_v1_<uuid v4>")
		}
		keys = append(keys, key)
	}
	return keys, nil
}

func getAuthAdminClient(
	ctx context.Context,
	authclient auth_client.Interface,
	logger *slog.Logger,
) (authmgmt.Interface, error) {
	authApiBaseUrl := getAuthApiBaseUrl()
	authApiClientId := getAuthApiClientId()
	authApiClientSecret := getAuthApiClientSecret()
	provider := getAuthApiProvider()
	switch provider {
	case "", "auth0":
		return auth0.New(authApiBaseUrl, authApiClientId, authApiClientSecret)
	case "keycloak":
		tokenurl, err := authclient.GetTokenEndpoint(ctx)
		if err != nil {
			return nil, err
		}
		tokenProvider := clientcredtokenprovider.New(
			tokenurl,
			authApiClientId,
			authApiClientSecret,
			keycloak.DefaultTokenExpirationBuffer,
			logger,
		)
		return keycloak.New(authApiBaseUrl, tokenProvider, logger)
	}
	logger.Warn(
		fmt.Sprintf(
			"unable to initialize auth admin client due to unsupported provider: %q",
			provider,
		),
	)
	return &authmgmt.UnimplementedClient{}, nil
}

// whether or not to serve metrics via the metrics proto
// this is not the same as serving up prometheus compliant metrics endpoints
func shouldEnableMetricsService() bool {
	return viper.GetBool("METRICS_SERVICE_ENABLED")
}

func getPromApiUrl() string {
	baseurl := viper.GetString("METRICS_URL")
	if baseurl == "" {
		return "http://localhost:9090"
	}
	return baseurl
}
func getPromApiKey() *string {
	key := viper.GetString("METRICS_API_KEY")
	if key == "" {
		return nil
	}
	return &key
}

func getRunLogConfig() (*v1alpha1_jobservice.RunLogConfig, error) {
	isRunLogsEnabled := viper.GetBool("RUN_LOGS_ENABLED")
	if !isRunLogsEnabled {
		return &v1alpha1_jobservice.RunLogConfig{
			IsEnabled: false,
		}, nil
	}
	runlogtype := getRunLogType()
	if runlogtype == nil {
		return nil, errors.New("run logs is enabled but run log type was unspecified or invalid")
	}
	switch *runlogtype {
	case v1alpha1_jobservice.KubePodRunLogType:
		ksNs := viper.GetString("RUN_LOGS_PODCONFIG_WORKER_NAMESPACE")
		ksWorkerAppName := viper.GetString("RUN_LOGS_PODCONFIG_WORKER_APPNAME")
		if ksNs == "" {
			ksNs = getKubernetesNamespace()
		}
		if ksNs == "" {
			ksNs = "husonym"
		}
		if ksWorkerAppName == "" {
			ksWorkerAppName = getKubernetesWorkerAppName()
		}
		if ksWorkerAppName == "" {
			ksWorkerAppName = "husonym-worker"
		}
		return &v1alpha1_jobservice.RunLogConfig{
			IsEnabled:  true,
			RunLogType: runlogtype,
			RunLogPodConfig: &v1alpha1_jobservice.KubePodRunLogConfig{
				Namespace:     ksNs,
				WorkerAppName: ksWorkerAppName,
			},
		}, nil
	case v1alpha1_jobservice.LokiRunLogType:
		lokibaseurl := viper.GetString("RUN_LOGS_LOKICONFIG_BASEURL")
		if lokibaseurl == "" {
			return nil, errors.New(
				"must provide loki baseurl when loki run log type has been configured",
			)
		}
		labelsQuery := viper.GetString("RUN_LOGS_LOKICONFIG_LABELSQUERY")
		if labelsQuery == "" {
			labelsQuery = `namespace="husonym", app="husonym-worker"`
		}
		keepLabels := viper.GetStringSlice("RUN_LOGS_LOKICONFIG_KEEPLABELS")
		return &v1alpha1_jobservice.RunLogConfig{
			IsEnabled:  true,
			RunLogType: runlogtype,
			LokiRunLogConfig: &v1alpha1_jobservice.LokiRunLogConfig{
				BaseUrl:     lokibaseurl,
				LabelsQuery: labelsQuery,
				KeepLabels:  keepLabels,
			},
		}, nil
	default:
		return nil, errors.New(
			"unsupported or no run log type configured, but run logs are enabled",
		)
	}
}

// getUsageFacts is what this process tells of itself in the usage report of the instance, from
// what the start resolved: the provider the administration client was chosen by, whether the
// analyzer is there, and where the logs of a run are read from once the fallbacks are applied.
func getUsageFacts(
	isAuthEnabled bool,
	presidio *presidioClients,
	runLogs *v1alpha1_jobservice.RunLogConfig,
) usagereport.Facts {
	runLogsType := ""
	if runLogs.RunLogType != nil {
		runLogsType = string(*runLogs.RunLogType)
	}
	return usagereport.FactsFromEnvironment(
		version.Get().GitVersion,
		isAuthEnabled,
		getAuthApiProvider(),
		presidio.transformsText(),
		runLogs.IsEnabled,
		runLogsType,
	)
}

func getRunLogType() *v1alpha1_jobservice.RunLogType {
	logtype := viper.GetString("RUN_LOGS_TYPE")
	switch logtype {
	case string(v1alpha1_jobservice.KubePodRunLogType):
		rt := v1alpha1_jobservice.KubePodRunLogType
		return &rt
	case string(v1alpha1_jobservice.LokiRunLogType):
		rt := v1alpha1_jobservice.LokiRunLogType
		return &rt
	default:
		if getIsKubernetes() {
			rt := v1alpha1_jobservice.KubePodRunLogType
			return &rt
		}
		return nil
	}
}

func getIsKubernetes() bool {
	return viper.GetBool("KUBERNETES_ENABLED")
}

func getKubernetesNamespace() string {
	return viper.GetString("KUBERNETES_NAMESPACE")
}

func getKubernetesWorkerAppName() string {
	return viper.GetString("KUBERNETES_WORKER_APP_NAME")
}

func getDefaultMaxAllowedRecords() *int64 {
	val := viper.GetInt64("MAX_ALLOWED_RECORDS")
	if val <= 0 {
		return nil
	}
	return &val
}

// getSymEncryptor builds the encryptor of the deployment's secrets, or nothing when no
// password is set — which says the deployment has no way to keep one.
func getSymEncryptor() (sym_encrypt.Interface, error) {
	password := viper.GetString("HUSONYM_SYM_ENCRYPTION_PASSWORD")
	if password == "" {
		return nil, nil
	}
	return sym_encrypt.NewEncryptor(password)
}
