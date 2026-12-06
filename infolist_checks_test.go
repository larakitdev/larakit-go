package larakit_test

import (
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
)

// The same entries are refused, and the same accepted, by rust/tests/infolist_checks.rs.
func TestInfolistEntryChecks(t *testing.T) {
	type listModel struct {
		ID    int64
		Items []map[string]any
	}
	tones := map[string]string{"true": "success"}
	refused := map[string]larakit.Screen{
		"format on a boolean":         larakit.For[app.Post]("posts", "Posts").Infolist(larakit.BoolEntry("featured", "Featured").Number(0)),
		"size on an icon":             larakit.For[app.Post]("posts", "Posts").Infolist(larakit.IconEntry("status", "Status").Size(24)),
		"round on a text":             larakit.For[app.Post]("posts", "Posts").Infolist(larakit.TextEntry("title", "Title").Round()),
		"colors on a text":            larakit.For[app.Post]("posts", "Posts").Infolist(larakit.TextEntry("title", "Title").Colors(tones)),
		"labels on a text":            larakit.For[app.Post]("posts", "Posts").Infolist(larakit.TextEntry("title", "Title").Labels(map[string]string{"a": "A"})),
		"tone on a text":              larakit.For[app.Post]("posts", "Posts").Infolist(larakit.TextEntry("title", "Title").Tone("primary")),
		"bulleted on an image":        larakit.For[app.Post]("posts", "Posts").Infolist(larakit.ImageEntry("cover", "Cover").Bulleted()),
		"true icon on a badge":        larakit.For[app.Post]("posts", "Posts").Infolist(larakit.BadgeEntry("status", "Status").TrueIcon("check")),
		"no such tone":                larakit.For[app.Post]("posts", "Posts").Infolist(larakit.BadgeEntry("status", "Status").Tone("neon")),
		"no such icon color":          larakit.For[app.Post]("posts", "Posts").Infolist(larakit.TextEntry("title", "Title").IconColor("neon")),
		"cents without money":         larakit.For[app.Post]("posts", "Posts").Infolist(larakit.TextEntry("priority", "Priority").Number(0).Cents()),
		"a size over 1000":            larakit.For[app.Post]("posts", "Posts").Infolist(larakit.ImageEntry("cover", "Cover").Size(1001)),
		"a span over 12":              larakit.For[app.Post]("posts", "Posts").Infolist(larakit.TextEntry("title", "Title").Span(13)),
		"sub-entry condition unknown": larakit.For[listModel]("lists", "Lists").Infolist(larakit.RepeatableEntry("items", "Items", larakit.TextEntry("sku", "SKU").VisibleWhen("nope", "x"))),
		"nested list":                 larakit.For[listModel]("lists", "Lists").Infolist(larakit.RepeatableEntry("items", "Items", larakit.RepeatableEntry("sub", "Sub", larakit.TextEntry("a", "A")))),
	}
	for name, s := range refused {
		if err := dataPanelCheck(t, s); err == nil || !strings.HasPrefix(err.Error(), "larakit: ") {
			t.Errorf("%s: err = %v, want a larakit error", name, err)
		}
	}
	accepted := larakit.For[app.Post]("posts", "Posts").Infolist(
		larakit.BoolEntry("featured", "Featured").Colors(map[string]string{"true": "success", "false": "danger"}).
			Labels(map[string]string{"true": "Yes"}).TrueIcon("check").FalseIcon("x"),
		larakit.IconEntry("status", "Status").Colors(map[string]string{"draft": "warning"}).Labels(map[string]string{"draft": "Draft"}).Tone("info"),
		larakit.BadgeEntry("category", "Category").Tone("primary").Bulleted(),
		larakit.TextEntry("title", "Title").Bulleted().Icon("check").IconColor("success"),
		larakit.ImageEntry("cover", "Cover").Size(64).Round(),
	)
	if err := dataPanelCheck(t, accepted); err != nil {
		t.Errorf("accepted entries: %v", err)
	}
	// A true-or-false value drawn as an icon, such as a truck for express shipping.
	iconForBool := larakit.For[app.Post]("posts", "Posts").Infolist(
		larakit.IconEntry("featured", "Featured").TrueIcon("star").FalseIcon("x").Labels(map[string]string{"true": "Featured"}))
	if err := dataPanelCheck(t, iconForBool); err != nil {
		t.Errorf("true and false icons on an icon entry: %v", err)
	}
	list := larakit.For[listModel]("lists", "Lists").Infolist(larakit.RepeatableEntry("items", "Items",
		larakit.TextEntry("sku", "SKU"), larakit.TextEntry("note", "Note").VisibleWhen("sku", "a")))
	if err := dataPanelCheck(t, list); err != nil {
		t.Errorf("a sub-entry condition on its sibling: %v", err)
	}
}
