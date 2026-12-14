package larakit_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
)

// filled gives a route's parameters real values from the demo.
var filled = strings.NewReplacer("{id}", "1", "{action}", "delete", "{field}", "user_id", "{filter}", "author", "{widget}", "overview", "{page}", "ratings")

// TestEveryAddressAsksCan fails when an address of the panel can be reached without a permission.
// A new address must ask Panel.Can, or this test names it.
func TestEveryAddressAsksCan(t *testing.T) {
	var mu sync.Mutex
	asked := map[string]bool{}
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Can = func(_ context.Context, name string) bool {
			mu.Lock()
			defer mu.Unlock()
			asked[name] = true
			return false
		}
		for i, s := range p.Screens {
			if posts, ok := s.(*larakit.Resource[app.Post]); ok {
				p.Screens[i] = posts.GloballySearchable()
			}
		}
	})
	var routes []struct {
		Methods []string
		URI     string
	}
	out := c.Command("route:list --json --path=/admin").AssertSuccessful()
	if err := json.Unmarshal([]byte(out.Stdout), &routes); err != nil {
		t.Fatal(err, out.Stdout)
	}
	checked := 0
	for _, r := range routes {
		switch {
		case r.URI == "/admin", r.URI == "/admin/api/panel", r.URI == "/admin/api/search", r.URI == "/admin/api/badges":
			continue // the page itself, the definition, the search and the badges, which are checked below
		case r.URI == "/admin/preview", r.URI == "/admin/tenant", r.URI == "/admin/mode", r.URI == "/admin/{rest...}":
			continue // a preview needs the Roles screen, checked with roles; a tenant needs tenancy, checked in tenant.json; light or dark is the visitor's own (signin.json); any other address is not found
		case strings.HasPrefix(r.URI, "/admin/api/plugins/"):
			continue // a plugin's own requests check for themselves
		}
		path := filled.Replace(r.URI)
		for _, m := range r.Methods {
			var status int
			switch m {
			case "GET":
				status = c.GetJSON(path).Status
			case "POST":
				status = c.PostJSON(path, map[string]any{"ids": []string{"1"}, "all": true}).Status
			case "PUT":
				status = c.PutJSON(path, map[string]any{}).Status
			default:
				continue
			}
			checked++
			if status != http.StatusForbidden {
				t.Errorf("%s %s answered %d without a permission", m, path, status)
			}
		}
	}
	if checked < 10 {
		t.Fatalf("only %d addresses were checked", checked)
	}
	c.GetJSON("/admin/api/panel").AssertOK().
		AssertJSONPath("resources", []any{}).
		AssertJSONPath("dashboard", []any{}).
		AssertJSONPath("pages", []any{}).
		AssertJSONPath("notifications", nil)
	// The search asks each screen, and finds nothing on a screen the visitor may not see.
	clear(asked)
	c.GetJSON("/admin/api/search?q=post").AssertOK().AssertJSONPath("groups", []any{})
	if !asked["posts.view"] {
		t.Errorf("the search did not ask Can: %v", asked)
	}
	// The menu has no number of a screen the visitor may not see.
	clear(asked)
	c.GetJSON("/admin/api/badges").AssertOK().AssertJSONPath("badges", map[string]any{})
	if !asked["posts.view"] {
		t.Errorf("the badges did not ask Can: %v", asked)
	}
	c.GetJSON("/admin/api/panel").AssertOK()
	if !asked["posts.view"] || !asked["widget.overview"] {
		t.Errorf("Can was asked only about %v", asked)
	}
}

// TestCanOpensOnePermission gives only what Can names.
func TestCanOpensOnePermission(t *testing.T) {
	given := []string{"posts.view", "posts.action.delete"}
	c := client(t, func(o *laravel.Options) {
		o.Packages[0].(*larakit.Panel).Can = func(_ context.Context, name string) bool { return slices.Contains(given, name) }
	})
	c.GetJSON("/admin/api/panel").AssertOK().AssertJSONPath("resources.0.name", "posts").AssertJSONPath("resources.0.canCreate", false)
	c.GetJSON("/admin/api/posts").AssertOK().
		AssertJSONPath("data.1.can.update", false).
		AssertJSONPath("data.1.can.actions", []any{"delete"}).
		AssertJSONPath("data.1.can.bulk", []any{"delete"})
	c.PostJSON("/admin/api/posts", map[string]any{"title": "x", "status": "draft"}).AssertStatus(http.StatusForbidden)
	c.PostJSON("/admin/api/posts/bulk/publish", map[string]any{"ids": []string{"2"}}).AssertStatus(http.StatusForbidden)
	c.PostJSON("/admin/api/posts/options/topics", map[string]any{"name": "x"}).AssertStatus(http.StatusForbidden)
	c.PostJSON("/admin/api/posts/2/actions/delete", map[string]any{}).AssertOK()
}

// TestFormPageNeedsSave shows a form read only to a visitor who may open the page but not save.
func TestFormPageNeedsSave(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		o.Packages[0].(*larakit.Panel).Can = func(_ context.Context, name string) bool { return name == "page.settings" }
	})
	c.GetJSON("/admin/api/panel").AssertOK().AssertJSONPath("pages.0.name", "settings").AssertJSONPath("pages.0.form.canSave", false)
	c.GetJSON("/admin/api/settings/form").AssertOK()
	c.PostJSON("/admin/api/settings/form", map[string]any{"name": "x"}).AssertStatus(http.StatusForbidden)
}

// demoPermissions is what the demo panel lets people do. The Rust test has the same list.
var demoPermissions = []string{
	"posts.view", "posts.create", "posts.update", "posts.action.note", "posts.action.delete", "posts.action.hello", "posts.bulk.publish",
	"posts.page.history", "posts.page.history.action.look",
	"topics.view",
	"page.reports", "page.reports.action.export", "page.reports.action.hidden",
	"page.settings", "page.settings.save",
	"page.greeting", "page.greeting.action.wave", "page.greeting.action.greet", "page.greeting.action.never",
	"page.stars/ratings", "page.stars/ratings.action.thank",
	"widget.overview", "widget.by-status", "widget.per-day", "widget.trend", "widget.by-author", "widget.latest", "widget.secret", "widget.stars-average",
	"notifications",
}

func TestPermissionsComeFromThePanel(t *testing.T) {
	o := app.Options()
	p := o.Packages[0].(*larakit.Panel)
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, perm := range p.Permissions() {
		names = append(names, perm.Name)
		if perm.Label == "" || perm.Group == "" {
			t.Errorf("%s has no label or group", perm.Name)
		}
	}
	if !slices.Equal(names, demoPermissions) {
		t.Errorf("permissions are\n%q\nwant\n%q", names, demoPermissions)
	}
}
