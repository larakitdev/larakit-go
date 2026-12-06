// Package larakit builds admin panels for Laravel Go applications.
package larakit

import (
	"cmp"
	"context"
	"embed"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/larakitdev/larakit-go/action"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/view"
	"go.laravel.com/web"
)

//go:embed all:assets
var assets embed.FS

// Screen is a resource in a panel. [For] creates one.
type Screen interface {
	key() string
	prepare() error
	check(types map[string]bool) error
	define(ctx context.Context) map[string]any
	// bind gives the screen the panel's permission check.
	bind(g gate)
	// permissions lists what the screen lets people do.
	permissions() []Permission
	// visible says whether the visitor may see the screen at all.
	visible(ctx context.Context) bool
	icons() []string
	routes(route *routing.Router, prefix string)
	// lookup finds a few records for the panel's search. It is nil when the screen is not searched.
	lookup(r *web.Request, text string) (map[string]any, error)
	// badge is the number next to the screen in the menu. It is 0 without one.
	badge(ctx context.Context) (int, error)
}

// Panel is a Laravel package that serves an admin panel.
type Panel struct {
	Name string
	// Path is where the panel lives, such as "/admin".
	Path string
	// Access decides who may enter. It is required: a nil Access stops the
	// application from starting, so that a panel is never open by accident.
	Access func(r *web.Request) bool
	// Auth is who signs people in. larakit.Auth[models.User]() gives the panel its own sign-in page, password
	// reset, profile and "Log out", which npx larakit install sets up. larakit.AppAuth("/login") sends guests to
	// the application's own sign-in page instead. Either way, a guest that Access refuses goes to the sign-in page
	// from the panel's pages, and the panel's JSON requests answer 401, so that the UI keeps an open form and asks
	// them to sign in again in another tab; someone signed in whom Access refuses gets 403. Without Auth, every
	// visitor that Access refuses gets 403.
	Auth SignIn
	// CSP is a Content-Security-Policy that every answer of the panel carries, unless it has one already. Larakit
	// sends none by default: the panel's pages are drawn by the application's root view and Vite bundle, so the
	// policy is the application's, here or in its own middleware. larakit:doctor warns in production when it is empty.
	CSP string
	// Parts draws parts of the layout with the application's own React components, such as
	// {"brand": "PanelBrand"} for resources/js/larakit/components/PanelBrand.tsx. The parts are [LayoutParts].
	// The component gets what Larakit's own drawing gets, typed by @larakit/react (BrandProps, TableProps, … one
	// for each part, in LayoutPartProps), with data, partKey and that drawing as Default. An item's own Component
	// comes before the cell, field and section parts, which get the item's Props as data. larakit:doctor checks
	// that the files are there.
	Parts   map[string]string
	Screens []Screen
	// Dashboard is the first page. Without widgets, the first screen is.
	Dashboard []*Widget
	// Pages are pages of their own in the menu, after the screens: a heading, buttons and widgets.
	Pages []*Page
	// Dates puts a date filter on the dashboard, which starts with this many last days.
	// Widgets read the choice with [Dates]. 0 is no filter.
	Dates int
	// Locale picks one of the 64 built-in languages (see [Locales]) or a custom locale
	// provided via [Panel.LangDir], [Panel.LangFS], or [Panel.Translations]. Empty means "en".
	Locale string
	// LocaleOf chooses the language per request (for example from the user or session).
	LocaleOf func(r *web.Request) string
	// LangDir is a directory of `<locale>.json` override or custom language files.
	// When empty, Larakit checks `lang/vendor/larakit` (and `lang/larakit`) if present.
	// Set to "-" to disable filesystem lookups.
	LangDir string
	// LangFS embeds `<locale>.json` (or `vendor/larakit/<locale>.json`) override files.
	LangFS fs.FS
	// Translations overrides individual UI strings (or defines custom locales) per locale code.
	Translations map[string]map[string]string
	// TranslationsOf returns per-request message overrides for the resolved locale.
	TranslationsOf func(r *web.Request, locale string) map[string]string
	// Theme changes how the panel looks.
	Theme Theme
	theme Theme
	// Layout changes how pages are arranged.
	Layout Layout
	layout Layout
	// User says who is using the panel. With it, the topbar has a user menu. nil hides the menu.
	User func(r *web.Request) *Visitor
	// UserMenu has more lines for the user menu, such as a profile.
	UserMenu []Link
	// Links are buttons in the topbar.
	Links []Link
	// TopbarActions are native action buttons in the topbar.
	TopbarActions []action.Action[None]
	// Hooks are native UI elements attached to named render hook slots.
	Hooks []RenderHook
	// Notifications puts a bell in the topbar.
	Notifications *Notifications
	// Logo is a picture in place of the name, such as "/img/logo.svg". LogoDark is the one for dark mode.
	Logo, LogoDark string
	// Favicon is the picture in the browser's tab.
	Favicon string
	// Icons adds icons: a name and the path of an SVG line drawing, 24 by 24.
	Icons map[string]string
	// Can decides permissions by name, such as "posts.update" or "widget.overview". It
	// comes before the rules in code: both must agree. nil gives every permission.
	// [Panel.Permissions] lists the names.
	Can func(ctx context.Context, permission string) bool
	// Roles keeps roles and permissions in the database, in place of Can.
	Roles *Roles
	// Plugins add screens, widgets, looks and components.
	Plugins     []*Plugin
	tenancy     func(ctx context.Context) ([]Tenant, error)
	rolesScreen *rolesScreen
	screens     []Screen
	widgets     []*Widget
	permissions []Permission
	gate        gate
}

