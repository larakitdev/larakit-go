package larakit_test

import (
	"context"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/action"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	"go.laravel.com/web"
)

func TestExtendedTonesButtonsAndVariants(t *testing.T) {
	p := larakit.For[app.Post]("posts", "Posts").
		Columns(
			larakit.Text("title", "Title"),
			larakit.Badge("status", "Status").Colors(map[string]string{
				"a": "indigo", "b": "purple", "c": "rose", "d": "orange", "e": "teal", "f": "cyan",
			}),
		).
		Actions(
			action.New("publish", "Publish", func(context.Context, *app.Post) (string, error) { return "", nil }).
				Color("indigo").Solid().Size("sm"),
			action.New("archive", "Archive", func(context.Context, *app.Post) (string, error) { return "", nil }).
				Color("teal").Outline().Size("xs"),
		).
		BulkActions(
			action.NewBulk("tag", "Tag", func(context.Context, []*app.Post) (string, error) { return "", nil }).
				Color("purple").Soft().Size("lg"),
		).
		ViewButton(larakit.Button{Color: "cyan", Variant: "ghost", Size: "sm"}).
		EditButton(larakit.Button{Color: "rose", Variant: "link", Size: "xs"}).
		Form(func(in struct {
			Status string `json:"status"`
		}, m *app.Post) {
			m.Status = in.Status
		},
			larakit.ToggleButtons("status", "Status").
				Choices(larakit.Choice{Value: "a", Label: "A"}, larakit.Choice{Value: "b", Label: "B"}).
				Colors(map[string]string{"a": "indigo", "b": "rose"}).
				Solid().Size("md"),
		)
	panel := &larakit.Panel{
		Path:    "/admin",
		Access:  func(*web.Request) bool { return true },
		Screens: []larakit.Screen{p},
		Theme: larakit.Theme{
			Tokens: map[string]string{
				"surface-2":  "#f0f0f0",
				"ring":       "#6366f1",
				"btn-radius": "9999px",
				"font-mono":  "monospace",
			},
		},
	}
	if err := panel.Check(); err != nil {
		t.Fatalf("unexpected Check error: %v", err)
	}
}

func TestButtonAndToggleValidationErrors(t *testing.T) {
	badPanels := map[string]larakit.Panel{
		"bad action variant": {Screens: []larakit.Screen{
			larakit.For[app.Post]("posts", "Posts").Actions(
				action.New("x", "X", func(context.Context, *app.Post) (string, error) { return "", nil }).Variant("3d"),
			),
		}},
		"bad action size": {Screens: []larakit.Screen{
			larakit.For[app.Post]("posts", "Posts").Actions(
				action.New("x", "X", func(context.Context, *app.Post) (string, error) { return "", nil }).Size("xxl"),
			),
		}},
		"bad row button variant": {Screens: []larakit.Screen{
			larakit.For[app.Post]("posts", "Posts").ViewButton(larakit.Button{Variant: "neon"}),
		}},
		"bad row button size": {Screens: []larakit.Screen{
			larakit.For[app.Post]("posts", "Posts").EditButton(larakit.Button{Size: "huge"}),
		}},
		"toggle variant on text": {Screens: []larakit.Screen{
			larakit.For[app.Post]("posts", "Posts").Form(func(in struct {
				Title string `json:"title"`
			}, _ *app.Post) {
			},
				larakit.TextInput("title", "Title").Variant("solid"),
			),
		}},
		"bad toggle variant": {Screens: []larakit.Screen{
			larakit.For[app.Post]("posts", "Posts").Form(func(in struct {
				Status string `json:"status"`
			}, _ *app.Post) {
			},
				larakit.ToggleButtons("status", "Status").Choices(larakit.Choice{Value: "a", Label: "A"}).Variant("ghost"),
			),
		}},
		"bad toggle size": {Screens: []larakit.Screen{
			larakit.For[app.Post]("posts", "Posts").Form(func(in struct {
				Status string `json:"status"`
			}, _ *app.Post) {
			},
				larakit.ToggleButtons("status", "Status").Choices(larakit.Choice{Value: "a", Label: "A"}).Size("xxl"),
			),
		}},
	}
	for name, pan := range badPanels {
		pan.Path = "/admin"
		if err := pan.Check(); err == nil {
			t.Errorf("%s: expected error, got nil", name)
		}
	}
}

func TestExtendedReplaceablePartsAccepted(t *testing.T) {
	allParts := []string{
		"nav", "topbar", "header", "breadcrumb",
		"table", "cell", "badge", "empty", "pagination", "filters",
		"form", "field", "button", "section", "tabs", "modal",
		"dashboard", "widget", "stat", "toast", "loading",
	}
	manifest := `{"id":"custom","name":"Custom","version":"1.0.0","protocol":1,"languages":["go"],"ui":"ui","replaces":["` + strings.Join(allParts, `","`) + `"]}`
	p := &larakit.Plugin{
		Manifest: []byte(manifest),
	}
	if err := p.Check(); err != nil {
		t.Fatalf("expected all 21 replaceable parts to pass Check, got: %v", err)
	}
}
