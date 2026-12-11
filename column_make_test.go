package larakit

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

type shelfItem struct {
	ID          int64
	Title       string
	PublishedAt time.Time
	Featured    bool
	Pinned      *bool
	Cover       string
	Tint        string
	Owner       struct{ Name string }
}

// A column made from a key names the model's field once: its label is made from the key.
func TestColumnsMadeFromAKey(t *testing.T) {
	for _, tc := range []struct {
		column          Column
		key, text, kind string
	}{
		{TextColumn("title"), "title", "Title", "text"},
		{TextColumn("published_at"), "published_at", "Published at", "text"},
		{TextColumn("owner.name"), "owner.name", "Owner name", "text"},
		{IconColumn("featured"), "featured", "Featured", "boolean"},
		{ImageColumn("cover"), "cover", "Cover", "image"},
		{ColorColumn("tint"), "tint", "Tint", "color"},
	} {
		c := tc.column
		if c.Key != tc.key || c.Text != tc.text || c.Type != tc.kind {
			t.Errorf("got %q %q %q, want %q %q %q", c.Key, c.Text, c.Type, tc.key, tc.text, tc.kind)
		}
		if err := c.prepare(reflect.TypeFor[shelfItem]()); err != nil {
			t.Errorf("%s: %v", tc.key, err)
		}
	}
	got, err := json.Marshal(TextColumn("title"))
	if err != nil || !strings.Contains(string(got), `"label":"Title"`) {
		t.Errorf("the JSON is %s (%v)", got, err)
	}
}

// Label replaces the label made from the key, and Badge shows a text column as a badge.
func TestColumnLabelAndBadge(t *testing.T) {
	if got := TextColumn("published_at").Label("Published").Text; got != "Published" {
		t.Errorf("the label is %q", got)
	}
	if got := TextColumn("title").Badge().Type; got != "badge" {
		t.Errorf("the type is %q", got)
	}
	if got := Text("title", "Title").Badge().Type; got != "badge" {
		t.Errorf("the type of an old text column is %q", got)
	}
}

// The panel refuses an icon column on a field that isn't a bool, and a badge on a column that isn't text.
func TestColumnsMadeFromAKeyAreChecked(t *testing.T) {
	for _, tc := range []struct {
		column Column
		want   string
	}{
		{IconColumn("title"), "an icon column shows a bool"},
		{IconColumn("pinned"), ""},
		{ImageColumn("cover").Badge(), "only a text column is shown as a badge"},
		{Bool("title", "Title"), ""},
	} {
		err := tc.column.prepare(reflect.TypeFor[shelfItem]())
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: got %v, want %q", tc.column.Key, err, tc.want)
		}
	}
}

// A data screen's map rows may hold anything, so an icon column on them is not refused.
func TestIconColumnOnMapRows(t *testing.T) {
	for _, key := range []string{"active", "user.active"} {
		c := IconColumn(key)
		if err := c.prepareWith(reflect.TypeFor[map[string]any](), resolveRow); err != nil {
			t.Errorf("%s: %v", key, err)
		}
	}
}
