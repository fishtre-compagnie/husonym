package compose

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"sync"
)

// Store records the values already given to a column, as fingerprints, with the row each was
// given to. It outlives a page: a run writes a table page after page, each in its own activity,
// and a value given on the first page must stay taken on the last.
type Store interface {
	// Lookup returns the owner recorded for each fingerprint, nil when none is.
	Lookup(ctx context.Context, fingerprints []string) ([][]byte, error)
	// Publish records owners under fingerprints.
	Publish(ctx context.Context, owners map[string][]byte) error
}

// MemoryStore is a Store held in memory: for a preview, or a run without Redis, where it keeps
// values distinct within what one process writes.
type MemoryStore struct {
	mu     sync.Mutex
	owners map[string][]byte
}

func NewMemoryStore() *MemoryStore { return &MemoryStore{owners: map[string][]byte{}} }

func (m *MemoryStore) Lookup(_ context.Context, fingerprints []string) ([][]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([][]byte, len(fingerprints))
	for i, f := range fingerprints {
		out[i] = m.owners[f]
	}
	return out, nil
}

func (m *MemoryStore) Publish(_ context.Context, owners map[string][]byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for f, o := range owners {
		m.owners[f] = o
	}
	return nil
}

// maxAttempts bounds the suffixes tried for one row. Each attempt draws a new suffix, longer
// every two attempts: running out means the column holds far more rows than its template has
// distinct values, which no suffix length fixes in a few tries.
const maxAttempts = 8

// Distinct makes the values of a batch distinct from one another and from every value the store
// already records for another row: a row whose value is taken gets a suffix drawn from its key.
// A row finding its own value recorded keeps it — a page written again after a failed attempt
// gives each row what it gave it the first time. NULL values are left alone; values holds
// strings or nil, keys the key of each row.
func Distinct(ctx context.Context, store Store, secret []byte, values []any, keys [][]byte) error {
	if len(values) != len(keys) {
		return fmt.Errorf("compose: %d values for %d keys", len(values), len(keys))
	}
	candidates := make([]string, len(values))
	var pending []int
	for i, v := range values {
		if s, ok := v.(string); ok {
			candidates[i] = s
			pending = append(pending, i)
		}
	}
	owner := func(i int) []byte { return []byte(hex.EncodeToString(keys[i][:min(len(keys[i]), 16)])) }
	accepted := map[string][]byte{}
	for attempt := 0; len(pending) > 0; attempt++ {
		if attempt == maxAttempts {
			return fmt.Errorf("compose: %d rows still share a value after %d suffixes: the template "+
				"gives too few distinct values for this table", len(pending), maxAttempts)
		}
		fingerprints := make([]string, len(pending))
		for j, i := range pending {
			fingerprints[j] = Fingerprint(secret, candidates[i])
		}
		owners, err := store.Lookup(ctx, fingerprints)
		if err != nil {
			return fmt.Errorf("compose: reading the values already given: %w", err)
		}
		var next []int
		for j, i := range pending {
			fp, mine := fingerprints[j], owner(i)
			taken := owners[j] != nil && !bytes.Equal(owners[j], mine)
			if prev, ok := accepted[fp]; ok && !bytes.Equal(prev, mine) {
				taken = true
			}
			if taken {
				candidates[i] = WithSuffix(values[i].(string), keys[i], attempt)
				next = append(next, i)
				continue
			}
			accepted[fp] = mine
		}
		pending = next
	}
	if len(accepted) > 0 {
		if err := store.Publish(ctx, accepted); err != nil {
			return fmt.Errorf("compose: recording the values given: %w", err)
		}
	}
	for i, v := range values {
		if _, ok := v.(string); ok {
			values[i] = candidates[i]
		}
	}
	return nil
}
