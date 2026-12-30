package larakit_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/action"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
	"go.laravel.com/web"
)

func TestTenantSwitcherInParts(t *testing.T) {
	if len(larakit.Parts) != 22 {
		t.Fatalf("len(Parts) = %d, want 22", len(larakit.Parts))
	}
	if !slices.Contains(larakit.Parts, "tenantSwitcher") {
		t.Fatalf("Parts missing tenantSwitcher: %v", larakit.Parts)
	}
	p := &larakit.Plugin{
		Manifest: []byte(`{"id":"switcher","name":"Switcher","version":"1.0.0","protocol":1,"languages":["go"],"ui":"ui","replaces":["tenantSwitcher"]}`),
	}
	if err := p.Check(); err != nil {
		t.Fatalf("plugin replacing tenantSwitcher failed Check: %v", err)
	}
}

func TestCanonicalHooksList(t *testing.T) {
	want := []string{
		"topbar.start", "topbar.before-search", "topbar.after-search", "topbar.end",
		"sidebar.header", "sidebar.nav.start", "sidebar.nav.end", "sidebar.footer",
		"content.start", "content.end",
		"page.header.actions.before", "page.header.actions.after",
		"table.toolbar.start", "table.toolbar.end", "table.before", "table.after",
		"form.before", "form.after",
		"infolist.before", "infolist.after",
		"body.start", "body.end",
		"auth.login.before", "auth.login.after",
	}
	if !slices.Equal(larakit.Hooks, want) {
		t.Fatalf("Hooks = %v, want %v", larakit.Hooks, want)
	}
}

func TestRichLinkSerializationAndValidation(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Links = []larakit.Link{
			{Label: "Plain", Href: "/plain", Icon: "home"},
			{
				Label:      "Docs",
				Href:       "https://example.com/docs",
				Icon:       "book",
				Color:      "indigo",
				Variant:    "soft",
				Size:       "sm",
				Badge:      "New",
				BadgeColor: "success",
				IconOnly:   true,
			},
		}
	})
	body := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	links := dig(body, "links").([]any)
	if len(links) != 2 {
		t.Fatalf("expected 2 links, got %d", len(links))
	}
	plain := links[0].(map[string]any)
	if len(plain) != 4 || plain["label"] != "Plain" || plain["href"] != "/plain" || plain["icon"] != "home" || plain["post"] != false {
		t.Fatalf("plain link has unexpected keys: %v", plain)
	}
	for _, omitted := range []string{"color", "variant", "size", "badge", "badgeColor", "iconOnly"} {
		if _, exists := plain[omitted]; exists {
			t.Errorf("plain link should omit %q: %v", omitted, plain)
		}
	}
	rich := links[1].(map[string]any)
	for k, want := range map[string]any{
		"label":      "Docs",
		"href":       "https://example.com/docs",
		"icon":       "book",
		"post":       false,
		"color":      "indigo",
		"variant":    "soft",
		"size":       "sm",
		"badge":      "New",
		"badgeColor": "success",
		"iconOnly":   true,
	} {
		if rich[k] != want {
			t.Errorf("rich[%q] = %v, want %v", k, rich[k], want)
		}
	}

	badLinks := map[string]larakit.Link{
		"bad color":       {Label: "X", Href: "/x", Color: "pink"},
		"bad badge color": {Label: "X", Href: "/x", BadgeColor: "neon"},
		"bad variant":     {Label: "X", Href: "/x", Variant: "3d"},
		"bad size":        {Label: "X", Href: "/x", Size: "xxl"},
		"bad icon":        {Label: "X", Href: "/x", Icon: "missing"},
	}
	for name, l := range badLinks {
		p := larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, Links: []larakit.Link{l}}
		if err := p.Check(); err == nil {
			t.Errorf("%s: expected validation error, got nil", name)
		}
	}
}

