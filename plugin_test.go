package larakit_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	"github.com/larakitdev/larakit-go/internal/testapp/stars"
	laravel "go.laravel.com"
	"go.laravel.com/web"
)

func star() *larakit.Plugin {
	return stars.Plugin(func(context.Context) (float64, error) { return 0, nil })
}

// changed is the stars plugin with one part of its manifest changed.
func changed(t *testing.T, key string, value any) *larakit.Plugin {
	t.Helper()
	p := star()
	p.Manifest = changedIn(t, p.Manifest, key, value)
	return p
}

func changedIn(t *testing.T, manifest []byte, key string, value any) []byte {
	t.Helper()
	m := map[string]any{}
	if err := json.Unmarshal(manifest, &m); err != nil {
		t.Fatal(err)
	}
	m[key] = value
	out, _ := json.Marshal(m)
	return out
}

func replacing(id string) *larakit.Plugin {
	return &larakit.Plugin{
		Manifest: []byte(`{"id":"` + id + `","name":"x","version":"1","protocol":1,"languages":["go"],"script":"plugin.js","replaces":["nav"]}`),
		Files:    fstest.MapFS{"plugin.js": {Data: []byte("x")}},
	}
}

func TestLayoutAndReplacedParts(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Layout = larakit.Layout{Nav: "top", Form: "drawer"}
		p.Plugins = append(p.Plugins, replacing("menu"))
	})
	body := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	for path, want := range map[string]string{"layout.nav": "top", "layout.width": "full", "layout.form": "drawer", "plugins.1.replaces.0": "nav"} {
		if got := dig(body, path); got != want {
			t.Errorf("%s = %v, want %s", path, got, want)
		}
	}
}

