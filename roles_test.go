package larakit_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
	"go.laravel.com/schema"
	"go.laravel.com/web"
	"go.laravel.com/webtest"
)

// withRoles turns roles on. The visitor is the X-User header, and X-Super makes them a super admin.
func withRoles(t *testing.T) *laraveltest.Client {
	return client(t, func(o *laravel.Options) {
		o.Packages[0].(*larakit.Panel).Roles = &larakit.Roles{
			User:  func(ctx context.Context) string { return ctx.(*web.Request).Header.Get("X-User") },
			Super: func(ctx context.Context) bool { return ctx.(*web.Request).Header.Get("X-Super") == "1" },
			// User 9 is a super admin by id.
			SuperAdmins: []string{"9"},
		}
	})
}

func TestRolesGiveWhatTheySay(t *testing.T) {
	c := withRoles(t)
	ctx := c.Context()
	if err := larakit.SaveRole(ctx, larakit.Role{Name: "editor", Label: "Editor", Permissions: []string{"posts.view", "posts.update", "gone.view"}}); err != nil {
		t.Fatal(err)
	}
	if err := larakit.GiveRole(ctx, "7", "editor"); err != nil {
		t.Fatal(err)
	}

	// Nobody, and someone without a role, see an empty panel.
	for _, user := range []string{"", "8"} {
		c.WithHeader("X-User", user).GetJSON("/admin/api/panel").AssertOK().AssertJSONPath("resources", []any{}).AssertJSONPath("dashboard", []any{})
		c.WithHeader("X-User", user).GetJSON("/admin/api/posts").AssertStatus(http.StatusForbidden)
	}

	editor := c.WithHeader("X-User", "7")
	editor.GetJSON("/admin/api/panel").AssertOK().
		AssertJSONPath("resources.0.name", "posts").
		AssertJSONPath("resources.0.canCreate", false).
		AssertJSONCount("resources", 1)
	editor.GetJSON("/admin/api/posts").AssertOK().AssertJSONPath("data.1.can.update", true).AssertJSONPath("data.1.can.actions", []any{})
	editor.PostJSON("/admin/api/posts", map[string]any{"title": "x", "status": "draft"}).AssertStatus(http.StatusForbidden)
	editor.PostJSON("/admin/api/posts/2/actions/delete", map[string]any{}).AssertStatus(http.StatusForbidden)

	// A role that is taken counts from the next request.
	if err := larakit.TakeRole(ctx, "7", "editor"); err != nil {
		t.Fatal(err)
	}
	editor.GetJSON("/admin/api/posts").AssertStatus(http.StatusForbidden)

	// Saving replaces the permissions, and deleting takes them from everyone.
	if err := larakit.GiveRole(ctx, "7", "editor"); err != nil {
		t.Fatal(err)
	}
	if err := larakit.SaveRole(ctx, larakit.Role{Name: "editor", Label: "Editors", Permissions: []string{"posts.view", "posts.action.delete"}}); err != nil {
		t.Fatal(err)
	}
	editor.GetJSON("/admin/api/posts").AssertOK().AssertJSONPath("data.1.can.update", false).AssertJSONPath("data.1.can.actions", []any{"delete"})
	if roles, err := larakit.RolesOf(ctx, "7"); err != nil || !slices.Equal(roles, []string{"editor"}) {
		t.Errorf("roles of 7 are %v, %v", roles, err)
	}
	if err := larakit.DeleteRole(ctx, "editor"); err != nil {
		t.Fatal(err)
	}
	editor.GetJSON("/admin/api/posts").AssertStatus(http.StatusForbidden)
	if roles, _ := larakit.RolesOf(ctx, "7"); len(roles) != 0 {
		t.Errorf("a deleted role is still given: %v", roles)
	}
}

func TestSuperAdminStillFollowsTheCode(t *testing.T) {
	super := withRoles(t).WithHeader("X-Super", "1")
	super.GetJSON("/admin/api/panel").AssertOK().AssertJSONPath("resources.0.canCreate", true).AssertJSONPath("notifications.poll", float64(30))
	// The demo's code never lets post 1 be deleted, and hides the topics screen.
	super.PostJSON("/admin/api/posts/bulk/delete", map[string]any{"ids": []string{"1"}}).AssertStatus(http.StatusForbidden)
	super.GetJSON("/admin/api/topics").AssertStatus(http.StatusForbidden)
}

