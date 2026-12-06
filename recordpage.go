package larakit

import (
	"context"
	"fmt"

	"go.laravel.com/web"
)

type recordKey struct{}

// Record is the record whose page is open, for the widgets and buttons of a page in
// [Resource.RecordPages]. It is nil anywhere else, such as when the panel describes the buttons.
func Record[T any](ctx context.Context) *T {
	m, _ := ctx.Value(recordKey{}).(*T)
	return m
}

// RecordPages gives each record pages of its own, such as its history: /admin/posts/7/history.
// [NewPage] creates them, with widgets and buttons, which read the record with [Record].
// They are in the ⋮ menu of each row. Their permissions are {screen}.page.{name} and
// {screen}.page.{name}.action.{action}.
func (s *Resource[T]) RecordPages(pages ...*Page) *Resource[T] { s.pages = pages; return s }

func (s *Resource[T]) checkPages(types map[string]bool) error {
	seen := map[string]bool{}
	for _, p := range s.pages {
		if p == nil || !validName.MatchString(p.name) || p.name == "edit" || p.name == "new" || seen[p.name] {
			return fmt.Errorf("larakit: a record page of %s needs a unique name of lowercase letters, digits and dashes, other than edit and new", s.name)
		}
		seen[p.name] = true
		if p.form != nil {
			return fmt.Errorf("larakit: the record page %s of %s has a form, which only a page of the panel has", p.name, s.name)
		}
		if p.component != "" {
			return fmt.Errorf("larakit: the record page %s of %s has a component, which only a page of the panel has", p.name, s.name)
		}
		if err := p.prepare(types); err != nil {
			return err
		}
	}
	return nil
}

func (s *Resource[T]) bindPages(g gate) []Permission {
	var list []Permission
	for _, p := range s.pages {
		list = append(list, p.bindAs(g, s.name+".page."+p.name, s.label, p.label)...)
	}
	return list
}

func (s *Resource[T]) definePages(ctx context.Context) []map[string]any {
	list := []map[string]any{}
	for _, p := range s.pages {
		if p.allowed(ctx) {
			list = append(list, p.define(ctx))
		}
	}
	return list
}

// onRecord runs a handler of a record page with the record of the address.
func (s *Resource[T]) onRecord(page *Page, h func(p *Page, r *web.Request) *web.Response) func(r *web.Request) *web.Response {
	return func(r *web.Request) *web.Response {
		if !page.allowed(r) {
			return web.Abort(403)
		}
		m, err := s.found(r)
		if err != nil {
			return web.Fail(err)
		}
		return h(page, r.WithContext(context.WithValue(r.Context(), recordKey{}, &m)))
	}
}