var (
	validPath = regexp.MustCompile(`^(/[a-z0-9-]+)+$`)
	validName = regexp.MustCompile(`^[a-z0-9-]+$`)
)

// Check checks the panel. Registering a panel that fails this check stops the application.
func (p *Panel) Check() error {
	if p.Access == nil {
		return errors.New("larakit: Panel.Access is required")
	}
	if !validPath.MatchString(p.Path) {
		return fmt.Errorf("larakit: invalid panel path %q", p.Path)
	}
	switch a := p.Auth.(type) {
	case *AuthPages:
		if err := a.check(p); err != nil {
			return err
		}
	case *AppSignIn:
		if err := a.check(p); err != nil {
			return err
		}
	case nil:
	default:
		return fmt.Errorf("larakit: Panel.Auth is larakit.Auth or larakit.AppAuth, not %T", a)
	}
	if p.Roles != nil && (p.Can != nil || p.Roles.User == nil) {
		return errors.New("larakit: Panel.Roles needs User, and takes the place of Panel.Can")
	}
	if err := checkParts(p.Parts); err != nil {
		return err
	}
	types, presets, err := p.plugins()
	if err != nil {
		return err
	}
	types[rolesFieldType] = p.Roles != nil && p.rolesScreen != nil
	p.screens, p.widgets = slices.Clone(p.Screens), slices.Clone(p.Dashboard)
	for _, plugin := range p.Plugins {
		p.screens = append(p.screens, plugin.Screens...)
		p.widgets = append(p.widgets, plugin.Dashboard...)
	}
	if p.rolesScreen != nil {
		p.screens = append(p.screens, p.rolesScreen)
	}
	if p.Dates < 0 || p.Dates > 366 {
		return errors.New("larakit: Panel.Dates must be from 0 to 366")
	}
	theme, err := p.Theme.prepare(presets)
	if err != nil {
		return err
	}
	p.theme = theme
	if p.layout, err = p.Layout.prepare(); err != nil {
		return err
	}
	if err := p.checkLocale(); err != nil {
		return err
	}
	// "page" and "widget" start the permissions of pages and widgets, so a screen named so could share one.
	seen := map[string]bool{"panel": true, "dashboard": true, "plugins": true, "notifications": true, "page": true, "widget": true}
	for _, s := range p.screens {
		if !validName.MatchString(s.key()) || seen[s.key()] {
			return fmt.Errorf("larakit: resource name %q is invalid, reserved or used twice", s.key())
		}
		seen[s.key()] = true
		if err := errors.Join(s.prepare(), s.check(types)); err != nil {
			return err
		}
	}
	for _, page := range p.Pages {
		if page == nil || !validName.MatchString(page.name) || seen[page.name] {
			return errors.New("larakit: a page needs a name of lowercase letters, digits and dashes that no screen or page has")
		}
		seen[page.name] = true
		if err := page.prepare(types); err != nil {
			return err
		}
	}
	if err := p.checkBar(types); err != nil {
		return err
	}
	widgets := map[string]bool{}
	for _, w := range p.widgets {
		if w == nil || !validName.MatchString(w.name) || widgets[w.name] {
			return errors.New("larakit: a dashboard widget needs a unique name of lowercase letters, digits and dashes")
		}
		widgets[w.name] = true
		if err := w.prepare(types); err != nil {
			return err
		}
	}
	p.bindGate()
	return nil
}

