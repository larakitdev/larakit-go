package larakit_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"testing/fstest"

	larakit "github.com/larakitdev/larakit-go"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"go.laravel.com/webtest"
)

// ssoPlugin is a plugin whose server part draws below the sign-in form. icon may be empty.
func ssoPlugin(icon string) *larakit.Plugin {
	never := func(context.Context) bool { return false }
	return &larakit.Plugin{
		Manifest: []byte(`{"id":"sso","name":"SSO","version":"1.0.0","protocol":1,"languages":["go","rust"]}`),
		Hooks: []larakit.RenderHook{{Name: "auth.login.after", Items: []larakit.HookItem{
			larakit.HookText("or"),
			larakit.HookButton("Sign in with Example", "/auth/example/redirect").Icon(icon),
			larakit.HookBadge("Hidden").Icon("lock").Allow(never),
		}}},
	}
}

// signInApp is a test app of conformance/signin.json: who signs people in to the panel.
func signInApp(t *testing.T, name string) *laraveltest.Client {
	c := client(t, func(o *laravel.Options) {
		withInertia(o)
		withAuth(o, func(p *larakit.Panel) {
			// Everyone signed in but Bob. Keys aren't known: PostgreSQL and MySQL don't take back a rolled back key.
			p.Access = func(r *web.Request) bool {
				m := auth.User[Member](r)
				return m != nil && m.Email != "bob@example.com"
			}
			p.UserMenu = nil
			switch name {
			case "pages":
			case "app":
				p.Auth = larakit.AppAuth("/login").Logout("/logout")
			case "none":
				p.Auth = nil
			case "hooks", "nopassword":
				sso := ssoPlugin("example")
				sso.NoPassword = name == "nopassword"
				p.Icons = map[string]string{"example": "M4 4h16v16H4z"}
				p.RenderHook("auth.login.before", larakit.HookText("Staff only"))
				p.Plugins = append(p.Plugins, sso, &larakit.Plugin{
					Manifest: []byte(`{"id":"badge","name":"Badge","version":"2.0.0","protocol":1,"languages":["go","rust"],"ui":"ui","hooks":["auth.login.after","topbar.end"]}`),
				})
			default:
				t.Fatalf("signin.json names the app %q", name)
			}
		})
		o.Views = fstest.MapFS{"app.html": {Data: []byte("<!DOCTYPE html><html><head>{{.Head}}</head><body>{{.Body}}</body></html>")}}
		o.Routes.Web = func(route *routing.Router, _ *config.Config) {
			route.Get("/login", func(*web.Request) *web.Response { return web.Text("The application's sign-in page") })
			route.Post("/login", func(r *web.Request) *web.Response {
				var in struct {
					Email    string `json:"email"`
					Password string `json:"password"`
				}
				if err := r.BindInto(&in); err != nil {
					return web.Fail(err)
				}
				if err := auth.Attempt(r, in.Email, in.Password, false); err != nil {
					return web.Fail(err)
				}
				return auth.RedirectIntended("/admin")
			})
			route.Get("/auth/example/refuse", func(r *web.Request) *web.Response {
				inertia.Flash(r, "larakit", map[string]string{"type": "danger", "message": "Only people of Example may sign in."})
				return web.Redirect("/admin/login")
			})
			route.Post("/logout", func(r *web.Request) *web.Response {
				if err := auth.Logout(r); err != nil {
					return web.Fail(err)
				}
				return web.Redirect("/login")
			})
		}
	})
	seedMembers(t, c.Context())
	return c.WithoutRedirects()
}

// pathOf is a URL without its scheme and host, which differ between the test clients.
func pathOf(v string) string {
	if u, err := url.Parse(v); err == nil && u.Scheme != "" && u.Host != "" {
		return u.RequestURI()
	}
	return v
}

