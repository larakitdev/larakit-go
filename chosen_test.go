package larakit_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

// pickInput has rules for the title and the note only, so nothing but the choices can refuse the rest.
type pickInput struct {
	Title      string       `json:"title"`
	Note       string       `json:"note"`
	Status     string       `json:"status"`
	Visibility string       `json:"visibility"`
	Layout     string       `json:"layout"`
	Category   string       `json:"category"`
	Priority   int64        `json:"priority"`
	Tags       []string     `json:"tags"`
	UserID     *int64       `json:"user_id"`
	Topics     []int64      `json:"topics"`
	Credits    []app.Credit `json:"credits"`
}

func (in *pickInput) Rules() validation.Rules {
	return validation.For(in, rule.Field(&in.Title, rule.Required), rule.Field(&in.Note, rule.In("a")))
}

type optionInput struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

func (in *optionInput) Rules() validation.Rules { return validation.Rules{} }

type moodInput struct {
	Mood string `json:"mood"`
	Rows []struct {
		Mood string `json:"mood"`
	} `json:"rows"`
}

func (in *moodInput) Rules() validation.Rules { return validation.Rules{} }

type themeInput struct {
	Theme string `json:"theme"`
}

func (in *themeInput) Rules() validation.Rules { return validation.Rules{} }

func options(values ...string) []larakit.Choice {
	var list []larakit.Choice
	for _, v := range values {
		list = append(list, larakit.Choice{Value: v, Label: v})
	}
	return list
}

// picks is a screen of posts with every kind of field that has choices. asked counts the queries of the row's author.
func picks(asked *atomic.Int64) *larakit.Resource[app.Post] {
	two := func(_ context.Context, q *model.Builder[app.User]) *model.Builder[app.User] {
		return q.Where("id", "<=", 2)
	}
	return larakit.For[app.Post]("picks", "Picks").
		Columns(larakit.TextColumn("title")).
		Form(func(in pickInput, p *app.Post) {
			if in.UserID != nil {
				p.UserID = *in.UserID
			} else if p.UserID == 0 {
				p.UserID = 1
			}
			p.Priority = in.Priority
			p.Title, p.Status, p.Note, p.Visibility, p.Layout, p.Category = in.Title, in.Status, in.Note, in.Visibility, in.Layout, in.Category
			tags, credits := db.NewJSON(append([]string{}, in.Tags...)), db.NewJSON(append([]app.Credit{}, in.Credits...))
			p.Tags, p.Credits = &tags, &credits
			p.Topics = larakit.Related[app.Topic](in.Topics)
		},
			larakit.TextInput("title"),
			larakit.Select("note").Choices(options("a", "b")...),
			larakit.Select("status").Choices(append(options("draft", "published"), larakit.Choice{Value: "archived", Label: "Archived", Disabled: true})...),
			larakit.Radio("visibility").Choices(options("everyone", "members")...).
				DisabledOn(larakit.Edit),
			larakit.ToggleButtons("layout").Choices(options("narrow", "wide")...),
			larakit.Select("category").Choices(options("guide")...).AnyValue(),
			larakit.Select("priority").Choices(larakit.Choice{Value: int64(9007199254740992), Label: "Large"}),
			larakit.CheckboxList("tags").Choices(options("go", "rust")...),
			larakit.SelectFrom[app.User]("user_id", "", "name", two),
			larakit.SelectMany[app.Topic]("topics", "", "name", func(_ context.Context, q *model.Builder[app.Topic]) *model.Builder[app.Topic] {
				return q.Where("id", "!=", 3)
			}).Creating(func(ctx context.Context, in optionInput) (larakit.Choice, error) {
				topic := app.Topic{Name: in.Name}
				err := model.Create(ctx, &topic)
				return larakit.Choice{Value: topic.ID, Label: topic.Name}, err
			}, larakit.TextInput("name"), larakit.Select("kind").Choices(options("big", "small")...)),
			larakit.Repeater("credits", "",
				larakit.SelectSearch("user_id", "", func(context.Context, string) ([]larakit.Choice, error) { return nil, nil },
					func(_ context.Context, values []string) ([]larakit.Choice, error) {
						asked.Add(1)
						var list []larakit.Choice
						for _, v := range values {
							if v == "1" || v == "2" {
								list = append(list, larakit.Choice{Value: v, Label: v})
							}
						}
						return list, nil
					}),
				larakit.Select("role").Choices(options("writer", "editor")...)),
		).
		HeaderActions(larakit.HeaderAsk("mark", "Mark", func(_ context.Context, in moodInput) (string, error) {
			return "Marked " + in.Mood, nil
		}, larakit.Select("mood").Choices(options("good", "bad")...),
			larakit.Repeater("rows", "", larakit.Select("mood").Choices(options("good", "bad")...))))
}

