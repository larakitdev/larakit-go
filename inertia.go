package larakit

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/head"

	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// The panel's screens are also Inertia pages at their own addresses, drawn by @larakit/react in the
// application's own frontend: /admin/orders lists, /admin/orders/create and /admin/orders/7/edit open the form
// as a modal over the list. They answer with what the JSON endpoints answer, so every rule of those holds here
// too. The pages need the application's inertia.Middleware in the web group.

// The Inertia page components of the panel, which the application's thin files under resources/js/pages/larakit/
// draw with @larakit/react.
const (
	// IndexPage is a screen's list, with a record's form or view as a modal over it.
	IndexPage = "larakit/Resource/Index"
	// DashboardPage is the panel's start: its widgets.
	DashboardPage = "larakit/Dashboard"
	// PanelPage is a page of the panel, a plugin's page or a page of a record.
	PanelPage = "larakit/Page"
	// ProfilePage is the profile of who is signed in.
	ProfilePage = "larakit/Profile"
	// ErrorPage is a 403, 404 or 500 inside the panel, drawn with the panel's menu.
	ErrorPage = "larakit/Error"
	// LoginPage, ForgotPasswordPage and ResetPasswordPage are Larakit's own pages for guests.
	LoginPage          = "larakit/Auth/Login"
	ForgotPasswordPage = "larakit/Auth/ForgotPassword"
	ResetPasswordPage  = "larakit/Auth/ResetPassword"
)

// listScreen is a screen that has a list, which the Inertia pages draw.
type listScreen interface {
	Screen
	index(r *web.Request) *web.Response
	act(r *web.Request) *web.Response
}

// pageScreen is a screen that has a list and a form.
type pageScreen interface {
	listScreen
	show(r *web.Request) *web.Response
	store(r *web.Request) *web.Response
	edit(r *web.Request) *web.Response
	canCreate(ctx context.Context) bool
}

// recordPaged is a screen whose records have pages of their own, such as /admin/posts/7/history.
type recordPaged interface {
	pagesOfRecord() []*Page
	onRecord(page *Page, h func(p *Page, r *web.Request) *web.Response) func(r *web.Request) *web.Response
}

