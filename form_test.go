package larakit_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/action"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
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

func TestCheckAskValidationAndNonFileFieldErrors(t *testing.T) {
	run := func(context.Context, *app.Post, app.NoteInput) (string, error) { return "", nil }
	hrun := func(context.Context, app.NoteInput) (string, error) { return "", nil }
	cases := []struct {
		name   string
		want   string
		screen *larakit.Resource[app.Post]
	}{
		{
			name: "duplicate ask field keys",
			want: "two fields named",
			screen: larakit.For[app.Post]("posts", "Posts").Actions(
				larakit.Ask("note", "Note", run, larakit.TextInput("text", "A"), larakit.TextInput("text", "B")),
			),
		},
		{
			name: "empty ask field key",
			want: "without a key",
			screen: larakit.For[app.Post]("posts", "Posts").Actions(
				larakit.Ask("note", "Note", run, larakit.TextInput("", "A")),
			),
		},
		{
			name: "invalid look on ask field",
			want: "Revealable needs",
			screen: larakit.For[app.Post]("posts", "Posts").Actions(
				larakit.Ask("note", "Note", run, larakit.TextInput("text", "A").Revealable()),
			),
		},
		{
			name: "duplicate header ask field keys",
			want: "two fields named",
			screen: larakit.For[app.Post]("posts", "Posts").HeaderActions(
				larakit.HeaderAsk("hello", "Hello", hrun, larakit.TextInput("text", "A"), larakit.TextInput("text", "B")),
			),
		},
		{
			name: "invalid look on header ask field",
			want: "only a text input",
			screen: larakit.For[app.Post]("posts", "Posts").HeaderActions(
				larakit.HeaderAsk("hello", "Hello", hrun, larakit.Textarea("text", "A").Copyable()),
			),
		},
		{
			name: "directory on non-file field",
			want: "is not a FileUpload",
			screen: larakit.For[app.Post]("posts", "Posts").Form(func(app.PostInput, *app.Post) {},
				larakit.TextInput("title", "Title").Directory("avatars"),
			),
		},
		{
			name: "image on non-file field",
			want: "is not a FileUpload",
			screen: larakit.For[app.Post]("posts", "Posts").Form(func(app.PostInput, *app.Post) {},
				larakit.TextInput("title", "Title").Image(),
			),
		},
		{
			name: "accept on non-file field in ask",
			want: "is not a FileUpload",
			screen: larakit.For[app.Post]("posts", "Posts").Actions(
				larakit.Ask("note", "Note", run, larakit.TextInput("text", "A").Accept("pdf")),
			),
		},
	}
	for _, tc := range cases {
		p := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, Screens: []larakit.Screen{tc.screen}}
		if err := p.Register(nil); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want substring %q", tc.name, err, tc.want)
		}
	}
}

func TestButtonsAreChecked(t *testing.T) {
	note := action.New("note", "Note", func(context.Context, *app.Post) (string, error) { return "", nil })
	for want, posts := range map[string]*larakit.Resource[app.Post]{
		`has no color "pink"`:    larakit.For[app.Post]("posts", "Posts").Actions(note.Color("pink")),
		"so it needs one":        larakit.For[app.Post]("posts", "Posts").Actions(note.IconOnly()),
		"view button has no":     larakit.For[app.Post]("posts", "Posts").ViewButton(larakit.Button{Color: "pink"}),
		"both an icon only and ": larakit.For[app.Post]("posts", "Posts").EditButton(larakit.Button{IconOnly: true, NoIcon: true}),
	} {
		p := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, Screens: []larakit.Screen{posts}}
		if err := p.Register(nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
}

func TestButtonsAreDescribed(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		posts := app.Posts()
		posts.Actions(action.New("ship", "Ship", func(context.Context, *app.Post) (string, error) { return "", nil }).Icon("check").Color("success").IconOnly().InMenu()).
			EditButton(larakit.Button{Color: "gray", NoIcon: true, InMenu: true})
		p.Screens = []larakit.Screen{posts}
	})
	body := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	for path, want := range map[string]any{
		"resources.0.actions.0.color": "success", "resources.0.actions.0.iconOnly": true, "resources.0.actions.0.place": "menu",
		"resources.0.table.editButton.color": "gray", "resources.0.table.editButton.noIcon": true, "resources.0.table.editButton.inMenu": true,
	} {
		if got := dig(body, path); got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
}

