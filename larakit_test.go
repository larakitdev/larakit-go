package larakit_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/web"
	"go.laravel.com/webtest"
)

func client(t testing.TB, change func(o *laravel.Options), options ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	o := app.Options()
	workers(&o)
	orderMigrations(&o)
	if change != nil {
		change(&o)
	}
	if p := o.Packages[0].(*larakit.Panel); p.Roles == nil {
		// With roles on, the panel brings this migration itself.
		o.Migrations = append(o.Migrations, larakit.RolesMigrations...)
	}
	options = append([]laraveltest.Option{laraveltest.Env(map[string]string{"DATABASE_URL": database()}), laraveltest.RefreshDatabase}, options...)
	return laraveltest.New(t, o, options...)
}

// database is the test database. Everything in it is deleted.
func database() string {
	if url := os.Getenv("LARAKIT_TEST_DATABASE_URL"); url != "" {
		return url
	}
	return "sqlite::memory:"
}

// dig reads "data.0.cells.user.name", trying the longest key first so dotted keys work.
func dig(v any, path string) any {
	if path == "" {
		return v
	}
	parts := strings.Split(path, ".")
	for n := len(parts); n > 0; n-- {
		key, rest := strings.Join(parts[:n], "."), strings.Join(parts[n:], ".")
		switch x := v.(type) {
		case map[string]any:
			if child, ok := x[key]; ok {
				return dig(child, rest)
			}
		case []any:
			if i, err := strconv.Atoi(key); err == nil && i < len(x) {
				return dig(x[i], rest)
			}
		}
	}
	return nil
}

func TestConformance(t *testing.T) {
	runCases(t, "../protocol/conformance/cases.json", client(t, withInertia))
}

// TestRoleConformance runs the cases of the role screen. The visitor is the X-User header, and
// X-Super makes them a super admin.
func TestRoleConformance(t *testing.T) {
	runCases(t, "../protocol/conformance/roles.json", roleClient(t))
}

// A role's preview is kept in the session: started and ended at {p}/preview, it holds for every request between, and
// nothing is saved on any address that would save. The panel has every kind of such address: a relation manager, a
// topbar action and a render hook's action besides the screens, pages and plugin of the test app.
func TestPreviewConformance(t *testing.T) {
	runCases(t, "../protocol/conformance/preview.json", client(t, func(o *laravel.Options) {
		withInertia(o)
		p := o.Packages[0].(*larakit.Panel)
		p.Screens = append(p.Screens, app.Users().Relations(larakit.HasMany[app.User, app.Post]("posts", "Posts", "user_id", app.Posts())))
		p.Roles = &larakit.Roles{
			User:  func(ctx context.Context) string { return ctx.(*web.Request).Header.Get("X-User") },
			Super: func(ctx context.Context) bool { return ctx.(*web.Request).Header.Get("X-Super") == "1" },
		}
		p.RolesScreen()
		p.TopbarAction(larakit.HeaderAction("ping", "Ping", func(context.Context) (string, error) { return "pong", nil }))
		p.RenderHook("topbar.end", larakit.HookAction(larakit.HeaderAction("purge", "Purge", func(context.Context) (string, error) { return "purged", nil })))
	}))
}

// TestAttacks tries what someone might do to get more than they were given.
func TestAttacks(t *testing.T) {
	runCases(t, "../protocol/conformance/attacks.json", roleClient(t))
}

func roleClient(t *testing.T) *laraveltest.Client {
	return client(t, func(o *laravel.Options) {
		withInertia(o)
		o.Packages[0].(*larakit.Panel).Screens = append(o.Packages[0].(*larakit.Panel).Screens, app.Users())
		o.Packages[0].(*larakit.Panel).Roles = &larakit.Roles{
			User:        func(ctx context.Context) string { return ctx.(*web.Request).Header.Get("X-User") },
			Super:       func(ctx context.Context) bool { return ctx.(*web.Request).Header.Get("X-Super") == "1" },
			SuperAdmins: []string{"6"},
		}
		o.Packages[0].(*larakit.Panel).RolesScreen()
	})
}

