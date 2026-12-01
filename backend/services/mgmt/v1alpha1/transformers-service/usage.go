package v1alpha1_transformersservice

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"connectrpc.com/connect"
	db_queries "github.com/fishtre-compagnie/husonym/backend/gen/go/db"
	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/backend/internal/userdata"
	"github.com/fishtre-compagnie/husonym/internal/husonymdb"
	job_util "github.com/fishtre-compagnie/husonym/internal/job"
	"github.com/fishtre-compagnie/husonym/internal/rbac"
	"github.com/fishtre-compagnie/husonym/internal/transformers/catalog"
)

// GetTransformerUsage tells, for each transformer the mappings of the account's jobs run,
// the jobs and the columns that run it. Only the jobs of the account are read.
func (s *Service) GetTransformerUsage(
	ctx context.Context,
	req *connect.Request[mgmtv1alpha1.GetTransformerUsageRequest],
) (*connect.Response[mgmtv1alpha1.GetTransformerUsageResponse], error) {
	user, err := s.userdataclient.GetUser(ctx)
	if err != nil {
		return nil, err
	}
	err = user.EnforceJob(ctx, userdata.NewWildcardDomainEntity(req.Msg.GetAccountId()), rbac.JobAction_View)
	if err != nil {
		return nil, err
	}
	accountUuid, err := husonymdb.ToUuid(req.Msg.GetAccountId())
	if err != nil {
		return nil, err
	}

	jobs, err := s.db.Q.GetJobsByAccount(ctx, s.db.Db, accountUuid)
	if err != nil && !husonymdb.IsNoRows(err) {
		return nil, fmt.Errorf("unable to get jobs by account: %w", err)
	}
	usages, err := transformerUsage(jobs)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&mgmtv1alpha1.GetTransformerUsageResponse{Usages: usages}), nil
}

// usageKey names a transformer a mapping runs: a system source, or a user-defined id.
type usageKey struct {
	source        mgmtv1alpha1.TransformerSource
	userDefinedID string
}

func (k usageKey) ref() *mgmtv1alpha1.TransformerRef {
	if k.userDefinedID != "" {
		return &mgmtv1alpha1.TransformerRef{
			Transformer: &mgmtv1alpha1.TransformerRef_UserDefinedTransformerId{UserDefinedTransformerId: k.userDefinedID},
		}
	}
	return &mgmtv1alpha1.TransformerRef{
		Transformer: &mgmtv1alpha1.TransformerRef_SystemSource{SystemSource: k.source},
	}
}

// transformerUsage gathers the transformers the mappings of jobs run: a mapping runs its
// transformer, and the ones the anonymizers of a TransformPiiText hand the PII it finds to.
// The system transformers come first, in the order of their sources, then the user-defined
// ones by id; the jobs of each by name, then id; the columns of each in the order of the
// job's mappings, each once.
func transformerUsage(jobs []db_queries.HusonymApiJob) ([]*mgmtv1alpha1.TransformerUsage, error) {
	type jobColumns struct {
		job     *mgmtv1alpha1.TransformerUsageJob
		columns map[string]bool
	}
	byTransformer := map[usageKey]map[string]*jobColumns{}

	for i := range jobs {
		job := &jobs[i]
		jobID := husonymdb.UUIDString(job.ID)
		for _, mapping := range job.Mappings {
			if mapping == nil {
				continue
			}
			dto, err := mapping.ToDto()
			if err != nil {
				return nil, fmt.Errorf("unable to read a mapping of job %s: %w", jobID, err)
			}
			column := &mgmtv1alpha1.TransformerColumnRef{
				Schema: dto.GetSchema(), Table: dto.GetTable(), Column: dto.GetColumn(),
			}
			columnKey := column.GetSchema() + "." + column.GetTable() + "." + column.GetColumn()
			for _, run := range job_util.TransformerConfigsRun(dto.GetTransformer().GetConfig()) {
				key, ok := usageKeyOf(run)
				if !ok {
					continue
				}
				usedBy, ok := byTransformer[key]
				if !ok {
					usedBy = map[string]*jobColumns{}
					byTransformer[key] = usedBy
				}
				entry, ok := usedBy[jobID]
				if !ok {
					entry = &jobColumns{
						job:     &mgmtv1alpha1.TransformerUsageJob{JobId: jobID, JobName: job.Name},
						columns: map[string]bool{},
					}
					usedBy[jobID] = entry
				}
				if !entry.columns[columnKey] {
					entry.columns[columnKey] = true
					entry.job.Columns = append(entry.job.Columns, column)
				}
			}
		}
	}

	keys := make([]usageKey, 0, len(byTransformer))
	for key := range byTransformer {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b usageKey) int {
		// A system transformer has no id: "" sorts first.
		return cmp.Or(cmp.Compare(a.userDefinedID, b.userDefinedID), cmp.Compare(a.source, b.source))
	})
	usages := make([]*mgmtv1alpha1.TransformerUsage, 0, len(keys))
	for _, key := range keys {
		usage := &mgmtv1alpha1.TransformerUsage{Transformer: key.ref()}
		for _, entry := range byTransformer[key] {
			usage.Jobs = append(usage.Jobs, entry.job)
		}
		slices.SortFunc(usage.Jobs, func(a, b *mgmtv1alpha1.TransformerUsageJob) int {
			return cmp.Or(cmp.Compare(a.GetJobName(), b.GetJobName()), cmp.Compare(a.GetJobId(), b.GetJobId()))
		})
		usages = append(usages, usage)
	}
	return usages, nil
}

// usageKeyOf names the transformer a config runs, false for a config of none.
func usageKeyOf(config *mgmtv1alpha1.TransformerConfig) (usageKey, bool) {
	if userDefined := config.GetUserDefinedTransformerConfig(); userDefined != nil {
		return usageKey{userDefinedID: userDefined.GetId()}, userDefined.GetId() != ""
	}
	source, ok := catalog.SourceOf(config)
	return usageKey{source: source}, ok
}
