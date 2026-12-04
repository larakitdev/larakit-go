package larakit

import (
	"context"
	"slices"

	"go.laravel.com/web"
)

// Page is a page that a plugin adds to the menu. [NewPage] creates one.
type Page struct {
	name, label string
	icon, group string
	allow       func(ctx context.Context) bool
	gate        gate
	permission  string
	load        func(ctx context.Context) (map[string]any, error)
}

// NewPage creates a page. name is in pages of the plugin's larakit.json. load runs each time
// the page is opened, and the plugin's component shows its answer.
func NewPage(name, label string, load func(ctx context.Context) (map[string]any, error)) *Page {
	return &Page{name: name, label: label, load: load}
}

// Allow decides who may open the page. The default is everyone in the panel.
// It does not cover the plugin's own routes: those check for themselves.
func (p *Page) Allow(f func(ctx context.Context) bool) *Page { p.allow = f; return p }

// Icon is the page's picture in the menu.
func (p *Page) Icon(name string) *Page { p.icon = name; return p }

// Group puts the page below a heading in the menu.
func (p *Page) Group(heading string) *Page { p.group = heading; return p }

func (p *Page) allowed(ctx context.Context) bool {
	return p.gate.allows(ctx, p.permission) && (p.allow == nil || p.allow(ctx))
}

func (p *Plugin) page(r *web.Request) *web.Response {
	name := r.PathValue("page")
	i := slices.IndexFunc(p.Pages, func(page *Page) bool { return page.name == name })
	if i < 0 {
		return web.Abort(404)
	}
	if !p.Pages[i].allowed(r) {
		return web.Abort(403)
	}
	data, err := p.Pages[i].load(r)
	if err != nil {
		return web.Fail(err)
	}
	if data == nil {
		data = map[string]any{}
	}
	return web.JSON(data)
}