func TestPanelOmitsEmptyTopbarActionsAndHooks(t *testing.T) {
	c := client(t, nil)
	body := c.GetJSON("/admin/api/panel").AssertOK().JSON[map[string]any]()
	if _, exists := body["topbarActions"]; exists {
		t.Errorf("expected topbarActions to be omitted when empty: %v", body["topbarActions"])
	}
	if _, exists := body["hooks"]; exists {
		t.Errorf("expected hooks to be omitted when empty: %v", body["hooks"])
	}
}

func TestTopbarActionsExecutionPermissionsAndAskForm(t *testing.T) {
	allowedPerms := map[string]bool{"topbar.action.sync": true, "topbar.action.announce": true}
	showHidden := false

	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Can = func(_ context.Context, perm string) bool { return allowedPerms[perm] }
		p.Tenancy(func(context.Context) ([]larakit.Tenant, error) {
			return []larakit.Tenant{{ID: "acme", Name: "Acme"}}, nil
		})
		p.TopbarActions = []action.Action[larakit.None]{
			larakit.HeaderAction("sync", "Sync", func(ctx context.Context) (string, error) {
				return "Synced " + larakit.TenantID(ctx), nil
			}).Icon("refresh").Color("primary").Soft().Size("sm"),
		}
		p.TopbarAction(
			larakit.HeaderAsk("announce", "Announce", func(_ context.Context, in app.NoteInput) (string, error) {
				return "Sent: " + in.Text, nil
			}, larakit.TextInput("text", "Message")),
			larakit.HeaderAction("secret", "Secret", func(context.Context) (string, error) {
				return "secret", nil
			}),
			larakit.HeaderAction("conditional", "Conditional", func(context.Context) (string, error) {
				return "ok", nil
			}).Authorize(func(context.Context, *larakit.None) bool { return showHidden }),
		)
	})

	// Permissions include all defined topbar actions.
	o := app.Options()
	panel := o.Packages[0].(*larakit.Panel)
	panel.TopbarAction(
		larakit.HeaderAction("sync", "Sync", func(context.Context) (string, error) { return "", nil }),
		larakit.HeaderAction("announce", "Announce", func(context.Context) (string, error) { return "", nil }),
	)
	if err := panel.Check(); err != nil {
		t.Fatal(err)
	}
	var permNames []string
	for _, perm := range panel.Permissions() {
		permNames = append(permNames, perm.Name)
	}
	if !slices.Contains(permNames, "topbar.action.sync") || !slices.Contains(permNames, "topbar.action.announce") {
		t.Fatalf("missing topbar.action permissions: %v", permNames)
	}

	// /api/panel only exposes permitted + allowed topbar actions.
	body := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	actions := dig(body, "topbarActions").([]any)
	if len(actions) != 2 {
		t.Fatalf("expected 2 visible topbarActions, got %d: %v", len(actions), actions)
	}
	if dig(actions, "0.name") != "sync" || dig(actions, "1.name") != "announce" {
		t.Fatalf("unexpected topbarActions: %v", actions)
	}

	// Execute plain topbar action with tenancy context.
	c.PostJSON("/admin/api/topbar/actions/sync", map[string]any{}).
		AssertOK().
		AssertJSONPath("message", "Synced acme")

	// A tenant the visitor may not see can't be chosen.
	c.PostJSON("/admin/tenant", map[string]any{"tenant": "other"}).AssertStatus(http.StatusForbidden)

	// HeaderAsk modal form validation & execution.
	c.PostJSON("/admin/api/topbar/actions/announce", map[string]any{}).
		AssertStatus(http.StatusUnprocessableEntity)
	c.PostJSON("/admin/api/topbar/actions/announce", map[string]any{"text": "Hello team"}).
		AssertOK().
		AssertJSONPath("message", "Sent: Hello team")

	// Permission denial returns 403.
	c.PostJSON("/admin/api/topbar/actions/secret", map[string]any{}).
		AssertStatus(http.StatusForbidden)

	// Authorize denial returns 403 even when Can allows.
	allowedPerms["topbar.action.conditional"] = true
	c.PostJSON("/admin/api/topbar/actions/conditional", map[string]any{}).
		AssertStatus(http.StatusForbidden)

	// Unknown action returns 404 when Can allows.
	allowedPerms["topbar.action.missing"] = true
	c.PostJSON("/admin/api/topbar/actions/missing", map[string]any{}).
		AssertStatus(http.StatusNotFound)
}