func TestSuperAdminsByID(t *testing.T) {
	c := withRoles(t)
	c.WithHeader("X-User", "9").GetJSON("/admin/api/panel").AssertOK().AssertJSONPath("resources.0.canCreate", true)
	c.WithHeader("X-User", "8").GetJSON("/admin/api/panel").AssertOK().AssertJSONPath("resources", []any{})
}

func TestRolesTakeThePlaceOfCan(t *testing.T) {
	p := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true },
		Roles: &larakit.Roles{User: func(context.Context) string { return "" }},
		Can:   func(context.Context, string) bool { return true }}
	if err := p.Check(); err == nil {
		t.Error("a panel with both Roles and Can was accepted")
	}
	p.Can, p.Roles.User = nil, nil
	if err := p.Check(); err == nil {
		t.Error("Roles without User was accepted")
	}
}

func TestTheRolesFieldNeedsTheRolesScreen(t *testing.T) {
	p := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true },
		Screens: []larakit.Screen{app.Users()}}
	if err := p.Check(); err == nil || !strings.Contains(err.Error(), "needs Roles with Screen") {
		t.Errorf("a roles field without roles: %v", err)
	}
	p.Roles = &larakit.Roles{User: func(context.Context) string { return "" }}
	if err := p.Check(); err == nil || !strings.Contains(err.Error(), "needs Roles with Screen") {
		t.Errorf("a roles field without the screen: %v", err)
	}
	p.Roles.Screen = true
	if err := p.Check(); err != nil {
		t.Error(err)
	}
}

// TestUnreadableRolesGiveNothing keeps the door shut when the permissions can't be read.
func TestUnreadableRolesGiveNothing(t *testing.T) {
	if strings.HasPrefix(os.Getenv("LARAKIT_TEST_DATABASE_URL"), "mysql") {
		t.Skip("MySQL commits the test's transaction when a table is dropped")
	}
	c := withRoles(t)
	ctx := c.Context()
	if err := larakit.SaveRole(ctx, larakit.Role{Name: "editor", Label: "Editor", Permissions: []string{"posts.view"}}); err != nil {
		t.Fatal(err)
	}
	if err := larakit.GiveRole(ctx, "7", "editor"); err != nil {
		t.Fatal(err)
	}
	c.WithHeader("X-User", "7").GetJSON("/admin/api/posts").AssertOK()
	if err := schema.Drop(ctx, "larakit_role_users"); err != nil {
		t.Fatal(err)
	}
	c.WithHeader("X-User", "7").GetJSON("/admin/api/posts").AssertStatus(http.StatusForbidden)
}

// TestEveryRoleAddressAsksPermission fails when an address of the role screen opens without the
// "roles" permission.
func TestEveryRoleAddressAsksPermission(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		o.Packages[0].(*larakit.Panel).Roles = &larakit.Roles{
			User:   func(ctx context.Context) string { return ctx.(*web.Request).Header.Get("X-User") },
			Screen: true,
			People: larakit.People{Detail: "name"},
		}
	})
	ctx := c.Context()
	if err := larakit.SaveRole(ctx, larakit.Role{Name: "editor", Label: "Editor", Permissions: []string{"posts.view"}}); err != nil {
		t.Fatal(err)
	}
	if err := larakit.GiveRole(ctx, "7", "editor"); err != nil {
		t.Fatal(err)
	}
	var routes []struct {
		Methods []string
		URI     string
	}
	out := c.Command("route:list --json --path=/admin/api/roles").AssertSuccessful()
	if err := json.Unmarshal([]byte(out.Stdout), &routes); err != nil {
		t.Fatal(err, out.Stdout)
	}
	editor, checked := c.WithHeader("X-User", "7"), 0
	for _, r := range routes {
		path := strings.NewReplacer("{role}", "editor", "{user}", "3").Replace(r.URI)
		for _, m := range r.Methods {
			var res *webtest.Response
			switch m {
			case "GET":
				res = editor.GetJSON(path)
			case "POST":
				res = editor.PostJSON(path, map[string]any{"name": "x", "label": "X", "user": "3"})
			case "PUT":
				res = editor.PutJSON(path, map[string]any{"label": "X"})
			case "DELETE":
				res = editor.DeleteJSON(path)
			default:
				continue
			}
			checked++
			if res.Status != http.StatusForbidden {
				t.Errorf("%s %s answered %d without the roles permission", m, path, res.Status)
			}
		}
	}
	if checked < 8 {
		t.Fatalf("only %d addresses were checked", checked)
	}
	editor.GetJSON("/admin/api/panel").AssertOK().AssertJSONPath("roles", nil)
}
