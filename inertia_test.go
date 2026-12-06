package larakit_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
)

// inertiaClient is the test app with Inertia's middleware in the web group, as a new Laravel app has it.
// withInertia puts Inertia's middleware in the web group, as a new Laravel app has it.
func withInertia(o *laravel.Options) {
	before := o.Middleware
	o.Middleware = func(m *laravel.Middleware, cfg *config.Config) {
		if before != nil {
			before(m, cfg)
		}
		m.Web.Append(inertia.Middleware{})
	}
}

func inertiaClient(t *testing.T) *laraveltest.Client {
	c := client(t, withInertia)
	// Inertia's client asks for HTML, so field errors go back to the form rather than out as JSON.
	return c.WithHeader("X-Inertia", "true").WithHeader("Accept", "text/html, application/xhtml+xml").WithoutRedirects()
}

// The list is an Inertia page: the panel, the screen and the rows the address asks for.
func TestScreenListIsAnInertiaPage(t *testing.T) {
	c := inertiaClient(t)
	res := c.Get("/admin/posts?search=Post+0&sort=-title&perPage=10")
	res.AssertOK().AssertInertia(larakit.IndexPage).
		AssertProp("screen.name", "posts").
		AssertProp("larakit.name", "Larakit").
		AssertProp("query.search", "Post 0").
		AssertProp("query.sort", "-title").
		AssertProp("modal", nil)
	if got := dig(res.JSON[any](), "props.table.data.0.cells.title"); got != "Post 09" {
		t.Errorf("the first row is %v, want Post 09", got)
	}
	// A reload of the table leaves the panel and the screen out.
	res.ReloadOnly("table").AssertPropMissing("larakit").AssertPropMissing("screen")

	// A filter that the screen doesn't have is a field error, as on the JSON endpoint.
	c.From("/admin/posts").Get("/admin/posts?filter.nope=1").AssertRedirectBackWithErrors("filter.nope")
	c.Get("/admin/posts?filter.status=draft").AssertOK().AssertProp("query.filters.status", "draft")
}

// The panel and the screen go to a browser once: a later visit that says it holds them gets only their keys, and
// the browser keeps its own. A key is a fingerprint of the value, so a browser that holds another one is sent it.
func TestPanelAndScreenAreSentOnce(t *testing.T) {
	c := inertiaClient(t)
	first := c.Get("/admin/posts").AssertOK().JSON[map[string]any]()
	keys := onceKeys(first)
	if len(keys) != 2 || !strings.HasPrefix(keys[0], "larakit:") || !strings.HasPrefix(keys[1], "screen:") {
		t.Fatalf("the once props are %v, want a larakit and a screen key", keys)
	}
	// The same visitor gets the same keys, so the browser's copy holds.
	if again := onceKeys(c.Get("/admin/posts/2/edit").AssertOK().JSON[map[string]any]()); !slices.Equal(again, keys) {
		t.Fatalf("the keys changed from %v to %v", keys, again)
	}
	held := c.WithHeader("X-Inertia-Except-Once-Props", strings.Join(keys, ","))
	res := held.Get("/admin/posts?page=2").AssertOK().AssertPropMissing("larakit").AssertPropMissing("screen").AssertProp("table.page", float64(2))
	if got := onceKeys(res.JSON[map[string]any]()); !slices.Equal(got, keys) {
		t.Errorf("the page names %v, want %v, so the browser keeps its copies", got, keys)
	}
	// A browser that holds another panel, such as another visitor's, is sent this one.
	c.WithHeader("X-Inertia-Except-Once-Props", "larakit:0000000000000000,"+keys[1]).Get("/admin/posts").
		AssertProp("larakit.name", "Larakit").AssertPropMissing("screen")
}