func TestTopbarActionsValidationErrors(t *testing.T) {
	run := func(context.Context) (string, error) { return "", nil }
	hrun := func(context.Context, app.NoteInput) (string, error) { return "", nil }
	bad := map[string][]action.Action[larakit.None]{
		"duplicate": {
			larakit.HeaderAction("dup", "A", run),
			larakit.HeaderAction("dup", "B", run),
		},
		"invalid look": {
			larakit.HeaderAction("bad", "Bad", run).Color("pink"),
		},
		"invalid ask form": {
			larakit.HeaderAsk("ask", "Ask", hrun, larakit.HiddenField("f")),
		},
		"unknown icon": {
			larakit.HeaderAction("ico", "Ico", run).Icon("nope"),
		},
	}
	for name, list := range bad {
		p := larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, TopbarActions: list}
		if err := p.Check(); err == nil {
			t.Errorf("%s: expected Check error, got nil", name)
		}
	}
}

func TestRenderHooksBuildersPermissionsAndExecution(t *testing.T) {
	allowedPerms := map[string]bool{"hook.action.purge": true, "hook.action.ask-note": true}
	showButton := true
	allowHookAction := true

	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Can = func(_ context.Context, perm string) bool { return allowedPerms[perm] }
		p.Tenancy(func(context.Context) ([]larakit.Tenant, error) {
			return []larakit.Tenant{{ID: "globex", Name: "Globex"}}, nil
		})
		p.Hooks = []larakit.RenderHook{
			{
				Name: "topbar.end",
				Items: []larakit.HookItem{
					larakit.HookButton("Support", "https://support.example.com").
						Icon("help").Color("teal").Outline().Size("sm").Badge("24/7").BadgeColor("info").
						Allow(func(context.Context) bool { return showButton }),
					larakit.HookButton("Hidden", "/hidden").
						Allow(func(context.Context) bool { return false }),
				},
			},
		}
		p.RenderHook("topbar.end",
			larakit.HookAction(
				larakit.HeaderAction("purge", "Purge", func(ctx context.Context) (string, error) {
					return "Purged " + larakit.TenantID(ctx), nil
				}).Icon("trash").Danger(),
			).Allow(func(context.Context) bool { return allowHookAction }),
			larakit.HookAction(
				larakit.HeaderAction("blocked", "Blocked", func(context.Context) (string, error) {
					return "no", nil
				}),
			),
		)
		p.RenderHook("content.start",
			larakit.HookBanner("Maintenance").Description("Window at 02:00 UTC").Icon("warning").Color("warning"),
		)
		p.RenderHook("table.toolbar.start",
			larakit.HookBadge("Beta").Icon("star").Color("purple").Href("/admin/posts"),
		)
		p.RenderHook("sidebar.footer",
			larakit.HookText("v1.0.0").Icon("code").Color("gray"),
		)
		p.RenderHook("form.after",
			larakit.HookAction(
				larakit.HeaderAsk("ask-note", "Note", func(_ context.Context, in app.NoteInput) (string, error) {
					return "Noted: " + in.Text, nil
				}, larakit.TextInput("text", "Note")),
			),
		)
	})

	// Check Permissions() includes hook.action.*
	o := app.Options()
	permPanel := o.Packages[0].(*larakit.Panel)
	permPanel.RenderHook("topbar.end", larakit.HookAction(larakit.HeaderAction("purge", "Purge", func(context.Context) (string, error) { return "", nil })))
	if err := permPanel.Check(); err != nil {
		t.Fatal(err)
	}
	var permNames []string
	for _, perm := range permPanel.Permissions() {
		permNames = append(permNames, perm.Name)
	}
	if !slices.Contains(permNames, "hook.action.purge") {
		t.Fatalf("missing hook.action.purge in Permissions(): %v", permNames)
	}

	// Inspect /api/panel hooks payload and visibility filtering.
	body := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	topbarEnd := dig(body, "hooks.topbar.end").([]any)
	if len(topbarEnd) != 2 {
		t.Fatalf("expected 2 visible items in topbar.end (Support + purge), got %d: %v", len(topbarEnd), topbarEnd)
	}
	if dig(topbarEnd, "0.type") != "button" || dig(topbarEnd, "0.label") != "Support" || dig(topbarEnd, "0.variant") != "outline" || dig(topbarEnd, "0.badge") != "24/7" {
		t.Fatalf("unexpected button hook item: %v", topbarEnd[0])
	}
	if dig(topbarEnd, "1.type") != "action" || dig(topbarEnd, "1.action.name") != "purge" {
		t.Fatalf("unexpected action hook item: %v", topbarEnd[1])
	}
	if dig(body, "hooks.content.start.0.type") != "banner" || dig(body, "hooks.content.start.0.title") != "Maintenance" || dig(body, "hooks.content.start.0.description") != "Window at 02:00 UTC" {
		t.Fatalf("unexpected banner hook: %v", dig(body, "hooks.content.start"))
	}
	if dig(body, "hooks.table.toolbar.start.0.type") != "badge" || dig(body, "hooks.table.toolbar.start.0.href") != "/admin/posts" {
		t.Fatalf("unexpected badge hook: %v", dig(body, "hooks.table.toolbar.start"))
	}
	if dig(body, "hooks.sidebar.footer.0.type") != "text" || dig(body, "hooks.sidebar.footer.0.text") != "v1.0.0" {
		t.Fatalf("unexpected text hook: %v", dig(body, "hooks.sidebar.footer"))
	}

	// Execute hook action (with tenant context).
	c.PostJSON("/admin/api/hooks/actions/purge", map[string]any{}).
		AssertOK().
		AssertJSONPath("message", "Purged globex")

	// Execute ask hook action.
	c.PostJSON("/admin/api/hooks/actions/ask-note", map[string]any{}).
		AssertStatus(http.StatusUnprocessableEntity)
	c.PostJSON("/admin/api/hooks/actions/ask-note", map[string]any{"text": "Check logs"}).
		AssertOK().
		AssertJSONPath("message", "Noted: Check logs")

	// Permission denial -> 403.
	c.PostJSON("/admin/api/hooks/actions/blocked", map[string]any{}).
		AssertStatus(http.StatusForbidden)

	// HookItem.Allow denial -> 403 and hidden from /api/panel.
	allowHookAction = false
	c.PostJSON("/admin/api/hooks/actions/purge", map[string]any{}).
		AssertStatus(http.StatusForbidden)
	showButton = false
	bodyAfter := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	if dig(bodyAfter, "hooks.topbar.end") != nil {
		t.Fatalf("expected topbar.end to be omitted when all items hidden, got %v", dig(bodyAfter, "hooks.topbar.end"))
	}
}