func runCases(t *testing.T, file string, base *laraveltest.Client) {
	raw, err := protocolFile(t, file)
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Method, Path string
		Body               map[string]any
		Status             int
		Expect             map[string]any
		Headers, Save      map[string]string
		// Schema is the protocol's schema that the answer follows, such as "endpoints.schema.json#/$defs/upload".
		Schema string
		// Inertia sends the request as Inertia's client does, and Location is where the answer then redirects.
		Inertia  bool
		Location string
		// Upload sends a file as multipart, under "file": a small PNG (Image), Text, or KB kilobytes of zeros.
		Upload *struct {
			Name, Text string
			Image      bool
			KB         int
		}
		// Browser "other" sends the case from a second browser, with a session of its own.
		Browser string
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	// A saved value goes into paths and headers as text, and replaces a whole "$name" in a
	// body or an expectation, keeping its type.
	saved := map[string]any{}
	fill := func(s string) string {
		for name, v := range saved {
			s = strings.ReplaceAll(s, "$"+name, fmt.Sprint(v))
		}
		return s
	}
	var value func(v any) any
	value = func(v any) any {
		switch v := v.(type) {
		case string:
			if found, ok := saved[strings.TrimPrefix(v, "$")]; ok && strings.HasPrefix(v, "$") {
				return found
			}
		case []any:
			out := make([]any, len(v))
			for i, item := range v {
				out[i] = value(item)
			}
			return out
		case map[string]any:
			out := map[string]any{}
			for k, item := range v {
				out[k] = value(item)
			}
			return out
		}
		return v
	}
	other := base.NewBrowser()
	for _, tc := range cases {
		c := base
		if tc.Browser == "other" {
			c = other
		}
		if tc.Inertia {
			c = c.WithHeader("X-Inertia", "true").WithHeader("Accept", "text/html, application/xhtml+xml").WithoutRedirects()
		}
		for k, v := range tc.Headers {
			c = c.WithHeader(k, fill(v))
		}
		path := "/admin" + fill(tc.Path)
		var res *webtest.Response
		switch {
		case tc.Upload != nil:
			file := webtest.FakeFile("file", tc.Upload.Name, tc.Upload.KB)
			if tc.Upload.Image {
				file = webtest.FakeImage("file", tc.Upload.Name, 2, 2)
			} else if tc.Upload.Text != "" {
				file.Content = []byte(tc.Upload.Text)
			}
			res = c.WithHeader("Accept", "application/json").Upload(path, nil, file)
		case tc.Inertia && tc.Method == "GET":
			res = c.Get(path)
		case tc.Inertia && tc.Method == "POST":
			res = c.PostBody(path, "application/json", mustJSON(value(tc.Body)))
		case tc.Inertia && tc.Method == "PUT":
			res = c.PutBody(path, "application/json", mustJSON(value(tc.Body)))
		case tc.Method == "GET":
			res = c.GetJSON(path)
		case tc.Method == "POST":
			res = c.PostJSON(path, value(tc.Body))
		case tc.Method == "PUT":
			res = c.PutJSON(path, value(tc.Body))
		case tc.Method == "PATCH":
			res = c.PatchJSON(path, value(tc.Body))
		case tc.Method == "DELETE":
			res = c.DeleteJSON(path)
		}
		if res == nil {
			t.Fatalf("%s: no client for %s", tc.Name, tc.Method)
		}
		if res.Status != tc.Status {
			t.Errorf("%s: status %d, want %d", tc.Name, res.Status, tc.Status)
			continue
		}
		if tc.Location != "" {
			if got := strings.TrimPrefix(res.Header.Get("Location"), "http://example.com"); got != "/admin"+fill(tc.Location) {
				t.Errorf("%s: goes to %q, want %q", tc.Name, got, "/admin"+fill(tc.Location))
			}
		}
		if tc.Schema != "" {
			if err := conforms(t, tc.Schema, []byte(res.Body)); err != nil {
				t.Errorf("%s: the answer doesn't follow %s: %v", tc.Name, tc.Schema, err)
			}
		}
		if len(tc.Expect)+len(tc.Save) == 0 {
			continue
		}
		body := res.JSON[any]()
		for name, path := range tc.Save {
			saved[name] = dig(body, path)
		}
		for path, want := range tc.Expect {
			want = value(want)
			if text, ok := want.(string); ok {
				want = fill(text)
			}
			if got := dig(body, path); got != want {
				t.Errorf("%s: %s = %v, want %v", tc.Name, path, got, want)
			}
		}
	}
}

