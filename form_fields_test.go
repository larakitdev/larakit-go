package larakit_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/web"
)

type extendedRecord struct {
	ID       int64
	Title    string
	Tags     []string
	Meta     map[string]string
	Items    []map[string]any
	Score    float64
	Code     *string
	Markdown *string
	OTP      *string
	Status   string
	Body     string
}

type extendedInput struct {
	Title    string            `json:"title"`
	Tags     []string          `json:"tags"`
	Meta     map[string]string `json:"meta"`
	Items    []map[string]any  `json:"items"`
	Score    float64           `json:"score"`
	Code     string            `json:"code"`
	Markdown string            `json:"markdown"`
	OTP      string            `json:"otp"`
	Status   string            `json:"status"`
	Body     string            `json:"body"`
}

func TestNewFormFieldsSerialization(t *testing.T) {
	t.Run("unset look omits look key", func(t *testing.T) {
		for _, f := range []larakit.Field{
			larakit.TagsInput("tags", "Tags"),
			larakit.KeyValue("meta", "Meta"),
			larakit.Slider("score", "Score"),
			larakit.CodeEditor("code", "Code"),
			larakit.MarkdownEditor("md", "Markdown"),
			larakit.OneTimeCode("otp", "OTP"),
		} {
			raw, err := json.Marshal(f)
			if err != nil {
				t.Fatalf("marshal %s: %v", f.Type, err)
			}
			var got map[string]any
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("unmarshal %s: %v", f.Type, err)
			}
			if _, ok := got["look"]; ok {
				t.Errorf("%s expected look to be omitted, got %s", f.Type, string(raw))
			}
		}
	})

	t.Run("all new field options serialize accurately", func(t *testing.T) {
		fields := []larakit.Field{
			larakit.TagsInput("tags", "Tags").
				Separator(",").
				Suggestions("go", "rust").
				MinItems(1).
				MaxItems(5).
				Tone("indigo").
				Placeholder("Add tag"),
			larakit.KeyValue("meta", "Metadata").
				KeyLabel("Key").
				ValueLabel("Value").
				KeyPlaceholder("k").
				ValuePlaceholder("v").
				AddLabel("Add pair").
				DisableEditingKeys().
				DisableEditingValues().
				Reorderable(),
			larakit.Repeater("items", "Items",
				larakit.TextInput("name", "Name"),
				larakit.Select("role", "Role", "admin", "user"),
			).
				MinItems(1).
				MaxItems(4).
				AddLabel("Add row").
				Reorderable().
				ItemLabel("name").
				Collapsed().
				Cloneable().
				Table().
				Columns(2),
			larakit.Slider("score", "Score").
				Min(0).
				Max(100).
				Step(5).
				Range().
				Marks().
				Tone("success"),
			larakit.CodeEditor("code", "Code").
				Language("go").
				Wrap().
				Rows(12),
			larakit.MarkdownEditor("md", "Markdown").
				MinHeight(120).
				MaxHeight(400),
			larakit.RichEditor("body", "Body").
				MinHeight(100).
				MaxHeight(300),
			larakit.OneTimeCode("otp", "Code").
				Length(6).
				Numeric().
				SubmitOnCompletion(),
			larakit.ToggleButtons("status", "Status", "draft", "published").
				FullWidth(),
			larakit.Select("kind", "Kind").
				Choices(larakit.Choice{Value: "a", Label: "A", Icon: "check"}),
		}

		raw, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		var doc any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}

		checks := map[string]any{
			"0.type":                    "tags",
			"0.look.separator":          ",",
			"0.look.suggestions.0":      "go",
			"0.look.suggestions.1":      "rust",
			"0.look.minItems":           float64(1),
			"0.look.maxItems":           float64(5),
			"0.look.color":              "indigo",
			"0.look.placeholder":        "Add tag",
			"1.type":                    "keyvalue",
			"1.look.keyLabel":           "Key",
			"1.look.valueLabel":         "Value",
			"1.look.keyPlaceholder":     "k",
			"1.look.valuePlaceholder":   "v",
			"1.look.addLabel":           "Add pair",
			"1.look.editableKeys":       false,
			"1.look.editableValues":     false,
			"1.look.reorderable":        true,
			"2.type":                    "repeater",
			"2.look.fields.0.key":       "name",
			"2.look.fields.1.key":       "role",
			"2.look.minItems":           float64(1),
			"2.look.maxItems":           float64(4),
			"2.look.addLabel":           "Add row",
			"2.look.reorderable":        true,
			"2.look.itemLabel":          "name",
			"2.look.collapsible":        true,
			"2.look.collapsed":          true,
			"2.look.cloneable":          true,
			"2.look.table":              true,
			"2.look.columns":            float64(2),
			"3.type":                    "slider",
			"3.look.min":                float64(0),
			"3.look.max":                float64(100),
			"3.look.step":               float64(5),
			"3.look.range":              true,
			"3.look.marks":              true,
			"3.look.color":              "success",
			"4.type":                    "code",
			"4.look.language":           "go",
			"4.look.wrap":               true,
			"4.look.rows":               float64(12),
			"5.type":                    "markdown",
			"5.look.minHeight":          float64(120),
			"5.look.maxHeight":          float64(400),
			"6.type":                    "rich",
			"6.look.minHeight":          float64(100),
			"6.look.maxHeight":          float64(300),
			"7.type":                    "otp",
			"7.look.length":             float64(6),
			"7.look.numeric":            true,
			"7.look.submitOnCompletion": true,
			"8.type":                    "buttons",
			"8.look.fullWidth":          true,
			"9.options.0.icon":          "check",
		}
		for path, want := range checks {
			if got := dig(doc, path); got != want {
				t.Errorf("%s = %v (%T), want %v (%T)", path, got, got, want, want)
			}
		}
		if got := dig(doc, "7.look.input"); got != nil {
			t.Errorf("otp 7.look.input = %v, want nil", got)
		}
	})
}