func (p *Panel) inertiaRoutes(route *routing.Router) {
	// Each page takes a POST too: a form on it that the browser sent before the scripts ran (see earlyForm).
	route.Get(p.Path, p.dashboardPage)
	route.Post(p.Path, earlyForm)
	if a := p.pages(); a != nil && !a.noProfile {
		route.Post(p.Path+"/profile", earlyForm)
		route.Get(p.Path+"/profile", func(r *web.Request) *web.Response { return p.render(r, ProfilePage, inertia.Props{}, nil) })
	}
	route.Post(p.Path+"/preview", p.startPreview)
	route.Delete(p.Path+"/preview", p.endPreview)
	route.Post(p.Path+"/tenant", p.chooseTenant)
	route.Post(p.Path+"/mode", p.chooseMode)
	for _, pg := range p.Pages {
		route.Post(p.Path+"/"+pg.name, func(r *web.Request) *web.Response {
			if !pg.allowed(r) {
				return web.Abort(403)
			}
			return earlyForm(r)
		})
		route.Get(p.Path+"/"+pg.name, func(r *web.Request) *web.Response {
			if !pg.allowed(r) {
				return web.Abort(403)
			}
			return p.pageWithData(r, pg, inertia.Props{"page": pg.define(r), "at": pg.name})
		})
	}
	for _, plugin := range p.Plugins {
		for _, pg := range plugin.Pages {
			name := plugin.manifest.ID + "/" + pg.name
			route.Get(p.Path+"/"+name+"/{rest...}", p.pluginPage(name, pg))
			route.Get(p.Path+"/"+name, p.pluginPage(name, pg))
			early := func(r *web.Request) *web.Response {
				if !pg.allowed(r) {
					return web.Abort(403)
				}
				return earlyForm(r)
			}
			route.Post(p.Path+"/"+name+"/{rest...}", early)
			route.Post(p.Path+"/"+name, early)
		}
	}
	for _, s := range p.screens {
		s, ok := s.(listScreen)
		if !ok {
			continue
		}
		base := p.Path + "/" + s.key()
		seen := func(h func(r *web.Request) *web.Response) func(r *web.Request) *web.Response {
			return func(r *web.Request) *web.Response {
				if !s.visible(r) {
					return web.Abort(403)
				}
				return h(r)
			}
		}
		route.Get(base, seen(func(r *web.Request) *web.Response { return p.listPage(r, s, nil, nil) }))
		route.Post(base+"/{id}/actions/{action}", seen(func(r *web.Request) *web.Response {
			res := s.act(r)
			body, ok := answered(res)
			if !ok {
				return res
			}
			var said struct {
				Message string `json:"message"`
			}
			_ = json.Unmarshal(body, &said)
			flash(r, "success", cmp.Or(said.Message, say(r, "form.done")))
			return web.Redirect(p.listURL(r, s)).WithStatus(http.StatusSeeOther)
		}))
		f, ok := s.(pageScreen)
		if !ok {
			continue
		}
		route.Post(base+"/create", seen(earlyForm))
		route.Post(base+"/{id}", seen(earlyForm))
		route.Post(base+"/{id}/edit", seen(earlyForm))
		route.Get(base+"/create", seen(func(r *web.Request) *web.Response {
			if c, ok := f.(interface{ creatable() bool }); ok && !c.creatable() {
				// A resource that never creates has no create page.
				return web.Abort(404)
			}
			if !f.canCreate(r) {
				return web.Abort(403)
			}
			return p.listPage(r, f, map[string]any{"mode": "create"}, nil)
		}))
		route.Get(base+"/{id}", seen(func(r *web.Request) *web.Response {
			if view, _ := f.define(r)["view"].(bool); !view {
				// Without a view, a record's address is its form.
				at := base + "/" + url.PathEscape(r.PathValue("id")) + "/edit"
				if q := r.URL.RawQuery; q != "" {
					at += "?" + q
				}
				return web.Redirect(at)
			}
			return p.recordModal(r, f, "view")
		}))
		route.Get(base+"/{id}/edit", seen(func(r *web.Request) *web.Response { return p.recordModal(r, f, "edit") }))
		route.Post(base, seen(func(r *web.Request) *web.Response {
			return p.saved(r, f, f.store(r), say(r, "table.created"))
		}))
		route.Put(base+"/{id}", seen(func(r *web.Request) *web.Response {
			return p.saved(r, f, f.edit(r), say(r, "form.saved"))
		}))
		if rp, ok := s.(recordPaged); ok {
			for _, pg := range rp.pagesOfRecord() {
				route.Post(base+"/{id}/"+pg.name, seen(earlyForm))
				route.Get(base+"/{id}/"+pg.name, seen(rp.onRecord(pg, func(pg *Page, r *web.Request) *web.Response {
					res := f.show(r)
					if _, ok := answered(res); !ok {
						return res
					}
					id := r.PathValue("id")
					return p.render(r, PanelPage, inertia.Props{
						"page":   pg.define(r),
						"at":     s.key() + "/" + url.PathEscape(id) + "/pages/" + pg.name,
						"back":   map[string]any{"href": base, "label": screenLabel(f, r)},
						"record": id,
					}, nil)
				})))
			}
		}
	}
	// Any other address in the panel is not found, drawn as the panel's own page.
	route.Any(p.Path+"/{rest...}", func(*web.Request) *web.Response { return web.Abort(404) })
}

// earlyForm sends a form the browser sent itself back to its page, and answers anything else as not found.
func earlyForm(r *web.Request) *web.Response {
	if sentEarly(r) {
		return backToThePage(r)
	}
	return web.Abort(404)
}

// sentEarly reports whether r is a form the browser sent itself, before the panel's scripts took it over: a POST
// in a form's own encoding, which is no Inertia visit. The scripts send every form as JSON to an endpoint of its
// own, so such a POST lands on the address of the page the form is on.
func sentEarly(r *web.Request) bool {
	if r.Method != http.MethodPost || r.Header.Get("X-Inertia") != "" {
		return false
	}
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return kind == "application/x-www-form-urlencoded" || kind == "multipart/form-data" || kind == "text/plain"
}

// backToThePage sends the browser back to the page it posted from, to fill the form in again once the scripts run.
// A 303 makes it a GET, so the fields go nowhere and reloading doesn't post them again.
func backToThePage(r *web.Request) *web.Response {
	return web.Redirect(r.URL.RequestURI()).WithStatus(http.StatusSeeOther)
}

// screenLabel is what a screen is called, as its definition says.
func screenLabel(s Screen, r *web.Request) string {
	label, _ := s.define(r)["label"].(string)
	return label
}

