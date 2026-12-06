package larakit_test

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/schema"
	"go.laravel.com/web"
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
	if editor, err := larakit.GetRole(ctx, "editor"); err != nil || editor == nil || len(editor.Permissions) != 3 {
		t.Fatalf("GetRole: %v, %v", editor, err)
	}
	if nobody, err := larakit.GetRole(ctx, "nobody"); err != nil || nobody != nil {
		t.Fatalf("GetRole of no role: %v, %v", nobody, err)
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
	if err := p.Check(); err == nil || !strings.Contains(err.Error(), "needs Roles and the roles screen") {
		t.Errorf("a roles field without roles: %v", err)
	}
	p.Roles = &larakit.Roles{User: func(context.Context) string { return "" }}
	if err := p.Check(); err == nil || !strings.Contains(err.Error(), "needs Roles and the roles screen") {
		t.Errorf("a roles field without the screen: %v", err)
	}
	p.RolesScreen()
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

func TestDeleteRoleCleansUpChildRows(t *testing.T) {
	c := withRoles(t)
	ctx := c.Context()
	if err := larakit.SaveRole(ctx, larakit.Role{Name: "editor", Label: "Editor", Permissions: []string{"posts.view", "posts.update"}}); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"7", "8"} {
		if err := larakit.GiveRole(ctx, user, "editor"); err != nil {
			t.Fatal(err)
		}
	}
	id, err := db.Table("larakit_roles").Where("name", "=", "editor").Value[int64](ctx, "id")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := db.Table("larakit_role_permissions").Where("role_id", "=", id).Count(ctx); err != nil || n != 2 {
		t.Fatalf("permissions before delete = %d, %v", n, err)
	}
	if n, err := db.Table("larakit_role_users").Where("role_id", "=", id).Count(ctx); err != nil || n != 2 {
		t.Fatalf("members before delete = %d, %v", n, err)
	}

	if err := larakit.DeleteRole(ctx, "editor"); err != nil {
		t.Fatal(err)
	}
	if n, err := db.Table("larakit_roles").Where("id", "=", id).Count(ctx); err != nil || n != 0 {
		t.Errorf("roles after delete = %d, %v", n, err)
	}
	if n, err := db.Table("larakit_role_permissions").Where("role_id", "=", id).Count(ctx); err != nil || n != 0 {
		t.Errorf("permission orphans after delete = %d, %v", n, err)
	}
	if n, err := db.Table("larakit_role_users").Where("role_id", "=", id).Count(ctx); err != nil || n != 0 {
		t.Errorf("member orphans after delete = %d, %v", n, err)
	}
	if err := larakit.DeleteRole(ctx, "missing"); err != nil {
		t.Errorf("deleting missing role returned %v", err)
	}
}