// withPicks is a panel with the screen, the same as a relation manager of the users, and a page. Post 2 holds values
// that are no longer among the choices.
func withPicks(t *testing.T, asked *atomic.Int64) *laraveltest.Client {
	c := client(t, func(o *laravel.Options) {
		withInertia(o)
		p := o.Packages[0].(*larakit.Panel)
		p.Screens = append(p.Screens, picks(asked), larakit.For[app.User]("users", "Users").Columns(larakit.TextColumn("name")).
			Relations(larakit.HasMany[app.User, app.Post]("picks", "Picks", "user_id", picks(asked))))
		p.Pages = append(p.Pages, larakit.NewPage("look", "Look").Form(larakit.NewPageForm(
			func(context.Context) (themeInput, error) { return themeInput{Theme: "old"}, nil },
			func(_ context.Context, in themeInput) (string, error) { return "Saved " + in.Theme, nil },
			larakit.Select("theme").Choices(options("light", "dark")...))))
	})
	post, err := model.Query[app.Post]().Find(c.Context(), 2)
	if err != nil {
		t.Fatal(err)
	}
	three := int64(3)
	tags, credits := db.NewJSON([]string{"old", "go"}), db.NewJSON([]app.Credit{{UserID: &three, Role: "gone"}})
	post.Status, post.Visibility, post.UserID, post.Tags, post.Credits = "legacy", "secret", three, &tags, &credits
	if err := model.Save(c.Context(), &post); err != nil {
		t.Fatal(err)
	}
	if _, err := model.Sync(c.Context(), &post, "topics", []int64{three}); err != nil {
		t.Fatal(err)
	}
	return c
}

// TestChoicesConformance: a value that is not among the choices of its field is refused, in every form.
func TestChoicesConformance(t *testing.T) {
	runCases(t, "../protocol/conformance/choices.json", withPicks(t, new(atomic.Int64)))
}

// The records of a field are asked for once, however many rows and values there are, and not at all when nothing is
// chosen.
func TestChoicesAskOnce(t *testing.T) {
	var asked atomic.Int64
	c := withPicks(t, &asked)
	row := func(id int) map[string]any { return map[string]any{"user_id": id, "role": "writer"} }
	for want, rows := range map[int64][]any{1: {row(1), row(2), row(1), row(2)}, 0: {}} {
		asked.Store(0)
		c.PostJSON("/admin/api/picks", map[string]any{"title": "x", "status": "draft", "credits": rows}).AssertCreated()
		if got := asked.Load(); got != want {
			t.Errorf("%d rows: asked %d times, want %d", len(rows), got, want)
		}
	}
}

// A form that is not JSON can't go around the check, and a number is compared exactly as it was sent, also one that a
// float64 can't hold.
func TestChoicesOfOtherBodies(t *testing.T) {
	c := withPicks(t, new(atomic.Int64)).WithHeader("Accept", "application/json")
	for _, tc := range []struct {
		path, kind, body string
		status           int
		names            string
	}{
		{"picks/actions/mark", "application/x-www-form-urlencoded", "mood=good&rows[0][mood]=nope", 422, "rows.0.mood"},
		{"picks/actions/mark", "application/x-www-form-urlencoded", "mood=good&rows[0][mood]=bad", 200, "Marked good"},
		{"picks", "application/json", `{"title":"x","status":"draft","priority":9007199254740992}`, 201, "id"},
		{"picks", "application/json", `{"title":"x","status":"draft","priority":9007199254740993}`, 422, "priority"},
	} {
		req := httptest.NewRequest("POST", "/admin/api/"+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", tc.kind)
		res := c.Do(req)
		if res.Status != tc.status || !strings.Contains(string(res.Body), tc.names) {
			t.Errorf("%s: %d %s, want %d with %q", tc.body, res.Status, res.Body, tc.status, tc.names)
		}
	}
}
