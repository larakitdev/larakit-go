package larakit_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/action"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/web"
)

// A form that is not JSON must not get around fields that nobody may change.
func TestGuardedFieldsNeedJSON(t *testing.T) {
	c := client(t, func(*laravel.Options) {})
	c.WithHeader("Accept", "application/json").Post("/admin/api/posts", url.Values{"title": {"x"}, "status": {"draft"}, "internal": {"stolen"}}).AssertStatus(http.StatusUnsupportedMediaType)
}

func TestFormsAreChecked(t *testing.T) {
	for want, items := range map[string][]larakit.Item{
		"two fields named":      {larakit.TextInput("title", "A"), larakit.TextInput("title", "B")},
		"not a field of":        {larakit.TextInput("title", "A").VisibleWhen("nope")},
		"Revealable needs":      {larakit.TextInput("title", "A").Revealable()},
		"only a text input":     {larakit.Textarea("note", "A").Copyable()},
		"no color":              {larakit.Toggle("featured", "A").OnColor("pink")},
		"12 columns":            {larakit.Grid(13, larakit.TextInput("title", "A"))},
		"only a section":        {larakit.Grid(2, larakit.TextInput("title", "A")).Aside()},
		"a form is for":         {larakit.TextInput("title", "A").HiddenOn("show")},
		"checkbox list several": {larakit.Radio("status", "A", "a").Multiple()},
	} {
		p := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true },
			Screens: []larakit.Screen{larakit.For[app.Post]("posts", "Posts").Form(func(app.PostInput, *app.Post) {}, items...)}}
		if err := p.Register(nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
}

func TestButtonsAreChecked(t *testing.T) {
	note := action.New("note", "Note", func(context.Context, *app.Post) (string, error) { return "", nil })
	for want, posts := range map[string]*larakit.Resource[app.Post]{
		`has no color "pink"`:    larakit.For[app.Post]("posts", "Posts").Actions(note.Color("pink")),
		"so it needs one":        larakit.For[app.Post]("posts", "Posts").Actions(note.IconOnly()),
		"view button has no":     larakit.For[app.Post]("posts", "Posts").ViewButton(larakit.Button{Color: "pink"}),
		"both an icon only and ": larakit.For[app.Post]("posts", "Posts").EditButton(larakit.Button{IconOnly: true, NoIcon: true}),
	} {
		p := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, Screens: []larakit.Screen{posts}}
		if err := p.Register(nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
}

func TestButtonsAreDescribed(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		posts := app.Posts()
		posts.Actions(action.New("ship", "Ship", func(context.Context, *app.Post) (string, error) { return "", nil }).Icon("check").Color("success").IconOnly().InMenu()).
			EditButton(larakit.Button{Color: "gray", NoIcon: true, InMenu: true})
		p.Screens = []larakit.Screen{posts}
	})
	body := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	for path, want := range map[string]any{
		"resources.0.actions.0.color": "success", "resources.0.actions.0.iconOnly": true, "resources.0.actions.0.place": "menu",
		"resources.0.table.editButton.color": "gray", "resources.0.table.editButton.noIcon": true, "resources.0.table.editButton.inMenu": true,
	} {
		if got := dig(body, path); got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
}
