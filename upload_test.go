package larakit_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
)

func TestUploads(t *testing.T) {
	o := app.Options()
	workers(&o)
	orderMigrations(&o)
	o.Migrations = append(o.Migrations, larakit.RolesMigrations...)
	// The panel's own policy doesn't replace a file's sandbox.
	o.Packages[0].(*larakit.Panel).CSP = "default-src 'self'"
	c := laraveltest.New(t, o, laraveltest.Env(map[string]string{"DATABASE_URL": database()}), laraveltest.RefreshDatabase, laraveltest.FakeDisk())

	// Only the kinds of file the field accepts.
	c.WithHeader("Accept", "application/json").Upload("/admin/api/posts/uploads/cover", nil, webtest.FakeFile("file", "a.png", 1)).AssertUnprocessable()
	c.WithHeader("Accept", "application/json").Upload("/admin/api/posts/uploads/title", nil, webtest.FakeImage("file", "a.png", 2, 2)).AssertNotFound()

	got := c.WithHeader("Accept", "application/json").Upload("/admin/api/posts/uploads/cover", nil, webtest.FakeImage("file", "a.png", 2, 2)).AssertCreated().JSON[map[string]any]()
	path, _ := got["value"].(string)
	if path == "" || got["name"] != "a.png" {
		t.Fatalf("upload answered %v", got)
	}
	c.Disk("local").AssertExists(path)
	file := c.Get("/admin/api/posts/files/cover?path=" + path).AssertOK()
	if !strings.HasPrefix(file.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("a served file needs the sandbox policy, got %q", file.Header.Get("Content-Security-Policy"))
	}
	c.Get("/admin/api/posts/files/cover?path=../.env").AssertNotFound()

	// A path this visitor did not upload is refused; their own is kept.
	c.PostJSON("/admin/api/posts", map[string]any{"title": "Cover", "status": "draft", "cover": "posts/someone-elses.png"}).AssertUnprocessable()
	c.PostJSON("/admin/api/posts", map[string]any{"title": "Cover", "status": "draft", "cover": []string{path, path}}).AssertUnprocessable()
	made := c.PostJSON("/admin/api/posts", map[string]any{"title": "Cover", "status": "draft", "cover": path}).AssertStatus(http.StatusCreated).JSON[map[string]any]()
	if made["id"] == nil {
		t.Fatalf("create answered %v", made)
	}

	// A file the record lets go of is deleted once the change is saved, and the rest when the record goes.
	post := fmt.Sprint(made["id"])
	next := c.WithHeader("Accept", "application/json").Upload("/admin/api/posts/uploads/cover", nil, webtest.FakeImage("file", "b.png", 2, 2)).AssertCreated().JSON[map[string]any]()["value"].(string)
	version := c.GetJSON("/admin/api/posts/" + post).AssertOK().JSON[map[string]any]()["version"].(string)
	c.WithHeader("X-Larakit-Version", version).PutJSON("/admin/api/posts/"+post, map[string]any{"title": "Cover", "status": "draft", "cover": next}).AssertOK()
	c.Disk("local").AssertMissing(path)
	c.Disk("local").AssertExists(next)

	// Someone else gets a file only through a record they may see that has it.
	other := c.NewBrowser()
	other.Get("/admin/api/posts/files/cover?path=" + next).AssertNotFound()
	other.Get("/admin/api/posts/files/cover?path=" + next + "&record=" + post).AssertOK()
	other.Get("/admin/api/posts/files/cover?path=" + next + "&record=1").AssertNotFound()
	other.WithHeader("X-Only-Author", "999").Get("/admin/api/posts/files/cover?path=" + next + "&record=" + post).AssertNotFound()
	c.PostJSON("/admin/api/posts/"+post+"/actions/delete", map[string]any{}).AssertOK()
	c.Disk("local").AssertMissing(next)
}