// TestSignInConformance runs conformance/signin.json: the panel's own sign-in, the application's, none, and
// what render hooks add to the panel's own, the same in Go and Rust.
func TestSignInConformance(t *testing.T) {
	raw, err := protocolFile(t, "../protocol/conformance/signin.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Apps map[string][]struct {
			Name, Request, Method, Path string
			Body                        map[string]any
			Status                      int
			Location, InertiaLocation   string
			Expect                      map[string]any
		}
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pages", "app", "none", "hooks", "nopassword"} {
		cases, ok := file.Apps[name]
		if !ok {
			t.Fatalf("signin.json has no app %q", name)
		}
		t.Run(name, func(t *testing.T) {
			base := signInApp(t, name)
			for _, tc := range cases {
				c := base
				switch tc.Request {
				case "inertia":
					c = c.WithHeader("X-Inertia", "true").WithHeader("Accept", "text/html, application/xhtml+xml")
				case "page":
					c = c.WithHeader("Accept", "text/html, application/xhtml+xml")
				case "json":
					c = c.WithHeader("Accept", "application/json")
				default:
					t.Fatalf("%s: request %q", tc.Name, tc.Request)
				}
				var res *webtest.Response
				switch {
				case tc.Method == "GET":
					res = c.Get(tc.Path)
				case tc.Request == "json" && tc.Method == "POST":
					res = c.PostBody(tc.Path, "application/json", mustJSON(tc.Body))
				case tc.Request == "json" && tc.Method == "PUT":
					res = c.PutBody(tc.Path, "application/json", mustJSON(tc.Body))
				case tc.Method == "POST":
					res = c.Post(tc.Path, url.Values{})
				default:
					t.Fatalf("%s: no client for a %s %s", tc.Name, tc.Request, tc.Method)
				}
				if res.Status != tc.Status {
					t.Errorf("%s: status %d, want %d", tc.Name, res.Status, tc.Status)
					continue
				}
				if got := pathOf(res.Header.Get("Location")); got != tc.Location {
					t.Errorf("%s: Location %q, want %q", tc.Name, got, tc.Location)
				}
				if got := pathOf(res.Header.Get("X-Inertia-Location")); got != tc.InertiaLocation {
					t.Errorf("%s: X-Inertia-Location %q, want %q", tc.Name, got, tc.InertiaLocation)
				}
				if len(tc.Expect) == 0 {
					continue
				}
				body := res.JSON[any]()
				for path, want := range tc.Expect {
					got := dig(body, path)
					if s, ok := got.(string); ok {
						got = pathOf(s)
					}
					if fmt.Sprint(got) != fmt.Sprint(want) {
						t.Errorf("%s: %s = %v, want %v", tc.Name, path, got, want)
					}
				}
			}
		})
	}
}

// With NoPasswordReset the addresses of the forgotten password pages are the application's, also with passwords off.
func TestNoPasswordLeavesTheApplicationItsOwnResetPages(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		withInertia(o)
		withAuth(o, func(p *larakit.Panel) {
			sso := ssoPlugin("")
			sso.NoPassword = true
			p.Auth = larakit.Auth[Member]().NoPasswordReset()
			p.Plugins = append(p.Plugins, sso)
		})
		o.Routes.Web = func(route *routing.Router, _ *config.Config) {
			route.Get("/admin/forgot-password", func(*web.Request) *web.Response { return web.Text("The application's own page") })
			route.Get("/admin/reset-password/{token}", func(*web.Request) *web.Response { return web.Text("The application's own page") })
		}
	}).WithoutRedirects()
	for _, at := range []string{"/admin/forgot-password", "/admin/reset-password/abc"} {
		if got := c.Get(at).AssertOK().Body; got != "The application's own page" {
			t.Errorf("%s answers %q", at, got)
		}
	}
	c.PostJSON("/admin/api/auth/login", map[string]any{"email": "ada@example.com", "password": "password"}).AssertNotFound()
	c.PostJSON("/admin/api/auth/forgot", map[string]any{"email": "ada@example.com"}).AssertNotFound()
	c.PostJSON("/admin/api/auth/reset", map[string]any{"email": "ada@example.com"}).AssertNotFound()
}

// With passwords off, the four password endpoints are found by nobody, whatever the method: not by a guest, whom they
// give no session, and not by someone signed in.
func TestWithoutPasswordsNobodyFindsAPasswordEndpoint(t *testing.T) {
	c := signInApp(t, "nopassword")
	body := map[string]any{"email": "ada@example.com", "password": "password", "current_password": "password"}
	tryAll := func(who string) {
		for _, path := range []string{"/admin/api/auth/login", "/admin/api/auth/forgot", "/admin/api/auth/reset", "/admin/api/profile/password"} {
			for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
				request := httptest.NewRequest(method, path, bytes.NewReader(mustJSON(body)))
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("Accept", "application/json")
				if got := c.Do(request).Status; got != http.StatusNotFound {
					t.Errorf("%s: %s %s answers %d", who, method, path, got)
				}
			}
		}
	}
	tryAll("a guest")
	c.GetJSON("/admin/api/panel").AssertStatus(http.StatusUnauthorized)
	// The client does keep a session: the application's own sign-in makes one that the panel takes.
	c.PostJSON("/login", body)
	c.GetJSON("/admin/api/panel").AssertOK()
	tryAll("someone signed in")
}

// The default the installer writes, Larakit's own pages, needs the user model and nothing else: the pages, the
// profile and Log out come with it.
func TestTheDefaultSignInNeedsOnlyTheUserModel(t *testing.T) {
	c := signInApp(t, "pages")
	c.WithHeader("X-Inertia", "true").Get("/admin/reset-password/abc?email=ada@example.com").AssertOK().
		AssertInertia(larakit.ResetPasswordPage).AssertProp("token", "abc")
	if got := c.WithHeader("Accept", "text/html").Get("/admin/login").Status; got != http.StatusOK {
		t.Errorf("the sign-in page answers %d", got)
	}
}