func TestAccessIsEnforcedOnEveryRoute(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		o.Packages[0].(*larakit.Panel).Access = func(*web.Request) bool { return false }
	})
	for _, p := range []string{"", "/api/panel", "/api/dashboard/overview", "/api/plugins/stars/about", "/api/plugins/stars/pages/ratings", "/api/posts", "/api/posts/1", "/api/posts/options/user_id", "/api/posts/filters/author"} {
		c.GetJSON("/admin" + p).AssertStatus(http.StatusForbidden)
	}
	c.PostJSON("/admin/api/posts/bulk/publish", map[string]any{"all": true}).AssertStatus(http.StatusForbidden)
	c.PostJSON("/admin/api/posts", map[string]any{}).AssertStatus(http.StatusForbidden)
	c.PutJSON("/admin/api/posts/1", map[string]any{}).AssertStatus(http.StatusForbidden)
	c.PostJSON("/admin/api/posts/2/actions/delete", map[string]any{}).AssertStatus(http.StatusForbidden)
}

// The panel's headers come with every answer (conformance/headers.json); a policy the application sets itself wins
// over the panel's.
func TestSecurityHeadersKeepTheApplicationsPolicy(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		withInertia(o)
		o.Packages[0].(*larakit.Panel).CSP = "default-src 'self'"
		before := o.Middleware
		o.Middleware = func(m *laravel.Middleware, cfg *config.Config) {
			if before != nil {
				before(m, cfg)
			}
			m.Web.Append(web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
				res := next(r)
				res.Header.Set("Content-Security-Policy", "default-src 'none'")
				return res
			}))
		}
	})
	res := c.WithHeader("X-Inertia", "true").Get("/admin/posts").AssertOK()
	for key, want := range map[string]string{"Content-Security-Policy": "default-src 'none'", "X-Frame-Options": "DENY", "X-Robots-Tag": "noindex"} {
		if got := res.Header.Get(key); got != want {
			t.Errorf("%s is %q, want %q", key, got, want)
		}
	}
}

func TestLoginKeepsTheFormOpen(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Access, p.Auth = func(*web.Request) bool { return false }, larakit.AppAuth("/login")
	})
	c.Get("/admin").AssertRedirect("/login")
	c.PutJSON("/admin/api/posts/1", map[string]any{}).AssertUnauthorized().AssertJSONPath("login", "/login")
	c.GetJSON("/admin/api/panel").AssertUnauthorized()
}

func TestQueryCountDoesNotGrowWithRows(t *testing.T) {
	n := 0
	c := client(t, func(o *laravel.Options) { o.QueryListener = func(context.Context, db.ExecutedQuery) { n++ } })
	count := func(path string) int { n = 0; c.GetJSON(path).AssertOK(); return n }
	one, many := count("/admin/api/posts?search=post%2007"), count("/admin/api/posts")
	if one != many {
		t.Errorf("1 row ran %d queries, 25 rows ran %d", one, many)
	}
}

func TestMissingAccessStopsTheApplication(t *testing.T) {
	if err := (&larakit.Panel{Path: "/admin"}).Register(nil); err == nil {
		t.Error("a panel without Access registered")
	}
}

