package larakit

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// The panel's screens are also Inertia pages at their own addresses, drawn by @larakit/react in the
// application's own frontend: /admin/orders lists, /admin/orders/create and /admin/orders/7/edit open the form
// as a modal over the list. They answer with what the JSON endpoints answer, so every rule of those holds here
// too. The pages need the application's inertia.Middleware in the web group.

// IndexPage is the Inertia page component of a screen's list.
const IndexPage = "larakit/Resource/Index"

// pageScreen is a screen that has a list and a form, which the Inertia pages draw.
type pageScreen interface {
	Screen
	index(r *web.Request) *web.Response
	show(r *web.Request) *web.Response
	store(r *web.Request) *web.Response
	edit(r *web.Request) *web.Response
	act(r *web.Request) *web.Response
	canCreate(ctx context.Context) bool
}

func (p *Panel) inertiaRoutes(route *routing.Router) {
	for _, s := range p.screens {
		s, ok := s.(pageScreen)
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
		route.Get(base, seen(func(r *web.Request) *web.Response { return p.listPage(r, s, nil) }))
		route.Get(base+"/create", seen(func(r *web.Request) *web.Response {
			if !s.canCreate(r) {
				return web.Abort(403)
			}
			return p.listPage(r, s, map[string]any{"mode": "create"})
		}))
		route.Get(base+"/{id}/edit", seen(func(r *web.Request) *web.Response {
			res := s.show(r)
			record, ok := answered(res)
			if !ok {
				return res
			}
			return p.listPage(r, s, map[string]any{"mode": "edit", "record": record})
		}))
		route.Post(base, seen(func(r *web.Request) *web.Response {
			return p.saved(r, s, s.store(r), say(r, "table.created"))
		}))
		route.Put(base+"/{id}", seen(func(r *web.Request) *web.Response {
			return p.saved(r, s, s.edit(r), say(r, "form.saved"))
		}))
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
	}
}

// listPage is the list of a screen, with the form open over it when modal is given.
func (p *Panel) listPage(r *web.Request, s pageScreen, modal map[string]any) *web.Response {
	res := s.index(r)
	table, ok := answered(res)
	if !ok {
		return res
	}
	props := inertia.Props{
		"path":  p.Path,
		"table": table,
		"query": listQuery(r),
	}
	// The panel and the screen change only with a deploy, a permission or the language, so a partial reload of
	// the table leaves them out, and a visit to another page sends them only to a browser that doesn't hold them.
	wanted := asked(r)
	if wanted("larakit") {
		props["larakit"] = once("larakit", p.definition(r))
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

// once is a prop the browser keeps across visits. Its key is a fingerprint of what it says, so a browser that holds
// another visitor's menu, another language or an older deploy is sent it again, while one that holds this very
// value gets only the key.
func once(name string, value any) *inertia.Prop {
	raw, _ := json.Marshal(value)
	sum := sha256.Sum256(raw)
	return inertia.Once(value).As(name + ":" + hex.EncodeToString(sum[:8]))
}

// asked reports whether the page is to carry a prop: a partial reload names the props it wants.
func asked(r *web.Request) func(string) bool {
	if r.Header.Get("X-Inertia-Partial-Component") != IndexPage {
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
func (p *Panel) listURL(r *web.Request, s pageScreen) string {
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
	return json.RawMessage(res.Body), true
}

func flash(r *web.Request, kind, message string) {
	if r.HasSession() {
		inertia.Flash(r, "larakit", map[string]string{"type": kind, "message": message})
	}
}
