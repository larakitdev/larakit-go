// Package admin is the example in the README, so that it keeps working.
package admin

import (
	"context"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/action"
	"go.laravel.com/auth"
	"go.laravel.com/model"
	"go.laravel.com/web"

	models "github.com/larakitdev/larakit-go/internal/testapp/app"
)

func Panel() *larakit.Panel {
	return &larakit.Panel{
		Name:    "Admin",
		Path:    "/admin",
		Access:  func(r *web.Request) bool { return auth.Check(r) },
		Screens: []larakit.Screen{Posts()},
		Theme:   larakit.Theme{Preset: "ocean", Tokens: map[string]string{"primary": "#7c3aed"}},
		Layout:  larakit.Layout{Nav: "top", Form: "drawer", Groups: "collapsible"},
		Dashboard: []*larakit.Widget{
			larakit.Stats("overview", "Overview", func(ctx context.Context) ([]larakit.Stat, error) {
				posts, err := model.Query[models.Post]().Count(ctx)
				return []larakit.Stat{{Label: "Posts", Value: posts, Icon: "file", Screen: "posts"}}, err
			}).Wide(),
			larakit.BarChart("by-status", "Posts by status", func(ctx context.Context) ([]larakit.Point, error) {
				var points []larakit.Point
				for _, status := range []string{"draft", "published"} {
					n, err := model.Query[models.Post]().WhereEq("status", status).Count(ctx)
					if err != nil {
						return nil, err
					}
					points = append(points, larakit.Point{Label: status, Value: float64(n), Href: "posts?filter.status=" + status})
				}
				return points, nil
			}),
			larakit.List("latest", "Latest posts", 5, func(_ context.Context, q *model.Builder[models.Post]) *model.Builder[models.Post] {
				return q.OrderByDesc("created_at")
			}, larakit.Text("title", "Title")).Screen("posts").Link("View all", "posts"),
		},
	}
}

func Posts() *larakit.Resource[models.Post] {
	return larakit.For[models.Post]("posts", "Posts").Icon("file").GloballySearchable().
		Columns(
			larakit.Text("title", "Title").Sortable().Searchable(),
			larakit.Text("user.name", "Author"),
			larakit.Badge("status", "Status").Colors(map[string]string{"draft": "warning", "published": "success"}),
			larakit.Text("created_at", "Created").DateTime().Sortable(),
		).
		DefaultSort("-created_at").
		Filters(
			larakit.SelectFilter[models.Post]("status", "Status",
				larakit.Choice{Value: "draft", Label: "Draft"}, larakit.Choice{Value: "published", Label: "Published"}),
			larakit.DateFilter[models.Post]("created_at", "Created"),
		).
		Form(func(in models.PostInput, p *models.Post) { p.Title, p.Status = in.Title, in.Status },
			larakit.TextInput("title", "Title").Required(),
			larakit.Select("status", "Status", "draft", "published").Default("draft").Required(),
		).
		Actions(
			action.New("publish", "Publish", func(ctx context.Context, p *models.Post) (string, error) {
				p.Status = "published"
				return "Published.", model.Save(ctx, p)
			}).Icon("send").Authorize(func(_ context.Context, p *models.Post) bool { return p.Status == "draft" }),
		)
}