// recordModal is the list with a record open over it, to edit or to view.
func (p *Panel) recordModal(r *web.Request, s pageScreen, mode string) *web.Response {
	var m any
	var res *web.Response
	if own, ok := s.(ownPaged); ok {
		m, res = own.shown(r)
	} else {
		res = s.show(r)
	}
	record, ok := answered(res)
	if !ok {
		return res
	}
	return p.listPage(r, s, map[string]any{"mode": mode, "record": record}, m)
}

// ownPaged is a screen whose own pages, list, create, edit or view, can have a Load, as a resource's Pages give
// them.
type ownPaged interface {
	shown(r *web.Request) (any, *web.Response)
	loads(page string) bool
	pageData(ctx context.Context, page string, record any) (map[string]any, error)
}

// dashboardPage is the panel's start: the dashboard's widgets, or the first screen when there are none.
func (p *Panel) dashboardPage(r *web.Request) *web.Response {
	def := p.definition(r)
	widgets, _ := def["dashboard"].([]map[string]any)
	if len(widgets) == 0 {
		if menu, _ := p.panelProp(def)["menu"].([]map[string]any); len(menu) > 0 {
			return web.Redirect(menu[0]["href"].(string))
		}
		widgets = []map[string]any{}
	}
	return p.render(r, DashboardPage, inertia.Props{"dashboard": widgets}, def)
}

// pluginPage is a plugin's page, which the plugin's ui draws. Its data comes with the page, so the server
// draws it too; what follows the page in the address is rest.
func (p *Panel) pluginPage(name string, pg *Page) func(r *web.Request) *web.Response {
	return func(r *web.Request) *web.Response {
		if !pg.allowed(r) {
			return web.Abort(403)
		}
		rest := strings.TrimPrefix(strings.TrimPrefix(r.URL.EscapedPath(), p.Path+"/"+name), "/")
		page := map[string]any{"type": name, "label": pg.label, "icon": pg.icon, "group": pg.group, "actions": pg.buttons(r)}
		return p.pageWithData(r, pg, inertia.Props{"page": page, "at": "plugins/" + name, "rest": rest})
	}
}

// pageWithData is a page that a component draws, the application's or a plugin's, with what the page's Load
// answers as data, so the server draws it too. A partial reload of data runs Load again. A page of widgets has
// no data.
func (p *Panel) pageWithData(r *web.Request, pg *Page, props inertia.Props) *web.Response {
	if (pg.component != "" || pg.load != nil) && asked(r, PanelPage)("data") {
		data, err := pg.data(r)
		if err != nil {
			return web.Fail(err)
		}
		props["data"] = data
	}
	return p.render(r, PanelPage, props, nil)
}

// render is one of the panel's Inertia pages, with the panel as the larakit prop. def is the panel's definition
// when the handler has it already.
func (p *Panel) render(r *web.Request, component string, props inertia.Props, def map[string]any) *web.Response {
	if asked(r, component)("larakit") {
		if def == nil {
			def = p.definition(r)
		}
		props["larakit"] = once("larakit", p.panelProp(def))
	}
	props["path"] = p.Path
	return inertia.Render(component, props)
}

// errorPages draws a 403, 404 or 500 of a page in the panel as the panel's own page, with its menu, for an Inertia
// visit of any method, so Inertia's client never shows an error in its modal. A request for a whole page (the
// address typed in, a reload) is the application's when its inertia.Middleware has an ErrorPage: errorFallback
// draws Larakit's only when nothing else did. The JSON endpoints answer as before, and a failure in debug mode keeps
// Laravel's page.
func (p *Panel) errorPages(r *web.Request, next web.Next) *web.Response {
	res := next(r)
	cause := res.Cause()
	switch {
	case cause == nil, res.Status != 403 && res.Status != 404 && res.Status < 500, r.ExpectsJSON(),
		strings.HasPrefix(r.URL.Path, p.Path+"/api/"):
		return res
	case res.Status >= 500 && config.From(r).App.Debug:
		return res
	}
	status := min(res.Status, 500)
	head.ErrorPage(r, status)
	page := web.Handler(func(r *web.Request) *web.Response {
		return p.render(r, ErrorPage, inertia.Props{"status": status}, nil).WithStatus(status)
	}).Respond(r)
	if r.Header.Get("X-Inertia") != "" {
		return page
	}
	held, _ := r.Context().Value(errorPageKey{}).(*errorPageHeld)
	if held == nil {
		return page
	}
	held.page = page
	return res
}

