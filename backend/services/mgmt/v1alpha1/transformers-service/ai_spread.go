package v1alpha1_transformersservice

import (
	"context"
	"fmt"
	"slices"
	"unicode"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/worker/pkg/athanor/runner"
)

const (
	checkSpread = "spread"

	// spreadInputs is how many distinct invented values the spread is measured on.
	spreadInputs = 1000
	// spreadMinDistinct is the fewest distinct outputs those values must give: a list of a
	// handful of cities would put a whole table in the same few.
	spreadMinDistinct = 100
	// spreadMaxShare is the largest share of the outputs one value may take.
	spreadMaxShare = 0.05
)

// fewValues are the categories whose values are few by nature: the spread says nothing of
// a transformer of genders or ages.
var fewValues = []string{"gender", "marital_status", "age", "ethnicity"}

// checkSpreadOf runs the code on a thousand distinct values shaped like the samples and
// says how its outputs spread: a transformer that sends 200 000 customers to four cities
// anonymizes them, but gives a dataset nobody can test with.
//
// A code that fails on some of these values is not measured: the values are invented by
// shape, and a code may rightly refuse one that breaks a rule the shape does not show (a
// check digit). The other checks have run on real-looking samples.
func checkSpreadOf(ctx context.Context, rules []runner.JavascriptRule, in *verifyInput) *mgmtv1alpha1.JavascriptTransformerCheck {
	if slices.Contains(fewValues, in.category) || len(in.samples) == 0 {
		return nil
	}
	rows := make([]map[string]any, 0, spreadInputs)
	for _, value := range spreadValues(in.samples, spreadInputs) {
		rows = append(rows, map[string]any{trialColumn: value})
	}
	out, failure, err := runTrial(ctx, rules, rows, tryMemoryLimit)
	if err != nil || failure != nil {
		return nil
	}

	counts := map[string]int{}
	top, topValue := 0, ""
	for _, row := range out {
		value := display(row[trialColumn])
		counts[value]++
		if counts[value] > top {
			top, topValue = counts[value], value
		}
	}
	share := float64(top) / float64(len(out))
	detail := fmt.Sprintf(
		"%d distinct values give %d distinct results; the most frequent, %s, takes %.1f%%",
		len(out), len(counts), topValue, 100*share,
	)
	if len(counts) < spreadMinDistinct || share > spreadMaxShare {
		return failed(checkSpread, detail)
	}
	check := passed(checkSpread)
	check.Detail = detail
	return check
}

// spreadValues invents n distinct values shaped like the samples: each letter replaced by a
// letter of the same case, each digit by a digit, the rest kept, so that a code reading a
// format still reads it. Integers are spread over the range of the samples.
func spreadValues(samples []any, n int) []any {
	values := make([]any, 0, n)
	seen := map[string]bool{}
	state := uint64(0x9e3779b97f4a7c15)
	next := func() uint64 {
		// xorshift: deterministic, so that the same code always gets the same verdict.
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		return state
	}
	for i := 0; len(values) < n && i < 50*n; i++ {
		switch sample := samples[i%len(samples)].(type) {
		case string:
			runes := []rune(sample)
			for j, r := range runes {
				switch {
				case unicode.IsDigit(r):
					runes[j] = rune('0' + next()%10)
				case unicode.IsUpper(r):
					runes[j] = rune('A' + next()%26)
				case unicode.IsLetter(r):
					runes[j] = rune('a' + next()%26)
				}
			}
			value := string(runes)
			if !seen[value] {
				seen[value] = true
				values = append(values, value)
			}
		case int64:
			span := max(sample, 1)
			value := sample/2 + int64(next()>>1)%(span+1)
			key := fmt.Sprint(value)
			if !seen[key] {
				seen[key] = true
				values = append(values, value)
			}
		default:
			return values
		}
	}
	return values
}
