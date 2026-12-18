package larakit

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

// Filter limits a table to some records.
type Filter[T any] struct {
	field  Field
	column string
	number bool
	apply  func(ctx context.Context, q *model.Builder[T], values []string) *model.Builder[T]
	check  func() error
	// build makes apply and check for the column, once [Filter.Column] may have changed it.
	build func(column string) (apply func(ctx context.Context, q *model.Builder[T], values []string) *model.Builder[T], check func() error)
}

type applyFunc[T any] = func(ctx context.Context, q *model.Builder[T], values []string) *model.Builder[T]

func filter[T any](kind, name, label string) Filter[T] {
	return Filter[T]{field: Field{Key: name, Text: label, Type: kind}, column: name}
}

// SelectFilter keeps the records whose column has the chosen value. name is the column.
func SelectFilter[T any](name, label string, choices ...Choice) Filter[T] {
	f := filter[T]("select", name, label)
	f.field.Options = choices
	f.field.Choosing.Clearable = true
	return f
}

// SelectFilterFrom keeps the records that belong to a chosen record of R, such as an author:
//
//	larakit.SelectFilterFrom[Post, User]("user_id", "Author", "name", nil)
//
// name is the column with R's key. query limits the records to choose from, nil is all of them.
func SelectFilterFrom[T, R any](name, label, column string, query func(ctx context.Context, q *model.Builder[R]) *model.Builder[R]) Filter[T] {
	f := filter[T]("select", name, label)
	f.field = SelectFrom[R](name, label, column, query).Label(label)
	f.field.Choosing.Clearable = true
	return f
}

// YesNoFilter keeps the records for which a true or false column is either.
func YesNoFilter[T any](name, label string) Filter[T] {
	f := filter[T]("select", name, label)
	f.field.Choosing.Clearable = true
	f.field.Options = []Choice{{Value: "yes", Label: "Yes"}, {Value: "no", Label: "No"}}
	f.build = func(column string) (applyFunc[T], func() error) {
		return func(_ context.Context, q *model.Builder[T], values []string) *model.Builder[T] {
				return q.WhereEq(column, values[0] == "yes")
			}, func() error {
				return check(reflect.TypeFor[T](), column, "true or false", func(t reflect.Type) bool { return t.Kind() == reflect.Bool })
			}
	}
	return f
}

// EmptyFilter keeps the records whose column has a value, or the ones without. The column may be null.
func EmptyFilter[T any](name, label string) Filter[T] {
	f := YesNoFilter[T](name, label)
	f.build = func(column string) (applyFunc[T], func() error) {
		return func(_ context.Context, q *model.Builder[T], values []string) *model.Builder[T] {
				if values[0] == "yes" {
					return q.WhereNotNull(column)
				}
				return q.WhereNull(column)
			}, func() error {
				return check(reflect.TypeFor[T](), column, "a column", func(reflect.Type) bool { return true })
			}
	}
	return f
}

// ToggleFilter keeps the records that query chooses, while it is on.
func ToggleFilter[T any](name, label string, query func(ctx context.Context, q *model.Builder[T]) *model.Builder[T]) Filter[T] {
	f := filter[T]("toggle", name, label)
	f.apply = func(ctx context.Context, q *model.Builder[T], _ []string) *model.Builder[T] { return query(ctx, q) }
	f.check = func() error {
		if query == nil {
			return fmt.Errorf("larakit: filter %s needs a query", name)
		}
		return nil
	}
	return f
}

// DateFilter keeps the records whose column is between two days, both included. Days start at
// midnight UTC. Either day may be left out.
func DateFilter[T any](name, label string) Filter[T] {
	f := filter[T]("dates", name, label)
	f.build = func(column string) (applyFunc[T], func() error) {
		return func(_ context.Context, q *model.Builder[T], values []string) *model.Builder[T] {
				if at, err := time.Parse(time.DateOnly, values[0]); err == nil {
					q = q.Where(column, ">=", at)
				}
				if at, err := time.Parse(time.DateOnly, values[1]); err == nil {
					q = q.Where(column, "<", at.Add(day))
				}
				return q
			}, func() error {
				return check(reflect.TypeFor[T](), column, "a time", func(t reflect.Type) bool { return t == reflect.TypeFor[time.Time]() })
			}
	}
	return f
}

// Query decides itself which records the chosen values keep. The name is then free.
func (f Filter[T]) Query(query func(ctx context.Context, q *model.Builder[T], values []string) *model.Builder[T]) Filter[T] {
	f.apply, f.check, f.build = query, nil, nil
	return f
}

// Column is the column to compare when it is not the filter's name.
func (f Filter[T]) Column(column string) Filter[T] { f.column = column; return f }

// Multiple lets users choose several values. A record needs one of them.
func (f Filter[T]) Multiple() Filter[T] { f.field.Choosing.Multiple = true; return f }

// Searchable puts a search box in a select.
func (f Filter[T]) Searchable() Filter[T] { f.field.Choosing.Searchable = true; return f }

// Native uses the browser's own select.
func (f Filter[T]) Native() Filter[T] { f.field.Choosing.Native = true; return f }

// Placeholder is shown while nothing is chosen.
func (f Filter[T]) Placeholder(text string) Filter[T] { f.field.Choosing.Placeholder = text; return f }

// Labels renames the two options of a [YesNoFilter] or [EmptyFilter].
func (f Filter[T]) Labels(yes, no string) Filter[T] {
	f.field.Options = []Choice{{Value: "yes", Label: yes}, {Value: "no", Label: no}}
	return f
}

