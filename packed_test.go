package larakit_test

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	larakit "github.com/larakitdev/larakit-go"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
)

func fetch(c *laraveltest.Client, method, path string, headers map[string]string) *webtest.Response {
	r := httptest.NewRequest(method, path, nil)
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	return c.Do(r)
}

func TestFilesAreCompressed(t *testing.T) {
	c := client(t, nil)
	for _, name := range []string{"app.js", "style.css"} {
		plain, err := os.ReadFile("assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		for header, want := range map[string]string{
			"gzip, deflate, br, zstd": "br", "gzip, deflate": "gzip", "br;q=0, GZIP": "gzip",
			"br;q=0.5, gzip;q=0.8": "gzip", "": "", "identity": "", "gzip;q=0, br; q=0": "", "deflate": "",
		} {
			w := fetch(c, "GET", "/vendor/larakit/"+name, map[string]string{"Accept-Encoding": header})
			if got := w.Header.Get("Content-Encoding"); w.Status != 200 || got != want {
				t.Errorf("%s with %q: %d, Content-Encoding %q, want %q", name, header, w.Status, got, want)
			}
			if w.Header.Get("Vary") != "Accept-Encoding" {
				t.Errorf("%s with %q: Vary %q", name, header, w.Header.Get("Vary"))
			}
			body := []byte(w.Body)
			switch want {
			case "gzip":
				z, err := gzip.NewReader(bytes.NewReader(body))
				if err != nil {
					t.Fatal(err)
				}
				if body, err = io.ReadAll(z); err != nil {
					t.Fatal(err)
				}
			case "br":
				if len(body) >= len(plain)/2 {
					t.Errorf("%s: %d bytes", name, len(body))
				}
				continue
			}
			if !bytes.Equal(body, plain) {
				t.Errorf("%s with %q: the file changed", name, header)
			}
		}
	}
	br := map[string]string{"Accept-Encoding": "br"}
	got := fetch(c, "GET", "/vendor/larakit/app.js", br).Header
	if got.Get("Cache-Control") != "no-cache" || got.Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Errorf("headers: %v", got)
	}
	br["If-None-Match"] = got.Get("ETag")
	if w := fetch(c, "GET", "/vendor/larakit/app.js", br); w.Status != 304 || len(w.Body) > 0 {
		t.Errorf("unchanged file: %d, %d bytes", w.Status, len(w.Body))
	}
	delete(br, "If-None-Match")
	if w := fetch(c, "HEAD", "/vendor/larakit/app.js", br); w.Status != 200 || len(w.Body) > 0 {
		t.Errorf("HEAD: %d, %d bytes", w.Status, len(w.Body))
	}
	if w := fetch(c, "POST", "/vendor/larakit/app.js", br); w.Status == http.StatusOK {
		t.Error("POST served a file")
	}
	if w := fetch(c, "GET", "/vendor/larakit/nothing.js", br); w.Status != 404 {
		t.Errorf("missing file: %d", w.Status)
	}
	br["Range"] = "bytes=0-9"
	if w := fetch(c, "GET", "/vendor/larakit/app.js", br); w.Status != 206 || w.Header.Get("Content-Encoding") != "" {
		t.Errorf("part of a file: %d %v", w.Status, w.Header)
	}
}

