// Package app is the application the tests run against: every feature, with the example plugin. It is open to everyone, so run it only on your own machine.
package app

import (
	"cmp"
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/action"
	"github.com/larakitdev/larakit-go/internal/testapp/stars"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/db/mysql"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/model"
	"go.laravel.com/schema"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

type User struct {
	ID   int64
	Name string
}

type Post struct {
	ID         int64
	UserID     int64
	Title      string
	Status     string
	Note       string
	Group      string
	Rating     string
	Category   string
	Tags       *db.JSON[[]string]
	Credits    *db.JSON[[]Credit]
	Featured   bool
	Priority   int64
	Visibility string
	Layout     string
	PublishOn  *date.Date
	RemindAt   *time.Time
	Code       string
	Internal   string
	Cover      string
	CreatedAt  time.Time
	UpdatedAt  time.Time

	User   *User   `model:"belongs_to"`
	Topics []Topic `model:"belongs_to_many"`
}

// Credit is a row of the credits that a post lists, each with an author, a topic and a role.
type Credit struct {
	UserID  *int64 `json:"user_id"`
	TopicID *int64 `json:"topic_id"`
	Role    string `json:"role"`
}

type Topic struct {
	ID   int64
	Name string
}

type TopicInput struct {
	Name string `json:"name"`
}

func (f *TopicInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Name, rule.Required, rule.Max(40), rule.Unique("topics", "name")))
}

// UserInput is what the users screen saves.
type UserInput struct {
	Name string `json:"name"`
}

func (f *UserInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Name, rule.Required, rule.Max(40)))
}

// NoteInput is what the note actions ask for.
type NoteInput struct {
	Text string `json:"text"`
}

func (f *NoteInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Text, rule.Required, rule.Max(200)))
}

func addTopic(ctx context.Context, in TopicInput) (larakit.Choice, error) {
	t := Topic{Name: in.Name}
	err := model.Create(ctx, &t)
	return larakit.Choice{Value: t.ID, Label: t.Name}, err
}

func addUser(ctx context.Context, in TopicInput) (larakit.Choice, error) {
	u := User{Name: in.Name}
	err := model.Create(ctx, &u)
	return larakit.Choice{Value: u.ID, Label: u.Name}, err
}

type PostInput struct {
	Title      string     `json:"title"`
	UserID     *int64     `json:"user_id"`
	Status     string     `json:"status"`
	Category   string     `json:"category"`
	Tags       []string   `json:"tags"`
	Credits    []Credit   `json:"credits"`
	Topics     []int64    `json:"topics"`
	Note       string     `json:"note"`
	Rating     string     `json:"rating"`
	Featured   bool       `json:"featured"`
	Priority   int64      `json:"priority"`
	Visibility string     `json:"visibility"`
	Layout     string     `json:"layout"`
	PublishOn  *date.Date `json:"publish_on"`
	RemindAt   *time.Time `json:"remind_at"`
	Code       string     `json:"code"`
	Internal   string     `json:"internal"`
	Pass       string     `json:"pass"`
	Cover      string     `json:"cover"`
}

func (f *PostInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Required, rule.Max(120)),
		rule.Field(&f.Status, rule.Required, rule.In("draft", "published")),
		rule.Field(&f.UserID, rule.Exists("users", "id")),
		rule.Field(&f.Category, rule.In("guide", "story", "fix", "feature")),
		rule.Field(&f.Tags, rule.Max(3), rule.Each(rule.In(tags...))),
		rule.Field(&f.Topics, rule.Max(5), rule.Each(rule.Exists("topics", "id"))),
		rule.Field(&f.Note, rule.Max(500)),
		rule.Field(&f.Priority, rule.Between(0, 10)),
		rule.Field(&f.Visibility, rule.In("everyone", "members", "nobody")),
		rule.Field(&f.Layout, rule.In("narrow", "wide")),
		rule.Field(&f.Code, rule.Max(20)),
		rule.Field(&f.Internal, rule.Max(20)),
		rule.Field(&f.Cover, rule.Max(255)),
		rule.Field(&f.Pass, rule.Min(8)),
		rule.Field(&f.Rating, rule.In("0", "1", "2", "3", "4", "5")),
	)
}

