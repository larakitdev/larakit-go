package larakit

import (
	"cmp"
	"fmt"
	"reflect"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// place is where a column lives in the database, so it can be searched and sorted.
type place struct {
	table  string // of the model
	hops   []hop  // the belongs_to relationships to follow
	column string
	text   bool
}

// hop follows one belongs_to relationship: local is a column of the table before it.
type hop struct{ table, local, remote string }

// locate finds key, which [resolve] accepted, through belongs_to relationships only:
// other kinds can reach many rows, so there is no one value to sort by.
func locate(t reflect.Type, key string) (place, error) {
	p := place{table: tableOf(t)}
	parts := strings.Split(key, ".")
	for i, part := range parts {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		var field reflect.StructField
		for f := range t.Fields() {
			if f.IsExported() && columnName(f) == part {
				field = f
				break
			}
		}
		if i == len(parts)-1 {
			p.column, p.text = part, isText(field.Type)
			return p, nil
		}
		kind, options, _ := strings.Cut(field.Tag.Get("model"), ",")
		related := field.Type
		for related.Kind() == reflect.Pointer {
			related = related.Elem()
		}
		if kind != "belongs_to" {
			return p, fmt.Errorf("larakit: %q can't be sorted or searched, because %s is not a belongs_to relationship", key, part)
		}
		owner, err := model.KeyField(related)
		if err != nil {
			return p, fmt.Errorf("larakit: %q: %w", key, err)
		}
		h := hop{table: tableOf(related), local: part + "_id", remote: columnName(owner)}
		for option := range strings.SplitSeq(options, ",") {
			switch name, value, _ := strings.Cut(option, "="); name {
			case "":
			case "foreign_key":
				h.local = value
			case "owner_key":
				h.remote = value
			default:
				return p, fmt.Errorf("larakit: %q can't be sorted or searched, because %s uses %q", key, part, name)
			}
		}
		p.hops = append(p.hops, h)
		t = related
	}
	return p, nil
}

func tableOf(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if named, ok := reflect.New(t).Interface().(interface{ TableName() string }); ok {
		return named.TableName()
	}
	return db.TableName(t.Name())
}

func isText(t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t.Kind() == reflect.String
}

// related selects the column for the current row of the model's table. Aliases
// keep a table that refers to itself apart.
func (p place) related() (*db.Query, string) {
	q := db.Table(p.hops[0].table+" as lk_0").WhereColumn("lk_0."+p.hops[0].remote, "=", p.table+"."+p.hops[0].local)
	last := "lk_0"
	for i, h := range p.hops[1:] {
		next := fmt.Sprintf("lk_%d", i+1)
		q = q.Join(h.table+" as "+next, next+"."+h.remote, "=", last+"."+h.local)
		last = next
	}
	return q.Select(last + "." + p.column), last + "." + p.column
}

// fold returns a condition that ignores case and Turkish accents, and the values to bind. SQLite, and PostgreSQL in
// some locales, lower only English letters, so Turkish letters are replaced with their ASCII equivalents. The four
// kinds of i become one, because which of them belong together depends on the language. The last
// pair drops the combining dot that some systems leave behind when they lower İ.
//
// Only letters that occur in the pattern matter, so the others cost nothing.
//
// A column inside replace(...) can't use an index. So on PostgreSQL the condition starts with an
// ilike on the column itself, which a pg_trgm index answers. The letters that fold are wildcards
// there, so it lets through a few rows too many, and the folded comparison keeps the right ones.
func fold(dialect db.Dialect, column, pattern string) (string, []any) {
	for _, pair := range folds {
		pattern = strings.ReplaceAll(pattern, pair[0], pair[1])
	}
	sql, rough := column, pattern
	for _, pair := range folds {
		// The combining dot follows an i.
		letter := cmp.Or(pair[1], "i")
		upper := strings.ToUpper(letter)
		if strings.Contains(pattern, letter) || strings.Contains(pattern, upper) {
			sql = "replace(" + sql + ", '" + pair[0] + "', '" + pair[1] + "')"
			rough = strings.ReplaceAll(rough, letter, "%")
			rough = strings.ReplaceAll(rough, upper, "%")
		}
	}
	exact := "lower(" + sql + ") like lower(?) escape '!'"
	switch {
	case dialect != db.Postgres:
		return exact, []any{pattern}
	case sql == column:
		return column + " ilike ? escape '!'", []any{pattern}
	default:
		return column + " ilike ? escape '!' and " + exact, []any{rough, pattern}
	}
}

var folds = [][2]string{
	{"I", "i"}, {"İ", "i"}, {"ı", "i"},
	{"Ç", "c"}, {"ç", "c"}, {"Ğ", "g"}, {"ğ", "g"}, {"Ö", "o"}, {"ö", "o"},
	{"Ş", "s"}, {"ş", "s"}, {"Ü", "u"}, {"ü", "u"}, {"\u0307", ""},
}

func search[T any](b *model.Builder[T], p place, dialect db.Dialect, pattern string) *model.Builder[T] {
	if len(p.hops) == 0 {
		sql, values := fold(dialect, dialect.Quote(p.table+"."+p.column), pattern)
		return b.OrWhereRaw(sql, values...)
	}
	q, column := p.related()
	sql, values := fold(dialect, dialect.Quote(column), pattern)
	q = q.WhereRaw(sql, values...)
	return b.OrWhereGroup(func(g *model.Builder[T]) *model.Builder[T] { return g.WhereExists(q) })
}

func order[T any](b *model.Builder[T], p place, desc bool) *model.Builder[T] {
	if len(p.hops) == 0 {
		if desc {
			return b.OrderByDesc(p.column)
		}
		return b.OrderBy(p.column)
	}
	q, _ := p.related()
	if desc {
		return b.OrderBySubDesc(q)
	}
	return b.OrderBySub(q)
}
