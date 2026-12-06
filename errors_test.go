package larakit_test

import (
	"encoding/json"
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// errorsApp is the test app for conformance/errors.json: with the application's own error page or without, in debug
// mode or not, and with two routes outside the panel.
func errorsApp(t *testing.T, errorPage bool, debug bool) *laraveltest.Client {
	o := app.Options()
	workers(&o)
	orderMigrations(&o)
	o.Migrations = append(o.Migrations, larakit.RolesMigrations...)
	page := ""
	if errorPage {
		page = "Error"
	}
	before := o.Middleware
	o.Middleware = func(m *laravel.Middleware, cfg *config.Config) {
		if before != nil {
			before(m, cfg)
		}
		m.Web.Append(inertia.Middleware{ErrorPage: page})
	}
	o.Views = fstest.MapFS{"app.html": {Data: []byte("<!DOCTYPE html><html><head>{{.Head}}</head><body>{{.Body}}</body></html>")}}
	o.Routes.Web = func(route *routing.Router, _ *config.Config) {
		route.Get("/outside/missing", func(*web.Request) *web.Response { return web.Abort(http.StatusNotFound) })
		route.Get("/outside/failing", func(*web.Request) *web.Response { return web.Fail(errBoom) })
	}
	env := map[string]string{"DATABASE_URL": database(), "APP_DEBUG": "false"}
	if debug {
		env["APP_DEBUG"] = "true"
	}
	return laraveltest.New(t, o, laraveltest.Env(env), laraveltest.RefreshDatabase).WithoutRedirects()
}

type boom struct{}

func (boom) Error() string { return "the page failed" }

var errBoom error = boom{}

// pageScript is the Inertia page in a whole page's HTML.
var pageScript = regexp.MustCompile(`(?s)<script data-page="[^"]*"[^>]*>(.*?)</script>`)

// TestErrorsConformance asks for every case of conformance/errors.json and wants the page it names: Go and Rust draw
// an error as the same page.
func TestErrorsConformance(t *testing.T) {
	raw, err := protocolFile(t, "../protocol/conformance/errors.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []struct {
			Name      string            `json:"name"`
			Apps      []string          `json:"apps"`
			Method    string            `json:"method"`
			Path      string            `json:"path"`
			Request   string            `json:"request"`
			Debug     bool              `json:"debug"`
			Headers   map[string]string `json:"headers"`
			Body      any               `json:"body"`
			Status    int               `json:"status"`
			Component *string           `json:"component"`
			Props     map[string]any    `json:"props"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	apps := map[string]*laraveltest.Client{}
	for _, cs := range file.Cases {
		for _, name := range cs.Apps {
			key := name
			if cs.Debug {
				key += " debug"
			}
			c, ok := apps[key]
			if !ok {
				c = errorsApp(t, name == "errorPage", cs.Debug)
				apps[key] = c
			}
			switch cs.Request {
			case "inertia":
				c = c.WithHeader("X-Inertia", "true").WithHeader("Accept", "text/html, application/xhtml+xml")
			case "page":
				c = c.WithHeader("Accept", "text/html, application/xhtml+xml")
			case "json":
				c = c.WithHeader("Accept", "application/json")
			}
			for k, v := range cs.Headers {
				c = c.WithHeader(k, v)
			}
			var body []byte
			if cs.Body != nil {
				body, _ = json.Marshal(cs.Body)
			}
			var res = c.Get(cs.Path)
			switch cs.Method {
			case "POST":
				res = c.PostBody(cs.Path, "application/json", body)
			case "PUT":
				res = c.PutBody(cs.Path, "application/json", body)
			}
			where := cs.Name + " (" + name + ")"
			if res.Status != cs.Status {
				t.Errorf("%s: status %d, want %d", where, res.Status, cs.Status)
			}
			page := inertiaPageOf(res.Header.Get("X-Inertia") != "", res.Body)
			switch {
			case cs.Component == nil && page != nil:
				t.Errorf("%s: the answer is the Inertia page %v, want the framework's own", where, page["component"])
			case cs.Component == nil && cs.Request == "json":
				var got map[string]any
				if err := json.Unmarshal([]byte(res.Body), &got); err != nil || got["message"] == nil {
					t.Errorf("%s: the answer is not JSON with a message: %.200s", where, res.Body)
				}
			case cs.Component != nil && page == nil:
				t.Errorf("%s: the answer is not an Inertia page: %.300s", where, res.Body)
			case cs.Component != nil && page["component"] != *cs.Component:
				t.Errorf("%s: the page is %v, want %s", where, page["component"], *cs.Component)
			case cs.Component != nil:
				for path, want := range cs.Props {
					if got := dig(page["props"], path); jsonText(got) != jsonText(want) {
						t.Errorf("%s: props.%s is %v, want %v", where, path, got, want)
					}
				}
			}
		}
	}
}

// inertiaPageOf is the Inertia page of an answer, or nil when it is none.
func inertiaPageOf(visit bool, body string) map[string]any {
	if !visit {
		match := pageScript.FindStringSubmatch(body)
		if match == nil {
			return nil
		}
		body = html.UnescapeString(match[1])
	}
	var page map[string]any
	if json.Unmarshal([]byte(body), &page) != nil || page["component"] == nil {
		return nil
	}
	return page
}

func jsonText(v any) string {
	raw, _ := json.Marshal(v)
	return strings.TrimSpace(string(raw))
}