var tags = []string{"go", "rust", "php", "design", "speed", "security"}

func tagChoices() []larakit.Choice {
	var list []larakit.Choice
	for _, t := range tags {
		list = append(list, larakit.Choice{Value: t, Label: t})
	}
	return list
}

func fill(in PostInput, p *Post) {
	if p.UserID == 0 {
		p.UserID, p.Group, p.Rating = 1, "news", "0"
	}
	if in.UserID != nil {
		p.UserID = *in.UserID
	}
	p.Featured, p.Priority, p.PublishOn, p.RemindAt = in.Featured, in.Priority, in.PublishOn, in.RemindAt
	p.Visibility = cmp.Or(in.Visibility, p.Visibility, "everyone")
	p.Layout = cmp.Or(in.Layout, p.Layout, "narrow")
	p.Code, p.Internal, p.Cover = in.Code, in.Internal, in.Cover
	if in.Rating != "" {
		p.Rating = in.Rating
	}
	p.Title, p.Status, p.Note = in.Title, in.Status, in.Note
	list := db.NewJSON(append([]string{}, in.Tags...))
	p.Category, p.Tags = in.Category, &list
	credits := db.NewJSON(append([]Credit{}, in.Credits...))
	p.Credits = &credits
	p.Topics = larakit.Related[Topic](in.Topics)
}

