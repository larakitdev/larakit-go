package larakit_test

import (
	"context"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	laravel "go.laravel.com"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/web"
)

// memberInput has no rule that the email is free, so only the database's unique index can tell.
type memberInput struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func (memberInput) Rules() validation.Rules { return validation.Rules{} }

// TestTakenConformance: a value that a unique index has already is an error of its field, and a NUL never reaches the
// database. X-Blind hides the email field.
func TestTakenConformance(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		withInertia(o)
		p := o.Packages[0].(*larakit.Panel)
		p.Screens = append(p.Screens, larakit.For[Member]("members", "Members").
			Columns(larakit.TextColumn("name").Searchable(), larakit.TextColumn("email").EditableText()).
			Form(func(in memberInput, m *Member) {
				m.Name = in.Name
				if in.Email != "" {
					m.Email = in.Email
				} else if m.Email == "" {
					m.Email = "ada@example.com"
				}
			}, larakit.TextInput("name"), larakit.TextInput("email").
				AllowSee(func(ctx context.Context) bool {
					r, ok := ctx.(*web.Request)
					return !ok || r.Header.Get("X-Blind") == ""
				})).
			Importable([]larakit.ImportColumn{{Key: "email", Label: "Email"}}, func(ctx context.Context, row map[string]string) error {
				return model.Create(ctx, &Member{Name: "New", Email: row["email"]})
			}))
	})
	seedMembers(t, c.Context())
	runCases(t, "../protocol/conformance/taken.json", c)
}