// errorPageKey holds the panel's error page of a request for a whole page, until errorFallback knows whether the
// application drew its own.
type errorPageKey struct{}

type errorPageHeld struct{ page *web.Response }

// errorFallback runs in the web group outside the application's inertia.Middleware, which comes later. A response
// that still has its error there was drawn by nobody's error page, so the panel's is sent instead.
func errorFallback(r *web.Request, next web.Next) *web.Response {
	held := &errorPageHeld{}
	res := next(r.WithContext(context.WithValue(r.Context(), errorPageKey{}, held)))
	if held.page == nil || res.Cause() == nil {
		return res
	}
	held.page.Header.Add("Vary", "X-Inertia")
	return held.page
}

// listPage is the list of a screen, with the form open over it when modal is given. record is the record the
// modal shows, a *T, for the Load of its page.
func (p *Panel) listPage(r *web.Request, s listScreen, modal map[string]any, record any) *web.Response {
	wanted := asked(r, IndexPage)
	props := inertia.Props{
		"path":  p.Path,
		"query": listQuery(r),
	}
	// A partial reload of the page's data alone runs its Load, not the table's query.
	if wanted("table") {
		res := s.index(r)
		table, ok := answered(res)
		if !ok {
			return res
		}
		props["table"] = table
	}
	// The page's own component gets what the page's Load answers as data. A partial reload of data runs Load again.
	page := "list"
	if modal != nil {
		page, _ = modal["mode"].(string)
	}
	if own, ok := s.(ownPaged); ok && own.loads(page) && wanted("data") {
		data, err := own.pageData(r, page, record)
		if err != nil {
			return web.Fail(err)
		}
		props["data"] = data
	}
	// The panel and the screen change only with a deploy, a permission or the language, so a partial reload of
	// the table leaves them out, and a visit to another page sends them only to a browser that doesn't hold them.
	if wanted("larakit") {
		props["larakit"] = once("larakit", p.panelProp(p.definition(r)))
	}
	if wanted("screen") {
		props["screen"] = once("screen", s.define(r))
	}
	// A nil map would be {}: the page reads null as "no modal".
	props["modal"] = nil
	if modal != nil {
		props["modal"] = modal
	}
	return inertia.Render(IndexPage, props)
}

// pageProtocol is the version of the props of Larakit's Inertia pages, as larakit.protocol on every page. The JSON
// endpoints, such as {p}/api/panel, keep protocol 1.
const pageProtocol = 2

// panelKeys are what the larakit prop keeps of the panel's definition: what draws the layout around a page.
var panelKeys = []string{"name", "logo", "logoDark", "icons", "locale", "dir", "messages", "dates", "theme", "layout",
	"parts", "user", "userMenu", "links", "notifications", "profile", "topbarActions", "preview", "hooks", "tenancy", "mode"}

// panelProp is the panel as every Inertia page carries it: the layout, who is signed in, the texts and the menu.
// The definition of a screen goes only with its own page, as screen, so the first visit doesn't carry every
// screen's columns, fields and filters.
func (p *Panel) panelProp(def map[string]any) map[string]any {
	path := p.Path
	out := map[string]any{"protocol": pageProtocol}
	for _, key := range panelKeys {
		if v, ok := def[key]; ok {
			out[key] = v
		}
	}
	menu := []map[string]any{}
	item := func(name, label, icon, group string) map[string]any {
		return map[string]any{"name": name, "label": label, "icon": icon, "group": group, "href": path + "/" + name}
	}
	if widgets, _ := def["dashboard"].([]map[string]any); len(widgets) > 0 {
		messages, _ := def["messages"].(map[string]string)
		home := item("dashboard", cmp.Or(messages["nav.dashboard"], "Dashboard"), "home", "")
		home["href"] = path
		menu = append(menu, home)
	}
	resources, _ := def["resources"].([]map[string]any)
	for _, s := range resources {
		label, _ := s["label"].(string)
		icon, _ := s["icon"].(string)
		group, _ := s["group"].(string)
		it := item(s["name"].(string), label, icon, group)
		for _, flag := range []string{"badge", "globalSearch"} {
			if on, _ := s[flag].(bool); on {
				it[flag] = true
			}
		}
		menu = append(menu, it)
	}
	pages, _ := def["pages"].([]map[string]any)
	for _, pg := range pages {
		name, _ := pg["type"].(string)
		if name == "" {
			name, _ = pg["name"].(string)
		}
		label, _ := pg["label"].(string)
		icon, _ := pg["icon"].(string)
		group, _ := pg["group"].(string)
		menu = append(menu, item(name, label, icon, group))
	}
	out["menu"] = orderMenu(menu, p.MenuGroups)
	out["plugins"] = p.pluginsProp(def)
	return out
}