func Posts() *larakit.Resource[Post] {
	return larakit.For[Post]("posts", "Posts").Icon("file").Group("Content").
		NavigationBadge(func(ctx context.Context) (int, error) {
			return model.Query[Post]().Where("status", "=", "draft").Count(ctx)
		}).
		Columns(
			larakit.Text("title", "Title").Sortable().Searchable(),
			larakit.Text("user.name", "Author").Sortable().Searchable(),
			larakit.Badge("status", "Status").Sortable().Colors(map[string]string{"draft": "warning", "published": "success"}),
			larakit.Text("group", "Group").Sortable().Searchable().Toggleable(),
			larakit.Custom("stars/stars", "rating", "Rating").Props(map[string]any{"max": 5}).Sortable(),
			larakit.Text("created_at", "Created").DateTime().NoWrap().Hidden(),
			larakit.Text("category", "Category").Placeholder("None").Description("note").Hidden(),
			larakit.Text("internal", "Internal").Hidden(),
			larakit.Image("cover", "Cover").Toggleable(),
		).
		Viewable().
		Pages(larakit.EditPage[Post]("posts/Edit").Load(func(context.Context, *Post) (map[string]any, error) {
			return map[string]any{"words": 3}, nil
		})).
		Form(fill, larakit.Tabs(larakit.Tab("Post",
			larakit.TextInput("title", "Title"),
			larakit.SelectFrom[User]("user_id", "Author", "name", nil).Default("1").
				Creating(addUser, larakit.TextInput("name", "Name")).
				AllowCreating(func(context.Context) bool { return false }),
			larakit.Select("status", "Status").Choices(
				larakit.Choice{Value: "draft", Label: "Draft", Description: "Only you can see it"},
				larakit.Choice{Value: "published", Label: "Published", Description: "Everyone can read it"},
				larakit.Choice{Value: "archived", Label: "Archived", Description: "Not possible yet", Disabled: true},
			).Default("draft"),
			larakit.Select("category", "Category").Choices(
				larakit.Choice{Value: "guide", Label: "Guide", Group: "Articles"},
				larakit.Choice{Value: "story", Label: "Story", Group: "Articles"},
				larakit.Choice{Value: "fix", Label: "Bug fix", Group: "Releases"},
				larakit.Choice{Value: "feature", Label: "New feature", Group: "Releases"},
			).Searchable().Clearable().Placeholder("No category"),
			larakit.Select("tags").Choices(tagChoices()...).Multiple().Searchable().MaxItems(3),
			larakit.SelectMany[Topic]("topics", "Topics", "name", nil).MaxItems(5).
				Creating(addTopic, larakit.TextInput("name", "Name")),
			larakit.Textarea("note", "Publishing note").VisibleWhen("status", "published"),
			larakit.CustomField("stars/stars", "rating", "Rating").Props(map[string]any{"max": 5}),
			larakit.FileUpload("cover", "Cover").Image().MaxSize(2048),
			larakit.Repeater("credits", "",
				larakit.SelectFrom[User]("user_id", "", "name", nil),
				larakit.SelectFrom[Topic]("topic_id", "", "name", nil).Creating(addTopic, larakit.TextInput("name", "Name")),
				larakit.TextInput("role")),
		), larakit.Tab("Publishing",
			larakit.Section("Publishing",
				larakit.Toggle("featured", "Featured").OnColor("success").Helper("Shown first on the home page."),
				larakit.TextInput("priority", "Priority").Integer().Min(0).Max(10).Suffix("of 10").Default(0).VisibleWhen("featured", "true"),
				larakit.Radio("visibility", "Visible to").Choices(
					larakit.Choice{Value: "everyone", Label: "Everyone", Description: "Also without an account"},
					larakit.Choice{Value: "members", Label: "Members"},
					larakit.Choice{Value: "nobody", Label: "Nobody", Disabled: true},
				).Default("everyone"),
				larakit.ToggleButtons("layout", "Layout", "narrow", "wide").Grouped().Colors(map[string]string{"wide": "info"}).Default("narrow"),
				larakit.DatePicker("publish_on", "Publish on").RequiredWhen("featured", "true"),
				larakit.DateTimePicker("remind_at", "Remind at").Hint("Your time"),
				larakit.TextInput("code", "Code").Mask("aa-999").Copyable().Placeholder("AB-123").DisabledOn(larakit.Edit),
				larakit.TextInput("pass", "Password").Password().Revealable().SpanFull(),
				larakit.TextInput("internal", "Internal").Default("kept").AllowSee(func(context.Context) bool { return false }),
			).Description("When and to whom the post is shown").Columns(2).Collapsible().SpanFull(),
		))).
		Filters(
			larakit.SelectFilter[Post]("status", "Status", larakit.Choice{Value: "draft", Label: "Draft"}, larakit.Choice{Value: "published", Label: "Published"}),
			larakit.SelectFilter[Post]("rating", "Rating", larakit.Choice{Value: "0", Label: "None"}, larakit.Choice{Value: "4", Label: "4 stars"}, larakit.Choice{Value: "5", Label: "5 stars"}).Multiple(),
			larakit.SelectFilterFrom[Post, User]("author", "Author", "name", nil).Column("user_id"),
			larakit.DateFilter[Post]("created_at", "Created"),
			larakit.EmptyFilter[Post]("tags", "Tags").Labels("With tags", "Without tags"),
			larakit.ToggleFilter[Post]("release", "Releases only", func(_ context.Context, q *model.Builder[Post]) *model.Builder[Post] {
				// The "or" shows that a filter stays apart from the others.
				return q.WhereEq("group", "release").OrWhereEq("group", "hotfix")
			}),
		).
		PerPage(10, 25, 50).DefaultPerPage(25).
		Empty("No posts found", "Try another search or fewer filters.").
		Deletable().AllowDelete(mayDelete).
		Actions(larakit.Ask("note", "Note", func(_ context.Context, p *Post, in NoteInput) (string, error) {
			// A note that fails, for the error pages (conformance/errors.json).
			if in.Text == "boom" {
				return "", errors.New("the note failed")
			}
			return "Noted on " + p.Title + ": " + in.Text, nil
		}, larakit.Textarea("text", "Note").Required()).Icon("edit")).
		HeaderActions(larakit.HeaderAsk("hello", "Say hello", func(_ context.Context, in NoteInput) (string, error) {
			return "Hello, " + in.Text + ".", nil
		}, larakit.TextInput("text", "Name").Required()).Icon("help")).
		RecordPages(history()).
		BulkActions(
			action.NewBulk("publish", "Publish", func(ctx context.Context, posts []*Post) (string, error) {
				for _, p := range posts {
					p.Status = "published"
					if err := model.Save(ctx, p); err != nil {
						return "", err
					}
				}
				return fmt.Sprintf("%d published.", len(posts)), nil
			}),
		).
		// A post titled "Hidden" is kept from everyone, to show a rule for one record.
		AllowViewRecord(func(_ context.Context, p *Post) bool { return p.Title != "Hidden" }).
		// The tests stand in for a signed-in author with a header, to show a query for each visitor.
		Query(func(ctx context.Context, q *model.Builder[Post]) *model.Builder[Post] {
			if id, ok := ctx.Value(authorKey{}).(string); ok {
				return q.WhereEq("user_id", id)
			}
			return q
		})
}

