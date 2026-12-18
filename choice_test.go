package larakit_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	"go.laravel.com/web"
)

func noOption(context.Context, app.TopicInput) (larakit.Choice, error) { return larakit.Choice{}, nil }

func TestChoicesAreChecked(t *testing.T) {
	s := func() larakit.Field { return larakit.Select("status", "") }
	c := func(v any, label string) larakit.Choice { return larakit.Choice{Value: v, Label: label} }
	from := func(column string) larakit.Field { return larakit.SelectFrom[app.User]("user_id", "", column, nil) }
	for name, f := range map[string]larakit.Field{
		"not a select": larakit.TextInput("title", "").Searchable(), "native search": s().Native().Searchable(),
		"native multiple": s().Native().Multiple(), "max": s().MaxItems(2), "negative": s().Multiple().MaxItems(-1),
		"twice": s().Choices(c("1", "a"), c(1, "b")), "no label": s().Choices(c("a", "")), "no value": s().Choices(c("", "a")),
		"kind": s().Choices(c(1.5, "a")), "nil value": s().Choices(c(nil, "a")), "list": from("name").Choices(c("a", "a")),
		"create without fields": from("name").Creating(noOption), "create from a list": s().Creating(noOption, larakit.TextInput("name", "")),
		"allow without create": from("name").AllowCreating(func(context.Context) bool { return true }),
		"select in create":     from("name").Creating(noOption, larakit.SelectFrom[app.User]("x", "", "name", nil)), "same key": from("name").Creating(noOption, larakit.TextInput("x", ""), larakit.TextInput("x", "")),
		"not a relationship": larakit.SelectMany[app.Topic]("tags", "", "name", nil), "other model": larakit.SelectMany[app.User]("topics", "", "name", nil),
		"column": from("nope"), "not text": from("id"), "search": larakit.SelectSearch("status", "", nil, nil),
	} {
		p := larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true },
			Screens: []larakit.Screen{larakit.For[app.Post]("posts", "").Form(func(app.PostInput, *app.Post) {}, f)}}
		if err := p.Check(); err == nil || !strings.HasPrefix(err.Error(), "larakit: ") {
			t.Errorf("%s: got %v", name, err)
		}
	}
	c2 := client(t, nil)
	if got := c2.GetJSON("/admin/api/posts/options/user_id?" + strings.Repeat("value=1&", 201)).Status; got != 422 {
		t.Errorf("too many values: %d", got)
	}
}

func TestOptionsOfARowSelect(t *testing.T) {
	c := client(t, nil)
	got := c.GetJSON("/admin/api/posts/options/credits/user_id?search=lin").AssertOK().JSON[map[string]any]()
	if label := dig(got, "options.0.label"); label != "Linus" {
		t.Errorf("label: %v", label)
	}
	for _, path := range []string{"credits/role", "credits/nope", "title/user_id"} {
		if s := c.GetJSON("/admin/api/posts/options/" + path).Status; s != 404 {
			t.Errorf("%s: %d", path, s)
		}
	}
	created := c.PostJSON("/admin/api/posts/options/credits/topic_id", map[string]any{"name": "Row topic"}).AssertStatus(201).JSON[map[string]any]()
	if label := dig(created, "option.label"); label != "Row topic" {
		t.Errorf("created: %v", label)
	}
	if s := c.PostJSON("/admin/api/posts/options/credits/user_id", map[string]any{"name": "Eve"}).Status; s != 404 {
		t.Errorf("add to a select that can't: %d", s)
	}
}

func TestViewerGetsLabelsHeldInRows(t *testing.T) {
	base := roleClient(t)
	super := base.WithHeader("X-User", "1").WithHeader("X-Super", "1")
	super.PostJSON("/admin/api/roles", map[string]any{"name": "viewer", "label": "Viewer", "permissions": []string{"posts.view"}}).AssertStatus(201)
	user := super.GetJSON("/admin/api/users/2").AssertOK().JSON[map[string]any]()
	super.WithHeader("X-Larakit-Version", dig(user, "version").(string)).
		PutJSON("/admin/api/users/2", map[string]any{"name": dig(user, "values.name"), "roles": []string{"viewer"}}).AssertOK()
	c := base.WithHeader("X-User", "2")
	got := c.GetJSON("/admin/api/posts/options/credits/user_id?value=2&record=2").AssertOK().JSON[map[string]any]()
	if label := dig(got, "options.0.label"); label != "Linus" {
		t.Errorf("label: %v", label)
	}
	for _, path := range []string{"value=1&record=2", "value=2&record=1"} {
		if s := c.GetJSON("/admin/api/posts/options/credits/user_id?" + path).Status; s != 403 {
			t.Errorf("%s: %d", path, s)
		}
	}
}

func TestRowValues(t *testing.T) {
	rows := []map[string]any{{"user_id": 2}, {"user_id": "3"}, {}, {"user_id": nil}, {"user_id": []int{4, 5}}}
	if got := larakit.RowValues(rows, "user_id"); !slices.Equal(got, []string{"2", "3", "4", "5"}) {
		t.Errorf("got %v", got)
	}
	if got := larakit.RowValues(nil, "user_id"); len(got) != 0 {
		t.Errorf("nil: %v", got)
	}
}

func TestRowValuesOfAKeyThatNamesTheRepeater(t *testing.T) {
	rows := []map[string]any{{"tags": []int{1, 2}}, {"tags": 3}}
	if got := larakit.RowValues(rows, "tags"); !slices.Equal(got, []string{"1", "2", "3"}) {
		t.Errorf("got %v", got)
	}
}