// Register installs the panel.
func (p *Panel) Register(app *laravel.Registrar) error {
	if err := p.Check(); err != nil {
		return err
	}
	if p.Roles != nil || p.rolesScreen != nil {
		// The tables of the roles come with them, so a panel without roles has none.
		app.Migrations(rolesMigration, rolesTenantMigration)
	}
	for _, plugin := range p.Plugins {
		if plugin.Files != nil {
			namespace := "larakit-" + plugin.manifest.ID
			app.Assets(namespace, plugin.Files)
			files := &zipped{namespace: namespace, files: plugin.Files, cache: map[string]zippedFile{}}
			app.Middleware(func(m *laravel.Middleware) { m.Global.Append(files) })
		}
		if plugin.Boot != nil {
			if err := plugin.Boot(app); err != nil {
				return fmt.Errorf("larakit: plugin %s: %w", plugin.manifest.ID, err)
			}
		}
	}
	p.registerCommands(app)
	files, err := fs.Sub(assets, "assets")
	if err != nil {
		return err
	}
	app.Assets("larakit", files)
	small, err := newPacked(files)
	if err != nil {
		return err
	}
	app.Middleware(func(m *laravel.Middleware) { m.Global.Append(small) })
	// Global, so that every answer of the panel has them, whoever drew it: see securityHeaders. Appended, so inside
	// the framework's middleware.SecurityHeaders, whose X-Frame-Options: SAMEORIGIN would otherwise come first.
	app.Middleware(func(m *laravel.Middleware) { m.Global.Append(web.MiddlewareFunc(p.securityHeaders)) })
	// Before the application's own web middleware, so outside its inertia.Middleware: see errorPages.
	app.Middleware(func(m *laravel.Middleware) { m.Web.Append(web.MiddlewareFunc(errorFallback)) })
	guard := web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		r = r.WithContext(context.WithValue(r, wordsKey{}, &words{p: p, r: r}))
		if !p.Access(r) {
			login := p.loginPath()
			switch {
			case login == "":
				return web.Abort(403)
			case auth.ID(r) != "":
				// Signed in, but Access says no: the sign-in page would only send them back.
				return web.Abort(403)
			case strings.HasPrefix(r.URL.Path, p.Path+"/api/"):
				return web.JSON(map[string]any{"message": say(r, "page.signedOut"), "login": login}).WithStatus(401)
			}
			rememberIntended(r)
			// An Inertia visit loads the sign-in page in full: it may be the application's, with another root view.
			return inertia.Location(login)
		}
		api := strings.HasPrefix(r.URL.Path, p.Path+"/api/")
		if p.tenancy != nil {
			var resp *web.Response
			if r, resp = p.resolveTenancy(r, api); resp != nil {
				return resp
			}
		}
		if p.Roles != nil {
			// The permissions are read once, so a role that was taken counts from the next request.
			given := p.Roles.load(r)
			given.panel = p
			r = r.WithContext(context.WithValue(r, givenKey{}, given))
			if role, kept := p.previewing(r, api); role != "" {
				as, resp := p.preview(r, given, role)
				if resp != nil && kept && (resp.Status == http.StatusForbidden || resp.Status == http.StatusNotFound) {
					// The role is gone, or the visitor no longer holds all of it: the preview ends by itself, as a
					// tenant that was taken away does, instead of shutting the visitor out of the panel.
					r.Session().Forget(previewKey)
					as, resp = given, nil
				}
				if resp != nil {
					return resp
				}
				if as != given && r.Method != http.MethodGet && r.Method != http.MethodHead {
					// Nothing is saved while the panel is seen as a role.
					if !api {
						flash(r, "danger", say(r, "roles.previewOnly"))
						return web.Back().WithStatus(http.StatusSeeOther)
					}
					return web.JSON(map[string]any{"message": say(r, "roles.previewOnly")}).WithStatus(403)
				}
				r = r.WithContext(context.WithValue(r, givenKey{}, as))
			}
		}
		return next(r)
	})
	app.Web(func(route *routing.Router, _ *config.Config) {
		if a := p.pages(); a != nil {
			route.Post(p.Path+"/logout", p.logout)
			a.routes(route, p, web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
				return next(r.WithContext(context.WithValue(r, wordsKey{}, &words{p: p, r: r})))
			}))
		}
		// An address under the JSON endpoints that is none of them is not found, as JSON, whoever asks.
		route.Any(p.Path+"/api/{rest...}", func(*web.Request) *web.Response { return web.Abort(404) })
		route.Middleware(guard, web.MiddlewareFunc(p.errorPages)).Group(func(route *routing.Router) {
			// The embedded panel stays at an address of its own until it is removed (0.5).
			route.Get(p.Path+"/embedded", p.shell)
			route.Get(p.Path+"/api/panel", p.define)
			route.Get(p.Path+"/api/search", p.search)
			route.Get(p.Path+"/api/badges", p.badges)
			route.Get(p.Path+"/api/dashboard/{widget}", p.widget)
			actionRoutes(route, p.Path+"/api/topbar/actions/{action}", p.topbarAct)
			actionRoutes(route, p.Path+"/api/hooks/actions/{action}", p.hookAct)
			if a := p.pages(); a != nil {
				a.profileRoutes(route, p)
			}
			if n := p.Notifications; n != nil {
				route.Get(p.Path+"/api/notifications", n.index)
				route.Post(p.Path+"/api/notifications/read", n.read)
			}
			for _, s := range p.screens {
				s.routes(route, p.Path)
			}
			p.inertiaRoutes(route)
			for _, page := range p.Pages {
				page.routes(route, p.Path)
			}
			for _, plugin := range p.Plugins {
				if len(plugin.Pages) > 0 {
					route.Get(p.Path+"/api/plugins/"+plugin.manifest.ID+"/pages/{page}", plugin.page)
				}
				if plugin.Routes != nil {
					plugin.Routes(route, p.Path+"/api/plugins/"+plugin.manifest.ID)
				}
			}
		})
	})
	return nil
}

