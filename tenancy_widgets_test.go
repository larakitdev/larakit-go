package larakit_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func TestTenancyDisabledOmitsMeta(t *testing.T) {
	c := client(t, nil)
	raw := map[string]any{}
	if err := json.Unmarshal([]byte(c.GetJSON("/admin/api/panel").AssertOK().Body), &raw); err != nil {
		t.Fatal(err)
	}
	if _, exists := raw["tenancy"]; exists {
		t.Fatalf("expected tenancy key to be omitted when disabled, got %v", raw["tenancy"])
	}
	if _, ok := larakit.CurrentTenant(context.Background()); ok {
		t.Fatal("expected no active tenant on background context")
	}
	if got := larakit.TenantID(context.Background()); got != "" {
		t.Fatalf("expected empty TenantID, got %q", got)
	}
}

func TestTenancyResolutionAndAuthorization(t *testing.T) {
	tenancyCalls := 0
	var seenInWidget larakit.Tenant
	var seenInList string

	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		baseAccess := p.Access
		p.Access = func(r *web.Request) bool {
			if r.Header.Get("X-Guest") == "1" {
				return false
			}
			return baseAccess(r)
		}
		p.Tenancy(func(ctx context.Context) ([]larakit.Tenant, error) {
			tenancyCalls++
			r := ctx.(*web.Request)
			if r.Header.Get("X-User") == "empty" {
				return nil, nil
			}
			return []larakit.Tenant{
				{ID: "acme", Name: "Acme Corp", Slug: "acme", Color: "primary"},
				{ID: "globex", Name: "Globex", Avatar: "/img/globex.png"},
			}, nil
		})
		p.Screens = append(p.Screens, larakit.For[app.Post]("tenant-posts", "Tenant Posts").
			Columns(larakit.Text("title", "Title")).
			Query(func(ctx context.Context, q *model.Builder[app.Post]) *model.Builder[app.Post] {
				seenInList = larakit.TenantID(ctx)
				return q
			}))
		p.Dashboard = append(p.Dashboard, larakit.Stats("tenant-stat", "Tenant Stat", func(ctx context.Context) ([]larakit.Stat, error) {
			seenInWidget, _ = larakit.CurrentTenant(ctx)
			return []larakit.Stat{{Label: "Tenant", Value: larakit.TenantID(ctx)}}, nil
		}))
	})

	// Unauthenticated request is rejected before tenancy runs.
	c.WithHeader("X-Guest", "1").GetJSON("/admin/api/panel").AssertStatus(http.StatusForbidden)
	if tenancyCalls != 0 {
		t.Fatalf("expected tenancy resolver not to run for unauthorized request, got %d calls", tenancyCalls)
	}

	// Default first tenant is chosen when no header or query parameter is sent.
	res := c.GetJSON("/admin/api/panel").AssertOK()
	res.AssertJSONPath("tenancy.enabled", true).
		AssertJSONPath("tenancy.active", "acme").
		AssertJSONPath("tenancy.tenants.0.id", "acme").
		AssertJSONPath("tenancy.tenants.0.slug", "acme").
		AssertJSONPath("tenancy.tenants.1.id", "globex").
		AssertJSONPath("tenancy.tenants.1.avatar", "/img/globex.png")

	var panelBody struct {
		Tenancy struct {
			Tenants []map[string]any `json:"tenants"`
		} `json:"tenancy"`
	}
	if err := json.Unmarshal([]byte(res.Body), &panelBody); err != nil {
		t.Fatal(err)
	}
	if _, hasSlug := panelBody.Tenancy.Tenants[1]["slug"]; hasSlug {
		t.Errorf("expected empty slug to be omitted, got %v", panelBody.Tenancy.Tenants[1])
	}

	// The chosen tenant reaches dashboard widgets and resource queries.
	inTenant(t, c, "globex").GetJSON("/admin/api/dashboard/tenant-stat").
		AssertOK().
		AssertJSONPath("stats.0.value", "globex")
	if seenInWidget.ID != "globex" || seenInWidget.Name != "Globex" {
		t.Fatalf("widget saw tenant %+v, want globex", seenInWidget)
	}

	c.GetJSON("/admin/api/tenant-posts").AssertOK()
	if seenInList != "globex" {
		t.Fatalf("resource query saw tenant %q, want globex", seenInList)
	}

	// An unauthorized or unknown tenant can't be chosen, with a JSON error.
	bad := c.PostJSON("/admin/tenant", map[string]any{"tenant": "unknown"}).AssertStatus(http.StatusForbidden)
	if !strings.Contains(bad.Body, "message") {
		t.Fatalf("expected JSON error message on 403, got %s", bad.Body)
	}

	// User with 0 tenants sees empty tenants list by default, and 403 if choosing a tenant.
	c.WithHeader("X-User", "empty").GetJSON("/admin/api/panel").
		AssertOK().
		AssertJSONPath("tenancy.enabled", true).
		AssertJSONCount("tenancy.tenants", 0)
	c.WithHeader("X-User", "empty").PostJSON("/admin/tenant", map[string]any{"tenant": "acme"}).AssertStatus(http.StatusForbidden)
}

