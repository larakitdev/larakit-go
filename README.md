<img src="https://raw.githubusercontent.com/larakitdev/larakit/main/docs/images/icon.svg" alt="" width="64">

# Larakit for Go

Admin panels for [Laravel Go](https://laravel.com/go): tables, forms, actions, dashboards, roles, themes and plugins.
You describe the screens in Go; Larakit sends them as Inertia pages, and your application's React frontend draws
them with the `@larakit/react` package.

![A Larakit dashboard](https://raw.githubusercontent.com/larakitdev/larakit/main/docs/images/dashboard.png)

> Larakit is before 1.0. Until then, a minor version may change the API.

## Install

In a Laravel Go project:

```bash
npx larakit install
```

It adds this module and `@larakit/core` and `@larakit/react`, writes the panel to `admin/admin.go`, registers it,
adds the panel's pages to your frontend, builds and creates the first admin. Coming from 0.4, run
`npx larakit upgrade` instead.

## A panel

```go
// admin/admin.go
package admin

import (
	"context"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/action"
	"go.laravel.com/auth"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

// Panel is the admin panel at /admin.
func Panel() *larakit.Panel {
	return &larakit.Panel{
		Name: "Admin",
		Path: "/admin",
		// Only people who are logged in may enter.
		Access:  func(r *web.Request) bool { return auth.Check(r) },
		Auth:    larakit.Auth[models.User](),
		Screens: []larakit.Screen{Posts()},
		Dashboard: []*larakit.Widget{
			larakit.Stats("overview", "Overview", func(ctx context.Context) ([]larakit.Stat, error) {
				posts, err := model.Query[models.Post]().Count(ctx)
				return []larakit.Stat{{Label: "Posts", Value: posts, Icon: "file", Screen: "posts"}}, err
			}),
		},
	}
}

// Posts is the screen of blog posts: a table, a filter, a form and a button.
func Posts() *larakit.Resource[models.Post] {
	return larakit.For[models.Post]("posts", "Posts").Icon("file").GloballySearchable().
		Columns(
			larakit.TextColumn("title").Sortable().Searchable(),
			larakit.TextColumn("user.name").Label("Author"),
			larakit.TextColumn("status").Badge().Colors(map[string]string{"draft": "warning", "published": "success"}),
			larakit.TextColumn("created_at").Label("Created").DateTime().Sortable(),
		).
		DefaultSort("-created_at").
		Filters(
			larakit.SelectFilter[models.Post]("status", "Status",
				larakit.Choice{Value: "draft", Label: "Draft"}, larakit.Choice{Value: "published", Label: "Published"}),
		).
		Form(func(in models.PostInput, p *models.Post) { p.Title, p.Status, p.UserID = in.Title, in.Status, in.UserID },
			larakit.TextInput("title").Required(),
			larakit.Select("status").Choices(
				larakit.Choice{Value: "draft", Label: "Draft"},
				larakit.Choice{Value: "published", Label: "Published"},
			).Default("draft").Required(),
			larakit.SelectFrom[models.User]("user_id", "Author", "name", nil).Required(),
		).
		Actions(
			action.New("publish", "Publish", func(ctx context.Context, p *models.Post) (string, error) {
				p.Status = "published"
				return "Published.", model.Save(ctx, p)
			}).Icon("send").Authorize(func(_ context.Context, p *models.Post) bool { return p.Status == "draft" }),
		)
}
```

## More

The documentation is at [larakit.com/docs](https://larakit.com/docs): installation by hand, your first screen, forms,
actions, dashboards, roles, themes, layout parts, plugins and the command line.
[larakitdev/demo](https://github.com/larakitdev/demo) is a demo shop. Build with Go 1.27.4 or later, which fixes a
crash in `net/http` (GO-2026-6859).

MIT license. Laravel is a trademark of Laravel Holdings Inc. Larakit is an independent project.