type authorKey struct{}

// onlyAuthor keeps the author of X-Only-Author with the request, as signing in would.
func onlyAuthor(r *web.Request, next web.Next) *web.Response {
	if id := r.Header.Get("X-Only-Author"); id != "" {
		r = r.WithContext(context.WithValue(r.Context(), authorKey{}, id))
	}
	return next(r)
}

// Topics is only for admins. The demo has none, so nobody sees the screen.
func Topics() *larakit.Resource[Topic] {
	return larakit.For[Topic]("topics", "Topics").
		Columns(larakit.Text("name", "Name")).
		AllowView(func(context.Context) bool { return false })
}

// Users is a screen of people with their roles. Tests add it when roles are on.
func Users() *larakit.Resource[User] {
	return larakit.For[User]("users", "Users").
		Columns(larakit.Text("name", "Name")).
		Form(func(in UserInput, u *User) { u.Name = in.Name }, larakit.TextInput("name", "Name"), larakit.RolesField("Roles"))
}

func mayDelete(_ context.Context, p *Post) bool { return p.ID != 1 }

func average(ctx context.Context) (float64, error) {
	posts, err := model.Query[Post]().Get(ctx)
	sum := 0
	for _, p := range posts {
		n, _ := strconv.Atoi(p.Rating)
		sum += n
	}
	return float64(sum) / float64(max(len(posts), 1)), err
}

// perDay counts new posts for each day.
func perDay(ctx context.Context, dates larakit.DateRange) ([]float64, error) {
	values := make([]float64, len(dates.Days()))
	posts, err := model.Query[Post]().Where("created_at", ">=", dates.From).Where("created_at", "<", dates.Until).Get(ctx)
	for _, p := range posts {
		values[int(p.CreatedAt.Sub(dates.From)/(24*time.Hour))]++
	}
	return values, err
}

// reports is a page of the panel with a widget and buttons, and one of each that nobody sees.
func reports() *larakit.Page {
	never := func(context.Context) bool { return false }
	return larakit.NewPage("reports", "Reports").Icon("chart").Group("Content").
		Description("How the blog is doing.").
		Widgets(
			larakit.Stats("totals", "Totals", func(ctx context.Context) ([]larakit.Stat, error) {
				all, err := model.Query[Post]().Count(ctx)
				return []larakit.Stat{{Label: "Posts", Value: all}}, err
			}),
			larakit.Stats("secret", "Secret", func(context.Context) ([]larakit.Stat, error) { return nil, nil }).Allow(never),
			larakit.ComponentWidget("visits", "Visits", "widgets/Visits", func(context.Context) (map[string]any, error) {
				return map[string]any{"today": 12}, nil
			}).Wide(),
		).
		Actions(
			larakit.HeaderAsk("export", "Export", func(_ context.Context, in NoteInput) (string, error) {
				return "Exported " + in.Text + ".", nil
			}, larakit.TextInput("text", "File name").Required()).Icon("download"),
			larakit.HeaderAction("hidden", "Hidden", func(context.Context) (string, error) { return "", nil }).
				Authorize(func(context.Context, *larakit.None) bool { return false }),
		)
}

