package larakit

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/larakitdev/larakit-go/action"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// Page is a page of its own in the menu. [NewPage] creates one.
//
// A page in [Panel.Pages] shows a heading, a description, buttons and widgets, and needs no
// browser code. A page of a plugin loads data with [Page.Load] and the plugin's component draws it.
type Page struct {
	name, label string
	icon, group string
	description string
	widgets     []*Widget
	actions     []action.Action[None]
	allow       func(ctx context.Context) bool
	gate        gate
	permission  string
	load        func(ctx context.Context) (map[string]any, error)
	form        *PageForm
}

// NewPage creates a page. Its address is #/{name}, or #/{plugin}/{name} for a plugin's page,
// whose name is in pages of the plugin's larakit.json.
func NewPage(name, label string) *Page {
	return &Page{name: name, label: label}
}

// Allow decides who may open the page. The default is everyone in the panel.
// It does not cover a plugin's own routes: those check for themselves.
func (p *Page) Allow(f func(ctx context.Context) bool) *Page { p.allow = f; return p }

// Icon is the page's picture in the menu.
func (p *Page) Icon(name string) *Page { p.icon = name; return p }

// Group puts the page below a heading in the menu.
func (p *Page) Group(heading string) *Page { p.group = heading; return p }

// Description is a line of text under the page's heading.
func (p *Page) Description(text string) *Page { p.description = text; return p }

// Widgets puts widgets on the page, as on the dashboard. Each name is used once on the page.
func (p *Page) Widgets(w ...*Widget) *Page { p.widgets = w; return p }

// Actions puts buttons next to the heading. [HeaderAction] and [HeaderAsk] create them. Their
// permissions are page.{page}.action.{name}.
func (p *Page) Actions(a ...action.Action[None]) *Page { p.actions = a; return p }

// Load runs each time a plugin's page is opened, and the plugin's component shows its answer.
// Only a plugin's page loads data: a page of the panel shows its widgets.
func (p *Page) Load(f func(ctx context.Context) (map[string]any, error)) *Page { p.load = f; return p }

func (p *Page) allowed(ctx context.Context) bool {
	return p.gate.allows(ctx, p.permission) && (p.allow == nil || p.allow(ctx))
}

// prepare checks a page of the panel.
func (p *Page) prepare(types map[string]bool) error {
	if p.label == "" {
		return fmt.Errorf("larakit: the page %s has no label", p.name)
	}
	if p.load != nil {
		return fmt.Errorf("larakit: the page %s loads data, which only a plugin's page can show; use widgets", p.name)
	}
	var errs []error
	names := map[string]bool{}
	for _, w := range p.widgets {
		if w == nil || !validName.MatchString(w.name) || names[w.name] {
			return fmt.Errorf("larakit: a widget of the page %s needs a unique name of lowercase letters, digits and dashes", p.name)
		}
		names[w.name] = true
		errs = append(errs, w.prepare(types))
	}
	names = map[string]bool{}
	for _, a := range p.actions {
		if names[a.Name()] {
			return fmt.Errorf("larakit: the page %s has two actions named %s", p.name, a.Name())
		}
		names[a.Name()] = true
		errs = append(errs, looks("action", a.Name(), a.Info), checkAsk(a.Name(), a.Form, types))
	}
	if p.form != nil {
		errs = append(errs, p.form.check(p.name, types))
	}
	return errors.Join(errs...)
}

func (p *Page) icons() []string {
	names := []string{p.icon}
	for _, a := range p.actions {
		names = append(names, a.Symbol)
	}
	return names
}

func (p *Page) bind(g gate) []Permission { return p.bindAs(g, "page."+p.name, p.label, "View") }

// bindAs gives the page its permission, which its buttons' start with.
func (p *Page) bindAs(g gate, permission, group, label string) []Permission {
	p.gate, p.permission = g, permission
	list := []Permission{{Name: p.permission, Label: label, Group: group}}
	if p.form != nil {
		list = append(list, Permission{Name: p.permission + ".save", Label: "Save", Group: group})
	}
	for _, a := range p.actions {
		list = append(list, Permission{Name: p.permission + ".action." + a.Name(), Label: a.Text, Group: group})
	}
	return list
}

func (p *Page) define(ctx context.Context) map[string]any {
	actions := []action.Info{}
	for _, a := range p.actions {
		if p.gate.allows(ctx, p.permission+".action."+a.Name()) && a.Allowed(ctx, &None{}) {
			actions = append(actions, said(ctx, a.Info))
		}
	}
	widgets := []map[string]any{}
	for _, w := range p.widgets {
		if w.allow == nil || w.allow(ctx) {
			widgets = append(widgets, w.define())
		}
	}
	out := map[string]any{"name": p.name, "label": p.label, "icon": p.icon, "group": p.group, "description": p.description, "actions": actions, "widgets": widgets}
	if p.form != nil {
		out["form"] = map[string]any{
			"fields":  p.form.shown(ctx),
			"items":   p.form.places,
			"columns": cmp.Or(p.form.columns, 1),
			"canSave": p.canSave(ctx),
		}
	}
	return out
}

func (p *Page) routes(route *routing.Router, prefix string) {
	base := prefix + "/api/" + p.name
	route.Get(base+"/widgets/{widget}", p.widget)
	route.Post(base+"/actions/{action}", p.act)
	if p.form != nil {
		route.Get(base+"/form", p.values)
		route.Post(base+"/form", p.saveForm)
	}
}

func (p *Page) widget(r *web.Request) *web.Response {
	if !p.allowed(r) {
		return web.Abort(403)
	}
	i := slices.IndexFunc(p.widgets, func(w *Widget) bool { return w.name == r.PathValue("widget") })
	if i < 0 {
		return web.Abort(404)
	}
	w := p.widgets[i]
	if w.allow != nil && !w.allow(r) {
		return web.Abort(403)
	}
	data, err := w.load(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(data)
}

func (p *Page) act(r *web.Request) *web.Response {
	if !p.allowed(r) {
		return web.Abort(403)
	}
	name := r.PathValue("action")
	if !slices.ContainsFunc(p.actions, func(a action.Action[None]) bool { return a.Name() == name }) {
		return web.Abort(404)
	}
	if !p.gate.allows(r, p.permission+".action."+name) {
		return web.Abort(403)
	}
	msg, err := action.Execute(r, p.actions, name, &None{})
	switch {
	case errors.Is(err, action.ErrForbidden):
		return web.Abort(403)
	case err != nil:
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"message": msg})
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
