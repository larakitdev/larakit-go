package larakit

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// Choice is one option of a select. Value is text, a whole number, true or false, and the form sends it as it is.
type Choice struct {
	Value any    `json:"value"`
	Label string `json:"label"`
	// Group is the heading above the option.
	Group string `json:"group,omitzero"`
	// Description is small text below the label.
	Description string `json:"description,omitzero"`
	Disabled    bool   `json:"disabled,omitzero"`
	Icon        string `json:"icon,omitempty"`
}

// Choosing is how a select works. The methods of [Field] set it.
type Choosing struct {
	Multiple    bool   `json:"multiple,omitzero"`
	Searchable  bool   `json:"searchable,omitzero"`
	Native      bool   `json:"native,omitzero"`
	Clearable   bool   `json:"clearable,omitzero"`
	Remote      bool   `json:"remote,omitzero"`
	MaxItems    int    `json:"maxItems,omitzero"`
	Placeholder string `json:"placeholder,omitzero"`
	// New is the form that adds an option, set by [Field.Creating].
	New *creating `json:"create,omitzero"`
}

type creating struct {
	Fields []Field `json:"fields"`
	save   func(r *web.Request) (Choice, error)
	allow  func(ctx context.Context) bool
}

const (
	choicesShown = 50
	choicesAsked = 200
)

type choices struct {
	check  func() error
	search func(ctx context.Context, text string) ([]Choice, error)
	find   func(ctx context.Context, values []string) ([]Choice, error)
}

// Select lets users choose one of the options that [Field.Choices] gives it:
//
//	larakit.Select("status").Choices(
//		larakit.Choice{Value: "draft", Label: "Draft"},
//		larakit.Choice{Value: "published", Label: "Published"})
//
// The texts after the key are deprecated from 0.6.0 and go in 0.7.0. The first is the label and the rest are
// options, so Select("status", "draft", "published") takes "draft" as the label.
func Select(key string, label ...string) Field {
	split := min(1, len(label))
	f := field("select", key, label[:split])
	for _, o := range label[split:] {
		f.Options = append(f.Options, Choice{Value: o, Label: o})
	}
	return f
}

// SelectSearch asks the server while the user types. search finds choices for a text, which is
// empty at first, and find the choices with these values. Both decide what this user may see. An empty label is
// made from the key.
func SelectSearch(key, label string, search func(ctx context.Context, text string) ([]Choice, error), find func(ctx context.Context, values []string) ([]Choice, error)) Field {
	f := field("select", key, labelUnlessEmpty(label))
	f.Choosing = Choosing{Searchable: true, Remote: true}
	f.from = &choices{search: search, find: find, check: func() error {
		if search == nil || find == nil {
			return fmt.Errorf("larakit: field %s needs a function to search and one to find", key)
		}
		return nil
	}}
	return f
}

// SelectFrom chooses a record of another model, such as the author of a post, and searches its
// column as the user types. query limits the records, nil is all of them. An empty label is made from the key.
// The server accepts only a record of query, or the one that is saved already.
func SelectFrom[T any](key, label, column string, query func(ctx context.Context, q *model.Builder[T]) *model.Builder[T]) Field {
	var read path
	var at place
	var id reflect.StructField
	start := func(ctx context.Context) *model.Builder[T] {
		q := model.Query[T]()
		if query != nil {
			q = query(ctx, q)
		}
		return q
	}
	list := func(items []T) []Choice {
		out := make([]Choice, 0, len(items))
		for i, key := range model.Keys(items) {
			out = append(out, Choice{Value: key, Label: fmt.Sprint(read.read(&items[i]))})
		}
		return out
	}
	f := SelectSearch(key, label, func(ctx context.Context, text string) ([]Choice, error) {
		q := start(ctx)
		if text != "" {
			dialect := db.From(ctx).Dialect()
			q = q.WhereGroup(func(g *model.Builder[T]) *model.Builder[T] { return search(g, at, dialect, like(text)) })
		}
		items, err := order(q, at, false).OrderBy(columnName(id)).Limit(choicesShown + 1).Get(ctx)
		return list(items), err
	}, func(ctx context.Context, values []string) ([]Choice, error) {
		items, err := start(ctx).FindMany(ctx, keysOf(reflect.TypeFor[T](), values))
		return list(items), err
	})
	f.from.check = func() error {
		t := reflect.TypeFor[T]()
		var errs [3]error
		read, errs[0] = resolve(t, column)
		if errs[0] == nil {
			at, errs[1] = locate(t, column)
			if errs[1] == nil && (!at.text || len(at.hops) > 0) {
				errs[1] = fmt.Errorf("larakit: field %s: %q is not a text column of its own", key, column)
			}
		}
		id, errs[2] = model.KeyField(t)
		return errors.Join(errs[:]...)
	}
	return f
}

