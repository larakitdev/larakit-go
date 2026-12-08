package larakit_test

import (
	"context"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	"go.laravel.com/web"
)

type postText struct {
	Note string `json:"note"`
}

type postInput struct {
	postText
	Title  string `json:"title"`
	Status string `json:"status"`
	Rating string `json:"-"`
}

func checkScreen(s larakit.Screen) error {
	p := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, Screens: []larakit.Screen{s}}
	return p.Check()
}

func TestFormFieldsNeedAPlaceInTheInput(t *testing.T) {
	fill := func(in postInput, p *app.Post) {}
	ok := larakit.For[app.Post]("posts", "Posts").Form(fill,
		larakit.TextInput("title", "Title"),
		larakit.Textarea("note", "Note"),               // from the embedded struct
		larakit.TextInput("group", "Group").Disabled(), // no form lets anyone change it
		larakit.Select("status", "Status", "draft", "published"),
	)
	if err := checkScreen(ok); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	missing := larakit.For[app.Post]("posts", "Posts").Form(fill,
		larakit.TextInput("title", "Title"),
		larakit.TextInput("rating", "Rating"), // tagged "-"
	)
	err := checkScreen(missing)
	if err == nil || !strings.Contains(err.Error(), `has no field for the form's field "rating"`) || !strings.Contains(err.Error(), "`json:\"rating\"`") {
		t.Fatalf("want an error about rating, got %v", err)
	}

	// A field tagged "-" takes nothing, and an untagged field takes its Go name only.
	untagged := larakit.For[app.Post]("posts", "Posts").Form(func(in struct{ Title string }, p *app.Post) {},
		larakit.TextInput("title", "Title"),
	)
	if err := checkScreen(untagged); err == nil || !strings.Contains(err.Error(), `"title"`) {
		t.Fatalf("want an error about title, got %v", err)
	}
}

func TestPageFormFieldsNeedAPlaceInTheInput(t *testing.T) {
	type shop struct {
		Name string `json:"name"`
	}
	page := larakit.NewPage("shop", "Shop").Form(larakit.NewPageForm(
		func(context.Context) (shop, error) { return shop{}, nil },
		func(context.Context, shop) (string, error) { return "Saved.", nil },
		larakit.TextInput("name", "Name"),
		larakit.TextInput("owner", "Owner"),
	))
	p := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, Pages: []*larakit.Page{page}}
	err := p.Check()
	if err == nil || !strings.Contains(err.Error(), `page shop: `) || !strings.Contains(err.Error(), `"owner"`) {
		t.Fatalf("want an error about owner, got %v", err)
	}
}