// A repeater's rows are held to what a form of an action or a page may hold, as its top-level fields are.
func TestRowsOfActionAndPageFormsAreChecked(t *testing.T) {
	user := func() larakit.Field { return larakit.SelectFrom[app.User]("user_id", "", "name", nil) }
	for name, row := range map[string]larakit.Field{
		"remote":   user(),
		"creating": user().Creating(noOption, larakit.TextInput("name", "")),
		"hidden":   larakit.HiddenField("x"),
	} {
		action := larakit.HeaderAsk("x", "X", func(context.Context, logoInput) (string, error) { return "", nil },
			larakit.Repeater("items", "", row))
		page := larakit.NewPage("made", "Made").Form(larakit.NewPageForm(
			func(context.Context) (linesInput, error) { return linesInput{}, nil },
			func(context.Context, linesInput) (string, error) { return "", nil },
			larakit.Repeater("lines", "", row),
		))
		for kind, want := range map[string]string{
			"action": "larakit: action x: field items." + row.Key + " of an action's form can't be remote, create options or be hidden",
			"page":   "larakit: page made: field lines." + row.Key + " of a page's form can't be remote, create options, be hidden or upload files",
		} {
			p := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }}
			if kind == "action" {
				p.TopbarAction(action)
			} else {
				p.Pages = []*larakit.Page{page}
			}
			if err := p.Check(); err == nil || err.Error() != want {
				t.Errorf("%s in a row of a %s form: got %v", name, kind, err)
			}
		}
	}
}

type rowRecord struct {
	ID     int64
	Items  []map[string]any
	Topics []app.Topic `model:"belongs_to_many"`
}

type rowInput struct {
	Items  []map[string]any `json:"items"`
	Topics []int64          `json:"topics"`
}

func TestRelationshipSelectInARowIsRefused(t *testing.T) {
	p := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true },
		Screens: []larakit.Screen{larakit.For[rowRecord]("rows", "Rows").Form(func(rowInput, *rowRecord) {},
			larakit.Repeater("items", "", larakit.SelectMany[app.Topic]("topics", "", "name", nil)))}}
	if err := p.Check(); err == nil || err.Error() != "larakit: field items.topics in a repeater's row can't choose from a relationship" {
		t.Fatalf("want a refusal of a relationship in a row, got %v", err)
	}
}

// Who may add an option is decided per visitor in a row as at the top level.
func TestRowCreateFollowsAllowCreating(t *testing.T) {
	for _, allowed := range []bool{false, true} {
		c := client(t, func(o *laravel.Options) {
			p := o.Packages[0].(*larakit.Panel)
			p.Screens = []larakit.Screen{larakit.For[rowRecord]("rows", "Rows").Form(func(rowInput, *rowRecord) {},
				larakit.Repeater("items", "", larakit.SelectFrom[app.User]("user_id", "", "name", nil).Creating(noOption, larakit.TextInput("name", "")).
					AllowCreating(func(context.Context) bool { return allowed })))}
		})
		got := dig(c.GetJSON("/admin/api/panel").AssertOK().JSON[any](), "resources.0.fields.0.look.fields.0.select.create") != nil
		if got != allowed {
			t.Errorf("allowed %v: create sent %v", allowed, got)
		}
	}
}

// A repeater's rows are read and saved whole, so a rule about who sees or changes one field of them would do nothing.
func TestRulesOfARowFieldAreRefused(t *testing.T) {
	never := func(context.Context) bool { return false }
	field := func() larakit.Field { return larakit.TextInput("cost") }
	resource := func(row larakit.Field) *larakit.Panel {
		return &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true },
			Screens: []larakit.Screen{larakit.For[rowRecord]("rows", "Rows").Form(func(rowInput, *rowRecord) {}, larakit.Repeater("items", "", row))}}
	}
	page := func(row larakit.Field) *larakit.Panel {
		return &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true },
			Pages: []*larakit.Page{larakit.NewPage("made", "Made").Form(larakit.NewPageForm(
				func(context.Context) (rowInput, error) { return rowInput{}, nil },
				func(context.Context, rowInput) (string, error) { return "", nil },
				larakit.Repeater("items", "", row),
			))}}
	}
	refused := "larakit: field items.cost in a repeater's row can't have AllowSee, AllowChange, Hidden, HiddenOn, VisibleOn, Disabled or DisabledOn: rows are read and saved whole, so give the rule to items"
	secret := "larakit: field items.cost in a repeater's row can't be a password: rows are sent to the form whole"
	for name, c := range map[string]struct {
		row  larakit.Field
		want string
	}{
		"AllowSee":           {field().AllowSee(never), refused},
		"AllowChange":        {field().AllowChange(never), refused},
		"Hidden":             {field().Hidden(), refused},
		"HiddenOn":           {field().HiddenOn(larakit.Edit), refused},
		"VisibleOn":          {field().VisibleOn(larakit.Create), refused},
		"Disabled":           {field().Disabled(), refused},
		"DisabledOn":         {field().DisabledOn(larakit.Edit), refused},
		"Password":           {field().Password(), secret},
		"VisibleOn of both":  {field().VisibleOn(larakit.Create, larakit.Edit), ""},
		"DisabledWhen":       {field().DisabledWhen("cost", "x"), ""},
		"without such rules": {field(), ""},
	} {
		for kind, p := range map[string]*larakit.Panel{"resource": resource(c.row), "page": page(c.row)} {
			got := ""
			if err := p.Check(); err != nil {
				got = err.Error()
			}
			if got != c.want {
				t.Errorf("%s in a row of a %s: got %q, want %q", name, kind, got, c.want)
			}
		}
	}
}
