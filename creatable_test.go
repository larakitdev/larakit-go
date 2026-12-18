package larakit_test

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
)

// notCreatable is the Inertia test app whose posts are edited but never created, also as the posts of a user.
func notCreatable(t *testing.T) *laraveltest.Client {
	return client(t, func(o *laravel.Options) {
		withInertia(o)
		p := o.Packages[0].(*larakit.Panel)
		for _, s := range p.Screens {
			if posts, ok := s.(*larakit.Resource[app.Post]); ok {
				posts.Creatable(false)
			}
		}
		p.Screens = append(p.Screens, larakit.For[app.User]("users", "Users").Columns(larakit.Text("name", "Name")).
			Relations(larakit.HasMany[app.User, app.Post]("posts", "Posts", "user_id", app.Posts().Creatable(false))))
	})
}

// Creatable(false): no New button, no create permission, the create addresses are not found, and editing still works.
func TestNotCreatableResourceOnlyEdits(t *testing.T) {
	c := notCreatable(t)
	panel := c.GetJSON("/admin/api/panel").AssertOK().AssertJSONPath("resources.0.name", "posts").
		AssertJSONPath("resources.0.canCreate", false).JSON[map[string]any]()
	users := 0
	for i, r := range panel["resources"].([]any) {
		if r.(map[string]any)["name"] == "users" {
			users = i
		}
	}
	if got := dig(panel, "resources."+strconv.Itoa(users)+".relations.0.canCreate"); got != false {
		t.Errorf("the relation's canCreate is %v", got)
	}
	c.PostJSON("/admin/api/posts", map[string]any{"title": "x", "status": "draft"}).AssertStatus(http.StatusNotFound)
	c.PostJSON("/admin/api/users/1/relations/posts", map[string]any{"title": "x", "status": "draft"}).AssertStatus(http.StatusNotFound)

	page := c.WithHeader("X-Inertia", "true").WithHeader("Accept", "text/html, application/xhtml+xml").WithoutRedirects()
	page.Get("/admin/posts/create").AssertStatus(http.StatusNotFound)
	page.PostJSON("/admin/posts", map[string]any{"title": "x", "status": "draft"}).AssertStatus(http.StatusNotFound)
	page.Get("/admin/posts/2/edit").AssertOK().AssertProp("modal.mode", "edit")

	version := c.GetJSON("/admin/api/posts/2").AssertOK().JSON[map[string]any]()["version"].(string)
	c.WithHeader("X-Larakit-Version", version).PutJSON("/admin/api/posts/2", map[string]any{"title": "Edited", "status": "draft"}).AssertOK()
	c.GetJSON("/admin/api/posts/2").AssertOK().AssertJSONPath("values.title", "Edited")
}

// A repeater's row select asks the relation manager's own address, and a field that is no row field is not found.
func TestRelationManagerAnswersARowSelect(t *testing.T) {
	c := notCreatable(t)
	base := "/admin/api/users/1/relations/posts/options/credits/"
	c.GetJSON(base+"user_id?search=lin").AssertOK().AssertJSONPath("options.0.label", "Linus")
	c.GetJSON(base + "nope").AssertStatus(http.StatusNotFound)
}

func TestNotCreatableHasNoCreatePermission(t *testing.T) {
	p := app.Options().Packages[0].(*larakit.Panel)
	for _, s := range p.Screens {
		if posts, ok := s.(*larakit.Resource[app.Post]); ok {
			posts.Creatable(false)
		}
	}
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, perm := range p.Permissions() {
		names = append(names, perm.Name)
	}
	if slices.Contains(names, "posts.create") || !slices.Contains(names, "posts.update") {
		t.Errorf("permissions are %q", names)
	}
}

// Creatable(false) refuses what would create: AllowCreate, a create page and an import.
func TestNotCreatableChecks(t *testing.T) {
	for _, tc := range []struct {
		posts *larakit.Resource[app.Post]
		want  string
	}{
		{app.Posts().Creatable(true).AllowCreate(func(context.Context) bool { return true }), ""},
		{app.Posts().Creatable(false).AllowCreate(func(context.Context) bool { return true }),
			"larakit: posts: it is not creatable, so AllowCreate has nothing to decide"},
		{app.Posts().Creatable(false).Pages(larakit.CreatePage[app.Post]("posts/Create")),
			"larakit: posts: page create: the resource is not creatable"},
		{app.Posts().Creatable(false).PageComponent("create", "posts/Create"),
			"larakit: posts: page create: the resource is not creatable"},
		{app.Posts().Creatable(false).Importable([]larakit.ImportColumn{{Key: "title", Label: "Title"}},
			func(context.Context, map[string]string) error { return nil }),
			"larakit: posts: it is not creatable, so it can't be Importable"},
	} {
		posts, want := tc.posts, tc.want
		p := app.Options().Packages[0].(*larakit.Panel)
		for i, s := range p.Screens {
			if _, ok := s.(*larakit.Resource[app.Post]); ok {
				p.Screens[i] = posts
			}
		}
		err := p.Check()
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}