// pluginsProp is what the browser needs of the panel's plugins: whether each has a ui that draws it, and the parts, bars
// and hooks it draws.
func (p *Panel) pluginsProp(def map[string]any) []map[string]any {
	drawn := map[any]bool{}
	for _, plugin := range p.Plugins {
		drawn[plugin.manifest.ID] = plugin.manifest.UI != ""
	}
	out := []map[string]any{}
	listed, _ := def["plugins"].([]map[string]any)
	for _, plugin := range listed {
		entry := map[string]any{"id": plugin["id"], "name": plugin["name"], "version": plugin["version"],
			"replaces": plugin["replaces"], "bars": plugin["bars"], "hooks": []string{}}
		if hooks, ok := plugin["hooks"].([]string); ok {
			entry["hooks"] = hooks
		}
		entry["ui"] = drawn[plugin["id"]]
		out = append(out, entry)
	}
	return out
}

// once is a prop the browser keeps across visits. Its key is a fingerprint of what it says, so a browser that holds
// another visitor's menu, another language or an older deploy is sent it again, while one that holds this very
// value gets only the key.
func once(name string, value any) *inertia.Prop {
	raw, _ := json.Marshal(value)
	sum := sha256.Sum256(raw)
	return inertia.Once(value).As(name + ":" + hex.EncodeToString(sum[:8]))
}

// asked reports whether the page is to carry a prop: a partial reload names the props it wants.
func asked(r *web.Request, component string) func(string) bool {
	if r.Header.Get("X-Inertia-Partial-Component") != component {
		return func(string) bool { return true }
	}
	only := strings.Split(r.Header.Get("X-Inertia-Partial-Data"), ",")
	for i := range only {
		only[i] = strings.TrimSpace(only[i])
	}
	return func(key string) bool { return slices.Contains(only, key) }
}

// saved turns the answer of a store or an update into an Inertia one: back to the list with a message when it
// worked, back to the form with the field errors when it did not.
func (p *Panel) saved(r *web.Request, s pageScreen, res *web.Response, message string) *web.Response {
	if res.Status == http.StatusConflict {
		// Someone else saved the record since the form was opened.
		flash(r, "danger", say(r, "server.changed"))
		return web.Back().WithStatus(http.StatusSeeOther)
	}
	if _, ok := answered(res); !ok {
		// Field errors go back to the form through the session, as Inertia expects.
		return res
	}
	flash(r, "success", message)
	return web.Redirect(p.listURL(r, s)).WithStatus(http.StatusSeeOther)
}

// listURL is the list the visitor came from, with its search, sort, filters and page.
func (p *Panel) listURL(r *web.Request, s listScreen) string {
	at := p.Path + "/" + s.key()
	if q := r.URL.RawQuery; q != "" {
		return at + "?" + q
	}
	return at
}

// listQuery is what the list was asked for, so the page can show it in its search box, sort and filters.
func listQuery(r *web.Request) map[string]any {
	out := map[string]any{}
	filters := map[string]any{}
	for key, values := range r.URL.Query() {
		if name, ok := strings.CutPrefix(key, "filter."); ok {
			if len(values) == 1 {
				filters[name] = values[0]
			} else {
				filters[name] = values
			}
			continue
		}
		if len(values) > 0 {
			out[key] = values[0]
		}
	}
	out["filters"] = filters
	return out
}

// answered is the JSON of a handler that worked. A failed answer, such as a 403 or field errors, is left to
// Laravel, which draws it as Inertia expects.
func answered(res *web.Response) (json.RawMessage, bool) {
	if res.Status >= 300 || res.Cause() != nil || res.Body == nil {
		return nil, false
	}
	return sorted(res.Body), true
}

// sorted is JSON with the keys of every object in order. web.JSON writes a map's keys in any order, so without it
// the same rows would be different bytes on every request.
func sorted(raw []byte) json.RawMessage {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return raw
	}
	out, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return out
}

func flash(r *web.Request, kind, message string) {
	if r.HasSession() {
		inertia.Flash(r, "larakit", map[string]string{"type": kind, "message": message})
	}
}
