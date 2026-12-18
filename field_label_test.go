package larakit_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/action"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

type reasonInput struct {
	Reason string `json:"reason"`
}

type lineInput struct {
	Sku string `json:"sku"`
}

type linesInput struct {
	Title string      `json:"title"`
	Lines []lineInput `json:"lines"`
}

func (f *lineInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Sku, rule.Required))
}

// madeLabels is a panel with a field or entry named by its key in every place that sends one.
func madeLabels(o *laravel.Options) {
	ask := func(name string) action.Action[larakit.None] {
		return larakit.HeaderAsk(name, "Ask", func(context.Context, reasonInput) (string, error) { return "", nil },
			larakit.Textarea("reason"))
	}
	p := withPosts(o, func(posts *larakit.Resource[app.Post]) *larakit.Resource[app.Post] {
		return posts.
			Form(func(in app.PostInput, p *app.Post) { p.Title, p.Note, p.Status = in.Title, in.Note, in.Status },
				larakit.TextInput("title"),
				larakit.TextInput("note").Label("Headline"),
				larakit.TextInput("status").Label(""),
				larakit.SelectMany[app.Topic]("topics", "", "name", nil).
					Creating(func(context.Context, app.TopicInput) (larakit.Choice, error) { return larakit.Choice{}, nil },
						larakit.TextInput("name")),
			).
			Infolist(
				larakit.TextEntry("title"),
				larakit.Section("Writer", larakit.TextEntry("user.name")),
				larakit.RepeatableEntry("tags", "", larakit.TextEntry("sku")),
			).
			Actions(larakit.Ask("reject", "Reject", func(context.Context, *app.Post, reasonInput) (string, error) { return "", nil },
				larakit.Textarea("reason"))).
			HeaderActions(ask("header"))
	})
	p.Translations = map[string]map[string]string{"tr": {
		"labels.title": "Başlık", "labels.note": "Not", "labels.status": "Durum", "labels.topics": "Konular", "labels.name": "Ad",
		"labels.user.name": "Yazar", "labels.tags": "Etiketler", "labels.sku": "Stok kodu", "labels.reason": "Neden",
		"labels.lines": "Satırlar",
	}}
	p.Pages = append([]*larakit.Page{larakit.NewPage("made", "Made").Form(larakit.NewPageForm(
		func(context.Context) (linesInput, error) { return linesInput{}, nil },
		func(context.Context, linesInput) (string, error) { return "Saved.", nil },
		larakit.TextInput("title"),
		larakit.Repeater("lines", "", larakit.TextInput("sku").Required()),
	)).Actions(ask("page"))}, p.Pages...)
	p.TopbarActions = []action.Action[larakit.None]{
		ask("topbar"),
		larakit.HeaderAction("purge", "Delete", func(context.Context) (string, error) { return "", nil }),
	}
	p.Hooks = append(p.Hooks, larakit.RenderHook{Name: "content.start", Items: []larakit.HookItem{larakit.HookAction(ask("hook"))}})
}

// The made label of a field or an entry is the panel's text labels.<key> in the visitor's language wherever
// the panel sends it, and one written with Label is shown as it is written.
func TestMadeFieldLabelsAreTranslated(t *testing.T) {
	c := client(t, madeLabels)
	panel := func(lang string) any {
		return c.WithHeader("X-Lang", lang).GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	}
	first, english, again := panel("tr"), panel("en"), panel("tr")
	for _, tc := range []struct{ path, tr, en string }{
		{"resources.0.fields.0.label", "Başlık", "Title"},
		{"resources.0.fields.1.label", "Headline", "Headline"},
		{"resources.0.fields.2.label", "", ""},
		{"resources.0.fields.3.label", "Konular", "Topics"},
		{"resources.0.fields.3.select.create.fields.0.label", "Ad", "Name"},
		{"resources.0.infolist.entries.0.label", "Başlık", "Title"},
		{"resources.0.infolist.entries.1.label", "Yazar", "User name"},
		{"resources.0.infolist.entries.2.label", "Etiketler", "Tags"},
		{"resources.0.infolist.entries.2.look.fields.0.label", "Stok kodu", "Sku"},
		{"resources.0.actions.0.form.0.label", "Neden", "Reason"},
		{"resources.0.headerActions.0.form.0.label", "Neden", "Reason"},
		{"pages.0.form.fields.0.label", "Başlık", "Title"},
		{"pages.0.form.fields.1.label", "Satırlar", "Lines"},
		{"pages.0.form.fields.1.look.fields.0.label", "Stok kodu", "Sku"},
		{"pages.0.actions.0.form.0.label", "Neden", "Reason"},
		{"topbarActions.0.form.0.label", "Neden", "Reason"},
		{"topbarActions.1.label", "Sil", "Delete"},
		{"hooks.content.start.0.action.form.0.label", "Neden", "Reason"},
	} {
		if got := dig(first, tc.path); got != tc.tr {
			t.Errorf("tr %s: got %v, want %q", tc.path, got, tc.tr)
		}
		if got := dig(english, tc.path); got != tc.en {
			t.Errorf("en %s: got %v, want %q", tc.path, got, tc.en)
		}
	}
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(again)
	if string(a) != string(b) {
		t.Error("the panel in Turkish changed after a visitor in English")
	}
}

// A validation error of a repeater's row names the field by its made label in the visitor's language.
func TestNestedErrorsUseTheTranslatedLabel(t *testing.T) {
	c := client(t, madeLabels)
	for lang, want := range map[string]string{"tr": "Stok kodu", "en": "Sku"} {
		res := c.WithHeader("X-Lang", lang).PostJSON("/admin/api/made/form", map[string]any{"title": "x", "lines": []any{map[string]any{"sku": ""}}}).
			AssertStatus(http.StatusUnprocessableEntity)
		message, _ := dig(res.JSON[any](), "errors.lines.0.sku.0").(string)
		if !strings.Contains(message, want) || strings.Contains(message, "lines.0.sku") {
			t.Errorf("%s: got %q, want it to name %q", lang, message, want)
		}
	}
}