func TestRenderHooksValidationErrors(t *testing.T) {
	run := func(context.Context) (string, error) { return "", nil }
	hrun := func(context.Context, app.NoteInput) (string, error) { return "", nil }
	badPanels := map[string]larakit.Panel{
		"unknown hook": {
			Hooks: []larakit.RenderHook{{Name: "not.a.hook", Items: []larakit.HookItem{larakit.HookText("hi")}}},
		},
		"duplicate hook actions": {
			Hooks: []larakit.RenderHook{
				{Name: "topbar.end", Items: []larakit.HookItem{larakit.HookAction(larakit.HeaderAction("same", "A", run))}},
				{Name: "body.end", Items: []larakit.HookItem{larakit.HookAction(larakit.HeaderAction("same", "B", run))}},
			},
		},
		"bad button href": {
			Hooks: []larakit.RenderHook{{Name: "topbar.end", Items: []larakit.HookItem{larakit.HookButton("Bad", "javascript:alert(1)")}}},
		},
		"bad button post": {
			Hooks: []larakit.RenderHook{{Name: "topbar.end", Items: []larakit.HookItem{larakit.HookButton("Bad", "https://example.com").Post()}}},
		},
		"bad button color": {
			Hooks: []larakit.RenderHook{{Name: "topbar.end", Items: []larakit.HookItem{larakit.HookButton("Bad", "/x").Color("pink")}}},
		},
		"bad button variant": {
			Hooks: []larakit.RenderHook{{Name: "topbar.end", Items: []larakit.HookItem{larakit.HookButton("Bad", "/x").Variant("3d")}}},
		},
		"bad button size": {
			Hooks: []larakit.RenderHook{{Name: "topbar.end", Items: []larakit.HookItem{larakit.HookButton("Bad", "/x").Size("xxl")}}},
		},
		"bad badge color": {
			Hooks: []larakit.RenderHook{{Name: "topbar.end", Items: []larakit.HookItem{larakit.HookBadge("B").Color("pink")}}},
		},
		"bad badge href": {
			Hooks: []larakit.RenderHook{{Name: "topbar.end", Items: []larakit.HookItem{larakit.HookBadge("B").Href("javascript:alert(1)")}}},
		},
		"bad banner icon": {
			Hooks: []larakit.RenderHook{{Name: "content.start", Items: []larakit.HookItem{larakit.HookBanner("T").Icon("nope")}}},
		},
		"bad text color": {
			Hooks: []larakit.RenderHook{{Name: "sidebar.footer", Items: []larakit.HookItem{larakit.HookText("hi").Color("pink")}}},
		},
		"bad hook ask form": {
			Hooks: []larakit.RenderHook{{Name: "form.after", Items: []larakit.HookItem{
				larakit.HookAction(larakit.HeaderAsk("a", "A", hrun, larakit.HiddenField("f"))),
			}}},
		},
	}
	for name, p := range badPanels {
		p.Path, p.Access = "/admin", func(*web.Request) bool { return true }
		if err := p.Check(); err == nil {
			t.Errorf("%s: expected Check error, got nil", name)
		}
	}
}