// greeting is a page that the application's own component draws, with what Load answers, a button and calls
// that the component runs, and one call that nobody may run.
func greeting() *larakit.Page {
	return larakit.NewPage("greeting", "Greeting").Icon("file").Component("pages/Greeting").
		Load(func(context.Context) (map[string]any, error) {
			return map[string]any{"message": "Hello from the server"}, nil
		}).
		Actions(larakit.HeaderAction("wave", "Wave", func(context.Context) (string, error) { return "Waved.", nil })).
		Calls(
			larakit.Call("greet", "Greet", func(_ context.Context, in NoteInput) (string, error) {
				return "Hello, " + in.Text + ".", nil
			}),
			larakit.Call("never", "Never", func(context.Context, NoteInput) (string, error) { return "", nil }).
				Authorize(func(context.Context, *larakit.None) bool { return false }),
		)
}

// history is a page of each post, whose widget and button read the post.
func history() *larakit.Page {
	return larakit.NewPage("history", "History").Icon("clock").Description("What happened to the post.").
		Widgets(larakit.Stats("about", "About", func(ctx context.Context) ([]larakit.Stat, error) {
			p := larakit.Record[Post](ctx)
			return []larakit.Stat{{Label: "Title", Value: p.Title}, {Label: "Status", Value: p.Status}}, nil
		})).
		Actions(larakit.HeaderAction("look", "Look", func(ctx context.Context) (string, error) {
			return "Looked at " + larakit.Record[Post](ctx).Title + ".", nil
		}))
}

// SettingsInput is the form of the settings page.
type SettingsInput struct {
	Name  string      `json:"name"`
	Open  bool        `json:"open"`
	About string      `json:"about"`
	Links []LinkInput `json:"links"`
}

func (f *SettingsInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Name, rule.Required, rule.Max(50)))
}

// LinkInput is a row of the settings page's links. Its error names it by the field's label.
type LinkInput struct {
	Title   string `json:"title"`
	Address string `json:"address"`
}

func (f *LinkInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Title, rule.Required))
}

// The settings are kept in memory: the test application has no table for them.
var (
	kept     = SettingsInput{Name: "Blog", Open: true}
	keptLock sync.Mutex
)

// settings is a page of the panel with a form.
func settings() *larakit.Page {
	load := func(context.Context) (SettingsInput, error) {
		keptLock.Lock()
		defer keptLock.Unlock()
		return kept, nil
	}
	save := func(_ context.Context, in SettingsInput) (string, error) {
		keptLock.Lock()
		defer keptLock.Unlock()
		kept = in
		return "Saved.", nil
	}
	return larakit.NewPage("settings", "Settings").Icon("gear").
		Form(larakit.NewPageForm(load, save,
			larakit.Section("General",
				larakit.TextInput("name", "Blog name").Required(),
				larakit.Toggle("open", "Open"),
			).Columns(2),
			larakit.RichEditor("about", "About"),
			larakit.Repeater("links", "Links", larakit.TextInput("title", "Link text").Required(), larakit.TextInput("address", "Address")),
		))
}