// Default is set when the table opens: a value, or a list of them with Multiple. A toggle takes "on".
func (f Filter[T]) Default(v any) Filter[T] { f.field.Start = v; return f }

func check(t reflect.Type, column, what string, ok func(reflect.Type) bool) error {
	for f := range t.Fields() {
		if !f.IsExported() || columnName(f) != column || f.Tag.Get("model") != "" {
			continue
		}
		at := f.Type
		for at.Kind() == reflect.Pointer {
			at = at.Elem()
		}
		if ok(at) {
			return nil
		}
	}
	return fmt.Errorf("larakit: filter %s: %s has no such column that holds %s", column, t, what)
}

func (f *Filter[T]) prepare() error {
	if f.build != nil {
		f.apply, f.check = f.build(f.column)
	}
	name := f.field.Key
	if name == "" || f.field.Text == "" {
		return fmt.Errorf("larakit: filter %q needs a name and a label", name)
	}
	var errs []error
	if f.field.Type == "select" {
		errs = append(errs, f.field.checkChoices())
	} else if f.field.Choosing != (Choosing{}) {
		errs = append(errs, fmt.Errorf("larakit: filter %s is not a select", name))
	}
	if f.check != nil {
		errs = append(errs, f.check())
	}
	if f.apply != nil {
		return errors.Join(errs...)
	}
	errs = append(errs, check(reflect.TypeFor[T](), f.column, "text or a whole number", func(t reflect.Type) bool {
		f.number = t.Kind() >= reflect.Int && t.Kind() <= reflect.Uint64
		return f.number || t.Kind() == reflect.String
	}))
	column, number := f.column, f.number
	f.apply = func(_ context.Context, q *model.Builder[T], values []string) *model.Builder[T] {
		if !number {
			return q.WhereIn(column, values)
		}
		numbers := []int64{}
		for _, v := range values {
			// A value that is no number is in no record.
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				numbers = append(numbers, n)
			}
		}
		return q.WhereIn(column, numbers)
	}
	return errors.Join(errs...)
}

// read checks what a request asks for. Empty is no filter.
func (f Filter[T]) read(r *web.Request, values []string) ([]string, *web.Response) {
	wrong := func(text string) ([]string, *web.Response) { return nil, web.Invalid("filter."+f.field.Key, text) }
	if f.field.Type == "dates" {
		if len(values) != 2 {
			return wrong(say(r, "server.twoDates"))
		}
		for _, v := range values {
			if at, err := time.Parse(time.DateOnly, v); v != "" && (err != nil || at.Year() < 1 || at.Year() > 9000) {
				return wrong(say(r, "server.notDate"))
			}
		}
		if cmp.Or(values...) == "" {
			return nil, nil
		}
		return values, nil
	}
	values = slices.DeleteFunc(slices.Clone(values), func(v string) bool { return v == "" })
	switch {
	case len(values) > choicesAsked, len(values) > 1 && !f.field.Choosing.Multiple:
		return wrong(say(r, "server.tooManyValues"))
	case f.field.Type == "toggle" && len(values) == 1 && values[0] != "on":
		return wrong(say(r, "server.onOrEmpty"))
	case f.field.Type == "select" && f.field.from == nil:
		for _, v := range values {
			if !slices.ContainsFunc(f.field.Options, func(o Choice) bool { return fmt.Sprint(o.Value) == v && !o.Disabled }) {
				return wrong(say(r, "server.notOption"))
			}
		}
	}
	return values, nil
}

// narrow limits b to what the request's search and filters ask for.
func (s *Resource[T]) narrow(ctx context.Context, r *web.Request, b *model.Builder[T]) (*model.Builder[T], *web.Response) {
	q := r.URL.Query()
	for key, values := range q {
		name, ok := strings.CutPrefix(key, "filter.")
		if !ok {
			continue
		}
		i := slices.IndexFunc(s.filters, func(f Filter[T]) bool { return f.field.Key == name })
		if i < 0 {
			return b, web.Invalid(key, say(r, "server.noFilter"))
		}
		f := s.filters[i]
		values, bad := f.read(r, values)
		if bad != nil {
			return b, bad
		}
		if len(values) > 0 {
			// In a group, so that an "or" in a query can't undo the rest.
			b = b.WhereGroup(func(g *model.Builder[T]) *model.Builder[T] { return f.apply(ctx, g, values) })
		}
	}
	text := q.Get("search")
	if text == "" {
		return b, nil
	}
	if utf8.RuneCountInString(text) > 100 {
		return b, web.Invalid("search", say(r, "server.searchTooLong"))
	}
	pattern := like(text)
	dialect := db.From(ctx).Dialect()
	return b.WhereGroup(func(g *model.Builder[T]) *model.Builder[T] {
		any := false
		for _, c := range s.columns {
			if c.CanSearch {
				any = true
				g = search(g, c.place, dialect, pattern)
			}
		}
		if !any {
			g = g.WhereRaw("1 = 0")
		}
		return g
	}), nil
}

// filterChoices are the options of a filter that asks the server.
func (s *Resource[T]) filterChoices(r *web.Request) *web.Response {
	i := slices.IndexFunc(s.filters, func(f Filter[T]) bool { return f.field.Key == r.PathValue("filter") && f.field.from != nil })
	if i < 0 {
		return web.Abort(404)
	}
	return answer(r, s.filters[i].field.from)
}