func TestPluginManifestHooks(t *testing.T) {
	good := &larakit.Plugin{
		Manifest: []byte(`{"id":"hooked","name":"Hooked","version":"1.0.0","protocol":1,"languages":["go"],"ui":"ui","hooks":["topbar.end","table.before","auth.login.after"]}`),
	}
	if err := good.Check(); err != nil {
		t.Fatalf("good plugin Check failed: %v", err)
	}

	bad := &larakit.Plugin{
		Manifest: []byte(`{"id":"badhook","name":"Bad","version":"1.0.0","protocol":1,"languages":["go"],"ui":"ui","hooks":["unknown.slot"]}`),
	}
	if err := bad.Check(); err == nil || !strings.Contains(err.Error(), "render hook") {
		t.Fatalf("expected render hook error, got: %v", err)
	}

	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Plugins = append(p.Plugins, good)
	})
	body := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	plugins := dig(body, "plugins").([]any)
	// Existing stars plugin has no hooks, so "hooks" should be omitted there.
	first := plugins[0].(map[string]any)
	if _, exists := first["hooks"]; exists {
		t.Errorf("stars plugin without hooks should omit hooks field: %v", first)
	}
	// Second plugin exposes "hooks".
	second := plugins[1].(map[string]any)
	hooks, ok := second["hooks"].([]any)
	if !ok || len(hooks) != 3 || hooks[0] != "topbar.end" || hooks[1] != "table.before" || hooks[2] != "auth.login.after" {
		t.Fatalf("expected plugin hooks in /api/panel, got: %v", second["hooks"])
	}
}

