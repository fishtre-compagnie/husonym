package integrationtests_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/fishtre-compagnie/husonym/internal/cloudidentity"

	"connectrpc.com/connect"
	db_queries "github.com/fishtre-compagnie/husonym/backend/gen/go/db"
	mysql_queries "github.com/fishtre-compagnie/husonym/backend/gen/go/db/dbschemas/mysql"
	pg_queries "github.com/fishtre-compagnie/husonym/backend/gen/go/db/dbschemas/postgresql"
	"github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1/mgmtv1alpha1connect"
	auth_apikey "github.com/fishtre-compagnie/husonym/backend/internal/auth/apikey"
	auth_jwt "github.com/fishtre-compagnie/husonym/backend/internal/auth/jwt"
	auth_interceptor "github.com/fishtre-compagnie/husonym/backend/internal/connect/interceptors/auth"
	"github.com/fishtre-compagnie/husonym/backend/internal/hooks"
	"github.com/fishtre-compagnie/husonym/backend/internal/licensegate"
	"github.com/fishtre-compagnie/husonym/backend/internal/licensestore"
	"github.com/fishtre-compagnie/husonym/backend/internal/usagereport"
	"github.com/fishtre-compagnie/husonym/backend/internal/usagestore"
	"github.com/fishtre-compagnie/husonym/backend/internal/userdata"
	"github.com/fishtre-compagnie/husonym/backend/internal/utils"
	"github.com/fishtre-compagnie/husonym/backend/pkg/mongoconnect"
	"github.com/fishtre-compagnie/husonym/backend/pkg/sqlconnect"
	v1alpha1_accounthookservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/account-hooks-service"
	v1alpha1_accountsettingservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/account-settings-service"
	v1alpha_anonymizationservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/anonymization-service"
	v1alpha1_connectiondataservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/connection-data-service"
	v1alpha1_connectionservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/connection-service"
	v1alpha1_jobservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/job-service"
	v1alpha1_transformersservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/transformers-service"
	v1alpha1_usageservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/usage-service"
	v1alpha1_useraccountservice "github.com/fishtre-compagnie/husonym/backend/services/mgmt/v1alpha1/user-account-service"
	"github.com/fishtre-compagnie/husonym/internal/apikey"
	"github.com/fishtre-compagnie/husonym/internal/authmgmt"
	awsmanager "github.com/fishtre-compagnie/husonym/internal/aws"
	"github.com/fishtre-compagnie/husonym/internal/connectiondata"
	sym_encrypt "github.com/fishtre-compagnie/husonym/internal/encrypt/sym"
	husonym_gcp "github.com/fishtre-compagnie/husonym/internal/gcp"
	husonymtypes "github.com/fishtre-compagnie/husonym/internal/husonym-types"
	"github.com/fishtre-compagnie/husonym/internal/husonymdb"
	"github.com/fishtre-compagnie/husonym/internal/license"
	"github.com/fishtre-compagnie/husonym/internal/piitext"
	"github.com/fishtre-compagnie/husonym/internal/rbac"
	"github.com/fishtre-compagnie/husonym/internal/testutil"
	tcpostgres "github.com/fishtre-compagnie/husonym/internal/testutil/testcontainers/postgres"
)

var (
	// TestIssuer is the issuer the fake tokens below carry, and what the services are
	// configured to expect. A token with no issuer is refused now, as a real one would
	// be: an identity is a pair, and the tests have to exercise the real shape.
	TestIssuer = "https://idp.test.husonym.dev/"

	validAuthUser = &authmgmt.User{Name: "foo", Email: "bar", EmailVerified: true, Picture: "baz"}
)

// issuerHeader carries the issuer a fake token claims, for a test that needs another one than
// TestIssuer. See WithIssuer.
const issuerHeader = "X-Husonym-Test-Issuer"

// identityTypeHeader carries what a fake token says it was issued to, for a test that needs the
// token of an application. See WithApplicationToken.
const identityTypeHeader = "X-Husonym-Test-Identity-Type"