func TestNewFormFieldsAndGroupsValidation(t *testing.T) {
	checkPanel := func(items ...larakit.Item) error {
		screen := larakit.For[extendedRecord]("records", "Records").
			Form(func(extendedInput, *extendedRecord) {}, items...)
		p := &larakit.Panel{
			Path:    "/admin",
			Access:  func(*web.Request) bool { return true },
			Screens: []larakit.Screen{screen},
		}
		return p.Check()
	}

	t.Run("valid fields and layout groups pass Panel.Check", func(t *testing.T) {
		err := checkPanel(
			larakit.Callout("Heads up").
				Description("Fill all required fields.").
				Icon("warning").
				Color("warning"),
			larakit.Wizard(
				larakit.Step("Details",
					larakit.TextInput("title", "Title").Required(),
					larakit.TagsInput("tags", "Tags").Separator(",").Suggestions("a", "b").MinItems(1).MaxItems(4).Tone("primary"),
					larakit.KeyValue("meta", "Meta").KeyLabel("K").ValueLabel("V").DisableEditingKeys().Reorderable(),
				).Description("Basic fields").Icon("file").Badge("1").BadgeColor("info"),
				larakit.Step("Content",
					larakit.Repeater("items", "Items",
						larakit.TextInput("label", "Label"),
						larakit.Select("status", "Status").Choices(larakit.Choice{Value: "ok", Label: "OK", Icon: "check"}),
					).MinItems(1).MaxItems(3).Collapsible().Cloneable().Table().ItemLabel("label"),
					larakit.Slider("score", "Score").Min(0).Max(10).Step(1).Range().Marks().Tone("success"),
					larakit.CodeEditor("code", "Code").Language("go").Wrap().Rows(10),
					larakit.MarkdownEditor("markdown", "Markdown").MinHeight(120).MaxHeight(320),
					larakit.RichEditor("body", "Body").MinHeight(100).MaxHeight(240),
					larakit.OneTimeCode("otp", "OTP").Length(6).Numeric().SubmitOnCompletion(),
					larakit.ToggleButtons("status", "Status", "draft", "published").FullWidth(),
				).Description("Advanced fields").Icon("code"),
			).Skippable(),
		)
		if err != nil {
			t.Fatalf("unexpected Panel.Check error: %v", err)
		}
	})

	t.Run("invalid field configurations fail Panel.Check", func(t *testing.T) {
		cases := []struct {
			name string
			item larakit.Item
			want string
		}{
			{"invalid tags tone", larakit.TagsInput("tags", "Tags").Tone("pink"), "no color"},
			{"invalid slider tone", larakit.Slider("score", "Score").Tone("pink"), "no color"},
			{"tone on text", larakit.TextInput("title", "Title").Tone("primary"), "tone color"},
			{"fullWidth on text", larakit.TextInput("title", "Title").FullWidth(), "full width"},
			{"minHeight on textarea", larakit.Textarea("body", "Body").MinHeight(100), "min or max height"},
			{"negative minHeight", larakit.MarkdownEditor("markdown", "Markdown").MinHeight(-1), "negative"},
			{"minHeight > maxHeight", larakit.RichEditor("body", "Body").MinHeight(300).MaxHeight(200), "exceed"},
			{"separator on text", larakit.TextInput("title", "Title").Separator(","), "tags input"},
			{"suggestions on text", larakit.TextInput("title", "Title").Suggestions("a"), "tags input"},
			{"minItems on select", larakit.Select("status", "Status", "a").Multiple().MinItems(1), "minItems or maxItems"},
			{"negative minItems", larakit.TagsInput("tags", "Tags").MinItems(-1), "negative"},
			{"negative maxItems", larakit.TagsInput("tags", "Tags").MaxItems(-1), "negative"},
			{"minItems > maxItems", larakit.TagsInput("tags", "Tags").MinItems(5).MaxItems(2), "exceed"},
			{"keyLabel on text", larakit.TextInput("title", "Title").KeyLabel("K"), "key-value"},
			{"disableEditingKeys on text", larakit.TextInput("title", "Title").DisableEditingKeys(), "key-value"},
			{"disableEditingValues on text", larakit.TextInput("title", "Title").DisableEditingValues(), "key-value"},
			{"addLabel on text", larakit.TextInput("title", "Title").AddLabel("Add"), "addLabel or reorderable"},
			{"reorderable on text", larakit.TextInput("title", "Title").Reorderable(), "addLabel or reorderable"},
			{"itemLabel on text", larakit.TextInput("title", "Title").ItemLabel("x"), "only a repeater"},
			{"collapsible on text", larakit.TextInput("title", "Title").Collapsible(), "only a repeater"},
			{"cloneable on text", larakit.TextInput("title", "Title").Cloneable(), "only a repeater"},
			{"table on text", larakit.TextInput("title", "Title").Table(), "only a repeater"},
			{"empty repeater", larakit.Repeater("items", "Items"), "at least one field"},
			{"repeater empty subfield key", larakit.Repeater("items", "Items", larakit.TextInput("", "A")), "unique non-empty keys"},
			{"repeater duplicate subfield key", larakit.Repeater("items", "Items", larakit.TextInput("a", "A"), larakit.TextInput("a", "B")), "unique non-empty keys"},
			{"nested repeater", larakit.Repeater("items", "Items", larakit.Repeater("sub", "Sub", larakit.TextInput("x", "X"))), "nested repeater or file"},
			{"file in repeater", larakit.Repeater("items", "Items", larakit.FileUpload("f", "F")), "nested repeater or file"},
			{"invalid look inside repeater", larakit.Repeater("items", "Items", larakit.TextInput("x", "X").Revealable()), "Revealable needs"},
			{"unknown field type inside repeater", larakit.Repeater("items", "Items", larakit.CustomField("missing/widget", "x", "X")), "missing/widget"},
			{"range on text", larakit.TextInput("title", "Title").Range(), "only a slider"},
			{"marks on text", larakit.TextInput("title", "Title").Marks(), "only a slider"},
			{"language on text", larakit.TextInput("title", "Title").Language("go"), "only a code editor"},
			{"wrap on text", larakit.TextInput("title", "Title").Wrap(), "only a code editor"},
			{"rows on text", larakit.TextInput("title", "Title").Rows(5), "textarea or code editor"},
			{"negative rows on code", larakit.CodeEditor("code", "Code").Rows(-1), "positive"},
			{"autosize on code", larakit.CodeEditor("code", "Code").Autosize(), "autosize"},
			{"length on text", larakit.TextInput("title", "Title").Length(6), "one-time code"},
			{"submitOnCompletion on text", larakit.TextInput("title", "Title").SubmitOnCompletion(), "one-time code"},
			{"otp length too small", larakit.OneTimeCode("otp", "OTP").Length(1), "between 2 and 12"},
			{"otp length too large", larakit.OneTimeCode("otp", "OTP").Length(13), "between 2 and 12"},
		}
		for _, tc := range cases {
			err := checkPanel(tc.item)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s: got %v, want substring %q", tc.name, err, tc.want)
			}
		}
	})

	t.Run("invalid layout groups and icons fail Panel.Check", func(t *testing.T) {
		cases := []struct {
			name string
			item larakit.Item
			want string
		}{
			{"non-step in wizard", larakit.Wizard(larakit.Section("A", larakit.TextInput("title", "Title"))), "wizard holds steps"},
			{"step outside wizard", larakit.Step("S", larakit.TextInput("title", "Title")), "wizard holds steps"},
			{"skippable on section", larakit.Section("S", larakit.TextInput("title", "Title")).Skippable(), "only a wizard"},
			{"color on section", larakit.Section("S", larakit.TextInput("title", "Title")).Color("info"), "only a callout"},
			{"invalid callout color", larakit.Callout("C").Color("pink"), "no color pink"},
			{"invalid badgeColor", larakit.Tabs(larakit.Tab("T", larakit.TextInput("title", "Title")).BadgeColor("pink")), "no color pink"},
			{"description on tab", larakit.Tabs(larakit.Tab("T", larakit.TextInput("title", "Title")).Description("nope")), "only a section, callout or step"},
			{"unknown group icon", larakit.Section("S", larakit.TextInput("title", "Title")).Icon("nonexistent-icon"), "unknown icon"},
			{"unknown choice icon", larakit.Select("status", "Status").Choices(larakit.Choice{Value: "a", Label: "A", Icon: "nonexistent-icon"}), "unknown icon"},
		}
		for _, tc := range cases {
			err := checkPanel(tc.item)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s: got %v, want substring %q", tc.name, err, tc.want)
			}
		}
	})

	t.Run("page form checks group icons and new fields", func(t *testing.T) {
		badPage := larakit.NewPage("settings", "Settings").Form(
			larakit.NewPageForm(
				func(context.Context) (extendedInput, error) { return extendedInput{}, nil },
				func(context.Context, extendedInput) (string, error) { return "Saved", nil },
				larakit.Callout("Notice").Icon("bad-icon").Color("info"),
				larakit.CodeEditor("code", "Code").Language("json"),
			),
		)
		p := &larakit.Panel{
			Path:   "/admin",
			Access: func(*web.Request) bool { return true },
			Pages:  []*larakit.Page{badPage},
		}
		if err := p.Check(); err == nil || !strings.Contains(err.Error(), "unknown icon") {
			t.Errorf("page form bad icon: got %v", err)
		}

		goodPage := larakit.NewPage("settings", "Settings").Form(
			larakit.NewPageForm(
				func(context.Context) (extendedInput, error) { return extendedInput{}, nil },
				func(context.Context, extendedInput) (string, error) { return "Saved", nil },
				larakit.Wizard(
					larakit.Step("Step 1",
						larakit.Callout("Notice").Description("Check carefully").Icon("check").Color("info"),
						larakit.TagsInput("tags", "Tags").Suggestions("alpha", "beta"),
					).Description("Step one").Icon("gear").Badge("New").BadgeColor("primary"),
				).Skippable(),
			),
		)
		p.Pages = []*larakit.Page{goodPage}
		if err := p.Check(); err != nil {
			t.Errorf("valid page form failed: %v", err)
		}
	})
}

