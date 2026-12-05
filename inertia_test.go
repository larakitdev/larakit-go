package larakit_test

import (
	"encoding/json"
	"net/http"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
)

// inertiaClient is the test app with Inertia's middleware in the web group, as a new Laravel app has it.
func inertiaClient(t *testing.T) *laraveltest.Client {
	c := client(t, func(o *laravel.Options) {
		before := o.Middleware
		o.Middleware = func(m *laravel.Middleware, cfg *config.Config) {
			if before != nil {
				before(m, cfg)
			}
			m.Web.Append(inertia.Middleware{})
		}
	})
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