func TestTenantScopedRoles(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Tenancy(func(context.Context) ([]larakit.Tenant, error) {
			return []larakit.Tenant{
				{ID: "acme", Name: "Acme"},
				{ID: "globex", Name: "Globex"},
			}, nil
		})
		p.Roles = &larakit.Roles{
			User:  func(ctx context.Context) string { return ctx.(*web.Request).Header.Get("X-User") },
			Super: func(ctx context.Context) bool { return ctx.(*web.Request).Header.Get("X-Super") == "1" },
		}
	})

	acmeCtx := larakit.WithTenant(c.Context(), larakit.Tenant{ID: "acme", Name: "Acme"})
	globexCtx := larakit.WithTenant(c.Context(), larakit.Tenant{ID: "globex", Name: "Globex"})

	// Same role name in different tenants holds independent permissions.
	if err := larakit.SaveRole(acmeCtx, larakit.Role{Name: "editor", Label: "Acme Editor", Permissions: []string{"posts.view", "posts.update"}}); err != nil {
		t.Fatal(err)
	}
	if err := larakit.SaveRole(globexCtx, larakit.Role{Name: "editor", Label: "Globex Editor", Permissions: []string{"page.reports"}}); err != nil {
		t.Fatal(err)
	}
	if err := larakit.GiveRole(acmeCtx, "7", "editor"); err != nil {
		t.Fatal(err)
	}

	if roles, err := larakit.RolesOf(acmeCtx, "7"); err != nil || !slices.Equal(roles, []string{"editor"}) {
		t.Fatalf("acme roles = %v, %v", roles, err)
	}
	if roles, err := larakit.RolesOf(globexCtx, "7"); err != nil || len(roles) != 0 {
		t.Fatalf("globex roles = %v, %v", roles, err)
	}

	// User 7 can view posts in Acme, but cannot create posts or open Globex.
	user7Acme := func() *laraveltest.Client { return inTenant(t, c.WithHeader("X-User", "7"), "acme") }
	user7Acme().GetJSON("/admin/api/posts").AssertOK()
	user7Acme().PostJSON("/admin/api/posts", map[string]any{"title": "x", "status": "draft"}).AssertStatus(http.StatusForbidden)

	user7Globex := func() *laraveltest.Client { return inTenant(t, c.WithHeader("X-User", "7"), "globex") }
	user7Globex().GetJSON("/admin/api/posts").AssertStatus(http.StatusForbidden)
	user7Globex().GetJSON("/admin/api/reports/widgets/totals").AssertStatus(http.StatusForbidden)

	// Deleting "editor" in Globex does not affect "editor" in Acme.
	if err := larakit.DeleteRole(globexCtx, "editor"); err != nil {
		t.Fatal(err)
	}
	user7Acme().GetJSON("/admin/api/posts").AssertOK()

	// Taking "editor" in Acme revokes Acme permissions.
	if err := larakit.TakeRole(acmeCtx, "7", "editor"); err != nil {
		t.Fatal(err)
	}
	user7Acme().GetJSON("/admin/api/posts").AssertStatus(http.StatusForbidden)
}

