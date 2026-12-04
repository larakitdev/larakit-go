package larakit_test

import (
	"net/http"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit/go"
	"github.com/larakitdev/larakit/go/internal/testapp/app"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
)

func TestUploads(t *testing.T) {
	o := app.Options()
	workers(&o)
	o.Migrations = append(o.Migrations, larakit.RolesMigration)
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
}
