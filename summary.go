package larakit

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Summary describes an aggregate calculation shown at the bottom of a table column.
type Summary struct {
	Type     string `json:"type"`
	Text     string `json:"label,omitempty"`
	NoLabel  bool   `json:"hiddenLabel,omitzero"`
	Format   string `json:"format,omitzero"`
	Decimals int    `json:"decimals,omitzero"`
	Currency string `json:"currency,omitzero"`
	InCents  bool   `json:"cents,omitzero"`
	Before   string `json:"prefix,omitzero"`
	After    string `json:"suffix,omitzero"`
}

// Sum adds the column's values across matching rows.
func Sum() Summary { return Summary{Type: "sum"} }

// Avg averages the column's values across matching rows.
func Avg() Summary { return Summary{Type: "avg"} }

// Min finds the smallest value in the column across matching rows.
func Min() Summary { return Summary{Type: "min"} }

// Max finds the largest value in the column across matching rows.
func Max() Summary { return Summary{Type: "max"} }

// Count counts non-empty values in the column across matching rows.
func Count() Summary { return Summary{Type: "count"} }

// Label sets the summary's visible label.
func (s Summary) Label(text string) Summary { s.Text = text; return s }

// HiddenLabel hides the summary's label in the table footer.
func (s Summary) HiddenLabel() Summary { s.NoLabel = true; return s }

// Money formats the summary value as a currency amount, such as "EUR".
func (s Summary) Money(curr string) Summary {
	s.Format, s.Currency = "money", curr
	return s
}

// Cents marks a Money summary value as stored in the currency's smallest unit.
func (s Summary) Cents() Summary { s.InCents = true; return s }

// Number formats the summary value with the given number of decimals.
func (s Summary) Number(decimals int) Summary {
	s.Format, s.Decimals = "number", decimals
	return s
}

// Prefix puts text before the summary value.
func (s Summary) Prefix(text string) Summary { s.Before = text; return s }

// Suffix puts text after the summary value.
func (s Summary) Suffix(text string) Summary { s.After = text; return s }

func isNumericType(t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	k := t.Kind()
	return (k >= reflect.Int && k <= reflect.Uint64) || k == reflect.Float32 || k == reflect.Float64
}

func checkSummaries(col Column, leaf reflect.Type) error {
	var errs []error
	bad := func(msg string) error { return fmt.Errorf("larakit: column %s: %s", col.Key, msg) }
	seen := map[string]bool{}
	for _, s := range col.Summaries {
		if seen[s.Type] {
			errs = append(errs, bad(fmt.Sprintf("duplicate summary %q", s.Type)))
		}
		seen[s.Type] = true
		switch s.Type {
		case "sum", "avg":
			// A value of a map, such as JSON gave, may hold anything: what isn't a number is left out.
			if !isNumericType(leaf) && leaf.Kind() != reflect.Interface {
				errs = append(errs, bad(fmt.Sprintf("%s summary requires a numeric column", s.Type)))
			}
		case "min", "max", "count":
		default:
			errs = append(errs, bad(fmt.Sprintf("unknown summary type %q", s.Type)))
		}
		if s.Format == "money" && !currency.MatchString(s.Currency) {
			errs = append(errs, bad("a currency has three capital letters, such as EUR"))
		}
		if s.InCents && s.Format != "money" {
			errs = append(errs, bad("only Money is in cents"))
		}
		if s.Decimals < 0 || s.Decimals > 20 {
			errs = append(errs, bad("the decimals must be from 0 to 20"))
		}
	}
	return errors.Join(errs...)
}

func normalizeSQLValue(v any) any {
	if b, ok := v.([]byte); ok {
		return string(b)
	}
	return v
}

// joinedPlaceQuery builds a db.Query joining p.hops from p.table restricted to matching keys.
func joinedPlaceQuery(p place, keysSubquery *db.Query, keyCol string) (*db.Query, string) {
	q := db.Table(p.table).WhereIn(p.table+"."+keyCol, keysSubquery)
	prev := p.table
	for i, h := range p.hops {
		alias := fmt.Sprintf("lk_%d", i)
		q = q.Join(h.table+" as "+alias, alias+"."+h.remote, "=", prev+"."+h.local)
		prev = alias
	}
	return q, prev + "." + p.column
}