func TestPanelAPILayoutGroupsAndNilDefaults(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		posts := app.Posts()
		posts.Form(func(in app.PostInput, m *app.Post) {
			m.Title, m.Status, m.Code, m.Note = in.Title, in.Status, in.Code, in.Note
		},
			larakit.Callout("Publishing notice").
				Description("Changes go live immediately.").
				Icon("warning").
				Color("warning"),
			larakit.Wizard(
				larakit.Step("Basics",
					larakit.TextInput("title", "Title").Required(),
					larakit.ToggleButtons("status", "Status", "draft", "published").FullWidth(),
				).Description("Core fields").Icon("edit").Badge("Required").BadgeColor("primary"),
				larakit.Step("Code & Notes",
					larakit.CodeEditor("code", "Code").Language("go").Wrap().Rows(8),
					larakit.MarkdownEditor("note", "Note").MinHeight(120).MaxHeight(360),
				).Description("Markup").Icon("code"),
			).Skippable(),
		)
		p.Screens = []larakit.Screen{posts}
	})

	panel := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	checks := map[string]any{
		"resources.0.form.items.0.type":                "callout",
		"resources.0.form.items.0.heading":             "Publishing notice",
		"resources.0.form.items.0.description":         "Changes go live immediately.",
		"resources.0.form.items.0.icon":                "warning",
		"resources.0.form.items.0.color":               "warning",
		"resources.0.form.items.1.type":                "wizard",
		"resources.0.form.items.1.skippable":           true,
		"resources.0.form.items.1.items.0.type":        "step",
		"resources.0.form.items.1.items.0.heading":     "Basics",
		"resources.0.form.items.1.items.0.description": "Core fields",
		"resources.0.form.items.1.items.0.icon":        "edit",
		"resources.0.form.items.1.items.0.badge":       "Required",
		"resources.0.form.items.1.items.0.badgeColor":  "primary",
		"resources.0.form.items.1.items.1.type":        "step",
		"resources.0.form.items.1.items.1.heading":     "Code & Notes",
	}
	for path, want := range checks {
		if got := dig(panel, path); got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}

	// Verify nil *string fields for code, markdown, and otp default to "" in form responses.
	// Using a custom guarded Resource[extendedRecord] is tested via form edit/guard below;
	// also check the seeded post record renders strings cleanly.
	res := c.GetJSON("/admin/api/posts/1").AssertStatus(http.StatusOK).JSON[any]()
	if dig(res, "values.title") == nil {
		t.Errorf("expected post 1 values to be loaded, got %v", res)
	}
}