func TestRolesScreenCRUDAndTenantIsolation(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Tenancy(func(context.Context) ([]larakit.Tenant, error) {
			return []larakit.Tenant{
				{ID: "acme", Name: "Acme"},
				{ID: "globex", Name: "Globex"},
			}, nil
		})
		p.Roles = &larakit.Roles{
			User:  func(ctx context.Context) string { return ctx.(*web.Request).Header.Get("X-User") },
			Super: func(ctx context.Context) bool { return ctx.(*web.Request).Header.Get("X-Super") == "1" },
		}
		p.RolesScreen(
			larakit.RolesScreenLabel("Access Roles"),
			larakit.RolesScreenGroup("Security"),
			larakit.RolesScreenAllow(func(ctx context.Context) bool {
				return ctx.(*web.Request).Header.Get("X-Admin-Guard") != "deny"
			}),
		)
	})

	superAcme := func() *laraveltest.Client { return inTenant(t, c.WithHeader("X-Super", "1"), "acme") }
	superGlobex := func() *laraveltest.Client { return inTenant(t, c.WithHeader("X-Super", "1"), "globex") }

	// Panel definition exposes the roles screen and its permission checkboxes from Panel.Permissions().
	panelRes := superAcme().GetJSON("/admin/api/panel").AssertOK()
	var panelData struct {
		Resources []struct {
			Name   string `json:"name"`
			Label  string `json:"label"`
			Group  string `json:"group"`
			Fields []struct {
				Key     string           `json:"key"`
				Type    string           `json:"type"`
				Options []larakit.Choice `json:"options"`
			} `json:"fields"`
		} `json:"resources"`
	}
	if err := json.Unmarshal([]byte(panelRes.Body), &panelData); err != nil {
		t.Fatal(err)
	}
	var foundRoles bool
	for _, res := range panelData.Resources {
		if res.Name != "roles" {
			continue
		}
		foundRoles = true
		if res.Label != "Access Roles" || res.Group != "Security" {
			t.Fatalf("unexpected roles metadata: %+v", res)
		}
		if len(res.Fields) < 3 || res.Fields[2].Key != "permissions" || res.Fields[2].Type != "checkboxes" {
			t.Fatalf("expected permissions checkboxes field, got %+v", res.Fields)
		}
		if !slices.ContainsFunc(res.Fields[2].Options, func(o larakit.Choice) bool { return o.Value == "posts.view" }) {
			t.Fatalf("expected posts.view in permission options, got %+v", res.Fields[2].Options)
		}
	}
	if !foundRoles {
		t.Fatal("expected roles resource in /api/panel")
	}

	// Admin guard blocks access when denied.
	superAcme().WithHeader("X-Admin-Guard", "deny").GetJSON("/admin/api/roles").AssertStatus(http.StatusForbidden)

	// Non-super user without roles.view permission is blocked.
	inTenant(t, c.WithHeader("X-User", "7"), "acme").
		GetJSON("/admin/api/roles").AssertStatus(http.StatusForbidden)

	// Validation: missing name, unknown permission.
	superAcme().PostJSON("/admin/api/roles", map[string]any{"name": "", "label": "X"}).AssertStatus(http.StatusUnprocessableEntity)
	superAcme().PostJSON("/admin/api/roles", map[string]any{"name": "bad", "label": "Bad", "permissions": []string{"no.such.perm"}}).
		AssertStatus(http.StatusUnprocessableEntity)

	// Create role in Acme.
	createRes := superAcme().PostJSON("/admin/api/roles", map[string]any{
		"name":        "editor",
		"label":       "Editor",
		"permissions": []string{"posts.view", "posts.create"},
	}).AssertStatus(http.StatusCreated)
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(createRes.Body), &created); err != nil || created.ID == "" {
		t.Fatalf("unexpected create response: %s (%v)", createRes.Body, err)
	}

	// Duplicate name in same tenant returns 422.
	superAcme().PostJSON("/admin/api/roles", map[string]any{"name": "editor", "label": "Dup"}).
		AssertStatus(http.StatusUnprocessableEntity)

	// Globex does not see Acme's role, and can create its own "editor".
	superGlobex().GetJSON("/admin/api/roles").AssertOK().AssertJSONPath("total", float64(0))
	superGlobex().GetJSON("/admin/api/roles/" + created.ID).AssertStatus(http.StatusNotFound)
	superGlobex().PostJSON("/admin/api/roles", map[string]any{
		"name":        "editor",
		"label":       "Globex Editor",
		"permissions": []string{"posts.view"},
	}).AssertStatus(http.StatusCreated)

	// Show and edit role in Acme with optimistic version check.
	showRes := superAcme().GetJSON("/admin/api/roles/"+created.ID).AssertOK().
		AssertJSONPath("values.name", "editor").
		AssertJSONPath("values.label", "Editor")
	var shown struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal([]byte(showRes.Body), &shown)

	// Missing X-Larakit-Version -> 428, stale -> 409, valid -> 200.
	superAcme().PutJSON("/admin/api/roles/"+created.ID, map[string]any{"label": "Lead Editor", "permissions": []string{"posts.view"}}).
		AssertStatus(http.StatusPreconditionRequired)
	superAcme().WithHeader("X-Larakit-Version", "stale").
		PutJSON("/admin/api/roles/"+created.ID, map[string]any{"label": "Lead Editor", "permissions": []string{"posts.view"}}).
		AssertStatus(http.StatusConflict)
	superAcme().WithHeader("X-Larakit-Version", shown.Version).
		PutJSON("/admin/api/roles/"+created.ID, map[string]any{"label": "Lead Editor", "permissions": []string{"posts.view", "posts.update"}}).
		AssertOK()

	// Search and sort in Acme index.
	superAcme().GetJSON("/admin/api/roles?search=lead&sort=-label").AssertOK().
		AssertJSONPath("total", float64(1)).
		AssertJSONPath("data.0.cells.label", "Lead Editor").
		AssertJSONPath("data.0.cells.permissions_count", float64(2))

	// Assign the updated role to user 7 in Acme and verify live permissions.
	acmeCtx := larakit.WithTenant(c.Context(), larakit.Tenant{ID: "acme"})
	if err := larakit.GiveRole(acmeCtx, "7", "editor"); err != nil {
		t.Fatal(err)
	}
	inTenant(t, c.WithHeader("X-User", "7"), "acme").
		GetJSON("/admin/api/posts").AssertOK().AssertJSONPath("data.0.can.update", true)

	// Globex cannot delete Acme's role via action or bulk delete.
	superGlobex().PostJSON("/admin/api/roles/"+created.ID+"/actions/delete", map[string]any{}).AssertStatus(http.StatusNotFound)
	superGlobex().PostJSON("/admin/api/roles/bulk/delete", map[string]any{"ids": []string{created.ID}}).
		AssertOK().AssertJSONPath("message", "0 deleted.")

	// Acme deletes its role cleanly.
	superAcme().PostJSON("/admin/api/roles/"+created.ID+"/actions/delete", map[string]any{}).
		AssertOK().AssertJSONPath("message", "Deleted.")
	superAcme().GetJSON("/admin/api/roles").AssertOK().AssertJSONPath("total", float64(0))
	superGlobex().GetJSON("/admin/api/roles").AssertOK().AssertJSONPath("total", float64(1))
}