func TestThemeIsChecked(t *testing.T) {
	for name, theme := range map[string]larakit.Theme{
		"preset":     {Preset: "nope"},
		"mode":       {Mode: "nope"},
		"token":      {Tokens: map[string]string{"nope": "red"}},
		"value":      {Dark: map[string]string{"bg": "red; } body { display: none"}},
		"url":        {Light: map[string]string{"bg": "URL(https://example.com)"}},
		"stylesheet": {Stylesheets: []string{"//example.com/a.css"}},
	} {
		p := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, Theme: theme}
		if err := p.Register(nil); err == nil || !strings.HasPrefix(err.Error(), "larakit: ") {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestThemeNamesMatchTheProtocol(t *testing.T) {
	raw, err := protocolFile(t, "../protocol/theme.json")
	if err != nil {
		t.Fatal(err)
	}
	var want struct{ Presets, Tokens []string }
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(want.Presets, larakit.Presets) || !slices.Equal(want.Tokens, larakit.TokenNames) {
		t.Error("theme names differ from protocol/theme.json")
	}
}

func TestFilesHaveVersionedAddresses(t *testing.T) {
	c := client(t, nil)
	page := c.Get("/admin/embedded").AssertOK()
	if got := page.Header.Get("Cache-Control"); got != "no-cache" {
		t.Errorf("page: Cache-Control %q", got)
	}
	found := regexp.MustCompile(`"(/vendor/larakit/(?:app\.js|style\.css)\?id=[0-9a-f]+)"`).FindAllStringSubmatch(string(page.Body), -1)
	if len(found) != 2 {
		t.Fatalf("addresses: %v in %s", found, page.Body)
	}
	for _, f := range found {
		for _, encoding := range []string{"br", "identity"} {
			if got := c.WithHeader("Accept-Encoding", encoding).Get(f[1]).AssertOK().Header.Get("Cache-Control"); !strings.Contains(got, "immutable") {
				t.Errorf("%s: Cache-Control %q", f[1], got)
			}
		}
	}
}

func TestGlobalSearch(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		for i, s := range p.Screens {
			if posts, ok := s.(*larakit.Resource[app.Post]); ok {
				p.Screens[i] = posts.GloballySearchable()
			}
		}
	})
	if got := dig(c.GetJSON("/admin/api/panel").AssertOK().JSON[any](), "resources.0.globalSearch"); got != true {
		t.Errorf("globalSearch = %v", got)
	}
	body := c.GetJSON("/admin/api/search?q=post%2007").AssertOK().JSON[any]()
	for path, want := range map[string]any{"groups.0.screen": "posts", "groups.0.label": "Posts", "groups.0.results.0.title": "Post 07"} {
		if got := dig(body, path); got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
	c.PostJSON("/admin/api/posts", map[string]any{"title": "üç", "status": "draft", "note": ""}).AssertStatus(http.StatusCreated)
	for _, query := range []string{"uc", "UC", "%C3%9C%C3%87"} {
		body := c.GetJSON("/admin/api/search?q=" + query).AssertOK().JSON[any]()
		if got := dig(body, "groups.0.results.0.title"); got != "üç" {
			t.Errorf("search %s found %v, want üç", query, got)
		}
	}
	// A record the visitor may not see is not found either.
	hidden := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		for i, s := range p.Screens {
			if posts, ok := s.(*larakit.Resource[app.Post]); ok {
				p.Screens[i] = posts.GloballySearchable().AllowViewRecord(func(_ context.Context, p *app.Post) bool { return p.Title != "Post 07" })
			}
		}
	})
	if got := dig(hidden.GetJSON("/admin/api/search?q=post%2007").AssertOK().JSON[any](), "groups.0"); got != nil {
		t.Errorf("found a hidden post: %v", got)
	}
	if got := dig(c.GetJSON("/admin/api/search?q=p").AssertOK().JSON[any](), "groups.0"); got != nil {
		t.Errorf("one letter found %v", got)
	}
	c.GetJSON("/admin/api/search?q=" + strings.Repeat("a", 101)).AssertStatus(422)
}

func TestGlobalSearchNeedsASearchableColumn(t *testing.T) {
	p := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true },
		Screens: []larakit.Screen{larakit.For[app.Post]("posts", "Posts").Columns(larakit.Text("title", "Title")).GloballySearchable()}}
	if err := p.Register(nil); err == nil || !strings.Contains(err.Error(), "needs a searchable column") {
		t.Errorf("got %v", err)
	}
}

func TestShowCanViewRecordWithRelations(t *testing.T) {
	queries := 0
	c := client(t, func(o *laravel.Options) {
		o.QueryListener = func(_ context.Context, q db.ExecutedQuery) {
			if strings.Contains(q.SQL, "posts") && !strings.Contains(q.SQL, "post_topic") {
				queries++
			}
		}
		p := o.Packages[0].(*larakit.Panel)
		for i, s := range p.Screens {
			if posts, ok := s.(*larakit.Resource[app.Post]); ok {
				p.Screens[i] = posts.AllowViewRecord(func(_ context.Context, post *app.Post) bool {
					return post.User != nil && post.User.Name == "Ada"
				})
			}
		}
	})
	queries = 0
	body := c.GetJSON("/admin/api/posts/1").AssertOK().JSON[any]()
	if got := dig(body, "cells.user.name"); got != "Ada" {
		t.Errorf("cells.user.name = %v, want Ada", got)
	}
	if queries != 1 {
		t.Errorf("show ran %d posts queries, want 1", queries)
	}
	c.GetJSON("/admin/api/posts/30").AssertNotFound()
}

// protocolFile reads a file of the shared protocol, which only the Larakit repository has: the
// read-only larakit-go copy skips the tests that need it.
func protocolFile(t *testing.T, path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("the protocol files are in the Larakit repository")
	}
	return raw, err
}
