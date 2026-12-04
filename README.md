<img src="https://raw.githubusercontent.com/larakitdev/larakit/main/docs/images/icon.svg" alt="" width="64">

# Larakit for Go

Admin panels for [Laravel Go](https://laravel.com/go): tables, forms, actions, dashboards, themes, plugins and
roles, with a polished React UI built into the package. Your project needs no Node and no build step.

![A Larakit dashboard](https://raw.githubusercontent.com/larakitdev/larakit/main/docs/images/dashboard.png)

> Larakit is in beta. Until 1.0, a minor version may change the API.

## Install

```bash
npx larakit install
```

The command writes the panel to `admin/admin.go` and registers it in your application. Then `go mod tidy`
fetches this module. The command shows every change and asks first. To do it by hand,
`go get github.com/larakitdev/larakit-go@v0.1.0-beta.2`, then:

```go
func Panel() *larakit.Panel {
	return &larakit.Panel{
		Name: "Admin",
		Path: "/admin",
		// Only people who are logged in may enter.
		Access:  func(r *web.Request) bool { return auth.Check(r) },
		Screens: []larakit.Screen{Posts()},
	}
}
```

and add `admin.Panel()` to `Packages` in your `laravel.Options`. A panel without `Access` refuses to start,
so it is never open by accident.

## A screen

```go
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
```

`PostInput` is your validated input, with a `Rules()` method. Relations such as `user.name` are loaded up front,
so a page of records takes the same few queries however many rows it has.

## A dashboard

```go
Dashboard: []*larakit.Widget{
	larakit.Stats("overview", "Overview", func(ctx context.Context) ([]larakit.Stat, error) {
		posts, err := model.Query[models.Post]().Count(ctx)
		return []larakit.Stat{{Label: "Posts", Value: posts, Icon: "file", Screen: "posts"}}, err
	}).Wide(),
	larakit.List("latest", "Latest posts", 5, func(_ context.Context, q *model.Builder[models.Post]) *model.Builder[models.Post] {
		return q.OrderByDesc("created_at")
	}, larakit.Text("title", "Title")).Screen("posts").Link("View all", "posts"),
},
```

There are also `BarChart`, `LineChart`, `ColumnChart`, `DoughnutChart` and series of up to four values.
`Dates: 30` on the panel adds a date filter, which widgets read with `larakit.Dates(ctx)`.

## More

The [Larakit repository](https://github.com/larakitdev/larakit) has the full tour: themes and layouts,
permissions and roles, plugins and large tables. [larakitdev/demo](https://github.com/larakitdev/demo) is a full
demo shop. Build with Go 1.27.4 or later, which fixes a
crash in `net/http` (GO-2026-6859).

MIT license. Laravel is a trademark of Laravel Holdings Inc. Larakit is an independent project.
