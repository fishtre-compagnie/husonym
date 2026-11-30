package v1alpha1_transformersservice

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	db_queries "github.com/fishtre-compagnie/husonym/backend/gen/go/db"
	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/backend/internal/userdata"
	pg_models "github.com/fishtre-compagnie/husonym/backend/sql/postgresql/models"
	"github.com/fishtre-compagnie/husonym/internal/husonymdb"
	"github.com/fishtre-compagnie/husonym/internal/license"
	"github.com/fishtre-compagnie/husonym/internal/rbac"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// noLicense is a deployment without a license: no enterprise transformer.
type noLicense struct{}

func (noLicense) IsValid() bool                   { return false }
func (noLicense) ExpiresAt() time.Time            { return time.Time{} }
func (noLicense) Limits() *license.Limits         { return nil }
func (noLicense) HasFeature(license.Feature) bool { return false }

func mapping(t *testing.T, schema, table, column string, config *mgmtv1alpha1.TransformerConfig) *pg_models.JobMapping {
	t.Helper()
	model := &pg_models.TransformerConfig{}
	require.NoError(t, model.FromTransformerConfigDto(config))
	return &pg_models.JobMapping{
		Schema: schema, Table: table, Column: column,
		JobMappingTransformer: &pg_models.JobMappingTransformerModel{Config: model},
	}
}

func pgUuid(t *testing.T, id string) db_queries.HusonymApiJob {
	t.Helper()
	value, err := husonymdb.ToUuid(id)
	require.NoError(t, err)
	return db_queries.HusonymApiJob{ID: value}
}

var (
	emailConfig = &mgmtv1alpha1.TransformerConfig{Config: &mgmtv1alpha1.TransformerConfig_GenerateEmailConfig{
		GenerateEmailConfig: &mgmtv1alpha1.GenerateEmail{},
	}}
	passthroughConfig = &mgmtv1alpha1.TransformerConfig{Config: &mgmtv1alpha1.TransformerConfig_PassthroughConfig{
		PassthroughConfig: &mgmtv1alpha1.Passthrough{},
	}}
)

func userDefinedConfig(id string) *mgmtv1alpha1.TransformerConfig {
	return &mgmtv1alpha1.TransformerConfig{Config: &mgmtv1alpha1.TransformerConfig_UserDefinedTransformerConfig{
		UserDefinedTransformerConfig: &mgmtv1alpha1.UserDefinedTransformerConfig{Id: id},
	}}
}

