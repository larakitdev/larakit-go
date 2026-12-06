package larakit_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"testing/fstest"

	larakit "github.com/larakitdev/larakit-go"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// headersApp is a test app of conformance/headers.json.
func headersApp(t *testing.T, name, csp string) *laraveltest.Client {
	change := func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		errorPage := ""
		switch name {
		case "plain", "csp":
		case "errorPage":
			errorPage = "Error"
		case "closed":
			p.Access, p.Auth = func(*web.Request) bool { return false }, larakit.AppAuth("/login")
		case "guest":
			withAuth(o, func(p *larakit.Panel) { p.Auth.(*larakit.AuthPages).Path("/sign-in") })
		default:
			t.Fatalf("headers.json names the app %q", name)
		}
		if name != "plain" {
			p.CSP = csp
		}
		before := o.Middleware
		o.Middleware = func(m *laravel.Middleware, cfg *config.Config) {
			if before != nil {
				before(m, cfg)
			}
			m.Web.Append(inertia.Middleware{ErrorPage: errorPage})
		}
		o.Views = fstest.MapFS{"app.html": {Data: []byte("<!DOCTYPE html><html><head>{{.Head}}</head><body>{{.Body}}</body></html>")}}
		o.Routes.Web = func(route *routing.Router, _ *config.Config) {
			route.Get("/outside/missing", func(*web.Request) *web.Response { return web.Abort(http.StatusNotFound) })
		}
	}
	return client(t, change).WithoutRedirects()
}

// TestHeadersConformance asks for every case of conformance/headers.json and wants its headers: Go and Rust send the
// same headers on the same answers.
func TestHeadersConformance(t *testing.T) {
	raw, err := protocolFile(t, "../protocol/conformance/headers.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		CSP   string            `json:"csp"`
		Panel map[string]string `json:"panel"`
		Cases []struct {
			Name    string            `json:"name"`
			Apps    []string          `json:"apps"`
			Method  string            `json:"method"`
			Path    string            `json:"path"`
			Request string            `json:"request"`
			Status  int               `json:"status"`
			Panel   bool              `json:"panel"`
			Headers map[string]string `json:"headers"`
			Absent  []string          `json:"absent"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	apps := map[string]*laraveltest.Client{}
	for _, cs := range file.Cases {
		for _, name := range cs.Apps {
			c, ok := apps[name]
			if !ok {
				c = headersApp(t, name, file.CSP)
				apps[name] = c
			}
			switch cs.Request {
			case "inertia":
				c = c.WithHeader("X-Inertia", "true").WithHeader("Accept", "text/html, application/xhtml+xml")
			case "page":
				c = c.WithHeader("Accept", "text/html, application/xhtml+xml")
			case "json":
				c = c.WithHeader("Accept", "application/json")
			}
			if cs.Method != "GET" {
				t.Fatalf("%s: only GET cases are run", cs.Name)
			}
			res := c.Get(cs.Path)
			where := cs.Name + " (" + name + ")"
			if res.Status != cs.Status {
				t.Errorf("%s: status %d, want %d", where, res.Status, cs.Status)
			}
			for key, want := range file.Panel {
				if got := res.Header.Get(key); cs.Panel && got != want {
					t.Errorf("%s: %s is %q, want %q", where, key, got, want)
				}
			}
			for key, want := range cs.Headers {
				if got := res.Header.Get(key); got != want {
					t.Errorf("%s: %s is %q, want %q", where, key, got, want)
				}
			}
			for _, key := range cs.Absent {
				if got := res.Header.Get(key); got != "" {
					t.Errorf("%s: %s is %q, want none", where, key, got)
				}
			}
		}
	}
}
