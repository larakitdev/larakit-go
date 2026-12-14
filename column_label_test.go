package larakit_test

import (
	"context"
	"encoding/csv"
	"strings"
	"testing"
	"testing/fstest"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/model"
)

// A label made from a key is the panel's text labels.<key> in the visitor's language, from Translations or a
// lang file, and the English made label without one. A label written with Label is shown as it is written.
func TestMadeLabelsAreTranslated(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := withPosts(o, func(posts *larakit.Resource[app.Post]) *larakit.Resource[app.Post] {
			return posts.Columns(
				larakit.TextColumn("title"),
				larakit.TextColumn("user.name"),
				larakit.TextColumn("created_at"),
				larakit.TextColumn("status").Label("State"),
				larakit.TextColumn("note"),
			).Exportable()
		})
		p.Translations = map[string]map[string]string{"tr": {
			"labels.title": "Başlık", "labels.user.name": "Yazar", "labels.status": "Durum",
		}}
		p.LangFS = fstest.MapFS{"tr.json": {Data: []byte(`{"labels.created_at": "Oluşturma"}`)}}
		p.Dashboard = append(p.Dashboard, larakit.List("made", "Made", 5,
			func(_ context.Context, q *model.Builder[app.Post]) *model.Builder[app.Post] { return q },
			larakit.TextColumn("title"), larakit.TextColumn("user.name"), larakit.TextColumn("note").Label("Remark")))
	})
	labels := func(lang, path string) []string {
		got := c.WithHeader("X-Lang", lang).GetJSON("/admin/api/" + path).AssertOK().JSON[any]()
		if path == "panel" {
			got = dig(got, "resources.0")
		}
		var out []string
		for _, col := range dig(got, "columns").([]any) {
			out = append(out, col.(map[string]any)["label"].(string))
		}
		return out
	}
	same := func(what string, got []string, want ...string) {
		t.Helper()
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	same("tr table", labels("tr", "panel"), "Başlık", "Yazar", "Oluşturma", "State", "Note")
	same("en table", labels("en", "panel"), "Title", "User name", "Created at", "State", "Note")
	same("tr list", labels("tr", "dashboard/made"), "Başlık", "Yazar", "Remark")

	exp := c.WithHeader("X-Lang", "tr").Get("/admin/api/posts/export?ids=1").AssertOK()
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(exp.Body, "\xEF\xBB\xBF"))).ReadAll()
	if err != nil || len(records) == 0 {
		t.Fatalf("export: %v %v", records, err)
	}
	same("tr export", records[0], "Başlık", "Yazar", "Oluşturma", "State", "Note")
}
