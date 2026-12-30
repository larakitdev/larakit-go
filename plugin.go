package larakit

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"

	laravel "go.laravel.com"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// Plugin adds to a panel. Only Manifest is required. New parts may be added to this
// struct later, so name the fields you set.
//
// A plugin is a Go module. What it draws in the browser is React code in a folder of the module that larakit.json
// names with ui. The application copies that folder to resources/js/larakit/plugins/{id}, with larakit.json beside
// it, and passes it to larakit({ plugins }) in app.tsx; its Vite builds it with the rest.
//
// A plugin is ordinary code: it can do whatever the application can. Install only
// plugins you trust. The permissions in a manifest inform people, they don't limit code.
type Plugin struct {
	// Manifest is the plugin's larakit.json, see protocol/plugin.schema.json.
	Manifest  []byte
	Screens   []Screen
	Dashboard []*Widget
	// Pages are added to the menu, after the screens.
	Pages []*Page
	// Hooks are native items at render hooks, after the panel's own and in the order of [Panel.Plugins].
	Hooks []RenderHook
	// NoPassword turns passwords off for the panel: its sign-in page keeps its message and render hooks but has no
	// form, and no endpoint of the panel signs anyone in with a password or changes one's own. The plugin must sign
	// people in another way, with a [HookButton] at auth.login.before or auth.login.after, or a component at one of
	// them, and the panel must have [Auth]. Set it only when the application asked for it with an option of the plugin.
	// It is read once, when the panel is checked: the panel refuses to start when Boot changes it, and a later change
	// does nothing.
	NoPassword bool
	// Presets are looks. The panel uses one as "id/name".
	Presets map[string]Preset
	// Routes adds requests, which only people allowed in the panel can make. Their paths must
	// start with prefix, which is {panel}/api/plugins/{id}.
	Routes func(route *routing.Router, prefix string)
	// Boot adds anything else to the application, such as migrations or jobs.
	Boot func(app *laravel.Registrar) error

	manifest manifest
}

// Preset is a starting look that a plugin brings.
type Preset struct{ Tokens, Light, Dark map[string]string }

type manifest struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Version   string   `json:"version"`
	Protocol  int      `json:"protocol"`
	Languages []string `json:"languages"`
	UI        string   `json:"ui"`
	Columns   []string `json:"columns"`
	Fields    []string `json:"fields"`
	Widgets   []string `json:"widgets"`
	Pages     []string `json:"pages"`
	Bars      []string `json:"bars"`
	Replaces  []string `json:"replaces"`
	Hooks     []string `json:"hooks"`
}

