package job

import (
	"fmt"
	"slices"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/internal/compose"
)

// ComposedRead is a column a composed column reads that the composed value cannot trust: one the
// table's mapping does not have, or one it copies as it is.
type ComposedRead struct {
	// Column is the composed column.
	Column string
	// Read is the column it reads.
	Read string
	// Missing is set when the mapping of the table has no such column: the value cannot be
	// computed. Unset, the column is copied as it is (passthrough), and its source value ends
	// up in the composed one.
	Missing bool
}

// ComposedReads lists, for the columns of one table composed from others, the columns they read
// that are missing from the table's mapping or copied as they are. transformers maps each column
// of the table's mapping to its transformer config, user-defined ones resolved when the caller
// can resolve them.
func ComposedReads(transformers map[string]*mgmtv1alpha1.TransformerConfig) []ComposedRead {
	var reads []ComposedRead
	columns := make([]string, 0, len(transformers))
	for column := range transformers {
		columns = append(columns, column)
	}
	slices.Sort(columns)
	for _, column := range columns {
		cfg := transformers[column].GetComposeColumnsConfig()
		if cfg == nil {
			continue
		}
		for _, read := range compose.Columns(cfg) {
			readCfg, ok := transformers[read]
			switch {
			case !ok || read == column:
				reads = append(reads, ComposedRead{Column: column, Read: read, Missing: true})
			case readCfg.GetPassthroughConfig() != nil:
				reads = append(reads, ComposedRead{Column: column, Read: read})
			}
		}
	}
	return reads
}

// Message tells what the read does to the composed column, naming the columns only.
func (r ComposedRead) Message(table string) string {
	if r.Missing {
		if r.Read == r.Column {
			return fmt.Sprintf("%s.%s is composed from itself", table, r.Column)
		}
		return fmt.Sprintf("%s.%s is composed from %s, which the mapping of the table does not have: "+
			"map %s, or remove it from the template", table, r.Column, r.Read, r.Read)
	}
	return fmt.Sprintf("%s.%s is composed from %s, which is copied as it is (passthrough): "+
		"the value carries the source's %s", table, r.Column, r.Read, r.Read)
}

// ValidateComposedColumns refuses a column composed from a column the mapping of its table does
// not have, and warns of one composed from a column copied as it is: the value would carry the
// source's. Only a warning, as a person may compose from a column that holds nothing personal.
func (j *JobMappingsValidator) ValidateComposedColumns() {
	for table, mappings := range j.jobMappings {
		transformers := make(map[string]*mgmtv1alpha1.TransformerConfig, len(mappings))
		for column, m := range mappings {
			transformers[column] = m.GetTransformer().GetConfig()
		}
		for _, r := range ComposedReads(transformers) {
			if r.Missing {
				j.addColumnError(table, r.Column, r.Message(table),
					mgmtv1alpha1.ColumnError_COLUMN_ERROR_CODE_COMPOSED_FROM_MISSING_COLUMN)
				continue
			}
			j.addColumnWarning(table, r.Column, r.Message(table),
				mgmtv1alpha1.ColumnWarning_COLUMN_WARNING_CODE_COMPOSED_FROM_PASSTHROUGH)
		}
	}
}