// newAuthInterceptor stands for the authentication of a deployment. A worker key is taken at its
// word, an account API key is looked up and held to its permissions as a deployment does, and
// anything else is the subject of a token TestIssuer issued, unless the call names another
// issuer.
func newAuthInterceptor(pgcontainer *tcpostgres.PostgresTestContainer) connect.Interceptor {
	accountKeys := auth_apikey.New(db_queries.New(), pgcontainer.DB, nil, nil)
	return auth_interceptor.NewInterceptor(
		func(ctx context.Context, header http.Header, spec connect.Spec) (context.Context, error) {
			// will need to further fill this out as the tests grow
			authuserid, err := utils.GetBearerTokenFromHeader(header, "Authorization")
			if err != nil {
				return nil, err
			}
			if apikey.IsValidV1WorkerKey(authuserid) {
				return auth_apikey.SetTokenData(ctx, &auth_apikey.TokenContextData{
					RawToken:   authuserid,
					ApiKey:     nil,
					ApiKeyType: apikey.WorkerApiKey,
				}), nil
			}
			if apikey.IsValidV1AccountKey(authuserid) {
				return accountKeys.InjectTokenCtx(ctx, header, spec)
			}
			issuer := TestIssuer
			if named := header.Get(issuerHeader); named != "" {
				issuer = named
			}
			return auth_jwt.SetTokenData(ctx, &auth_jwt.TokenContextData{
				AuthUserId: authuserid,
				AuthIssuer: issuer,
				Claims: &auth_jwt.CustomClaims{
					Email:         &validAuthUser.Email,
					EmailVerified: utils.LenientBool(validAuthUser.EmailVerified),
					IdentityType:  header.Get(identityTypeHeader),
				},
			}), nil
		},
	)
}

const (
	// OSS, Unauthenticated, Licensed
	openSourceUnauthenticatedLicensedPostfix = "/oss-unauthenticated-licensed"
	// OSS, Authenticated, Licensed
	openSourceAuthenticatedLicensedPostfix = "/oss-authenticated-licensed"
	// OSS, Authenticated, Licensed with a license of its own that a test can make invalid
	openSourceAuthenticatedExpiringPostfix = "/oss-authenticated-expiring"
	// OSS, Unauthenticated, Unlicensed
	openSourceUnauthenticatedUnlicensedPostfix = "/oss-unauthenticated-unlicensed"
	// OSS, Unauthenticated, Licensed with usage caps deliberately small enough for a test
	// to reach them
	openSourceUnauthenticatedLimitedPostfix = "/oss-unauthenticated-limited"
	// OSS, Authenticated, with the license key the database holds
	openSourceAuthenticatedStoredLicensePostfix = "/oss-authenticated-stored-license"
)

func (s *HusonymApiTestClient) setupOssUnauthenticatedLicensedMux(
	ctx context.Context,
	pgcontainer *tcpostgres.PostgresTestContainer,
	logger *slog.Logger,
) (*http.ServeMux, error) {
	isAuthEnabled := false
	enforcedRbacClient, err := rbac.New(ctx, pgcontainer.DB, logger)
	if err != nil {
		return nil, fmt.Errorf("unable to get enforced rbac client: %w", err)
	}
	return s.setupMux(
		pgcontainer,
		isAuthEnabled,
		enforcedRbacClient,
		logger,
		fakeLicense(testutil.NewFakeEELicense(testutil.WithIsValid())),
	)
}

func (s *HusonymApiTestClient) setupOssLicensedAuthMux(
	ctx context.Context,
	pgcontainer *tcpostgres.PostgresTestContainer,
	logger *slog.Logger,
) (*http.ServeMux, error) {
	isAuthEnabled := true
	enforcedRbacClient, err := rbac.New(ctx, pgcontainer.DB, logger)
	if err != nil {
		return nil, fmt.Errorf("unable to get enforced rbac client: %w", err)
	}
	return s.setupMux(
		pgcontainer,
		isAuthEnabled,
		enforcedRbacClient,
		logger,
		fakeLicense(testutil.NewFakeEELicense(testutil.WithIsValid())),
	)
}

