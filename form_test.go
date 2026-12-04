package larakit_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit/go"
	"github.com/larakitdev/larakit/go/internal/testapp/app"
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
