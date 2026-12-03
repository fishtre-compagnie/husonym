package v1alpha1_connectiondataservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"connectrpc.com/connect"
	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	logger_interceptor "github.com/fishtre-compagnie/husonym/backend/internal/connect/interceptors/logger"
	"github.com/fishtre-compagnie/husonym/backend/internal/userdata"
	"github.com/fishtre-compagnie/husonym/backend/pkg/transformercaps"
	"github.com/fishtre-compagnie/husonym/internal/compose"
	job_util "github.com/fishtre-compagnie/husonym/internal/job"
	jsonanonymizer "github.com/fishtre-compagnie/husonym/internal/json-anonymizer"
	"github.com/fishtre-compagnie/husonym/internal/license"
	"github.com/fishtre-compagnie/husonym/internal/transformers/catalog"
	"github.com/fishtre-compagnie/husonym/worker/pkg/benthos/transformer_executor"
)

const (
	defaultPreviewLimit = 20
	// Lower than the plain sample: every value goes through the transformer.
	maxPreviewLimit = 50
)

// PreviewColumnTransformer shows what a transformer would make of a column's values, before
// anybody maps the column with it or accepts that it stays as it is.
//
// The server reads the values itself. Taking them from the caller would make this an unmetered
// copy of AnonymizeMany — which is licensed, refused to personal accounts and counted against the
// account's record quota — able to anonymize anything, twenty-five values at a time. Reading a
// column of a connection the caller can already open, capped like the plain sample, keeps it what
// it is for: a look at a real column.
//
// It runs the transformer the way it would run for real: a javascript rule through the rule
// trial, which uses the engine's runner, and any other transformer through the anonymizer
// AnonymizeMany uses, Presidio-backed ones included. A user-defined transformer is resolved first,
// so it takes the path of what it actually is.
func (s *Service) PreviewColumnTransformer(
	ctx context.Context,
	req *connect.Request[mgmtv1alpha1.PreviewColumnTransformerRequest],
) (*connect.Response[mgmtv1alpha1.PreviewColumnTransformerResponse], error) {
	logger := logger_interceptor.GetLoggerFromContextOrDefault(ctx)

	connection, err := s.getConnection(ctx, req.Msg.GetConnectionId())
	if err != nil {
		return nil, err
	}
	// The preview executes the transformer it is given. JavaScript and a user-defined transformer,
	// themselves or among the anonymizers of a PII text, are custom_transformers: without the
	// feature the preview is refused before the transformer is even resolved, as the anonymization
	// API refuses a request that carries one.
	composed := req.Msg.GetTransformer().GetComposeColumnsConfig()
	readTransformers := composedReadTransformers(composed, req.Msg.GetRowTransformers())
	runsCustom := job_util.RunsCustomTransformer(req.Msg.GetTransformer())
	for _, t := range readTransformers {
		runsCustom = runsCustom || job_util.RunsCustomTransformer(t)
	}
	if runsCustom {
		if err := userdata.FeatureRefusal(
			s.transformers.License, connection.GetAccountId(), license.FeatureCustomTransformers,
		); err != nil {
			return nil, err
		}
	}
	// The transformer is resolved before the source is read: what it turns out to be decides how
	// many rows the preview may show. A user-defined one is taken from the connection's account.
	userDefinedTransformers := transformer_executor.NewUserDefinedTransformerResolver(
		s.transformers.Client,
		connection.GetAccountId(),
	)
	config, err := resolveTransformer(ctx, userDefinedTransformers, req.Msg.GetTransformer())
	if err != nil {
		return nil, err
	}
	if err := s.refusePiiTextPreview(connection.GetAccountId(), config); err != nil {
		return nil, err
	}
	// A javascript rule is shown over one trial, and a trial takes at most maxJavascriptTrialRows
	// rows. Reading more would leave the extra rows out of the answer and count the distinct
	// values over a sample the caller never sees.
	var maxRows uint32 = maxPreviewLimit
	if isJavascriptRule(config) {
		maxRows = maxJavascriptTrialRows
	}
	// A composed column runs the transformers of the columns it reads: a javascript rule among
	// them is tried on one trial too.
	for _, t := range readTransformers {
		resolved, err := resolveTransformer(ctx, userDefinedTransformers, t)
		if err != nil {
			return nil, err
		}
		if isJavascriptRule(resolved) {
			maxRows = maxJavascriptTrialRows
		}
	}

	sampled, err := s.sampleRows(
		ctx,
		connection,
		req.Msg.GetSchema(),
		req.Msg.GetTable(),
		clampLimit(req.Msg.GetLimit(), defaultPreviewLimit, maxRows),
	)
	if err != nil {
		return nil, err
	}
	if composed := config.GetComposeColumnsConfig(); composed != nil {
		resp, err := s.previewComposed(ctx, sampled, req.Msg.GetColumn(), composed, readTransformers, userDefinedTransformers, logger)
		if err != nil {
			return nil, err
		}
		resp.GuaranteesUnique = guaranteesUnique(config)
		return connect.NewResponse(resp), nil
	}
	raws, err := columnValues(sampled.rows, req.Msg.GetSchema(), req.Msg.GetTable(), req.Msg.GetColumn())
	if err != nil {
		return nil, err
	}

	// A javascript rule goes through the trial a rule's author uses, which runs it with the
	// engine's own runner. The anonymizer below would hand it Benthos' structured values, where
	// a number arrives as a string-like object: `value + 1` would read "281" here and 29 in the
	// run, and a preview that shows something else than the run is worse than none.
	if isJavascriptRule(config) {
		resp := s.previewJavascript(ctx, sampled, req.Msg.GetColumn(), raws, config)
		resp.GuaranteesUnique = guaranteesUnique(config)
		return connect.NewResponse(resp), nil
	}

	resp, err := s.previewAnonymized(ctx, connection.GetAccountId(), raws, config, userDefinedTransformers, logger)
	if err != nil {
		return nil, err
	}
	resp.GuaranteesUnique = guaranteesUnique(config)
	return connect.NewResponse(resp), nil
}