// search finds records of every screen that may be searched, for the box at the top.
func (p *Panel) search(r *web.Request) *web.Response {
	text := strings.TrimSpace(r.URL.Query().Get("q"))
	groups := []map[string]any{}
	if utf8.RuneCountInString(text) < 2 {
		return web.JSON(map[string]any{"groups": groups})
	}
	if utf8.RuneCountInString(text) > 100 {
		return web.Invalid("q", say(r, "server.searchTooLong"))
	}
	for _, s := range p.screens {
		group, err := s.lookup(r, text)
		if err != nil {
			return web.Fail(err)
		}
		if group != nil && len(group["results"].([]map[string]any)) > 0 {
			groups = append(groups, group)
		}
	}
	return web.JSON(map[string]any{"groups": groups})
}

// badges are the numbers next to the screens in the menu. A screen without a number is left out.
func (p *Panel) badges(r *web.Request) *web.Response {
	out := map[string]int{}
	for _, s := range p.screens {
		n, err := s.badge(r)
		if err != nil {
			return web.Fail(err)
		}
		if n != 0 {
			out[s.key()] = n
		}
	}
	return web.JSON(map[string]any{"badges": out})
}

// asset is the path of a file, with an id that changes when the file does. The host
// is left out, so it can't be wrong behind a proxy.
func asset(r *web.Request, namespace, name string) string {
	url := view.VendorAsset(r, namespace, name)
	return url[strings.Index(url, "/vendor/"):]
}

func (p *Panel) shell(r *web.Request) *web.Response {
	_, lang, dir, _ := p.resolveLocale(r)
	icon := ""
	if p.Favicon != "" {
		icon = `<link rel="icon" href="` + html.EscapeString(p.Favicon) + `">`
	}
	return web.HTML(fmt.Sprintf(`<!doctype html><html lang="%s" dir="%s"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title>%s<link rel="stylesheet" href="%s"></head><body><div id="larakit" data-path="%s" data-loading-delay="%d"></div><script type="module" src="%s"></script></body></html>`,
		html.EscapeString(lang), dir, html.EscapeString(p.Name), icon, html.EscapeString(asset(r, "larakit", "style.css")),
		p.Path, p.layout.LoadingDelay, html.EscapeString(asset(r, "larakit", "app.js")))).WithHeader("Cache-Control", "no-cache")
}

func (p *Panel) define(r *web.Request) *web.Response { return web.JSON(p.definition(r)) }

