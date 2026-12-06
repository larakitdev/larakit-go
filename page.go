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
// browser code. A page with [Page.Component] is drawn by the application's own React component
// instead, with the data that [Page.Load] gives, and runs the page's actions and [Page.Calls]
// from the browser. A page of a plugin loads data with [Page.Load] and the plugin's component draws it.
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
	component   string
	calls       []action.Action[None]
}

// NewPage creates a page. Its address is {panel}/{name}, or {panel}/{plugin}/{name} for a plugin's page,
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

// Load runs each time the page is opened, and the page's component gets its answer as data:
// the application's component that [Page.Component] names, or a plugin's. A page without a
// component shows its widgets instead, and can't load data. A partial reload of data runs it again.
func (p *Page) Load(f func(ctx context.Context) (map[string]any, error)) *Page { p.load = f; return p }

// Component draws the page's body with the application's own React component:
// Component("pages/Report") is resources/js/larakit/components/pages/Report.tsx. Larakit draws
// the menu, the heading, the description and the buttons of [Page.Actions]; the component gets
// the answer of [Page.Load] as data, and run, which runs an action or a call of the page. A page
// with a component has no widgets or form.
func (p *Page) Component(name string) *Page { p.component = name; return p }

// Calls are what the page's component runs on the server with run(name, payload), which are not
// buttons: [Call] makes one. Their permissions are page.{page}.action.{name}, as the buttons'.
func (p *Page) Calls(c ...action.Action[None]) *Page { p.calls = c; return p }

// runnable are the page's buttons and calls, which run at the page's actions/{name}.
func (p *Page) runnable() []action.Action[None] { return slices.Concat(p.actions, p.calls) }

func (p *Page) allowed(ctx context.Context) bool {
	return p.gate.allows(ctx, p.permission) && (p.allow == nil || p.allow(ctx))
}

// prepare checks a page of the panel.
func (p *Page) prepare(types map[string]bool) error {
	if p.label == "" {
		return fmt.Errorf("larakit: the page %s has no label", p.name)
	}
	if p.component != "" {
		if err := checkCustom("page "+p.name, p.component, ""); err != nil {
			return err
		}
		if len(p.widgets) > 0 || p.form != nil {
			return fmt.Errorf("larakit: the page %s has a component, which draws all of it, so it can't have widgets or a form", p.name)
		}
	} else if p.load != nil {
		return fmt.Errorf("larakit: the page %s loads data, which only a page with a component can show; name it with Component, or use widgets", p.name)
	} else if len(p.calls) > 0 {
		return fmt.Errorf("larakit: the page %s has calls, which only a page with a component runs; name it with Component", p.name)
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
	errs = append(errs, p.checkActions(types))
	if p.form != nil {
		errs = append(errs, p.form.check(p.name, types))
	}
	return errors.Join(errs...)
}

// checkActions checks the page's buttons and calls, whose names are one list.
func (p *Page) checkActions(types map[string]bool) error {
	var errs []error
	names := map[string]bool{}
	for _, a := range p.runnable() {
		if names[a.Name()] {
			return fmt.Errorf("larakit: the page %s has two actions named %s", p.name, a.Name())
		}
		names[a.Name()] = true
		errs = append(errs, looks("action", a.Name(), a.Info), checkAsk(a.Name(), a.Form, types))
	}
	return errors.Join(errs...)
}

func (p *Page) icons() []string {
	names := []string{p.icon}
	for _, a := range p.runnable() {
		names = append(names, actionIcons(a.Info)...)
	}
	if p.form != nil {
		names = append(names, itemIcons(p.form.items)...)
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
	for _, a := range p.runnable() {
		list = append(list, Permission{Name: p.permission + ".action." + a.Name(), Label: a.Text, Group: group})
	}
	return list
}

// buttons are the page's buttons that the visitor may run.
func (p *Page) buttons(ctx context.Context) []action.Info {
	actions := []action.Info{}
	for _, a := range p.actions {
		if p.gate.allows(ctx, p.permission+".action."+a.Name()) && a.Allowed(ctx, &None{}) {
			actions = append(actions, said(ctx, a.Info))
		}
	}
	return actions
}

func (p *Page) define(ctx context.Context) map[string]any {
	actions := p.buttons(ctx)
	widgets := []map[string]any{}
	for _, w := range p.widgets {
		if w.allow == nil || w.allow(ctx) {
			widgets = append(widgets, w.define())
		}
	}
	out := map[string]any{"name": p.name, "label": p.label, "icon": p.icon, "group": p.group, "description": p.description, "actions": actions, "widgets": widgets}
	if p.component != "" {
		out["component"] = p.component
	}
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
	actionRoutes(route, base+"/actions/{action}", p.act)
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
	data, err := w.execute(r, nil)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(data)
}

func (p *Page) act(r *web.Request) *web.Response {
	if !p.allowed(r) {
		return web.Abort(403)
	}
	return execAction(r, p.runnable(), p.gate, p.permission+".action", &None{})
}

// data is what the page's Load answers, for its component: an empty object without Load.
func (p *Page) data(ctx context.Context) (map[string]any, error) {
	if p.load == nil {
		return map[string]any{}, nil
	}
	data, err := p.load(ctx)
	if data == nil {
		data = map[string]any{}
	}
	return data, err
}