// refusePiiTextPreview refuses the preview of a PII text that the license does not let run. A
// deployment without the engine is another cause, which the anonymizer tells in its own words.
func (s *Service) refusePiiTextPreview(accountId string, resolved *mgmtv1alpha1.TransformerConfig) error {
	if s.transformers.PiiText == nil || resolved.GetTransformPiiTextConfig() == nil {
		return nil
	}
	return userdata.FeatureRefusal(s.transformers.License, accountId, license.FeaturePiiText)
}

// previewAnonymized runs the sampled values through the anonymizer AnonymizeMany uses.
//
// TransformPiiText is enabled only under a license that includes pii_text, read here on every
// preview; the handler has already refused, naming the feature, a preview that the license does
// not allow. Without Presidio it is not enabled either, which the anonymizer says. Every other
// transformer runs the same either way. A preview belongs to no run: the hashes it shows are
// computed under the key the process keeps for the account, and are not those a run writes.
func (s *Service) previewAnonymized(
	ctx context.Context,
	accountId string,
	raws []any,
	config *mgmtv1alpha1.TransformerConfig,
	userDefinedTransformers transformer_executor.UserDefinedTransformerResolver,
	logger *slog.Logger,
) (*mgmtv1alpha1.PreviewColumnTransformerResponse, error) {
	anonymizer, err := jsonanonymizer.NewAnonymizer(
		ctx,
		jsonanonymizer.WithTransformerMappings([]*mgmtv1alpha1.TransformerMapping{{
			Expression:  ".value",
			Transformer: config,
		}}),
		jsonanonymizer.WithPiiText(
			s.transformers.PiiText,
			s.transformers.PiiText != nil && s.transformers.License.HasFeature(license.FeaturePiiText),
			s.transformers.PiiText.AccountHashKey(accountId),
		),
		jsonanonymizer.WithUserDefinedTransformerResolver(userDefinedTransformers),
		jsonanonymizer.WithLogger(logger),
	)
	if err != nil {
		// The transformer itself cannot be built — a bad configuration, not a bad value.
		return nil, connect.NewError(
			connect.CodeInvalidArgument,
			fmt.Errorf("unable to build the transformer: %w", err),
		)
	}

	return previewValues(raws, func(raw any) (any, error) {
		return transformValue(anonymizer, raw)
	}), nil
}