var (
	validType = regexp.MustCompile(`^[a-z0-9-]+/[a-z0-9-]+$`)
	// validUI is a folder below the plugin's larakit.json, such as ui or web/ui: no .., no leading /.
	validUI = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*(/[A-Za-z0-9_-][A-Za-z0-9._-]*)*$`)
)

func (p *Plugin) prepare() error {
	m := &p.manifest
	*m = manifest{}
	if err := json.Unmarshal(p.Manifest, m); err != nil {
		return fmt.Errorf("larakit: a plugin's larakit.json can't be read: %w", err)
	}
	if !validName.MatchString(m.ID) {
		return fmt.Errorf("larakit: plugin id %q must be lowercase letters, digits and dashes", m.ID)
	}
	fail := func(format string, args ...any) error {
		return fmt.Errorf("larakit: plugin %s: "+format, append([]any{m.ID}, args...)...)
	}
	if m.Name == "" || m.Version == "" {
		return fail("larakit.json needs a name and a version")
	}
	if m.Protocol != 1 {
		return fail("it is made for protocol %d, this panel uses protocol 1", m.Protocol)
	}
	if !slices.Contains(m.Languages, "go") {
		return fail("larakit.json does not list go as a language")
	}
	var old struct {
		Script *string `json:"script"`
		Style  *string `json:"style"`
	}
	if json.Unmarshal(p.Manifest, &old) == nil && (old.Script != nil || old.Style != nil) {
		return fail("larakit.json names a script or style, which only the embedded UI of Larakit 0.4 loaded: draw with a ui folder instead (ui in larakit.json)")
	}
	if m.UI != "" && (len(m.UI) > 200 || !validUI.MatchString(m.UI)) {
		return fail("ui %q is not a folder below larakit.json, such as ui", m.UI)
	}
	// What the plugin draws comes with its ui folder.
	drawn := m.UI != ""
	components := slices.Concat(m.Columns, m.Fields, m.Widgets, m.Pages, m.Bars)
	if len(components) > 0 && !drawn {
		return fail("larakit.json has columns, fields, widgets, pages or bars, but no ui")
	}
	if len(m.Replaces) > 0 && !drawn {
		return fail("larakit.json replaces parts, but has no ui")
	}
	if len(m.Hooks) > 0 && !drawn {
		return fail("larakit.json has hooks, but no ui")
	}
	for i, part := range m.Replaces {
		if !slices.Contains(Parts, part) {
			return fail("%q is not a part that can be replaced", part)
		}
		if slices.Contains(m.Replaces[:i], part) {
			return fail("it replaces %s twice", part)
		}
	}
	for i, hook := range m.Hooks {
		if !slices.Contains(Hooks, hook) {
			return fail("%q is not a render hook", hook)
		}
		if slices.Contains(m.Hooks[:i], hook) {
			return fail("it registers hook %s twice", hook)
		}
	}
	for _, name := range components {
		if !validName.MatchString(name) {
			return fail("%q must be lowercase letters, digits and dashes", name)
		}
	}
	pages := map[string]bool{}
	for _, page := range p.Pages {
		if page == nil || page.load == nil {
			return fail("a page is nil or has no Load")
		}
		if len(page.widgets) > 0 || page.form != nil || page.component != "" {
			return fail("the page %s has widgets, a form or a component, which are for a page of the panel; the plugin's ui draws it", page.name)
		}
		if !slices.Contains(m.Pages, page.name) {
			return fail("larakit.json does not list the page %q", page.name)
		}
		if page.label == "" || pages[page.name] {
			return fail("the page %s has no label or is used twice", page.name)
		}
		pages[page.name] = true
	}
	if p.NoPassword && !p.fillsLoginHook() {
		return fail("it turns passwords off, so it needs a button of its own at auth.login.before or auth.login.after, or one of them in the hooks of larakit.json")
	}
	for name := range p.Presets {
		if !validName.MatchString(name) {
			return fail("preset %q must be lowercase letters, digits and dashes", name)
		}
	}
	return nil
}

// fillsLoginHook reports whether the plugin itself draws a way to sign in around the sign-in form: a button, or a
// component of its ui.
func (p *Plugin) fillsLoginHook() bool {
	isLoginHook := func(name string) bool { return slices.Contains(loginHooks, name) }
	isButton := func(item HookItem) bool { return item.Type == "button" }
	return slices.ContainsFunc(p.manifest.Hooks, isLoginHook) || slices.ContainsFunc(p.Hooks, func(h RenderHook) bool {
		return isLoginHook(h.Name) && slices.ContainsFunc(h.Items, isButton)
	})
}

// Check checks the plugin in a panel of its own, with every look it brings. Call it in a test.
func (p *Plugin) Check() error {
	looks := []string{""}
	if p != nil {
		if err := p.prepare(); err != nil {
			return err
		}
		for _, name := range slices.Sorted(maps.Keys(p.Presets)) {
			looks = append(looks, p.manifest.ID+"/"+name)
		}
	}
	for _, look := range looks {
		panel := &Panel{Path: "/admin", Access: func(*web.Request) bool { return false }, Plugins: []*Plugin{p}, Theme: Theme{Preset: look}, pluginAlone: true}
		if err := panel.Check(); err != nil {
			return err
		}
	}
	return nil
}

// passwordsOff reports whether a plugin turned passwords off for the panel, as [Panel.Check] found it.
func (p *Panel) passwordsOff() bool { return len(p.passwordless) > 0 }

// checkBooted refuses a NoPassword that a Boot changed, since [Panel.Check] has judged the panel without it.
func (p *Panel) checkBooted() error {
	for _, plugin := range p.Plugins {
		if plugin.NoPassword != slices.Contains(p.passwordless, plugin) {
			return fmt.Errorf("larakit: plugin %s: NoPassword changed in Boot; set it before the panel is registered", plugin.manifest.ID)
		}
	}
	return nil
}

// plugins checks the panel's plugins and returns every component type they bring, such as
// "column stars/stars", and every preset.
func (p *Panel) plugins() (types map[string]bool, presets map[string]Preset, err error) {
	types, presets = map[string]bool{}, map[string]Preset{}
	seen := map[string]bool{}
	p.passwordless = nil
	for _, plugin := range p.Plugins {
		if plugin == nil {
			return nil, nil, errors.New("larakit: a plugin is nil")
		}
		if err := plugin.prepare(); err != nil {
			return nil, nil, err
		}
		m := plugin.manifest
		if seen[m.ID] {
			return nil, nil, fmt.Errorf("larakit: plugin %s is installed twice", m.ID)
		}
		if plugin.NoPassword && p.pages() == nil && !p.pluginAlone {
			return nil, nil, fmt.Errorf("larakit: plugin %s: it turns passwords off, which needs a panel with sign-in pages of its own", m.ID)
		}
		if plugin.NoPassword {
			p.passwordless = append(p.passwordless, plugin)
		}
		// Plugins may replace the same part: the application's larakit({ plugins }) says which one draws it.
		seen[m.ID] = true
		for place, names := range map[string][]string{"column": m.Columns, "field": m.Fields, "widget": m.Widgets} {
			for _, name := range names {
				types[place+" "+m.ID+"/"+name] = true
			}
		}
		for name, preset := range plugin.Presets {
			presets[m.ID+"/"+name] = preset
		}
	}
	return types, presets, nil
}

func checkType(types map[string]bool, builtIn []string, place, kind string) error {
	if slices.Contains(builtIn, kind) {
		return nil
	}
	if !validType.MatchString(kind) {
		return fmt.Errorf("larakit: the %s type %q must look like plugin/name", place, kind)
	}
	if !types[place+" "+kind] {
		return fmt.Errorf("larakit: no installed plugin has the %s type %q", place, kind)
	}
	return nil
}