func TestPluginsAreChecked(t *testing.T) {
	with := func(p *larakit.Plugin, change func(p *larakit.Plugin)) *larakit.Plugin { change(p); return p }
	for name, panel := range map[string]larakit.Panel{
		"nil":        {Plugins: []*larakit.Plugin{nil}},
		"manifest":   {Plugins: []*larakit.Plugin{{Manifest: []byte("{")}}},
		"twice":      {Plugins: []*larakit.Plugin{star(), star()}},
		"id":         {Plugins: []*larakit.Plugin{changed(t, "id", "../x")}},
		"no name":    {Plugins: []*larakit.Plugin{changed(t, "name", "")}},
		"no version": {Plugins: []*larakit.Plugin{changed(t, "version", "")}},
		"protocol":   {Plugins: []*larakit.Plugin{changed(t, "protocol", 2)}},
		"language":   {Plugins: []*larakit.Plugin{changed(t, "languages", []string{"rust"})}},
		"file":       {Plugins: []*larakit.Plugin{changed(t, "script", "gone.js")}},
		"path":       {Plugins: []*larakit.Plugin{changed(t, "script", "../plugin.js")}},
		"no ui":      {Plugins: []*larakit.Plugin{with(changed(t, "script", ""), func(p *larakit.Plugin) { p.Manifest = changedIn(t, p.Manifest, "ui", "") })}},
		"ui up":      {Plugins: []*larakit.Plugin{changed(t, "ui", "../ui")}},
		"ui root":    {Plugins: []*larakit.Plugin{changed(t, "ui", "/ui")}},
		"ui dots":    {Plugins: []*larakit.Plugin{changed(t, "ui", "web/../../x")}},
		"component":  {Plugins: []*larakit.Plugin{changed(t, "columns", []string{"a/b"})}},
		"no files":   {Plugins: []*larakit.Plugin{with(star(), func(p *larakit.Plugin) { p.Files = nil })}},
		"folder":     {Plugins: []*larakit.Plugin{with(star(), func(p *larakit.Plugin) { p.Files = fstest.MapFS{"plugin.js/x": {}, "plugin.css": {}} })}},
		"preset":     {Plugins: []*larakit.Plugin{with(star(), func(p *larakit.Plugin) { p.Presets = map[string]larakit.Preset{"A b": {}} })}},
		"bad token": {Theme: larakit.Theme{Preset: "stars/x"}, Plugins: []*larakit.Plugin{with(star(), func(p *larakit.Plugin) {
			p.Presets = map[string]larakit.Preset{"x": {Dark: map[string]string{"bg": "url(x)"}}}
		})}},
		"unknown part":    {Plugins: []*larakit.Plugin{changed(t, "replaces", []string{"footer"})}},
		"part twice":      {Plugins: []*larakit.Plugin{changed(t, "replaces", []string{"nav", "nav"})}},
		"hook twice":      {Plugins: []*larakit.Plugin{changed(t, "hooks", []string{"topbar.end", "topbar.end"})}},
		"hook, no code":   {Plugins: []*larakit.Plugin{{Manifest: []byte(`{"id":"x","name":"x","version":"1","protocol":1,"languages":["go"],"hooks":["topbar.end"]}`)}}},
		"part, no code":   {Plugins: []*larakit.Plugin{{Manifest: []byte(`{"id":"x","name":"x","version":"1","protocol":1,"languages":["go"],"replaces":["nav"]}`)}}},
		"page not listed": {Plugins: []*larakit.Plugin{changed(t, "pages", []string{})}},
		"page name":       {Plugins: []*larakit.Plugin{changed(t, "pages", []string{"ratings", "a/b"})}},
		"page twice":      {Plugins: []*larakit.Plugin{with(star(), func(p *larakit.Plugin) { p.Pages = append(p.Pages, p.Pages[0]) })}},
		"page nil":        {Plugins: []*larakit.Plugin{with(star(), func(p *larakit.Plugin) { p.Pages = append(p.Pages, nil) })}},
		"plugin page widgets": {Plugins: []*larakit.Plugin{with(star(), func(p *larakit.Plugin) {
			p.Pages = []*larakit.Page{larakit.NewPage("ratings", "x").Load(nothing).Widgets(larakit.BarChart("a", "", points))}
		})}},
		"panel page loads":    {Pages: []*larakit.Page{larakit.NewPage("a", "A").Load(nothing)}},
		"panel page label":    {Pages: []*larakit.Page{larakit.NewPage("a", "")}},
		"panel page name":     {Pages: []*larakit.Page{larakit.NewPage("A b", "A")}},
		"panel page taken":    {Screens: []larakit.Screen{larakit.For[app.Post]("posts", "")}, Pages: []*larakit.Page{larakit.NewPage("posts", "A")}},
		"panel page reserved": {Pages: []*larakit.Page{larakit.NewPage("dashboard", "A")}},
		"panel page icon":     {Pages: []*larakit.Page{larakit.NewPage("a", "A").Icon("nope")}},
		"panel page widgets":  {Pages: []*larakit.Page{larakit.NewPage("a", "A").Widgets(larakit.BarChart("b", "", points), larakit.BarChart("b", "", points))}},
		"panel page actions": {Pages: []*larakit.Page{larakit.NewPage("a", "A").Actions(
			larakit.HeaderAction("b", "B", func(context.Context) (string, error) { return "", nil }),
			larakit.HeaderAction("b", "B", func(context.Context) (string, error) { return "", nil }))}},
		"panel page action color": {Pages: []*larakit.Page{larakit.NewPage("a", "A").Actions(
			larakit.HeaderAction("b", "B", func(context.Context) (string, error) { return "", nil }).Color("pink"))}},
		"panel page form file":  {Pages: []*larakit.Page{larakit.NewPage("a", "A").Form(larakit.NewPageForm(noSettings, saveNothing, larakit.FileUpload("f", "F")))}},
		"panel page form empty": {Pages: []*larakit.Page{larakit.NewPage("a", "A").Form(larakit.NewPageForm(noSettings, saveNothing))}},
		"plugin page form": {Plugins: []*larakit.Plugin{with(star(), func(p *larakit.Plugin) {
			p.Pages = []*larakit.Page{larakit.NewPage("ratings", "x").Load(nothing).Form(larakit.NewPageForm(noSettings, saveNothing, larakit.TextInput("a", "A")))}
		})}},
		"record page name": {Screens: []larakit.Screen{larakit.For[app.Post]("posts", "Posts").RecordPages(larakit.NewPage("edit", "Edit"))}},
		"record page form": {Screens: []larakit.Screen{larakit.For[app.Post]("posts", "Posts").RecordPages(
			larakit.NewPage("a", "A").Form(larakit.NewPageForm(noSettings, saveNothing, larakit.TextInput("a", "A"))))}},
		"page no load":  {Plugins: []*larakit.Plugin{with(star(), func(p *larakit.Plugin) { p.Pages = []*larakit.Page{larakit.NewPage("ratings", "x")} })}},
		"page no label": {Plugins: []*larakit.Plugin{with(star(), func(p *larakit.Plugin) { p.Pages = []*larakit.Page{larakit.NewPage("ratings", "").Load(nothing)} })}},
		"nav":           {Layout: larakit.Layout{Nav: "bottom"}},
		"width":         {Layout: larakit.Layout{Width: "10px"}},
		"form":          {Layout: larakit.Layout{Form: "modal"}},
		"groups":        {Layout: larakit.Layout{Groups: "folded"}},
		"no plugin":     {Screens: []larakit.Screen{app.Posts()}},
		"other preset":  {Theme: larakit.Theme{Preset: "stars/night"}},
		"unknown widget": {Plugins: []*larakit.Plugin{star()}, Dashboard: []*larakit.Widget{larakit.CustomWidget("stars/stars", "a", "",
			func(context.Context) (map[string]any, error) { return nil, nil })}},
		"unknown field": {Plugins: []*larakit.Plugin{changed(t, "fields", []string{})}, Screens: []larakit.Screen{app.Posts()}},
		"list column":   {Dashboard: []*larakit.Widget{larakit.List("a", "", 5, all, larakit.Custom("stars/stars", "rating", ""))}},
		"widget name":   {Plugins: []*larakit.Plugin{star()}, Dashboard: []*larakit.Widget{larakit.BarChart("stars-average", "", points)}},
		"screen name":   {Plugins: []*larakit.Plugin{with(star(), func(p *larakit.Plugin) { p.Screens = []larakit.Screen{app.Posts()} })}, Screens: []larakit.Screen{app.Posts()}},
		"reserved":      {Plugins: []*larakit.Plugin{star()}, Screens: []larakit.Screen{larakit.For[app.Post]("plugins", "")}},
	} {
		panel.Path, panel.Access = "/admin", func(*web.Request) bool { return true }
		if err := panel.Register(nil); err == nil || !strings.HasPrefix(err.Error(), "larakit: ") {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

// Plugins may replace the same part: the application's larakit({ plugins }) says which one draws it. A plugin that
// draws with its ui folder needs no files.
func TestPluginsReplaceAPartTogether(t *testing.T) {
	ui := func(id string) *larakit.Plugin {
		return &larakit.Plugin{Manifest: []byte(`{"id":"` + id + `","name":"x","version":"1","protocol":1,"languages":["go"],"ui":"web/ui","replaces":["nav"],"hooks":["topbar.end"]}`)}
	}
	for name, plugins := range map[string][]*larakit.Plugin{"embedded": {replacing("a"), replacing("b")}, "ui": {ui("a"), ui("b")}} {
		panel := larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, Plugins: plugins}
		if err := panel.Check(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := ui("a").Check(); err != nil {
		t.Error(err)
	}
}

func TestPluginFilesAreServed(t *testing.T) {
	c := client(t, nil)
	plugin := c.GetJSON("/admin/api/panel").AssertOK().JSON[map[string]any]()["plugins"].([]any)[0].(map[string]any)
	for _, key := range []string{"script", "style"} {
		url, _ := plugin[key].(string)
		if !strings.HasPrefix(url, "/vendor/larakit-stars/plugin.") || !strings.Contains(url, "?id=") {
			t.Errorf("%s: %q", key, url)
		}
		c.Get(url).AssertOK()
	}
}

func TestPluginPresetOrder(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		o.Packages[0].(*larakit.Panel).Theme = larakit.Theme{Preset: "stars/night", Tokens: map[string]string{"bg": "#111"}, Dark: map[string]string{"surface": "#222"}}
	})
	body := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	for path, want := range map[string]string{
		"theme.light.primary": "#7c3aed", "theme.light.bg": "#111", "theme.dark.primary": "#a78bfa",
		"theme.dark.bg": "#111", "theme.dark.surface": "#222", "theme.dark.radius": "1rem",
	} {
		if got := dig(body, path); got != want {
			t.Errorf("%s = %v, want %s", path, got, want)
		}
	}
}

func nothing(context.Context) (map[string]any, error) { return nil, nil }

func TestPagesAreGuarded(t *testing.T) {
	open := true
	c := client(t, func(o *laravel.Options) {
		panel := o.Packages[0].(*larakit.Panel)
		allow := func(context.Context) bool { return open }
		panel.Plugins[0].Pages = []*larakit.Page{larakit.NewPage("ratings", "x").Load(nothing).Allow(allow)}
		panel.Pages = []*larakit.Page{larakit.NewPage("closed", "Closed").Allow(allow).
			Widgets(larakit.BarChart("a", "", points)).
			Actions(larakit.HeaderAction("b", "B", func(context.Context) (string, error) { return "done", nil }))}
	})
	c.GetJSON("/admin/api/plugins/stars/pages/ratings").AssertOK()
	c.GetJSON("/admin/api/closed/widgets/a").AssertOK()
	c.PostJSON("/admin/api/closed/actions/b", map[string]any{}).AssertOK()
	open = false
	c.GetJSON("/admin/api/plugins/stars/pages/ratings").AssertStatus(403)
	c.GetJSON("/admin/api/closed/widgets/a").AssertStatus(403)
	c.PostJSON("/admin/api/closed/actions/b", map[string]any{}).AssertStatus(403)
	if got := dig(c.GetJSON("/admin/api/panel").JSON[any](), "pages.0"); got != nil {
		t.Errorf("a hidden page is listed: %v", got)
	}
}

func TestPluginBootErrorStopsTheApplication(t *testing.T) {
	p := star()
	p.Files, p.Manifest = nil, []byte(`{"id":"x","name":"x","version":"1","protocol":1,"languages":["go"]}`)
	p.Dashboard, p.Pages = nil, nil
	p.Boot = func(*laravel.Registrar) error { return errors.New("no license") }
	panel := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, Plugins: []*larakit.Plugin{p}}
	if err := panel.Register(nil); err == nil || !strings.Contains(err.Error(), "plugin x: no license") {
		t.Errorf("got %v", err)
	}
}

func TestPluginChecksItself(t *testing.T) {
	if err := star().Check(); err != nil {
		t.Error(err)
	}
	bad := star()
	bad.Presets = map[string]larakit.Preset{"x": {Dark: map[string]string{"bg": "url(x)"}}}
	for _, p := range []*larakit.Plugin{nil, bad, changed(t, "widgets", []string{})} {
		if p.Check() == nil {
			t.Error("a broken plugin passed")
		}
	}
}

func noSettings(context.Context) (app.SettingsInput, error) { return app.SettingsInput{}, nil }

func saveNothing(context.Context, app.SettingsInput) (string, error) { return "", nil }