// withHooks is a plugin of the server only, with items at one render hook.
func withHooks(id, hook string, items ...larakit.HookItem) *larakit.Plugin {
	return &larakit.Plugin{
		Manifest: []byte(`{"id":"` + id + `","name":"` + id + `","version":"1.0.0","protocol":1,"languages":["go"]}`),
		Hooks:    []larakit.RenderHook{{Name: hook, Items: items}},
	}
}

func hookSync(answer string) larakit.HookItem {
	return larakit.HookAction(larakit.HeaderAction("sync", "Sync", func(context.Context) (string, error) { return answer, nil }))
}

func TestPluginHookItemsJoinThePanels(t *testing.T) {
	var panel *larakit.Panel
	c := client(t, func(o *laravel.Options) {
		panel = o.Packages[0].(*larakit.Panel)
		panel.RenderHook("topbar.end", larakit.HookText("a"))
		panel.Plugins = append(panel.Plugins,
			withHooks("first", "topbar.end", larakit.HookText("b")),
			withHooks("second", "topbar.end", larakit.HookText("c")),
			withHooks("third", "body.end", hookSync("Synced")),
		)
	})
	body := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	var texts []any
	items, _ := dig(body, "/hooks/topbar.end").([]any)
	for _, item := range items {
		texts = append(texts, dig(item, "text"))
	}
	if !slices.Equal(texts, []any{"a", "b", "c"}) {
		t.Errorf("topbar.end = %v, want a, b, c", texts)
	}
	if !slices.ContainsFunc(panel.Permissions(), func(p larakit.Permission) bool { return p.Name == "hook.action.sync" }) {
		t.Error("the plugin's action has no permission hook.action.sync")
	}
	c.PostJSON("/admin/api/hooks/actions/sync", map[string]any{}).AssertOK().AssertJSONPath("message", "Synced")
}

// syncShown says whether the panel's definition has the action of hookSync at body.end.
func syncShown(t *testing.T, c *laraveltest.Client) bool {
	t.Helper()
	body := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	return dig(body, "/hooks/body.end/0/action/name") == "sync"
}

func TestPluginHookActionIsRefusedByItsAllow(t *testing.T) {
	allowed := true
	c := client(t, func(o *laravel.Options) {
		panel := o.Packages[0].(*larakit.Panel)
		item := hookSync("Synced").Allow(func(context.Context) bool { return allowed })
		panel.Plugins = append(panel.Plugins, withHooks("sso", "body.end", item))
	})
	if !syncShown(t, c) {
		t.Error("the plugin's action is missing while its Allow lets it")
	}
	c.PostJSON("/admin/api/hooks/actions/sync", map[string]any{}).AssertOK()

	allowed = false
	if syncShown(t, c) {
		t.Error("the plugin's action is shown while its Allow refuses it")
	}
	c.PostJSON("/admin/api/hooks/actions/sync", map[string]any{}).AssertStatus(http.StatusForbidden)
}

func TestPluginHookActionIsRefusedByItsPermission(t *testing.T) {
	denied := ""
	c := client(t, func(o *laravel.Options) {
		panel := o.Packages[0].(*larakit.Panel)
		panel.Can = func(_ context.Context, perm string) bool { return perm != denied }
		panel.Plugins = append(panel.Plugins, withHooks("sso", "body.end", hookSync("Synced")))
	})
	if !syncShown(t, c) {
		t.Error("the plugin's action is missing while the panel allows it")
	}
	c.PostJSON("/admin/api/hooks/actions/sync", map[string]any{}).AssertOK()

	denied = "hook.action.sync"
	if syncShown(t, c) {
		t.Error("the plugin's action is shown while the panel refuses it")
	}
	c.PostJSON("/admin/api/hooks/actions/sync", map[string]any{}).AssertStatus(http.StatusForbidden)
}