func TestDashboardWidgetUpgradesAndFilters(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Dashboard = append(p.Dashboard,
			larakit.PieChart("status-pie", "Status Pie", func(ctx context.Context) ([]larakit.Point, error) {
				status := larakit.WidgetFilter(ctx, "status")
				if status == "draft" {
					return []larakit.Point{{Label: "draft", Value: 15}}, nil
				}
				return []larakit.Point{{Label: "draft", Value: 15}, {Label: "published", Value: 15}}, nil
			}).
				Empty("No statuses").
				Assistive("Distribution of posts by status").
				DeferFilters().
				Filters(larakit.FilterSpec{
					Name:    "status",
					Label:   "Status",
					Default: "all",
					Options: []larakit.Choice{
						{Value: "all", Label: "All"},
						{Value: "draft", Label: "Draft"},
						{Value: "published", Label: "Published"},
					},
				}),
			larakit.AreaChart("traffic-area", "Traffic Area", func(ctx context.Context) ([]larakit.Point, error) {
				return []larakit.Point{
					{Label: "Mon", Value: 10},
					{Label: "Tue", Value: 25},
				}, nil
			}),
			larakit.AreaSeries("stacked-area", "Stacked Area", func(ctx context.Context) ([]string, []larakit.Series, error) {
				rangeVal := larakit.WidgetFilter(ctx, "range")
				mult := 1.0
				if rangeVal == "30d" {
					mult = 2.0
				}
				return []string{"Mon", "Tue"}, []larakit.Series{
					{Label: "Direct", Values: []float64{10 * mult, 20 * mult}, Color: "primary", Fill: true, Smooth: true, Stack: "traffic"},
					{Label: "Organic", Values: []float64{5 * mult, 15 * mult}, Fill: true, Stack: "traffic"},
				}, nil
			}).Filters(larakit.FilterSpec{
				Name:    "range",
				Label:   "Range",
				Default: "7d",
				Options: []larakit.Choice{{Value: "7d", Label: "7 days"}, {Value: "30d", Label: "30 days"}},
			}),
			larakit.PieChart("neg-pie", "Negative Pie", func(context.Context) ([]larakit.Point, error) {
				return []larakit.Point{{Label: "bad", Value: -1}}, nil
			}),
		)
	})

	// Check /api/panel metadata for new chart types and widget options (and omission on existing widgets).
	var panel struct {
		Dashboard []map[string]any `json:"dashboard"`
	}
	if err := json.Unmarshal([]byte(c.GetJSON("/admin/api/panel").AssertOK().Body), &panel); err != nil {
		t.Fatal(err)
	}
	byName := map[string]map[string]any{}
	for _, w := range panel.Dashboard {
		byName[w["name"].(string)] = w
	}

	// Existing widget omits new optional keys.
	overview := byName["overview"]
	for _, omitted := range []string{"empty", "filters", "deferFilters", "assistive"} {
		if _, exists := overview[omitted]; exists {
			t.Errorf("expected overview widget to omit %q, got %v", omitted, overview[omitted])
		}
	}

	pie := byName["status-pie"]
	if pie["type"] != "pie" || pie["empty"] != "No statuses" || pie["assistive"] != "Distribution of posts by status" || pie["deferFilters"] != true {
		t.Fatalf("unexpected status-pie metadata: %v", pie)
	}
	if filters, ok := pie["filters"].([]any); !ok || len(filters) != 1 {
		t.Fatalf("expected 1 filter on status-pie, got %v", pie["filters"])
	}

	area := byName["traffic-area"]
	if area["type"] != "area" {
		t.Fatalf("expected traffic-area type area, got %v", area["type"])
	}

	// Test WidgetFilter via default, filter_<key>, filter.<key>, and JSON filters param.
	c.GetJSON("/admin/api/dashboard/status-pie").AssertOK().AssertJSONCount("points", 2)
	c.GetJSON("/admin/api/dashboard/status-pie?filter_status=draft").AssertOK().AssertJSONCount("points", 1)
	c.GetJSON("/admin/api/dashboard/status-pie?filter.status=draft").AssertOK().AssertJSONCount("points", 1)
	c.GetJSON("/admin/api/dashboard/status-pie?filters="+url.QueryEscape(`{"status":"draft"}`)).AssertOK().AssertJSONCount("points", 1)

	// Test AreaChart and AreaSeries responses.
	c.GetJSON("/admin/api/dashboard/traffic-area").AssertOK().AssertJSONPath("points.1.value", float64(25))
	c.GetJSON("/admin/api/dashboard/stacked-area").AssertOK().
		AssertJSONPath("series.0.values.0", float64(10)).
		AssertJSONPath("series.0.color", "primary").
		AssertJSONPath("series.0.fill", true).
		AssertJSONPath("series.0.smooth", true).
		AssertJSONPath("series.0.stack", "traffic")
	c.GetJSON("/admin/api/dashboard/stacked-area?filter_range=30d").AssertOK().
		AssertJSONPath("series.0.values.0", float64(20))

	// Negative pie slice fails with 500.
	c.GetJSON("/admin/api/dashboard/neg-pie").AssertStatus(http.StatusInternalServerError)

	// Invalid widget filters are caught by Panel.Check().
	badPanel := &larakit.Panel{
		Path:   "/admin",
		Access: func(*web.Request) bool { return true },
		Dashboard: []*larakit.Widget{
			larakit.PieChart("bad", "Bad", points).Filters(
				larakit.FilterSpec{Name: "dup", Label: "One"},
				larakit.FilterSpec{Name: "dup", Label: "Two"},
			),
		},
	}
	if err := badPanel.Check(); err == nil {
		t.Error("expected Panel.Check to reject duplicate widget filter names")
	}
}