// transformValue runs one value through the anonymizer, wrapped the way the anonymizer takes it.
func transformValue(anonymizer *jsonanonymizer.JsonAnonymizer, raw any) (any, error) {
	in, err := json.Marshal(map[string]any{"value": raw})
	if err != nil {
		return nil, fmt.Errorf("unable to hand the value to the transformer: %w", err)
	}
	out, err := anonymizer.AnonymizeJSONObject(string(in))
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		return nil, fmt.Errorf("unable to read the transformer's output: %w", err)
	}
	return doc["value"], nil
}

// previewValues pairs every sampled value with what transform made of it, and counts the distinct
// values on both sides.
//
// A value the transformer fails on is reported against that value and does not stop the others:
// a preview that gave up at the first bad row would hide how many rows are bad.
func previewValues(
	raws []any,
	transform func(any) (any, error),
) *mgmtv1alpha1.PreviewColumnTransformerResponse {
	resp := &mgmtv1alpha1.PreviewColumnTransformerResponse{
		Values: make([]*mgmtv1alpha1.ColumnTransformerPreview, 0, len(raws)),
	}
	inputs := map[string]struct{}{}
	outputs := map[string]struct{}{}

	for _, raw := range raws {
		row := &mgmtv1alpha1.ColumnTransformerPreview{Input: toSampleValue(raw)}
		if raw != nil {
			inputs[valueToText(raw)] = struct{}{}
		}

		transformed, err := transform(raw)
		if err != nil {
			message := err.Error()
			row.Error = &message
		} else {
			row.Output = toSampleValue(transformed)
			if transformed != nil {
				outputs[valueToText(transformed)] = struct{}{}
			}
		}
		resp.Values = append(resp.Values, row)
	}

	// Both counts are at most the number of sampled rows, which clampLimit holds under
	// maxPreviewLimit.
	resp.DistinctInputs = uint32(len(inputs))   //nolint:gosec // at most maxPreviewLimit
	resp.DistinctOutputs = uint32(len(outputs)) //nolint:gosec // at most maxPreviewLimit
	return resp
}

// guaranteesUnique tells whether a transformer, with its options, gives distinct outputs for
// distinct inputs: GenerateEmail in its uuid mode does, its default mode does not. The answer
// comes from the capabilities the suggestions rank with, so that the two never disagree.
func guaranteesUnique(config *mgmtv1alpha1.TransformerConfig) bool {
	source, ok := catalog.SourceOf(config)
	if !ok {
		return false
	}
	capability, ok := transformercaps.ForConfig(source, config)
	return ok && capability.Unique
}

// resolveTransformer replaces a reference to a user-defined transformer by its configuration, so
// the preview can tell what kind of transformer it is actually running.
func resolveTransformer(
	ctx context.Context,
	userDefinedTransformers transformer_executor.UserDefinedTransformerResolver,
	config *mgmtv1alpha1.TransformerConfig,
) (*mgmtv1alpha1.TransformerConfig, error) {
	userDefined := config.GetUserDefinedTransformerConfig()
	if userDefined == nil {
		return config, nil
	}
	return userDefinedTransformers.GetUserDefinedTransformer(ctx, userDefined.GetId())
}

func isJavascriptRule(config *mgmtv1alpha1.TransformerConfig) bool {
	return config.GetTransformJavascriptConfig() != nil || config.GetGenerateJavascriptConfig() != nil
}

// maxJavascriptTrialRows is the most rows TryJavascriptRules takes in one trial.
const maxJavascriptTrialRows = 20

// previewTrialBudget is all the time a preview may spend at the rule trial: five seconds waiting
// for its turn, then the ten a trial may take (tryTimeLimit, in the transformers service).
//
// Trials run one at a time in the API process and nothing bounds the queue. A preview is a
// passive look at a column, opened by anybody scrolling a review, where a trial is somebody
// writing a rule: the preview gives up its place rather than making that person wait behind it.
const previewTrialBudget = 15 * time.Second