func TestPluginHookItemsAreChecked(t *testing.T) {
	for name, tc := range map[string]struct {
		plugin *larakit.Plugin
		want   string
	}{
		"unknown hook": {withHooks("sso", "not.a.hook", larakit.HookText("hi")), `larakit: plugin sso: unknown render hook "not.a.hook"`},
		"unknown icon": {withHooks("sso", "topbar.end", larakit.HookText("hi").Icon("nope")), `larakit: plugin sso: unknown icon "nope"`},
		"second item":  {withHooks("sso", "topbar.end", larakit.HookText(""), larakit.HookText("hi").Icon("nope")), `larakit: plugin sso: unknown icon "nope"`},
		"action twice": {withHooks("sso", "topbar.end", hookSync("")), `larakit: plugin sso: hook action "sync" is defined twice`},
	} {
		p := larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, Plugins: []*larakit.Plugin{tc.plugin}}
		p.RenderHook("body.end", hookSync(""))
		if err := p.Check(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %s", name, err, tc.want)
		}
	}
}

func TestLoginHooksTakeNoAction(t *testing.T) {
	own := larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }}
	own.RenderHook("auth.login.after", hookSync(""))
	plugins := larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true },
		Plugins: []*larakit.Plugin{withHooks("sso", "auth.login.after", hookSync(""))}}
	for want, p := range map[string]*larakit.Panel{
		`larakit: hook "auth.login.after" can't have an action`:             &own,
		`larakit: plugin sso: hook "auth.login.after" can't have an action`: &plugins,
	} {
		if err := p.Check(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %s", err, want)
		}
	}
}

func TestLoginHooksWithoutSignInPages(t *testing.T) {
	for name, signIn := range map[string]larakit.SignIn{"the application's": larakit.AppAuth("/login"), "none": nil} {
		p := larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, Auth: signIn,
			Icons: map[string]string{"example": "M4 4h16v16H4z"}, Plugins: []*larakit.Plugin{ssoPlugin("example")}}
		if err := p.Check(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := ssoPlugin("").Check(); err != nil {
		t.Errorf("the plugin alone: %v", err)
	}
}

// A guest gets only the icons of the items they see, and nothing of what the panel has elsewhere.
func TestTheSignInPageHasOnlyTheIconsOfVisibleItems(t *testing.T) {
	visible := false
	c, _ := authClient(t, func(p *larakit.Panel) {
		p.Icons = map[string]string{"secret": "M1 1h2", "unused": "M2 2h2"}
		p.RenderHook("auth.login.after", larakit.HookText("Secret").Icon("secret").Allow(func(context.Context) bool { return visible }))
		p.RenderHook("topbar.end", larakit.HookText("Inside").Icon("unused"))
	})
	page := func() map[string]any {
		body := c.WithHeader("X-Inertia", "true").Get("/admin/login").AssertOK().JSON[any]()
		return dig(body, "/props/auth").(map[string]any)
	}
	hidden := page()
	for _, key := range []string{"hooks", "icons", "plugins"} {
		if v, ok := hidden[key]; ok {
			t.Errorf("with nothing visible, %s = %v, want it left out", key, v)
		}
	}
	visible = true
	shown := page()
	if icons, _ := shown["icons"].(map[string]any); len(icons) != 1 || icons["secret"] != "M1 1h2" {
		t.Errorf("icons = %v, want only secret", shown["icons"])
	}
	if hooks, _ := shown["hooks"].(map[string]any); len(hooks) != 1 || dig(shown, "/hooks/auth.login.after/0/text") != "Secret" {
		t.Errorf("hooks = %v, want only auth.login.after", shown["hooks"])
	}
}