// Licensed and authenticated like setupOssLicensedAuthMux, but with a license of its own
// so a test can make it invalid without touching the other modes. It starts valid.
func (s *HusonymApiTestClient) setupOssExpiringAuthMux(
	ctx context.Context,
	pgcontainer *tcpostgres.PostgresTestContainer,
	logger *slog.Logger,
) (*http.ServeMux, error) {
	isAuthEnabled := true
	enforcedRbacClient, err := rbac.New(ctx, pgcontainer.DB, logger)
	if err != nil {
		return nil, fmt.Errorf("unable to get enforced rbac client: %w", err)
	}
	s.Mocks.ExpiringLicense = testutil.NewFakeEELicense(testutil.WithIsValid())
	return s.setupMux(
		pgcontainer,
		isAuthEnabled,
		enforcedRbacClient,
		logger,
		fakeLicense(s.Mocks.ExpiringLicense),
	)
}

func (s *HusonymApiTestClient) setupOssUnlicensedMux(
	ctx context.Context,
	pgcontainer *tcpostgres.PostgresTestContainer,
	logger *slog.Logger,
) (*http.ServeMux, error) {
	isAuthEnabled := false
	enforcedRbacClient, err := rbac.New(ctx, pgcontainer.DB, logger)
	if err != nil {
		return nil, fmt.Errorf("unable to get enforced rbac client: %w", err)
	}
	return s.setupMux(
		pgcontainer,
		isAuthEnabled,
		enforcedRbacClient,
		logger,
		fakeLicense(testutil.NewFakeEELicense()),
	)
}

// Licensed, with usage caps small enough that a test can actually reach them: one job,
// two connections (the minimum a job needs, so the job cap stays reachable), and postgres
// only.
func (s *HusonymApiTestClient) setupOssLimitedMux(
	ctx context.Context,
	pgcontainer *tcpostgres.PostgresTestContainer,
	logger *slog.Logger,
) (*http.ServeMux, error) {
	isAuthEnabled := false
	maxJobs := 1
	maxConnections := 2
	enforcedRbacClient, err := rbac.New(ctx, pgcontainer.DB, logger)
	if err != nil {
		return nil, fmt.Errorf("unable to get enforced rbac client: %w", err)
	}
	return s.setupMux(
		pgcontainer,
		isAuthEnabled,
		enforcedRbacClient,
		logger,
		fakeLicense(testutil.NewFakeEELicense(
			testutil.WithIsValid(),
			testutil.WithLimits(&license.Limits{
				MaxJobs:                &maxJobs,
				MaxConnections:         &maxConnections,
				AllowedConnectionTypes: []string{"postgres"},
			}),
		)),
	)
}

// Licensed and authenticated, with the license an instance really runs with: the key in force
// is the one the database holds, read by a provider that verifies it against
// HusonymApiTestClient.LicenseKeyring. It starts without a key; a test gives it one through
// SetSystemLicense, signed with LicenseSigningKey.
func (s *HusonymApiTestClient) setupOssStoredLicenseAuthMux(
	ctx context.Context,
	pgcontainer *tcpostgres.PostgresTestContainer,
	logger *slog.Logger,
) (*http.ServeMux, error) {
	isAuthEnabled := true
	enforcedRbacClient, err := rbac.New(ctx, pgcontainer.DB, logger)
	if err != nil {
		return nil, fmt.Errorf("unable to get enforced rbac client: %w", err)
	}
	provider := license.NewProviderWithKeyring(s.licenseStore(pgcontainer).Current, s.LicenseKeyring, logger)
	return s.setupMux(
		pgcontainer,
		isAuthEnabled,
		enforcedRbacClient,
		logger,
		muxLicense{license: provider, refresh: provider.Refresh},
	)
}

// licenseStore gives the place the license keys are kept in, on the database of the test.
func (s *HusonymApiTestClient) licenseStore(
	pgcontainer *tcpostgres.PostgresTestContainer,
) *licensestore.Store {
	return licensestore.New(husonymdb.New(pgcontainer.DB, db_queries.New()), s.LicenseKeyring)
}

// muxLicense is the license every service of a mux reads, and how the mux reads it again once
// a key was stored. Each mode has its own, so that a test can change one without touching the
// others.
type muxLicense struct {
	license interface {
		license.EEInterface
		Describe() license.Description
	}
	refresh func(ctx context.Context) error
}

