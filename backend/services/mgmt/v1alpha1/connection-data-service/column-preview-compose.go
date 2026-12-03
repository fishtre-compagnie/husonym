package v1alpha1_connectiondataservice

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"connectrpc.com/connect"
	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/internal/compose"
	"github.com/fishtre-compagnie/husonym/worker/pkg/benthos/transformer_executor"
)

// previewSecret is the key a preview draws row keys and suffixes under. It is the process's own,
// drawn at start: a preview belongs to no run, and shows the shape of a suffix, not the one a run
// writes.
var previewSecret = func() []byte {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	return key
}()

// readColumn is a column a composed value reads, on the sampled rows.
type readColumn struct {
	column string
	// values is what the column's transformer made of each sampled row, as the composed value
	// reads it; errs, why it could not, row by row.
	values []any
	errs   []error
	// previews pairs each source value with its transformed one, for the response.
	previews []*mgmtv1alpha1.ColumnTransformerPreview
}

// previewComposed shows a composed column on the sampled rows: each column it reads is run
// through the transformer the mapping gives it — the one the caller sent — and the value is
// composed from what they made, as a run composes it once they ran.
func (s *Service) previewComposed(
	ctx context.Context,
	sampled *sampledTable,
	column string,
	config *mgmtv1alpha1.ComposeColumns,
	rowTransformers map[string]*mgmtv1alpha1.TransformerConfig,
	userDefinedTransformers transformer_executor.UserDefinedTransformerResolver,
	logger *slog.Logger,
) (*mgmtv1alpha1.PreviewColumnTransformerResponse, error) {
	composer, err := compose.New(config)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if len(sampled.rows) == 0 {
		return &mgmtv1alpha1.PreviewColumnTransformerResponse{}, nil
	}

	reads := make(map[string]*readColumn, len(composer.Columns()))
	for _, name := range composer.Columns() {
		if name == column {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("the column %q is composed from itself", column))
		}
		raws := make([]any, len(sampled.rows))
		for i, row := range sampled.rows {
			raw, ok := row[name]
			if !ok {
				return nil, connect.NewError(connect.CodeNotFound,
					fmt.Errorf("the column %q the template reads is not in the table", name))
			}
			raws[i] = raw
		}
		read, err := s.previewRead(ctx, sampled, name, raws, rowTransformers[name], userDefinedTransformers, logger)
		if err != nil {
			return nil, err
		}
		reads[name] = read
	}

	values := make([]any, len(sampled.rows))
	errs := make([]error, len(sampled.rows))
	keys := make([][]byte, len(sampled.rows))
	for i, row := range sampled.rows {
		keys[i] = compose.RowKey(previewSecret, rowValues(row, column))
		for _, name := range composer.Columns() {
			if err := reads[name].errs[i]; err != nil {
				errs[i] = fmt.Errorf("%s: %w", name, err)
			}
		}
		if errs[i] != nil {
			continue
		}
		values[i], errs[i] = composer.Compose(func(name string) (any, bool) {
			read, ok := reads[name]
			if !ok {
				return nil, false
			}
			return read.values[i], true
		}, keys[i])
	}
	if composer.Unique() {
		if err := compose.Distinct(ctx, compose.NewMemoryStore(), previewSecret, values, keys); err != nil {
			for i := range errs {
				if errs[i] == nil {
					errs[i] = err
				}
			}
		}
	}

	index := 0
	resp := previewValues(columnOrNil(sampled.rows, column), func(any) (any, error) {
		i := index
		index++
		return values[i], errs[i]
	})
	for i, preview := range resp.GetValues() {
		for _, name := range composer.Columns() {
			p := reads[name].previews[i]
			preview.Reads = append(preview.Reads, &mgmtv1alpha1.ColumnReadPreview{
				Column: name, Input: p.GetInput(), Output: p.Output,
			})
		}
	}
	return resp, nil
}

// previewRead runs one column a composed value reads through its own transformer. Left out of
// the mapping sent, or copied as it is, the column is read as the source holds it — which is
// what a run would write into the composed value.
func (s *Service) previewRead(
	ctx context.Context,
	sampled *sampledTable,
	column string,
	raws []any,
	config *mgmtv1alpha1.TransformerConfig,
	userDefinedTransformers transformer_executor.UserDefinedTransformerResolver,
	logger *slog.Logger,
) (*readColumn, error) {
	read := &readColumn{column: column, values: make([]any, len(raws)), errs: make([]error, len(raws))}
	var resp *mgmtv1alpha1.PreviewColumnTransformerResponse
	resolved := config
	if config != nil {
		var err error
		resolved, err = resolveTransformer(ctx, userDefinedTransformers, config)
		if err != nil {
			return nil, err
		}
		if err := s.refusePiiTextPreview(sampled.accountId, resolved); err != nil {
			return nil, err
		}
	}
	switch {
	case resolved == nil || resolved.GetPassthroughConfig() != nil:
		resp = previewValues(raws, func(raw any) (any, error) { return raw, nil })
	case resolved.GetComposeColumnsConfig() != nil:
		resp = failAll(raws, errors.New("a column composed from a composed column is not previewed"))
	case isJavascriptRule(resolved):
		resp = s.previewJavascript(ctx, sampled, column, raws, resolved)
	default:
		var err error
		resp, err = s.previewAnonymized(ctx, sampled.accountId, raws, resolved, userDefinedTransformers, logger)
		if err != nil {
			return nil, err
		}
	}
	read.previews = resp.GetValues()
	for i, p := range read.previews {
		switch {
		case p.Error != nil:
			read.errs[i] = errors.New(p.GetError())
		case p.GetOutput().GetIsNull():
			read.values[i] = nil
		default:
			read.values[i] = p.GetOutput().GetValue()
		}
	}
	return read, nil
}

// rowValues are the values of a sampled row but the composed column's, in the order of their
// names: what a preview draws a row's key from.
func rowValues(row map[string]any, composed string) []any {
	names := make([]string, 0, len(row))
	for name := range row {
		if name != composed {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	values := make([]any, len(names))
	for i, name := range names {
		values[i] = row[name]
	}
	return values
}

// columnOrNil reads a column of the sampled rows, nil where a row lacks it.
func columnOrNil(rows []map[string]any, column string) []any {
	values := make([]any, len(rows))
	for i, row := range rows {
		values[i] = row[column]
	}
	return values
}
