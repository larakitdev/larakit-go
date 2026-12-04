package larakit_test

import (
	"context"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit/go"
	"github.com/larakitdev/larakit/go/internal/testapp/app"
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