func dashboard() []*larakit.Widget {
	count := func(ctx context.Context, status string) (int, error) {
		return model.Query[Post]().Where("status", "=", status).Count(ctx)
	}
	return []*larakit.Widget{
		larakit.Stats("overview", "Overview", func(ctx context.Context) ([]larakit.Stat, error) {
			all, err := model.Query[Post]().Count(ctx)
			if err != nil {
				return nil, err
			}
			published, err := count(ctx, "published")
			if err != nil {
				return nil, err
			}
			return []larakit.Stat{
				{Label: "Posts", Value: all, Screen: "posts"},
				{Label: "Drafts", Value: all - published},
				{Label: "Share", Value: fmt.Sprintf("%d%%", published*100/max(all, 1)), Note: "published"},
			}, nil
		}).Wide().Poll(30 * time.Second),
		larakit.BarChart("by-status", "Posts by status", func(ctx context.Context) ([]larakit.Point, error) {
			var points []larakit.Point
			for _, status := range []string{"draft", "published"} {
				n, err := count(ctx, status)
				if err != nil {
					return nil, err
				}
				points = append(points, larakit.Point{Label: status, Value: float64(n)})
			}
			return points, nil
		}),
		larakit.LineChart("per-day", "New posts per day", func(ctx context.Context) ([]larakit.Point, error) {
			dates := larakit.Dates(ctx)
			values, err := perDay(ctx, dates)
			var points []larakit.Point
			for i, day := range dates.Days() {
				points = append(points, larakit.Point{Label: day.Format("Jan 2"), Value: values[i]})
			}
			return points, err
		}),
		larakit.LineSeries("trend", "New posts, this and the previous period", func(ctx context.Context) ([]string, []larakit.Series, error) {
			dates := larakit.Dates(ctx)
			var labels []string
			for _, day := range dates.Days() {
				labels = append(labels, day.Format("Jan 2"))
			}
			now, err := perDay(ctx, dates)
			if err != nil {
				return nil, nil, err
			}
			before, err := perDay(ctx, dates.Previous())
			return labels, []larakit.Series{{Label: "This period", Values: now}, {Label: "Previous", Values: before}}, err
		}),
		larakit.BarSeries("by-author", "Posts by author", func(ctx context.Context) ([]string, []larakit.Series, error) {
			users, err := model.Query[User]().OrderBy("id").Get(ctx)
			if err != nil {
				return nil, nil, err
			}
			dates := larakit.Dates(ctx)
			posts, err := model.Query[Post]().Where("created_at", ">=", dates.From).Where("created_at", "<", dates.Until).Get(ctx)
			if err != nil {
				return nil, nil, err
			}
			var labels []string
			series := []larakit.Series{{Label: "draft"}, {Label: "published"}}
			for _, u := range users {
				if !slices.ContainsFunc(posts, func(p Post) bool { return p.UserID == u.ID }) {
					continue
				}
				labels = append(labels, u.Name)
				for i := range series {
					n := 0.0
					for _, p := range posts {
						if p.UserID == u.ID && p.Status == series[i].Label {
							n++
						}
					}
					series[i].Values = append(series[i].Values, n)
				}
			}
			return labels, series, nil
		}),
		larakit.List("latest", "Latest posts", 5, func(_ context.Context, q *model.Builder[Post]) *model.Builder[Post] {
			return q.OrderByDesc("id")
		}, larakit.Text("title", "Title"), larakit.Text("user.name", "Author"), larakit.Badge("status", "Status"),
			// Its label is made from the key, and lang/tr.json says it in Turkish; labels.title is not used for the
			// title column, whose label is written.
			larakit.TextColumn("category")).Wide(),
		larakit.Stats("secret", "Secret", func(context.Context) ([]larakit.Stat, error) { return nil, nil }).
			Allow(func(context.Context) bool { return false }),
	}
}

