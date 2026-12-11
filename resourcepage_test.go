package larakit_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
)

// pagesClient is the Inertia test app whose posts have the given pages.
func pagesClient(t *testing.T, pages ...*larakit.ResourcePage[app.Post]) *laraveltest.Client {
	c := client(t, func(o *laravel.Options) {
		withInertia(o)
		p := o.Packages[0].(*larakit.Panel)
		for _, s := range p.Screens {
			if posts, ok := s.(*larakit.Resource[app.Post]); ok {
				posts.Pages(pages...)
			}
		}
	})
	return c.WithHeader("X-Inertia", "true").WithHeader("Accept", "text/html, application/xhtml+xml").WithoutRedirects()
}

// The test app's edit page of posts has a Load: its component gets what it answers as data.
func TestResourcePageDataComesWithThePage(t *testing.T) {
	c := inertiaClient(t)
	c.Get("/admin/posts/2/edit").AssertOK().AssertProp("modal.mode", "edit").AssertProp("data.words", float64(3)).
		AssertProp("screen.pageComponents.edit", "posts/Edit")
	// The other pages have no Load, so no data.
	c.Get("/admin/posts").AssertOK().AssertPropMissing("data")
	c.Get("/admin/posts/create").AssertOK().AssertPropMissing("data")
	c.Get("/admin/posts/2").AssertOK().AssertPropMissing("data")
}

// On the edit and view pages Load gets the record the page shows; on the list and create pages nil.
func TestResourcePageLoadGetsTheRecord(t *testing.T) {
	var got []string
	load := func(page string) func(ctx context.Context, post *app.Post) (map[string]any, error) {
		return func(_ context.Context, post *app.Post) (map[string]any, error) {
			title := "<nil>"
			if post != nil {
				title = post.Title
			}
			got = append(got, page+" "+title)
			return map[string]any{"title": title}, nil
		}
	}
	c := pagesClient(t,
		larakit.ListPage[app.Post]("posts/List").Load(load("list")),
		larakit.CreatePage[app.Post]("posts/Create").Load(load("create")),
		larakit.EditPage[app.Post]("posts/Edit").Load(load("edit")),
		larakit.ViewPage[app.Post]("posts/View").Load(load("view")),
	)
	edit := c.Get("/admin/posts/2/edit").AssertOK()
	title, _ := dig(edit.JSON[any](), "props.modal.record.values.title").(string)
	if title == "" {
		t.Fatal("the record has no title")
	}
	edit.AssertProp("data.title", title)
	c.Get("/admin/posts/2").AssertOK().AssertProp("modal.mode", "view").AssertProp("data.title", title)
	c.Get("/admin/posts").AssertOK().AssertProp("data.title", "<nil>")
	c.Get("/admin/posts/create").AssertOK().AssertProp("data.title", "<nil>")
	want := []string{"edit " + title, "view " + title, "list <nil>", "create <nil>"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("Load ran for %q, want %q", got, want)
	}
	// A record the visitor may not see runs no Load.
	got = nil
	c.Get("/admin/posts/999999/edit").AssertNotFound()
	if len(got) != 0 {
		t.Errorf("Load ran for %q", got)
	}

	// A partial reload of data runs Load and leaves the rest out.
	got = nil
	edit.ReloadOnly("data").AssertOK().AssertProp("data.title", title).
		AssertPropMissing("table").AssertPropMissing("screen").AssertPropMissing("larakit")
	if len(got) != 1 {
		t.Errorf("the reload ran Load %d times", len(got))
	}
	// A reload of the table runs no Load.
	got = nil
	edit.ReloadOnly("table").AssertOK().AssertPropMissing("data")
	if len(got) != 0 {
		t.Errorf("the reload of the table ran Load for %q", got)
	}
}

// A page without Load has no data; an error of Load fails the page, as on a panel page.
func TestResourcePageWithoutLoadAndWithAFailingOne(t *testing.T) {
	c := pagesClient(t, larakit.EditPage[app.Post]("posts/Edit"))
	c.Get("/admin/posts/2/edit").AssertOK().AssertPropMissing("data").AssertProp("screen.pageComponents.edit", "posts/Edit")

	c = pagesClient(t, larakit.ListPage[app.Post]("posts/List").Load(func(context.Context, *app.Post) (map[string]any, error) {
		return nil, errors.New("the list is down")
	}))
	c.Get("/admin/posts").AssertStatus(http.StatusInternalServerError)
}