// definition is what the panel tells the browser about itself: its menu, theme, user and screens.
func (p *Panel) definition(r *web.Request) map[string]any {
	resources := make([]map[string]any, 0, len(p.screens))
	for _, s := range p.screens {
		if s.visible(r) {
			resources = append(resources, s.define(r))
		}
	}
	dashboard := []map[string]any{}
	for _, w := range p.widgets {
		if w.allowed(r) {
			dashboard = append(dashboard, w.define())
		}
	}
	plugins := make([]map[string]any, 0, len(p.Plugins))
	pages := []map[string]any{}
	for _, page := range p.Pages {
		if page.allowed(r) {
			pages = append(pages, page.define(r))
		}
	}
	for _, plugin := range p.Plugins {
		m := plugin.manifest
		for _, page := range plugin.Pages {
			if page.allowed(r) {
				pages = append(pages, map[string]any{"type": m.ID + "/" + page.name, "label": page.label, "icon": page.icon, "group": page.group})
			}
		}
		urls := map[string]string{}
		for _, file := range []string{m.Script, m.Style} {
			if file != "" {
				urls[file] = asset(r, "larakit-"+m.ID, file)
			}
		}
		entry := map[string]any{"id": m.ID, "name": m.Name, "version": m.Version, "script": urls[m.Script], "style": urls[m.Style], "replaces": append([]string{}, m.Replaces...), "bars": append([]string{}, m.Bars...)}
		if len(m.Hooks) > 0 {
			entry["hooks"] = append([]string{}, m.Hooks...)
		}
		if m.Npm != "" {
			entry["npm"] = m.Npm
		}
		plugins = append(plugins, entry)
	}
	var user any
	if p.User != nil {
		if v := p.User(r); v != nil {
			user = v
		}
	} else if a := p.pages(); a != nil {
		if v := a.visitor(r); v != nil {
			user = v
		}
	}
	icons := p.Icons
	if icons == nil {
		icons = map[string]string{}
	}
	locale, _, dir, messages := p.resolveLocale(r)
	out := map[string]any{"logo": p.Logo, "logoDark": p.LogoDark, "icons": icons, "locale": locale, "dir": dir, "messages": messages,
		"user": user, "userMenu": p.userMenu(r, messages["nav.logout"]), "links": defineLinks(r, p.Links),
		"notifications": p.Notifications.define(r), "protocol": 1, "name": p.Name, "theme": p.theme, "layout": p.layout, "dates": p.Dates, "parts": p.layoutParts(), "dashboard": dashboard, "pages": pages, "plugins": plugins, "resources": resources}
	if actions := p.defineTopbarActions(r); len(actions) > 0 {
		out["topbarActions"] = actions
	}
	if g, ok := r.Value(givenKey{}).(*granted); ok && g.preview != nil {
		out["preview"] = g.preview
	}
	if hooks := p.defineHooks(r); len(hooks) > 0 {
		out["hooks"] = hooks
	}
	if meta := p.tenancyMeta(r); meta != nil {
		out["tenancy"] = meta
	}
	if a := p.pages(); a != nil && !a.noProfile {
		out["profile"] = true
	}
	return out
}

// userMenu is the lines of the user menu, with "Log out" last.
func (p *Panel) userMenu(r *web.Request, logoutLabel string) []map[string]any {
	menu := defineLinks(r, p.UserMenu)
	a := p.pages()
	if a != nil && !a.noProfile {
		menu = append([]map[string]any{{"label": say(r, "auth.profile"), "href": "#/profile", "icon": "user"}}, menu...)
	}
	logout := ""
	if a != nil {
		logout = p.Path + "/logout"
	} else if app, ok := p.Auth.(*AppSignIn); ok {
		logout = app.logout
	}
	if logout != "" {
		menu = append(menu, map[string]any{"label": cmp.Or(logoutLabel, "Log out"), "href": logout, "icon": "logout", "post": true})
	}
	return menu
}

// logout signs out of the panel's own sign-in.
func (p *Panel) logout(r *web.Request) *web.Response {
	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}
	return web.Redirect(p.loginPath())
}

// pages are the panel's own sign-in pages, or nil when Larakit doesn't sign people in.
func (p *Panel) pages() *AuthPages {
	a, _ := p.Auth.(*AuthPages)
	return a
}

// loginPath is where guests sign in: the panel's own sign-in page, the application's, or "" without Auth.
func (p *Panel) loginPath() string {
	if p.Auth == nil {
		return ""
	}
	return p.Auth.login()
}

// layoutParts is Parts for the page: an empty object rather than null without any.
func (p *Panel) layoutParts() map[string]string {
	if p.Parts == nil {
		return map[string]string{}
	}
	return p.Parts
}