var Migrations = []db.Migration{
	{Name: "2026_12_03_000001_create_demo_tables", Run: func(ctx context.Context) error {
		if err := schema.Create(ctx, "users", func(t *schema.Blueprint) { t.ID(); t.String("name") }); err != nil {
			return err
		}
		return schema.Create(ctx, "posts", func(t *schema.Blueprint) {
			t.ID()
			t.ForeignID("user_id")
			t.String("title")
			t.String("status")
			t.Text("note")
			t.Timestamps()
		})
	}},
	{Name: "2026_12_03_000002_fill_demo_tables", Run: func(ctx context.Context) error {
		if err := model.Create(ctx, &User{Name: "Ada"}); err != nil {
			return err
		}
		for i := 1; i <= 30; i++ {
			status := "published"
			if i%2 == 1 {
				status = "draft"
			}
			now := time.Now().UTC()
			if err := db.Table("posts").Insert(ctx, db.Values{
				"user_id": 1, "title": fmt.Sprintf("Post %02d", i), "status": status, "note": "", "created_at": now, "updated_at": now,
			}); err != nil {
				return err
			}
		}
		return nil
	}},
	{Name: "2026_12_03_000003_add_groups", Run: func(ctx context.Context) error {
		if err := schema.Alter(ctx, "posts", func(t *schema.Blueprint) { t.String("group").Default("news") }); err != nil {
			return err
		}
		linus := User{Name: "Linus"}
		if err := model.Create(ctx, &linus); err != nil {
			return err
		}
		_, err := db.Table("posts").Where("title", "=", "Post 30").Update(ctx, db.Values{"group": "release", "user_id": linus.ID})
		return err
	}},
	{Name: "2026_12_03_000004_add_ratings", Run: func(ctx context.Context) error {
		if err := schema.Alter(ctx, "posts", func(t *schema.Blueprint) { t.String("rating").Default("0") }); err != nil {
			return err
		}
		_, err := db.Table("posts").Where("status", "=", "published").Update(ctx, db.Values{"rating": "4"})
		return err
	}},
	{Name: "2026_12_03_000005_add_choices", Run: func(ctx context.Context) error {
		if err := schema.Alter(ctx, "posts", func(t *schema.Blueprint) {
			t.String("category").Default("")
			t.JSON("tags").Nullable()
		}); err != nil {
			return err
		}
		for i := 1; i <= 60; i++ {
			if err := model.Create(ctx, &User{Name: fmt.Sprintf("Işıl %02d", i)}); err != nil {
				return err
			}
		}
		return nil
	}},
	{Name: "2026_12_03_000006_add_topics", Run: func(ctx context.Context) error {
		if err := schema.Create(ctx, "topics", func(t *schema.Blueprint) { t.ID(); t.String("name") }); err != nil {
			return err
		}
		if err := schema.Create(ctx, "post_topic", func(t *schema.Blueprint) {
			t.ForeignID("post_id")
			t.ForeignID("topic_id")
			t.Unique("post_id", "topic_id")
		}); err != nil {
			return err
		}
		for _, name := range []string{"Databases", "Design", "Releases"} {
			if err := model.Create(ctx, &Topic{Name: name}); err != nil {
				return err
			}
		}
		return nil
	}},
	{Name: "2026_12_03_000007_add_publishing", Run: func(ctx context.Context) error {
		return schema.Alter(ctx, "posts", func(t *schema.Blueprint) {
			t.Boolean("featured").Default(false)
			t.BigInteger("priority").Default(0)
			t.String("visibility").Default("everyone")
			t.String("layout").Default("narrow")
			t.Date("publish_on").Nullable()
			t.Timestamp("remind_at").Nullable()
			t.String("code").Default("")
			t.String("internal").Default("kept")
		})
	}},
	{Name: "2026_12_04_000008_add_covers", Run: func(ctx context.Context) error {
		return schema.Alter(ctx, "posts", func(t *schema.Blueprint) { t.String("cover").Default("") })
	}},
	{Name: "2026_12_18_000009_add_credits", Run: func(ctx context.Context) error {
		if err := schema.Alter(ctx, "posts", func(t *schema.Blueprint) { t.JSON("credits").Default("[]") }); err != nil {
			return err
		}
		credits := db.NewJSON([]Credit{{UserID: new(int64(2)), TopicID: new(int64(1)), Role: "editor"}})
		_, err := db.Table("posts").Where("id", "=", 2).Update(ctx, db.Values{"credits": credits})
		return err
	}},
}