func unzip(t *testing.T, body string) string {
	t.Helper()
	z, err := gzip.NewReader(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	return string(plain)
}

func TestPluginFilesAreCompressed(t *testing.T) {
	long := strings.Repeat("a()\n", 500)
	files := fstest.MapFS{
		"plugin.js": {Data: []byte(long)}, "more/part.mjs": {Data: []byte(long)}, "tiny.js": {Data: []byte("a()")},
		"picture.png": {Data: []byte(long)}, ".secret.js": {Data: []byte(long)},
	}
	c := client(t, func(o *laravel.Options) {
		panel := o.Packages[0].(*larakit.Panel)
		panel.Plugins = append(panel.Plugins, &larakit.Plugin{
			Manifest: []byte(`{"id":"zip","name":"Zip","version":"1","protocol":1,"languages":["go"],"script":"plugin.js"}`), Files: files})
	})
	all := map[string]string{"Accept-Encoding": "gzip, deflate, br, zstd"}
	for name, want := range map[string]string{"plugin.js": "gzip", "more/part.mjs": "gzip", "tiny.js": "", "picture.png": ""} {
		w := fetch(c, "GET", "/vendor/larakit-zip/"+name, all)
		if got := w.Header.Get("Content-Encoding"); w.Status != 200 || got != want {
			t.Errorf("%s: %d, Content-Encoding %q, want %q", name, w.Status, got, want)
		}
		if want == "gzip" && (unzip(t, w.Body) != long || w.Header.Get("Vary") != "Accept-Encoding") {
			t.Errorf("%s: %v", name, w.Header)
		}
	}
	for _, header := range []string{"", "br", "gzip;q=0", "identity"} {
		w := fetch(c, "GET", "/vendor/larakit-zip/plugin.js", map[string]string{"Accept-Encoding": header})
		if w.Body != long || w.Header.Get("Content-Encoding") != "" || w.Header.Get("Vary") != "Accept-Encoding" {
			t.Errorf("%q: %v", header, w.Header)
		}
	}
	plain := fetch(c, "GET", "/vendor/larakit-zip/.secret.js", nil)
	if w := fetch(c, "GET", "/vendor/larakit-zip/.secret.js", all); w.Status != plain.Status {
		t.Errorf("hidden file: %d, plain %d", w.Status, plain.Status)
	}
	for _, name := range []string{"gone.js", "../larakit/app.js", "more"} {
		if w := fetch(c, "GET", "/vendor/larakit-zip/"+name, all); w.Status == 200 {
			t.Errorf("%s: served", name)
		}
	}
	tag := fetch(c, "GET", "/vendor/larakit-zip/plugin.js", all).Header.Get("ETag")
	if w := fetch(c, "GET", "/vendor/larakit-zip/plugin.js", map[string]string{"Accept-Encoding": "gzip", "If-None-Match": tag}); w.Status != 304 {
		t.Errorf("unchanged file: %d", w.Status)
	}
	script := ""
	for _, p := range c.GetJSON("/admin/api/panel").JSON[map[string]any]()["plugins"].([]any) {
		if p := p.(map[string]any); p["id"] == "zip" {
			script = p["script"].(string)
		}
	}
	if w := fetch(c, "GET", script, all); !strings.Contains(w.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("with its id: %v", w.Header)
	}
	if w := fetch(c, "HEAD", "/vendor/larakit-zip/plugin.js", all); w.Status != 200 || len(w.Body) > 0 {
		t.Errorf("HEAD: %d, %d bytes", w.Status, len(w.Body))
	}
	if w := fetch(c, "GET", "/vendor/larakit-zip/plugin.js", map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=0-9"}); w.Status != 206 || w.Header.Get("Content-Encoding") != "" {
		t.Errorf("part of a file: %d %v", w.Status, w.Header)
	}
	files["plugin.js"] = &fstest.MapFile{Data: []byte("b()" + long)}
	w := fetch(c, "GET", "/vendor/larakit-zip/plugin.js", all)
	body := w.Body
	if w.Header.Get("Content-Encoding") == "gzip" {
		body = unzip(t, body)
	}
	if !strings.HasPrefix(body, "b()") {
		t.Errorf("changed file: %.10q", body)
	}
}

func TestReplacedFilesAreKept(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "public", "vendor", "larakit")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("mine()"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := client(t, func(o *laravel.Options) {
		before := o.Configure
		o.Configure = func(cfg *config.Config, env *config.Env) {
			if before != nil {
				before(cfg, env)
			}
			cfg.App.BasePath = root
		}
	})
	w := fetch(c, "GET", "/vendor/larakit/app.js", map[string]string{"Accept-Encoding": "br"})
	if w.Body != "mine()" || w.Header.Get("Content-Encoding") != "" {
		t.Errorf("%v %.40q", w.Header, w.Body)
	}
	w = fetch(c, "GET", "/vendor/larakit/style.css", map[string]string{"Accept-Encoding": "br"})
	if w.Header.Get("Content-Encoding") != "br" {
		t.Errorf("other file: %v", w.Header)
	}
	plugin := filepath.Join(root, "public", "vendor", "larakit-stars")
	if err := os.MkdirAll(plugin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugin, "plugin.js"), []byte("mine()"), 0o644); err != nil {
		t.Fatal(err)
	}
	w = fetch(c, "GET", "/vendor/larakit-stars/plugin.js", map[string]string{"Accept-Encoding": "gzip"})
	if w.Body != "mine()" || w.Header.Get("Content-Encoding") != "" {
		t.Errorf("plugin: %v %.40q", w.Header, w.Body)
	}
}
