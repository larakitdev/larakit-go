package larakit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"go.laravel.com/web"
)

// PageForm is a form on a page of the panel, such as the settings of a shop. [NewPageForm]
// creates one, and [Page.Form] puts it on a page.
type PageForm struct {
	items   []Item
	fields  []Field
	places  []any
	columns int
	input   reflect.Type
	load    func(ctx context.Context) (any, error)
	save    func(r *web.Request, k *known) (string, error)
}

// NewPageForm makes a form for a page. It accepts [Field] values and layout groups such as
// [Section], [Tabs], [Fieldset] and [Grid]. load gives the values the form starts with, by the JSON
// names of In. save gets what the visitor typed, validated by the rules of In, and answers with
// a message:
//
//	larakit.NewPageForm(loadSettings, saveSettings,
//		larakit.TextInput("name").Label("Shop name"),
//		larakit.Toggle("open"))
func NewPageForm[In any](load func(ctx context.Context) (In, error), save func(ctx context.Context, in In) (string, error), items ...Item) *PageForm {
	fields, _ := layout(items)
	return &PageForm{
		items: append([]Item{}, items...),
		input: reflect.TypeFor[In](),
		load:  func(ctx context.Context) (any, error) { return load(ctx) },
		save: func(r *web.Request, k *known) (string, error) {
			in, err := validated[In](r, fields, k)
			if err != nil {
				return "", err
			}
			return save(r, in)
		},
	}
}

// Columns sets how many fields sit side by side on top level of the page form.
func (f *PageForm) Columns(n int) *PageForm { f.columns = n; return f }

// Form puts a form on the page, with a Save button. Saving needs the permission
// page.{page}.save; without it, the form is shown read only.
func (p *Page) Form(f *PageForm) *Page { p.form = f; return p }

func (f *PageForm) check(page string, types map[string]bool) error {
	if len(f.items) == 0 {
		return fmt.Errorf("larakit: the form of the page %s has no fields", page)
	}
	if f.columns < 0 || f.columns > 12 {
		return fmt.Errorf("larakit: page %s: a form has from 1 to 12 columns", page)
	}
	fields, places := layout(f.items)
	if len(fields) == 0 {
		return fmt.Errorf("larakit: the form of the page %s has no fields", page)
	}
	var errs []error
	seen := map[string]bool{}
	for _, field := range fields {
		if seen[field.Key] {
			return fmt.Errorf("larakit: the form of the page %s has two fields named %s", page, field.Key)
		}
		seen[field.Key] = true
		errs = append(errs, checkFieldTypes(types, []Field{field}), field.checkLook(), field.checkRowSecrets(), field.checkChoices())
		if field.Choosing.Remote || field.Choosing.New != nil || field.Type == "hidden" || field.Type == "file" {
			errs = append(errs, fmt.Errorf("larakit: page %s: a field of a page's form can't be remote, create options, be hidden or upload files", page))
		} else if i := slices.IndexFunc(field.Look.Fields, refusedInPlainForm); i >= 0 {
			errs = append(errs, fmt.Errorf("larakit: page %s: field %s.%s of a page's form can't be remote, create options, be hidden or upload files", page, field.Key, field.Look.Fields[i].Key))
		}
	}
	errs = append(errs, checkLayout(f.items, seen, ""), checkInput("page "+page, f.input, fields))
	f.fields, f.places = fields, places
	return errors.Join(errs...)
}

func (p *Page) canSave(ctx context.Context) bool {
	return p.gate.allows(ctx, p.permission+".save")
}

// values reads the form's values. A secret field, such as a password, starts empty.
func (p *Page) values(r *web.Request) *web.Response {
	if p.form == nil {
		return web.Abort(404)
	}
	if !p.allowed(r) {
		return web.Abort(403)
	}
	in, err := p.form.load(r)
	if err != nil {
		return web.Fail(err)
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return web.Fail(err)
	}
	all := map[string]any{}
	if err := json.Unmarshal(raw, &all); err != nil {
		return web.Fail(fmt.Errorf("larakit: the form of the page %s loads %T, which is not an object", p.name, in))
	}
	values := map[string]any{}
	for _, f := range p.form.fields {
		if !f.secret() && f.seen(r, Edit) {
			values[f.Key] = all[f.Key]
		}
	}
	return web.JSON(map[string]any{"values": values})
}

// shown are the fields of the form as this visitor sees them.
func (f *PageForm) shown(ctx context.Context) []Field {
	list := []Field{}
	for _, field := range f.fields {
		if !field.seen(ctx, Edit) {
			continue
		}
		if !field.open(ctx, Edit) {
			field.DisabledIn = []string{Create, Edit}
		}
		list = append(list, field.inLanguage(ctx))
	}
	return list
}

// guarded keeps what the visitor may not change as it was, and drops what is no field.
func (f *PageForm) guarded(r *web.Request) (*web.Request, *known, error) {
	var closed []Field
	for _, field := range f.fields {
		if !field.open(r, Edit) {
			closed = append(closed, field)
		}
	}
	kept := map[string]any{}
	if len(closed) > 0 {
		all, err := f.now(r)
		if err != nil {
			return nil, nil, err
		}
		for _, field := range closed {
			if v, ok := all[field.Key]; ok && !field.secret() {
				kept[field.Key] = v
			}
		}
	}
	own, err := guard(r, closed, kept, f.fields)
	return own, knows(r, closed, func() (map[string]any, error) { return f.now(r) }), err
}

// now are the values that the page has, with the numbers exactly as they are.
func (f *PageForm) now(ctx context.Context) (map[string]any, error) {
	in, err := f.load(ctx)
	if err != nil {
		return nil, err
	}
	v, err := plainJSON(in)
	all, _ := v.(map[string]any)
	if err == nil && all == nil {
		err = fmt.Errorf("larakit: a page's form loads %T, which is not an object", in)
	}
	return all, err
}

func (p *Page) saveForm(r *web.Request) *web.Response {
	if p.form == nil {
		return web.Abort(404)
	}
	if !p.allowed(r) || !p.canSave(r) {
		return web.Abort(403)
	}
	own, k, err := p.form.guarded(r)
	if err != nil {
		return web.Fail(err)
	}
	msg, err := p.form.save(own, k)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"message": msg})
}