// SelectMany chooses records of a belongs_to_many relationship, such as the tags of a post. key is
// the relationship's name, and an empty label is made from it. fill sets the relationship's models, with
// [Related], and Larakit links exactly these:
//
//	func fill(in PostInput, p *Post) { p.Tags = larakit.Related[Tag](in.Tags) }
//
// The server accepts only records of query, and those that are linked already.
func SelectMany[T any](key, label, column string, query func(ctx context.Context, q *model.Builder[T]) *model.Builder[T]) Field {
	f := SelectFrom(key, label, column, query).Multiple()
	f.linked = func(v any) []any {
		items, _ := v.([]T)
		// In order, so that the version does not depend on how the database sorts.
		keys := model.Keys(items)
		slices.SortFunc(keys, func(a, b any) int {
			if x, y := reflect.ValueOf(a), reflect.ValueOf(b); x.CanInt() && y.CanInt() {
				return cmp.Compare(x.Int(), y.Int())
			}
			return cmp.Compare(fmt.Sprint(a), fmt.Sprint(b))
		})
		return append([]any{}, keys...)
	}
	f.holds = reflect.TypeFor[[]T]()
	return f
}

// Related makes models that have nothing but a key, for the fill of a form with [SelectMany].
func Related[T, K any](keys []K) []T {
	field, err := model.KeyField(reflect.TypeFor[T]())
	if err != nil {
		panic(err)
	}
	items := make([]T, len(keys))
	for i, key := range keys {
		at := reflect.ValueOf(&items[i]).Elem().FieldByIndex(field.Index)
		at.Set(reflect.ValueOf(key).Convert(at.Type()))
	}
	return items
}

// checkLinked checks that a SelectMany names a relationship of t that Larakit can write.
func (f Field) checkLinked(t reflect.Type) error {
	if f.linked == nil {
		return nil
	}
	for at := range t.Fields() {
		if columnName(at) != f.Key {
			continue
		}
		kind, _, _ := strings.Cut(at.Tag.Get("model"), ",")
		if !slices.Contains([]string{"belongs_to_many", "morph_to_many", "morphed_by_many"}, kind) || at.Type != f.holds {
			return fmt.Errorf("larakit: field %s: %s is not a belongs_to_many relationship that holds %s", f.Key, at.Name, f.holds)
		}
	}
	if !f.Choosing.Multiple {
		return fmt.Errorf("larakit: field %s chooses several records", f.Key)
	}
	return nil
}

// links are the relationships that the form writes.
func (s *Resource[T]) links() []string {
	var names []string
	for _, f := range s.fields {
		if f.linked != nil {
			names = append(names, f.Key)
		}
	}
	return names
}

func (s *Resource[T]) loadLinks(ctx context.Context, m *T) error {
	if names := s.links(); len(names) > 0 {
		return model.Load(ctx, m, names...)
	}
	return nil
}

