// Package compose builds the value of a column from other columns of the same row and fixed
// text (the ComposeColumns transformer), such as {first_name}.{last_name}@example.com.
//
// It is shared by the engine, which runs it on every row once the columns it reads are
// transformed, and by the preview of the mapping, which runs it on sampled rows: what a person
// sees before applying it is what a run writes.
//
// The suffixes that keep values unique and the invented addresses given to rows with an empty
// column are drawn from a key the caller derives from the row (its primary key, under a secret),
// never from what the row holds.
package compose

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"golang.org/x/text/unicode/norm"
)

// part is one part of a composed value: a column of the row, or fixed text.
type part struct {
	column string // empty for fixed text
	text   string
}

// Composer builds the value of one column.
type Composer struct {
	parts                            []part
	columns                          []string
	lowercase, noAccents, onlySimple bool
	unique                           bool
	onEmpty                          mgmtv1alpha1.ComposeOnEmpty
}

// New reads a ComposeColumns config. It fails on a config that reads no column: such a value
// would be the same on every row.
func New(cfg *mgmtv1alpha1.ComposeColumns) (*Composer, error) {
	if cfg == nil {
		return nil, errors.New("compose: no config")
	}
	c := &Composer{
		lowercase:  cfg.GetLowercase(),
		noAccents:  cfg.GetStripAccents(),
		onlySimple: cfg.GetStripSpecialCharacters(),
		unique:     cfg.GetUnique(),
		onEmpty:    cfg.GetOnEmpty(),
	}
	seen := map[string]bool{}
	for _, p := range cfg.GetParts() {
		switch x := p.GetPart().(type) {
		case *mgmtv1alpha1.ComposePart_Column:
			if x.Column == "" {
				return nil, errors.New("compose: a part names no column")
			}
			c.parts = append(c.parts, part{column: x.Column})
			if !seen[x.Column] {
				seen[x.Column] = true
				c.columns = append(c.columns, x.Column)
			}
		case *mgmtv1alpha1.ComposePart_Text:
			if x.Text != "" {
				c.parts = append(c.parts, part{text: x.Text})
			}
		}
	}
	if len(c.columns) == 0 {
		return nil, errors.New("compose: the value reads no column")
	}
	return c, nil
}

// Columns returns the columns the value reads, each once, in the order of the template.
func Columns(cfg *mgmtv1alpha1.ComposeColumns) []string {
	var columns []string
	seen := map[string]bool{}
	for _, p := range cfg.GetParts() {
		if column := p.GetColumn(); column != "" && !seen[column] {
			seen[column] = true
			columns = append(columns, column)
		}
	}
	return columns
}

// Columns returns the columns the value reads, each once, in the order of the template.
func (c *Composer) Columns() []string { return c.columns }

// Unique tells whether no two rows may share a value.
func (c *Composer) Unique() bool { return c.unique }

// EmptyColumnError is the error of a row with an empty column under COMPOSE_ON_EMPTY_FAIL. It
// names the column and never quotes a value.
type EmptyColumnError struct{ Column string }

func (e *EmptyColumnError) Error() string {
	return fmt.Sprintf("compose: the column %q is empty on a row, and the transformer stops the run on it", e.Column)
}