// lang holds language files, the same as rust/tests/testapp/lang: tr.json changes a Turkish
// string and tlh.json is a language Larakit doesn't ship.
//
//go:embed lang
var lang embed.FS

func langFiles() fs.FS {
	sub, err := fs.Sub(lang, "lang")
	if err != nil {
		panic(err)
	}
	return sub
}

func Options() laravel.Options {
	return laravel.Options{
		Drivers:    []db.Driver{sqlite.Driver, postgres.Driver, mysql.Driver},
		Migrations: Migrations,
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.Web.Append(web.MiddlewareFunc(onlyAuthor))
		},
		Packages: []laravel.Package{&larakit.Panel{
			Name: "Larakit", Path: "/admin",
			Access:    func(*web.Request) bool { return true },
			Plugins:   []*larakit.Plugin{stars.Plugin(average)},
			Screens:   []larakit.Screen{Posts(), Topics()},
			Dashboard: dashboard(),
			Pages:     []*larakit.Page{reports(), settings(), greeting()},
			Dates:     7,
			// Tests pick the language with a header; a real app reads the user or session.
			LocaleOf:     func(r *web.Request) string { return r.Header.Get("X-Lang") },
			Translations: map[string]map[string]string{"tr": {"form.save": "Kaydet!", "labels.title": "Başlık"}},
			LangFS:       langFiles(),
			User: func(*web.Request) *larakit.Visitor {
				return &larakit.Visitor{Name: "Ada Lovelace", Detail: "ada@example.com"}
			},
			UserMenu: []larakit.Link{
				{Label: "Website", Href: "https://larakit.com", Icon: "globe"},
				{Label: "Say thanks", Href: "/admin/api/plugins/stars/thanks", Icon: "heart", Post: true},
				{Label: "Secret", Href: "/secret", Allow: func(context.Context) bool { return false }},
			},
			Links:         []larakit.Link{{Label: "Help", Href: "https://larakit.com", Icon: "help"}},
			Notifications: notifications(),

			Theme:  theme(),
			Layout: larakit.Layout{Nav: os.Getenv("LARAKIT_NAV"), Topbar: os.Getenv("LARAKIT_TOPBAR"), Width: os.Getenv("LARAKIT_WIDTH"), Form: os.Getenv("LARAKIT_FORM")},
		}},
	}
}

// notifications keeps two lines in memory, the same for everyone. A real application has a table.
func notifications() *larakit.Notifications {
	start := time.Now()
	var lock sync.Mutex
	list := []larakit.Notification{
		{ID: "2", Title: "Post 30 was published", Body: "Linus published it.", Icon: "check", Color: "success", Href: "/admin/posts", At: start},
		{ID: "1", Title: "Welcome to Larakit", Icon: "star", At: start.Add(-24 * time.Hour), Read: true},
	}
	return &larakit.Notifications{
		List: func(context.Context) ([]larakit.Notification, error) {
			lock.Lock()
			defer lock.Unlock()
			return slices.Clone(list), nil
		},
		Read: func(_ context.Context, ids []string, all bool) error {
			lock.Lock()
			defer lock.Unlock()
			for i := range list {
				list[i].Read = list[i].Read || all || slices.Contains(ids, list[i].ID)
			}
			return nil
		},
		Poll: 30 * time.Second,
	}
}

// theme lets you try looks without editing code: LARAKIT_PRESET=ocean LARAKIT_PRIMARY=#7c3aed.
func theme() larakit.Theme {
	t := larakit.Theme{Preset: os.Getenv("LARAKIT_PRESET")}
	if c := os.Getenv("LARAKIT_PRIMARY"); c != "" {
		t.Tokens = map[string]string{"primary": c}
	}
	return t
}