// saveLinks links m to exactly the records that its relationships hold.
func (s *Resource[T]) saveLinks(ctx context.Context, m *T) error {
	for _, f := range s.fields {
		if f.linked == nil {
			continue
		}
		key, err := model.KeyField(f.holds.Elem())
		if err != nil {
			return err
		}
		keys := f.linked(f.path.read(m))
		switch key.Type.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			numbers := make([]int64, len(keys))
			for i, k := range keys {
				numbers[i] = reflect.ValueOf(k).Int()
			}
			_, err = model.Sync(ctx, m, f.Key, numbers)
		default:
			texts := make([]string, len(keys))
			for i, k := range keys {
				texts[i] = fmt.Sprint(k)
			}
			_, err = model.Sync(ctx, m, f.Key, texts)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Creating lets users add an option that is not there yet, without leaving the form. In is
// validated by its Rules, then save stores it and gives back the new option.
func (f Field) Creating[In any](save func(ctx context.Context, in In) (Choice, error), fields ...Field) Field {
	n := f.Choosing.New.copy()
	n.Fields = fields
	n.save = func(r *web.Request) (Choice, error) {
		in, err := validated[In](r, fields, nil)
		if err != nil {
			return Choice{}, err
		}
		return save(r, in)
	}
	f.Choosing.New = n
	return f
}

// AllowCreating decides who may add an option. Only someone who may fill in the field, on the create or the edit
// form, can ever add one; the default lets all of them.
func (f Field) AllowCreating(allow func(ctx context.Context) bool) Field {
	n := f.Choosing.New.copy()
	n.allow = allow
	f.Choosing.New = n
	return f
}

func (c *creating) copy() *creating {
	if c == nil {
		return &creating{}
	}
	own := *c
	return &own
}

func (c *creating) allowed(ctx context.Context) bool {
	return c != nil && (c.allow == nil || c.allow(ctx))
}

func (c *creating) check(key string) error {
	if len(c.Fields) == 0 || c.save == nil {
		return fmt.Errorf("larakit: field %s: a new option needs Creating with fields", key)
	}
	seen := map[string]bool{}
	for _, f := range c.Fields {
		if f.from != nil || f.Choosing.New != nil || f.linked != nil {
			return fmt.Errorf("larakit: field %s: %s of a new option can't get its own choices from the server", key, f.Key)
		}
		if f.Key == "" || seen[f.Key] {
			return fmt.Errorf("larakit: field %s: the fields of a new option need a key of their own", key)
		}
		seen[f.Key] = true
		if err := errors.Join(f.checkChoices(), f.checkLook()); err != nil {
			return err
		}
		if f.see != nil || f.change != nil || f.HiddenIn != nil || f.DisabledIn != nil {
			return fmt.Errorf("larakit: field %s: %s of a new option is always shown", key, f.Key)
		}
	}
	return nil
}

func (s *Resource[T]) addChoice(r *web.Request) *web.Response {
	sel, gate, ok := s.pick(r, func(f Field) bool { return f.Choosing.New != nil })
	if !ok {
		return web.Abort(404)
	}
	n := sel.Choosing.New
	// Adding an option writes a record, so it needs a form that this visitor may send.
	writes := s.canCreate(r) || s.read != nil && s.gate.allows(r, s.name+".update")
	if !writes || !n.allowed(r) || (!gate.open(r, Create) && !gate.open(r, Edit)) {
		return web.Abort(403)
	}
	c, err := n.save(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.Created(map[string]any{"option": c})
}

// Choices sets the options of a select, in order.
func (f Field) Choices(c ...Choice) Field { f.Options = c; return f }

// Searchable puts a search box in a select.
func (f Field) Searchable() Field { f.Choosing.Searchable = true; return f }

// Multiple lets users choose several options. The value is a list.
func (f Field) Multiple() Field {
	if f.File != nil {
		return f.files(func(s *FileSettings) { s.Multiple = true })
	}
	f.Choosing.Multiple = true
	return f
}

// MaxItems limits how many options, files, tags or repeater rows users can have. The form's Rules must still check it.
func (f Field) MaxItems(n int) Field {
	if f.File != nil {
		return f.files(func(s *FileSettings) { s.MaxFiles = n })
	}
	if f.Type == "tags" || f.Type == "repeater" {
		f.Look.MaxItems = n
		return f
	}
	f.Choosing.MaxItems = n
	return f
}

// Clearable lets users choose nothing again.
func (f Field) Clearable() Field { f.Choosing.Clearable = true; return f }

// Native uses the browser's own select, which suits a short list on a phone.
func (f Field) Native() Field { f.Choosing.Native = true; return f }

func (f Field) checkChoices() error {
	c := f.Choosing
	if !hasOptions(f.Type) {
		if f.anyValue || c != (Choosing{}) || f.Options != nil {
			return fmt.Errorf("larakit: field %s is not a select, so it has no choices", f.Key)
		}
		return nil
	}
	if f.Type != "select" && (c.Native || c.Clearable || c.New != nil) {
		return fmt.Errorf("larakit: field %s: only a select can be native or clearable, or add options", f.Key)
	}
	if f.Type != "checkboxes" && f.Type != "select" && (f.from != nil || c.Searchable) {
		return fmt.Errorf("larakit: field %s has its own list, without search", f.Key)
	}
	if c.Multiple != (f.Type == "checkboxes") && (f.Type == "checkboxes" || f.Type == "radio") {
		return fmt.Errorf("larakit: field %s: a radio has one value, a checkbox list several", f.Key)
	}
	if c.Native && (c.Multiple || c.Searchable) {
		return fmt.Errorf("larakit: field %s: the browser's own select can't search or choose several", f.Key)
	}
	if c.MaxItems < 0 || (c.MaxItems > 0 && !c.Multiple) {
		return fmt.Errorf("larakit: field %s: MaxItems needs Multiple", f.Key)
	}
	if f.from != nil {
		if f.Options != nil {
			return fmt.Errorf("larakit: field %s gets its choices from the server, so it has no list", f.Key)
		}
		errs := []error{f.from.check()}
		if c.New != nil {
			errs = append(errs, c.New.check(f.Key))
		}
		return errors.Join(errs...)
	}
	if c.New != nil {
		return fmt.Errorf("larakit: field %s: only a select that asks the server can add options", f.Key)
	}
	seen := map[string]bool{}
	for _, o := range f.Options {
		v := fmt.Sprint(o.Value)
		switch reflect.ValueOf(o.Value).Kind() {
		case reflect.String, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		default:
			return fmt.Errorf("larakit: field %s: a choice must be text, a whole number, true or false", f.Key)
		}
		if v == "" || o.Label == "" || seen[v] {
			return fmt.Errorf("larakit: field %s: choice %q needs a label and a value of its own", f.Key, v)
		}
		seen[v] = true
	}
	return nil
}

func (s *Resource[T]) choose(r *web.Request) *web.Response {
	sel, gate, ok := s.pick(r, func(f Field) bool { return f.from != nil })
	if !ok {
		return web.Abort(404)
	}
	// The options are for those who fill in the form. Someone who only looks gets the labels of
	// what a record they may see already has, and nothing else.
	fills := s.canCreate(r) && gate.open(r, Create) || s.read != nil && s.gate.allows(r, s.name+".update") && gate.open(r, Edit)
	if !fills && !s.holds(r, sel, gate) {
		return web.Abort(403)
	}
	return answer(r, sel.from)
}

// rowOptionRoutes registers where the select of each repeater's rows asks the server for options and adds one. The
// repeater's key is in the path itself, because POST ".../options/{repeater}/{field}" would meet the route of an
// action, ".../{id}/actions/{action}", and the router refuses two patterns that neither is more specific than the other.
func rowOptionRoutes(route *routing.Router, at string, fields []Field, choose, add func(r *web.Request) *web.Response) {
	for _, f := range fields {
		if f.Type != "repeater" {
			continue
		}
		route.Get(at+"/"+f.Key+"/{field}", withRepeater(f.Key, choose))
		route.Post(at+"/"+f.Key+"/{field}", withRepeater(f.Key, add))
	}
}

// withRepeater lets a handler read the repeater of its route as it reads a wildcard.
func withRepeater(key string, h func(r *web.Request) *web.Response) func(r *web.Request) *web.Response {
	return func(r *web.Request) *web.Response {
		r.SetPathValue("repeater", key)
		return h(r)
	}
}

// pick finds the select that a request names: a field of the form, or with a "repeater" in the path a field of that
// repeater's rows. gate is the field whose permissions decide, which is the repeater for a row's select, and sel is the
// select itself. need says what the select must have to be the one asked for.
func (s *Resource[T]) pick(r *web.Request, need func(Field) bool) (sel, gate Field, ok bool) {
	repeater, name := r.PathValue("repeater"), r.PathValue("field")
	if repeater == "" {
		i := slices.IndexFunc(s.fields, func(f Field) bool { return f.Key == name && need(f) })
		if i < 0 {
			return Field{}, Field{}, false
		}
		return s.fields[i], s.fields[i], true
	}
	g := slices.IndexFunc(s.fields, func(f Field) bool { return f.Key == repeater && f.Type == "repeater" })
	if g < 0 {
		return Field{}, Field{}, false
	}
	rows := s.fields[g].Look.Fields
	i := slices.IndexFunc(rows, func(f Field) bool { return f.Key == name && need(f) })
	if i < 0 {
		return Field{}, Field{}, false
	}
	return rows[i], s.fields[g], true
}

// holds says whether every value asked for is one that the record of "record" has in this field,
// and the visitor may see that record and the field.
func (s *Resource[T]) holds(r *web.Request, sel, gate Field) bool {
	q := r.URL.Query()
	asked, id := q["value"], q.Get("record")
	if len(asked) == 0 || id == "" || !gate.seen(r, Edit) {
		return false
	}
	r.SetPathValue("id", id)
	m, err := s.found(r)
	if err != nil || s.loadLinks(r, &m) != nil {
		return false
	}
	var has []string
	if r.PathValue("repeater") != "" {
		has = rowValues(gate.value(&m), sel.Key)
	} else {
		has = texts(sel.value(&m))
	}
	for _, v := range asked {
		if !slices.Contains(has, v) {
			return false
		}
	}
	return true
}

// rowValues reads one key of every row of a repeater's value. A row without the key or with null adds nothing,
// and a list adds each of its items. Numbers are the text that texts gives them.
func rowValues(v any, key string) []string {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var rows []map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&rows) != nil {
		return nil
	}
	var out []string
	for _, row := range rows {
		out = append(out, texts(row[key])...)
	}
	return out
}

// texts reads a value, or a list of them, as texts.
func texts(v any) []string {
	switch v := v.(type) {
	case nil:
		return nil
	case []string:
		return v
	case []any:
		list := make([]string, 0, len(v))
		for _, x := range v {
			list = append(list, fmt.Sprint(x))
		}
		return list
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Slice {
		list := make([]string, 0, rv.Len())
		for i := range rv.Len() {
			list = append(list, fmt.Sprint(rv.Index(i).Interface()))
		}
		return list
	}
	return []string{fmt.Sprint(v)}
}

// answer gives the choices that a select asks for.
func answer(r *web.Request, from *choices) *web.Response {
	q := r.URL.Query()
	var list []Choice
	var err error
	if values := q["value"]; len(values) > choicesAsked {
		return web.Invalid("value", say(r, "server.tooManyValues"))
	} else if len(values) > 0 {
		list, err = from.find(r, values)
	} else {
		list, err = from.search(r, strings.TrimSpace(q.Get("search")))
	}
	if err != nil {
		return web.Fail(err)
	}
	more := !q.Has("value") && len(list) > choicesShown
	if more {
		list = list[:choicesShown]
	}
	return web.JSON(map[string]any{"options": append([]Choice{}, list...), "more": more})
}

func like(text string) string {
	return "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(text) + "%"
}
