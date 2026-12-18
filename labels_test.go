package larakit

import (
	"errors"
	"slices"
	"testing"

	"go.laravel.com/validation"
	"go.laravel.com/web"
)

func TestNestedFieldsAreNamedByTheirLabel(t *testing.T) {
	fields := []Field{
		TextInput("title", "Title"),
		Select("tags", "Tags", "go").Multiple(),
		Repeater("items", "Items", TextInput("sku", "SKU")),
	}
	in := &web.InputError{Bag: "orders", Fields: validation.Errors{
		{Field: "title", Messages: []string{"The title field is required."}},
		{Field: "items.1.sku", Messages: []string{"The items.1.sku field is required."}},
		{Field: "items.0.sku", Messages: []string{"Items.0.sku must be short."}},
		{Field: "tags.0", Messages: []string{"The selected tags.0 is invalid."}},
		{Field: "items.0.other", Messages: []string{"The items.0.other field is required."}},
	}}
	var out *web.InputError
	if !errors.As(labelNested(t.Context(), in, fields), &out) {
		t.Fatal("not invalid input any more")
	}
	want := map[string]string{
		"title":         "The title field is required.",
		"items.1.sku":   "The SKU field is required.",
		"items.0.sku":   "SKU must be short.",
		"tags.0":        "The selected Tags is invalid.",
		"items.0.other": "The items.0.other field is required.",
	}
	for path, message := range want {
		if got := out.Fields.Messages(path); !slices.Equal(got, []string{message}) {
			t.Errorf("%s: %q, want %q", path, got, message)
		}
	}
	if out.Bag != "orders" {
		t.Errorf("bag %q", out.Bag)
	}
	if in.Fields.Messages("items.1.sku")[0] != "The items.1.sku field is required." {
		t.Error("the error it was given changed")
	}
	other := errors.New("down")
	if labelNested(t.Context(), other, fields) != other {
		t.Error("another error changed")
	}
}