// Compose builds the value of a row. get reads a column of the row, already transformed; key is
// the row's key, which an invented address derives from. The value is nil when the row is to be
// written NULL.
func (c *Composer) Compose(get func(column string) (any, bool), key []byte) (any, error) {
	type token struct {
		value  string
		column bool
		empty  bool
	}
	tokens := make([]token, 0, len(c.parts))
	firstEmpty := ""
	for _, p := range c.parts {
		if p.column == "" {
			tokens = append(tokens, token{value: p.text})
			continue
		}
		raw, _ := get(p.column)
		value := c.normalize(text(raw))
		empty := strings.TrimSpace(value) == ""
		if empty && firstEmpty == "" {
			firstEmpty = p.column
		}
		tokens = append(tokens, token{value: value, column: true, empty: empty})
	}
	if firstEmpty != "" {
		switch c.onEmpty {
		case mgmtv1alpha1.ComposeOnEmpty_COMPOSE_ON_EMPTY_NULL:
			return nil, nil
		case mgmtv1alpha1.ComposeOnEmpty_COMPOSE_ON_EMPTY_FAIL:
			return nil, &EmptyColumnError{Column: firstEmpty}
		case mgmtv1alpha1.ComposeOnEmpty_COMPOSE_ON_EMPTY_GENERATE_EMAIL:
			return c.inventedEmail(key), nil
		}
	}

	// Leaves out each empty column with the separator next to it: the text before it when a
	// kept column comes before that text, else the text after it when a column follows.
	dropped := make([]bool, len(tokens))
	keptColumnBefore := func(i int) bool {
		for k := i - 1; k >= 0; k-- {
			if tokens[k].column && !dropped[k] {
				return true
			}
		}
		return false
	}
	for i, t := range tokens {
		if !t.column || !t.empty {
			continue
		}
		dropped[i] = true
		switch {
		case i > 0 && !tokens[i-1].column && !dropped[i-1] && keptColumnBefore(i-1):
			dropped[i-1] = true
		case i+2 < len(tokens) && !tokens[i+1].column && tokens[i+2].column:
			dropped[i+1] = true
		}
	}
	var b strings.Builder
	kept := false
	for i, t := range tokens {
		if dropped[i] {
			continue
		}
		kept = kept || t.column
		b.WriteString(t.value)
	}
	if !kept {
		// Every column is empty: what is left is fixed text alone, the same on every row.
		return nil, nil
	}
	return b.String(), nil
}

// normalize applies the formatting options to a part read from a column.
func (c *Composer) normalize(s string) string {
	if c.noAccents {
		s = stripAccents(s)
	}
	if c.lowercase {
		s = strings.ToLower(s)
	}
	if c.onlySimple {
		s = strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '-' {
				return r
			}
			return -1
		}, s)
	}
	return s
}

// stripAccents removes the combining marks of a decomposed string: Hélène gives Helene.
func stripAccents(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(s))
}

// text reads a value of a row as text.
func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case time.Time:
		return x.Format(time.RFC3339)
	default:
		return fmt.Sprint(x)
	}
}

// domain is the part after the last @ of the fixed text, example.com when there is none.
func (c *Composer) domain() string {
	for i := len(c.parts) - 1; i >= 0; i-- {
		if at := strings.LastIndex(c.parts[i].text, "@"); at >= 0 && at+1 < len(c.parts[i].text) {
			return c.parts[i].text[at+1:]
		}
	}
	return "example.com"
}

// inventedEmail is the address given to a row with an empty column: drawn from the key of the
// row, so the same row gets the same address on every run of the consistency scope.
func (c *Composer) inventedEmail(key []byte) string {
	return "u" + base36(key, 0, 10) + "@" + c.domain()
}

// WithSuffix returns a value made distinct by a suffix drawn from the row's key: before the @ of
// an address, at the end otherwise. A higher attempt gives a longer suffix, for the rare row whose
// first suffix is already taken.
func WithSuffix(value string, key []byte, attempt int) string {
	suffix := "." + base36(key, attempt, 3+2*(attempt/2))
	if at := strings.LastIndex(value, "@"); at > 0 {
		return value[:at] + suffix + value[at:]
	}
	return value + suffix
}

// base36 is n base-36 characters of a hash of the key and the attempt.
func base36(key []byte, attempt, n int) string {
	h := sha256.Sum256(append([]byte(fmt.Sprintf("%d:", attempt)), key...))
	s := new(big.Int).SetBytes(h[:]).Text(36)
	if len(s) < n {
		s = strings.Repeat("0", n-len(s)) + s
	}
	return s[:n]
}

// RowKey derives the key of a row from the values identifying it, under a secret: the key says
// nothing of those values to whoever reads a suffix.
func RowKey(secret []byte, values []any) []byte {
	mac := hmac.New(sha256.New, secret)
	for _, v := range values {
		s := text(v)
		fmt.Fprintf(mac, "%d:%s", len(s), s)
	}
	return mac.Sum(nil)
}

// Fingerprint is what a value is recorded as among the values already given: a keyed hash, so
// the record holds none of them.
func Fingerprint(secret []byte, value string) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}