// previewJavascript tries the rule on the sampled rows, all in one trial.
//
// One trial, never several: each trial draws its own consistency key, so the deterministic
// pseudo functions agree within a trial and not across two. Split over several trials, the same
// value could come out two different ways in the same preview, and the one property that keeps a
// foreign key on its parent — same input, same output — could not be seen. That is also why the
// sample is capped at what one trial takes.
//
// The price is the run's own: a trial stops at the first row a rule fails on and hands back
// nothing else. The failing value gets the message; the others say they were not tried, rather
// than the preview inventing what they would have been.
//
// The whole row goes in, since a rule may read the row's other columns; only the reviewed column
// comes out.
func (s *Service) previewJavascript(
	ctx context.Context,
	sampled *sampledTable,
	column string,
	raws []any,
	config *mgmtv1alpha1.TransformerConfig,
) *mgmtv1alpha1.PreviewColumnTransformerResponse {
	if len(raws) > maxJavascriptTrialRows {
		raws = raws[:maxJavascriptTrialRows]
	}
	rows := make([]string, 0, len(raws))
	for _, row := range sampled.rows[:len(raws)] {
		bits, err := json.Marshal(row)
		if err != nil {
			return failAll(raws, fmt.Errorf("unable to hand the row to the rule: %w", err))
		}
		rows = append(rows, string(bits))
	}
	if len(rows) == 0 {
		return previewValues(raws, func(any) (any, error) { return nil, nil })
	}

	trialCtx, cancel := context.WithTimeout(ctx, previewTrialBudget)
	defer cancel()
	resp, err := s.transformers.Client.TryJavascriptRules(
		trialCtx,
		connect.NewRequest(&mgmtv1alpha1.TryJavascriptRulesRequest{
			AccountId: sampled.accountId,
			Rules:     []*mgmtv1alpha1.JavascriptRule{{Column: column, Transformer: config}},
			Rows:      rows,
		}),
	)
	if err != nil {
		if ctx.Err() == nil && trialCtx.Err() != nil {
			return failAll(raws, errors.New(
				"the rule trial is busy with other rules: open the preview again in a moment",
			))
		}
		return failAll(raws, err)
	}

	failure := resp.Msg.GetFailure()
	index := 0
	return previewValues(raws, func(any) (any, error) {
		i := index
		index++
		if failure != nil {
			if uint32(i) == failure.GetRow() { //nolint:gosec // an index among at most 20 rows
				return nil, errors.New(failure.GetMessage())
			}
			return nil, errors.New("not tried: the rule stopped at the first row it failed on, as a run does")
		}
		if i >= len(resp.Msg.GetRows()) {
			return nil, fmt.Errorf("the rule returned %d rows for %d", len(resp.Msg.GetRows()), len(rows))
		}
		return columnOf(resp.Msg.GetRows()[i], column)
	})
}

// failAll reports the same error against every value.
func failAll(raws []any, err error) *mgmtv1alpha1.PreviewColumnTransformerResponse {
	return previewValues(raws, func(any) (any, error) { return nil, err })
}

// columnOf reads one column of a row the trial returned, integers kept exact.
func columnOf(rowJson, column string) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(rowJson))
	decoder.UseNumber()
	var row map[string]any
	if err := decoder.Decode(&row); err != nil {
		return nil, fmt.Errorf("unable to read the rule's output: %w", err)
	}
	return row[column], nil
}

// composedReadTransformers keeps, of the transformers sent for the other columns, those of the
// columns a composed value reads: the preview runs nothing else.
func composedReadTransformers(
	composed *mgmtv1alpha1.ComposeColumns,
	rowTransformers map[string]*mgmtv1alpha1.TransformerConfig,
) map[string]*mgmtv1alpha1.TransformerConfig {
	reads := map[string]*mgmtv1alpha1.TransformerConfig{}
	for _, column := range compose.Columns(composed) {
		if t, ok := rowTransformers[column]; ok && t != nil {
			reads[column] = t
		}
	}
	return reads
}