func onceKeys(page map[string]any) []string {
	once, _ := page["onceProps"].(map[string]any)
	keys := make([]string, 0, len(once))
	for key := range once {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// The form opens as a modal at its own address, for a new record and for one that exists.
func TestScreenFormIsAModalAtItsOwnAddress(t *testing.T) {
	c := inertiaClient(t)
	c.Get("/admin/posts/create").AssertOK().AssertInertia(larakit.IndexPage).AssertProp("modal.mode", "create")
	res := c.Get("/admin/posts/2/edit").AssertOK().AssertProp("modal.mode", "edit").AssertProp("modal.record.id", "2")
	if dig(res.JSON[any](), "props.modal.record.version") == "" {
		t.Error("the record has no version")
	}
	// A record the visitor may not see stays hidden.
	c.Get("/admin/posts/999999/edit").AssertNotFound()
	// Topics may not be seen at all.
	c.Get("/admin/topics").AssertForbidden()
}

// Saving goes back to the list with a message; field errors go back to the form.
func TestScreenFormSavesThroughInertia(t *testing.T) {
	c := inertiaClient(t)
	post(c.From("/admin/posts/create"), "/admin/posts", map[string]any{"status": "draft"}).
		AssertRedirectBackWithErrors("title")
	post(c, "/admin/posts?sort=-title", map[string]any{"title": "From Inertia", "status": "draft"}).
		AssertStatus(http.StatusSeeOther).AssertRedirect("/admin/posts?sort=-title")
	c.AssertDatabaseHas("posts", map[string]any{"title": "From Inertia"})
	c.Get("/admin/posts").AssertFlash("larakit.type", "success")

	version, _ := dig(c.Get("/admin/posts/2/edit").JSON[any](), "props.modal.record.version").(string)
	put(c.WithHeader("X-Larakit-Version", version), "/admin/posts/2", map[string]any{"title": "Changed", "status": "draft"}).
		AssertStatus(http.StatusSeeOther).AssertRedirect("/admin/posts")
	c.AssertDatabaseHas("posts", map[string]any{"id": 2, "title": "Changed"})
	// The same version again is stale now: back to the form, with a message.
	put(c.From("/admin/posts/2/edit").WithHeader("X-Larakit-Version", version),
		"/admin/posts/2", map[string]any{"title": "Again", "status": "draft"}).
		AssertStatus(http.StatusSeeOther).AssertRedirect("/admin/posts/2/edit")
	c.AssertDatabaseMissing("posts", map[string]any{"title": "Again"})
}

// An error inside a list keeps its place, items.0.sku, from the validator to the page's errors, which is
// where Inertia's form reads it: @larakit/react shows it under the field of that row.
func TestNestedErrorsKeepTheirPlace(t *testing.T) {
	c := inertiaClient(t)
	post(c.From("/admin/posts/create"), "/admin/posts", map[string]any{"title": "Tags", "status": "draft", "tags": []string{"go", "cobol"}}).
		AssertRedirectBackWithErrors("tags.1")
	page := c.Get("/admin/posts/create").AssertOK().JSON[map[string]any]()
	errors, _ := dig(page, "props.errors").(map[string]any)
	if _, ok := errors["tags.1"]; !ok || len(errors) != 1 {
		t.Errorf("the page's errors are %v, want only tags.1", errors)
	}
}

// A file goes to its field's uploads endpoint first; the form then sends its path as JSON, with the rest.
// The form's own address takes no multipart body, so a file sent with it is refused, not lost silently.
func TestFilesGoThroughTheirOwnEndpoint(t *testing.T) {
	o := app.Options()
	workers(&o)
	orderMigrations(&o)
	o.Migrations = append(o.Migrations, larakit.RolesMigrations...)
	before := o.Middleware
	o.Middleware = func(m *laravel.Middleware, cfg *config.Config) {
		before(m, cfg)
		m.Web.Append(inertia.Middleware{})
	}
	c := laraveltest.New(t, o, laraveltest.Env(map[string]string{"DATABASE_URL": database()}), laraveltest.RefreshDatabase, laraveltest.FakeDisk()).
		WithHeader("X-Inertia", "true").WithHeader("Accept", "text/html, application/xhtml+xml").WithoutRedirects()
	c.Upload("/admin/posts", url.Values{"title": {"Cover"}, "status": {"draft"}}, webtest.FakeImage("cover", "a.png", 2, 2)).
		AssertStatus(http.StatusUnsupportedMediaType)

	got := c.WithHeader("Accept", "application/json").Upload("/admin/api/posts/uploads/cover", nil, webtest.FakeImage("file", "a.png", 2, 2)).
		AssertCreated().JSON[map[string]any]()
	path, _ := got["value"].(string)
	post(c, "/admin/posts", map[string]any{"title": "Cover", "status": "draft", "cover": path}).AssertStatus(http.StatusSeeOther)
	c.AssertDatabaseHas("posts", map[string]any{"title": "Cover", "cover": path})
	// Somebody else's path is a field error on the form.
	post(c.From("/admin/posts/create"), "/admin/posts", map[string]any{"title": "Other", "status": "draft", "cover": "posts/theirs.png"}).
		AssertRedirectBackWithErrors("cover")
}

// A row action runs and goes back to the list with its message.
func TestScreenRowActionThroughInertia(t *testing.T) {
	c := inertiaClient(t)
	post(c, "/admin/posts/2/actions/note", map[string]any{"text": "hi"}).
		AssertStatus(http.StatusSeeOther).AssertRedirect("/admin/posts")
	c.Get("/admin/posts").AssertFlash("larakit.message", "Noted on Post 02: hi")
	post(c.From("/admin/posts"), "/admin/posts/2/actions/note", map[string]any{}).AssertRedirectBackWithErrors("text")
	post(c, "/admin/posts/2/actions/nope", map[string]any{}).AssertNotFound()
}

// post sends body as JSON, as Inertia's form does: the answer may be HTML.
func post(c *laraveltest.Client, path string, body any) *webtest.Response {
	raw, _ := json.Marshal(body)
	return c.PostBody(path, "application/json", raw)
}

func put(c *laraveltest.Client, path string, body any) *webtest.Response {
	raw, _ := json.Marshal(body)
	return c.PutBody(path, "application/json", raw)
}