// fakeLicense is a license a test sets by hand: a key stored in the database does not change
// it.
func fakeLicense(fake *testutil.FakeEELicense) muxLicense {
	return muxLicense{license: fake, refresh: func(context.Context) error { return nil }}
}

func (s *HusonymApiTestClient) setupMux(
	pgcontainer *tcpostgres.PostgresTestContainer,
	isAuthEnabled bool,
	rbacClient rbac.Interface,
	logger *slog.Logger,
	licensing muxLicense,
) (*http.ServeMux, error) {
	eelicense := licensing.license

	// Presidio is wired the same way in every mode: the license is read per request.
	isPresidioEnabled := true

	maxAllowed := int64(10000)

	husonymDb := husonymdb.New(pgcontainer.DB, db_queries.New())
	jobGate := licensegate.NewJobGate(husonymDb, eelicense)

	userService := v1alpha1_useraccountservice.New(
		&v1alpha1_useraccountservice.Config{
			IsAuthEnabled:            isAuthEnabled,
			DeploymentIssuer:         TestIssuer,
			DefaultMaxAllowedRecords: &maxAllowed,
			WorkerOnly:               userdata.WorkerOnly{IsAuthEnabled: isAuthEnabled},
		},
		husonymdb.New(pgcontainer.DB, db_queries.New()),
		s.Mocks.TemporalConfigProvider,
		s.Mocks.Authclient,
		s.Mocks.Authmanagerclient,
		rbacClient, // rbac client
		eelicense,
		eelicense,
		s.licenseStore(pgcontainer),
		licensing.refresh,
		jobGate,
		licensegate.NewUsageReader(husonymDb, rbacClient),
		usagestore.New(husonymDb),
	)
	userclient := userdata.NewClient(userService, rbacClient, eelicense)

	transformerService := v1alpha1_transformersservice.New(
		&v1alpha1_transformersservice.Config{
			IsPresidioEnabled: isPresidioEnabled,
		},
		husonymdb.New(pgcontainer.DB, db_queries.New()),
		s.Mocks.Presidio,
		userclient,
		eelicense,
	)

	sqlmanagerclient := NewTestSqlManagerClient()

	connectionService := v1alpha1_connectionservice.New(
		&v1alpha1_connectionservice.Config{},
		husonymDb,
		userclient,
		mongoconnect.NewConnector(),
		awsmanager.New(cloudidentity.Policy{}),
		sqlmanagerclient,
		&sqlconnect.SqlOpenConnector{},
	)

	jobhookService := hooks.NewJobService(husonymDb, userclient)

	awsManager := awsmanager.New(cloudidentity.Policy{})
	sqlConnector := &sqlconnect.SqlOpenConnector{}
	pgquerier := pg_queries.New()
	mysqlquerier := mysql_queries.New()
	mongoconnector := mongoconnect.NewConnector()
	sqlmanager := sqlmanagerclient
	gcpmanager := husonym_gcp.NewManager(cloudidentity.Policy{})
	husonymtyperegistry := husonymtypes.NewTypeRegistry(logger)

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

	jobService := v1alpha1_jobservice.New(
		&v1alpha1_jobservice.Config{
			IsAuthEnabled: isAuthEnabled,
			WorkerOnly:    userdata.WorkerOnly{IsAuthEnabled: isAuthEnabled},
		},
		husonymDb,
		s.Mocks.TemporalClientManager,
		connectionService,
		sqlmanagerclient,
		jobhookService,
		userclient,
		connectiondatabuilder,
		jobGate,
	)

	// Free text is analyzed by the Presidio of the test, which answers what the test tells it
	// to and fails it on any other call.
	piiText, err := piitext.NewEngine(s.Mocks.Presidio, "")
	if err != nil {
		return nil, err
	}

	anonymizationService := v1alpha_anonymizationservice.New(
		&v1alpha_anonymizationservice.Config{
			IsAuthEnabled: isAuthEnabled,
			WorkerOnly:    userdata.WorkerOnly{IsAuthEnabled: isAuthEnabled},
		},
		nil, // meter
		userclient,
		userService,
		transformerService,
		piiText,
		husonymDb,
		eelicense,
		usagestore.New(husonymDb),
	)

	connectionDataService := v1alpha1_connectiondataservice.New(
		&v1alpha1_connectiondataservice.Config{},
		connectionService,
		connectiondatabuilder,
		// Pas d'analyseur Presidio dans les tests d'intégration : IsPresidioEnabled
		// reste faux, le scan de contenu répond donc FailedPrecondition.
		nil,
		v1alpha1_connectiondataservice.Transformers{
			Client:  transformerService,
			License: eelicense,
		},
		v1alpha1_connectiondataservice.NewScanResults(husonymDb),
	)
	transformerService.UseSchemaSource(connectionDataService)

	accountHookService := v1alpha1_accounthookservice.New(
		hooks.NewAccountService(husonymDb, userclient, userdata.WorkerOnly{IsAuthEnabled: isAuthEnabled}),
	)

	// The settings of an account, with a password of their own: the tests exercise the
	// service the way a deployment that can keep a secret runs it.
	settingsEncryptor, err := sym_encrypt.NewEncryptor("husonym-integration-tests-encryption-password")
	if err != nil {
		return nil, err
	}
	accountSettingService := v1alpha1_accountsettingservice.New(
		&v1alpha1_accountsettingservice.Config{
			WorkerOnly: userdata.WorkerOnly{IsAuthEnabled: isAuthEnabled},
		},
		husonymDb,
		userclient,
		settingsEncryptor,
	)

	// The usage reports are made the way a deployment makes them, but for what is asked of the
	// orchestrator, which the tests do not run: only the report of a day asks it anything.
	usageStore := usagestore.New(husonymDb)
	usageService := v1alpha1_usageservice.New(
		&v1alpha1_usageservice.Config{WorkerOnly: userdata.WorkerOnly{IsAuthEnabled: isAuthEnabled}},
		husonymDb,
		userclient,
		usageStore,
		usagereport.NewInstanceKey(s.licenseStore(pgcontainer), s.LicenseKeyring),
		usagereport.NewBuilder(
			usageStore,
			usagereport.NewInventoryReader(
				husonymDb, licensegate.NewUsageReader(husonymDb, rbacClient), rbacClient, usageStore, isAuthEnabled,
			),
			usagereport.NewInstanceReader(husonymDb, nil),
			eelicense,
			s.licenseStore(pgcontainer),
			s.LicenseKeyring,
			usagereport.Facts{Diagnostics: true},
		),
	)

	mux := http.NewServeMux()

	interceptors := []connect.Interceptor{}

	if isAuthEnabled {
		interceptors = append(interceptors, newAuthInterceptor(pgcontainer))
	}

	mux.Handle(mgmtv1alpha1connect.NewUserAccountServiceHandler(
		userService,
		connect.WithInterceptors(interceptors...),
	))
	mux.Handle(mgmtv1alpha1connect.NewTransformersServiceHandler(
		transformerService,
		connect.WithInterceptors(interceptors...),
	))
	mux.Handle(mgmtv1alpha1connect.NewConnectionServiceHandler(
		connectionService,
		connect.WithInterceptors(interceptors...),
	))
	mux.Handle(mgmtv1alpha1connect.NewJobServiceHandler(
		jobService,
		connect.WithInterceptors(interceptors...),
	))
	mux.Handle(mgmtv1alpha1connect.NewAnonymizationServiceHandler(
		anonymizationService,
		connect.WithInterceptors(interceptors...),
	))
	mux.Handle(mgmtv1alpha1connect.NewConnectionDataServiceHandler(
		connectionDataService,
		connect.WithInterceptors(interceptors...),
	))
	mux.Handle(mgmtv1alpha1connect.NewAccountSettingServiceHandler(
		accountSettingService,
		connect.WithInterceptors(interceptors...),
	))

	mux.Handle(mgmtv1alpha1connect.NewUsageServiceHandler(
		usageService,
		connect.WithInterceptors(interceptors...),
	))

	mux.Handle(mgmtv1alpha1connect.NewAccountHookServiceHandler(
		accountHookService,
		connect.WithInterceptors(interceptors...),
	))

	return mux, nil
}