func Test_transformerUsage(t *testing.T) {
	udt := "11111111-1111-1111-1111-111111111111"
	billing := pgUuid(t, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
	billing.Name = "billing"
	billing.Mappings = []*pg_models.JobMapping{
		mapping(t, "public", "users", "email", emailConfig),
		mapping(t, "public", "users", "id", passthroughConfig),
		mapping(t, "public", "users", "first_name", userDefinedConfig(udt)),
	}
	analytics := pgUuid(t, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb")
	analytics.Name = "analytics"
	analytics.Mappings = []*pg_models.JobMapping{
		mapping(t, "public", "contacts", "mail", emailConfig),
		mapping(t, "public", "contacts", "alt_mail", emailConfig),
	}

	usages, err := transformerUsage([]db_queries.HusonymApiJob{billing, analytics})
	require.NoError(t, err)
	require.Len(t, usages, 3)

	// The system transformers first, by source: Passthrough (1) before Generate Email (4).
	require.Equal(t, mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_PASSTHROUGH, usages[0].GetTransformer().GetSystemSource())
	require.Equal(t, mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_EMAIL, usages[1].GetTransformer().GetSystemSource())
	require.Equal(t, udt, usages[2].GetTransformer().GetUserDefinedTransformerId())

	// The jobs by name, their columns in the order of the mappings.
	email := usages[1]
	require.Len(t, email.GetJobs(), 2)
	require.Equal(t, "analytics", email.GetJobs()[0].GetJobName())
	require.Equal(t, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", email.GetJobs()[0].GetJobId())
	require.Equal(t, []string{"mail", "alt_mail"}, columnNames(email.GetJobs()[0]))
	require.Equal(t, "billing", email.GetJobs()[1].GetJobName())
	require.Equal(t, []string{"email"}, columnNames(email.GetJobs()[1]))
	require.Equal(t, "users", email.GetJobs()[1].GetColumns()[0].GetTable())
}

// A transformer handed the PII TransformPiiText finds is used by the column too.
func Test_transformerUsage_AnonymizersOfPiiText(t *testing.T) {
	udt := "22222222-2222-2222-2222-222222222222"
	piiText := &mgmtv1alpha1.TransformerConfig{Config: &mgmtv1alpha1.TransformerConfig_TransformPiiTextConfig{
		TransformPiiTextConfig: &mgmtv1alpha1.TransformPiiText{
			DefaultAnonymizer: &mgmtv1alpha1.PiiAnonymizer{Config: &mgmtv1alpha1.PiiAnonymizer_Transform_{
				Transform: &mgmtv1alpha1.PiiAnonymizer_Transform{Config: userDefinedConfig(udt)},
			}},
		},
	}}
	job := pgUuid(t, "cccccccc-cccc-cccc-cccc-cccccccccccc")
	job.Name = "notes"
	job.Mappings = []*pg_models.JobMapping{mapping(t, "public", "notes", "body", piiText)}

	usages, err := transformerUsage([]db_queries.HusonymApiJob{job})
	require.NoError(t, err)
	require.Len(t, usages, 2)
	require.Equal(t, mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_PII_TEXT, usages[0].GetTransformer().GetSystemSource())
	require.Equal(t, udt, usages[1].GetTransformer().GetUserDefinedTransformerId())
	require.Equal(t, []string{"body"}, columnNames(usages[1].GetJobs()[0]))
}

func columnNames(job *mgmtv1alpha1.TransformerUsageJob) []string {
	var names []string
	for _, column := range job.GetColumns() {
		names = append(names, column.GetColumn())
	}
	return names
}

// Only the jobs of the account asked for are read, once the caller may view them.
func Test_GetTransformerUsage_ScopedToTheAccount(t *testing.T) {
	accountId := uuid.NewString()
	enforcer := userdata.NewMockEntityEnforcer(t)
	enforcer.On("EnforceJob", mock.Anything, mock.Anything, rbac.JobAction_View).Return(nil)
	users := userdata.NewMockInterface(t)
	users.On("GetUser", mock.Anything).Return(&userdata.User{EntityEnforcer: enforcer}, nil)

	querier := db_queries.NewMockQuerier(t)
	accountUuid, err := husonymdb.ToUuid(accountId)
	require.NoError(t, err)
	job := pgUuid(t, uuid.NewString())
	job.Name = "billing"
	job.Mappings = []*pg_models.JobMapping{mapping(t, "public", "users", "email", emailConfig)}
	querier.On("GetJobsByAccount", mock.Anything, mock.Anything, accountUuid).Return([]db_queries.HusonymApiJob{job}, nil)

	svc := New(&Config{}, husonymdb.New(husonymdb.NewMockDBTX(t), querier), nil, users, noLicense{})
	resp, err := svc.GetTransformerUsage(context.Background(), connect.NewRequest(
		&mgmtv1alpha1.GetTransformerUsageRequest{AccountId: accountId},
	))
	require.NoError(t, err)
	require.Len(t, resp.Msg.GetUsages(), 1)
	require.Equal(t, "billing", resp.Msg.GetUsages()[0].GetJobs()[0].GetJobName())
}

var errNoView = errors.New("test: cannot view jobs")

func Test_GetTransformerUsage_RefusedWithoutView(t *testing.T) {
	enforcer := userdata.NewMockEntityEnforcer(t)
	enforcer.On("EnforceJob", mock.Anything, mock.Anything, rbac.JobAction_View).Return(errNoView)
	users := userdata.NewMockInterface(t)
	users.On("GetUser", mock.Anything).Return(&userdata.User{EntityEnforcer: enforcer}, nil)
	querier := db_queries.NewMockQuerier(t)

	svc := New(&Config{}, husonymdb.New(husonymdb.NewMockDBTX(t), querier), nil, users, noLicense{})
	_, err := svc.GetTransformerUsage(context.Background(), connect.NewRequest(
		&mgmtv1alpha1.GetTransformerUsageRequest{AccountId: uuid.NewString()},
	))
	require.ErrorIs(t, err, errNoView)
	querier.AssertNotCalled(t, "GetJobsByAccount", mock.Anything, mock.Anything, mock.Anything)
}
