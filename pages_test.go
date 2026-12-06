package larakit_test

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestPagesConformance asks for the Inertia pages of conformance/pages.json and wants each to be the one written
// there, so Go and Rust send the same page for the same data. What differs from one run to the next, such as the
// time a post was made, is masked first. LARAKIT_WRITE_PAGES=1 writes the file from Go's answers instead.
func TestPagesConformance(t *testing.T) {
	const file = "../protocol/conformance/pages.json"
	raw, err := protocolFile(t, file)
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name    string            `json:"name"`
		Path    string            `json:"path"`
		Headers map[string]string `json:"headers,omitempty"`
		Status  int               `json:"status,omitempty"`
		Page    any               `json:"page"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	c := inertiaClient(t)
	held := ""
	for i, cs := range cases {
		req := c
		for key, value := range cs.Headers {
			req = req.WithHeader(key, strings.ReplaceAll(value, "$once", held))
		}
		status := cs.Status
		if status == 0 {
			status = 200
		}
		res := req.Get("/admin" + cs.Path).AssertStatus(status)
		if err := conforms(t, "pages.schema.json", []byte(res.Body)); err != nil {
			t.Errorf("%s: the page doesn't follow pages.schema.json: %v", cs.Name, err)
		}
		page := res.JSON[map[string]any]()
		if held == "" {
			held = strings.Join(onceKeys(page), ",")
		}
		got := maskPage(page, "")
		if os.Getenv("LARAKIT_WRITE_PAGES") == "1" {
			cases[i].Page = got
			continue
		}
		var want any
		_ = json.Unmarshal(mustJSON(cs.Page), &want)
		if at := firstDifference(want, got, "page"); at != "" {
			t.Errorf("%s: %s differs; the whole page is\n%s", cs.Name, at, mustJSON(got))
		}
	}
	if os.Getenv("LARAKIT_WRITE_PAGES") == "1" {
		out, _ := json.MarshalIndent(cases, "", " ")
		if err := os.WriteFile(file, append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

var (
	assetID     = regexp.MustCompile(`\?id=[0-9a-f]+`)
	fingerprint = regexp.MustCompile(`^(\w+):[0-9a-f]{16}$`)
	hexVersion  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// maskPage replaces what differs from one run to the next: times, a record's version, the hash of an asset and
// the fingerprint in a once prop's key. The application's head is left out.
func maskPage(value any, key string) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			if key == "onceProps" {
				k = fingerprint.ReplaceAllString(k, "$1:*")
			}
			if key == "props" && k == "head" {
				// The head is the application's own shared prop, and its title follows the framework.
				out[k] = "*"
				continue
			}
			out[k] = maskPage(item, k)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = maskPage(item, key)
		}
		return out
	case string:
		switch {
		case (key == "created_at" || key == "updated_at") && v != "":
			return "*"
		case key == "version" && hexVersion.MatchString(v):
			return "*"
		}
		return assetID.ReplaceAllString(v, "?id=*")
	}
	return value
}

// firstDifference is where two decoded JSON values first differ, or "" when they are the same.
func firstDifference(want, got any, at string) string {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return at
		}
		keys := make([]string, 0, len(w)+len(g))
		for k := range w {
			keys = append(keys, k)
		}
		for k := range g {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range slices.Compact(keys) {
			wv, inWant := w[k]
			gv, inGot := g[k]
			if inWant != inGot {
				return at + "." + k
			}
			if d := firstDifference(wv, gv, at+"."+k); d != "" {
				return d
			}
		}
		return ""
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return at
		}
		for i := range w {
			if d := firstDifference(w[i], g[i], fmt.Sprintf("%s.%d", at, i)); d != "" {
				return d
			}
		}
		return ""
	}
	if !reflect.DeepEqual(want, got) {
		return at
	}
	return ""
}

func mustJSON(v any) []byte {
	out, _ := json.Marshal(v)
	return out
}

// The same page is the same bytes on every request, so a cache or an ETag can rely on it. A table's cells are a map
// on the server, written in whatever order the map has unless Larakit puts them in order.
func TestPagesAreTheSameBytes(t *testing.T) {
	c := inertiaClient(t)
	for _, path := range []string{"/admin/posts?perPage=50", "/admin/posts/2/edit"} {
		first := c.Get(path).AssertOK().Body
		for range 5 {
			if again := c.Get(path).Body; again != first {
				t.Fatalf("%s: the page differs from one request to the next", path)
			}
		}
	}
}
