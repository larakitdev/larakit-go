package larakit_test

import (
	"context"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"go.laravel.com"
)

// A page form keeps the rules of its fields: what a visitor may not see isn't sent to them, and
// what they may not change, or what is no field, never reaches save.
func TestPageFormKeepsFieldRules(t *testing.T) {
	type shop struct {
		Name  string `json:"name"`
		Admin bool   `json:"admin"`
		Owner string `json:"owner"`
	}
	var saved shop
	no := func(context.Context) bool { return false }
	page := larakit.NewPage("shop", "Shop").Form(larakit.NewPageForm(
		func(context.Context) (shop, error) { return shop{Name: "shop", Admin: true, Owner: "ada"}, nil },
		func(_ context.Context, in shop) (string, error) { saved = in; return "Saved.", nil },
		larakit.TextInput("name", "Name"),
		larakit.Toggle("admin", "Admin").AllowSee(no),
		larakit.TextInput("owner", "Owner").AllowChange(no),
	))
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Pages = append(p.Pages, page)
	})
	values := c.GetJSON("/admin/api/shop/form").AssertOK().JSON[map[string]any]()
	if v := values["values"].(map[string]any); v["admin"] != nil || v["owner"] != "ada" {
		t.Fatalf("the form sent %v", v)
	}
	c.PostJSON("/admin/api/shop/form", map[string]any{"name": "x", "admin": false, "owner": "eve", "extra": 1}).AssertOK()
	if saved != (shop{Name: "x", Admin: true, Owner: "ada"}) {
		t.Fatalf("save got %+v", saved)
	}
}
