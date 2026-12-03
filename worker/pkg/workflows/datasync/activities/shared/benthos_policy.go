package shared

import (
	"context"
	"fmt"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	javascript_userland "github.com/fishtre-compagnie/husonym/internal/javascript/userland"
)

// UserDefinedTransformerResolver gives the configuration a user-defined transformer
// stands for. Declared here rather than taken from the transformer executor, which would
// pull every transformer into a package the whole workflow imports.
type UserDefinedTransformerResolver interface {
	GetUserDefinedTransformer(ctx context.Context, id string) (*mgmtv1alpha1.TransformerConfig, error)
}

// EngineUnsupportedError says the engine of a run cannot run what the job asks of it: the
// job, not the run, has to change. Any other error of AthanorRuns and BenthosRuns is one of
// finding out.
type EngineUnsupportedError struct {
	reason string
}

func (e *EngineUnsupportedError) Error() string { return e.reason }

// BenthosRuns tells whether Benthos can run the JavaScript rules of a job, user-defined
// transformers included. The deterministic functions offered to rules (pseudo.*) derive
// from the consistency scope of Athanor, which Benthos does not have: the run is stopped
// at its start, naming the column, rather than on its first row, which Benthos retries
// until its activity times out.
func BenthosRuns(ctx context.Context, job *mgmtv1alpha1.Job, resolver UserDefinedTransformerResolver) error {
	for _, mapping := range job.GetMappings() {
		cfg := mapping.GetTransformer().GetConfig()
		if udt := cfg.GetUserDefinedTransformerConfig(); udt != nil {
			resolved, err := resolver.GetUserDefinedTransformer(ctx, udt.GetId())
			if err != nil {
				return fmt.Errorf("resolving the transformer of %s.%s.%s: %w",
					mapping.GetSchema(), mapping.GetTable(), mapping.GetColumn(), err)
			}
			cfg = resolved
		}
		if cfg.GetComposeColumnsConfig() != nil {
			return &EngineUnsupportedError{fmt.Sprintf(
				"benthos cannot compose %s.%s.%s from other columns: run the job with athanor",
				mapping.GetSchema(), mapping.GetTable(), mapping.GetColumn())}
		}
		code := cfg.GetTransformJavascriptConfig().GetCode()
		if code == "" {
			code = cfg.GetGenerateJavascriptConfig().GetCode()
		}
		if code == "" {
			continue
		}
		analysis, err := javascript_userland.Analyze(code)
		if err != nil {
			continue // code that does not compile fails its table, as it always did
		}
		if analysis.UsesPseudo {
			return &EngineUnsupportedError{fmt.Sprintf(
				"benthos cannot run the pseudo functions of the rule of %s.%s.%s: run the job with athanor",
				mapping.GetSchema(), mapping.GetTable(), mapping.GetColumn())}
		}
	}
	return nil
}