// The tenant chosen with the switcher is kept in the session: pages, records, the JSON endpoints and the search all
// show it, and a record of another tenant is not found.
func TestTenantConformance(t *testing.T) {
	runCases(t, "../protocol/conformance/tenant.json", client(t, func(o *laravel.Options) {
		withInertia(o)
		p := o.Packages[0].(*larakit.Panel)
		p.Tenancy(func(ctx context.Context) ([]larakit.Tenant, error) {
			beta := larakit.Tenant{ID: "beta", Name: "Beta Labs"}
			if ctx.(*web.Request).Header.Get("X-User") == "bob" {
				return []larakit.Tenant{beta}, nil
			}
			return []larakit.Tenant{{ID: "acme", Name: "Acme Corp"}, beta}, nil
		})
		for i, s := range p.Screens {
			if posts, ok := s.(*larakit.Resource[app.Post]); ok {
				// Acme has the drafts, Beta the published posts.
				p.Screens[i] = posts.GloballySearchable().Query(func(ctx context.Context, q *model.Builder[app.Post]) *model.Builder[app.Post] {
					return q.Where("status", "=", map[string]string{"acme": "draft", "beta": "published"}[larakit.TenantID(ctx)])
				})
			}
		}
	}))
}

// inTenant chooses a tenant as the switcher does. The session keeps it for c and every client made from it.
func inTenant(t *testing.T, c *laraveltest.Client, id string) *laraveltest.Client {
	t.Helper()
	c.PostJSON("/admin/tenant", map[string]any{"tenant": id}).AssertOK()
	return c
}