func computeSummaries[T any](ctx context.Context, columns []Column, b *model.Builder[T], keyCol string) (map[string]any, error) {
	var out map[string]any
	for _, c := range columns {
		if len(c.Summaries) == 0 {
			continue
		}
		if out == nil {
			out = map[string]any{}
		}
		vals := make(map[string]any, len(c.Summaries))
		if len(c.place.hops) == 0 {
			for _, sm := range c.Summaries {
				v, err := runModelSummary(ctx, b, c.place.column, sm.Type)
				if err != nil {
					return nil, err
				}
				vals[sm.Type] = v
			}
		} else {
			q, target := joinedPlaceQuery(c.place, b.Select(keyCol), keyCol)
			for _, sm := range c.Summaries {
				v, err := runDBSummary(ctx, q, target, sm.Type)
				if err != nil {
					return nil, err
				}
				vals[sm.Type] = v
			}
		}
		out[c.Key] = vals
	}
	return out, nil
}

func runModelSummary[T any](ctx context.Context, b *model.Builder[T], col, kind string) (any, error) {
	switch kind {
	case "sum":
		return b.Sum[float64](ctx, col)
	case "avg":
		p, err := b.Avg[*float64](ctx, col)
		if err != nil || p == nil {
			return nil, err
		}
		return *p, nil
	case "min":
		v, err := b.Min[any](ctx, col)
		return normalizeSQLValue(v), err
	case "max":
		v, err := b.Max[any](ctx, col)
		return normalizeSQLValue(v), err
	case "count":
		return b.WhereNotNull(col).Count(ctx)
	default:
		return nil, fmt.Errorf("larakit: unknown summary %q", kind)
	}
}

func runDBSummary(ctx context.Context, q *db.Query, col, kind string) (any, error) {
	switch kind {
	case "sum":
		return q.Sum[float64](ctx, col)
	case "avg":
		p, err := q.Avg[*float64](ctx, col)
		if err != nil || p == nil {
			return nil, err
		}
		return *p, nil
	case "min":
		v, err := q.Min[any](ctx, col)
		return normalizeSQLValue(v), err
	case "max":
		v, err := q.Max[any](ctx, col)
		return normalizeSQLValue(v), err
	case "count":
		return q.WhereNotNull(col).Count(ctx)
	default:
		return nil, fmt.Errorf("larakit: unknown summary %q", kind)
	}
}

func toFloat64(v any) (float64, bool) {
	if v == nil {
		return 0, false
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return 0, false
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(rv.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(rv.Uint()), true
	case reflect.Float32, reflect.Float64:
		return rv.Float(), true
	}
	return 0, false
}

func compareAny(a, b any) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return -1
	}
	if b == nil {
		return 1
	}
	if fa, ok := toFloat64(a); ok {
		if fb, ok := toFloat64(b); ok {
			return cmp.Compare(fa, fb)
		}
	}
	if ta, ok := a.(time.Time); ok {
		if tb, ok := b.(time.Time); ok {
			return ta.Compare(tb)
		}
	}
	if ba, ok := a.(bool); ok {
		if bb, ok := b.(bool); ok {
			switch {
			case ba == bb:
				return 0
			case !ba:
				return -1
			default:
				return 1
			}
		}
	}
	return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
}

func computeRowSummaries[Row any](columns []Column, rows []Row) map[string]any {
	var out map[string]any
	for _, c := range columns {
		if len(c.Summaries) == 0 {
			continue
		}
		if out == nil {
			out = map[string]any{}
		}
		vals := make(map[string]any, len(c.Summaries))
		for _, sm := range c.Summaries {
			vals[sm.Type] = evalRowSummary(c.path, rows, sm.Type)
		}
		out[c.Key] = vals
	}
	return out
}

func evalRowSummary[Row any](p path, rows []Row, kind string) any {
	switch kind {
	case "sum":
		total := 0.0
		for i := range rows {
			if n, ok := toFloat64(p.read(&rows[i])); ok {
				total += n
			}
		}
		return total
	case "avg":
		total, n := 0.0, 0
		for i := range rows {
			if v, ok := toFloat64(p.read(&rows[i])); ok {
				total += v
				n++
			}
		}
		if n == 0 {
			return nil
		}
		return total / float64(n)
	case "count":
		n := 0
		for i := range rows {
			if p.read(&rows[i]) != nil {
				n++
			}
		}
		return n
	case "min", "max":
		var best any
		hasBest := false
		for i := range rows {
			v := p.read(&rows[i])
			if v == nil {
				continue
			}
			if !hasBest {
				best, hasBest = v, true
				continue
			}
			c := compareAny(v, best)
			if (kind == "min" && c < 0) || (kind == "max" && c > 0) {
				best = v
			}
		}
		return best
	default:
		return nil
	}
}
