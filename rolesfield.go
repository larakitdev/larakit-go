package larakit

import (
	"context"
	"encoding/json"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/validation"
	"go.laravel.com/web"
)

// lockedRole says why a role can't be ticked or unticked.
const lockedRole = "It has permissions you don't have."

// rolesFieldType marks, among the panel's types, that roles with a screen are on.
const rolesFieldType = "field larakit:roles"

// RolesField gives a person roles in their own form, such as on a users screen. It lists the
// roles of the database as checkboxes and saves them for the record's id, the same id that
// [Roles.User] gives. It needs [Roles] with Screen, and follows the rules of the Roles screen:
// only someone with the "roles" permission sees it, a role with a permission the visitor lacks
// can't be ticked or unticked, and nobody can change their own roles.
//
// The form's In needs no field for it, and fill leaves it alone.
func RolesField(label string) Field {
	allow := func(ctx context.Context) bool { return mine(ctx, rolesPermission) }
	return Field{Key: "roles", Label: label, Type: "checkboxes", Choosing: Choosing{Multiple: true}, forRoles: true, see: allow, change: allow}
}

// panelOf is the panel of a request that went through it with roles on.
func panelOf(ctx context.Context) *Panel {
	if g, ok := ctx.Value(givenKey{}).(*granted); ok {
		return g.panel
	}
	return nil
}

type namedRole struct {
	ID    int64  `db:"id"`
	Name  string `db:"name"`
	Label string `db:"label"`
}

// allRoles lists the roles with their permissions, and whether the visitor may give each.
func allRoles(ctx context.Context) ([]namedRole, []bool, error) {
	p := panelOf(ctx)
	rows, err := db.Select[namedRole](ctx, "select id, name, label from "+rolesTable+" order by label, name")
	if err != nil || p == nil {
		return rows, make([]bool, len(rows)), err
	}
	yours := make([]bool, len(rows))
	for i, row := range rows {
		names, err := rolePermissions(ctx, row.ID)
		if err != nil {
			return nil, nil, err
		}
		yours[i] = p.holdsAll(ctx, names)
	}
	return rows, yours, nil
}

// roleChoices are the field's options for this visitor. A role they can't give is shown, but off.
func roleChoices(ctx context.Context) []Choice {
	rows, yours, err := allRoles(ctx)
	if err != nil {
		return []Choice{}
	}
	out := make([]Choice, 0, len(rows))
	for i, row := range rows {
		c := Choice{Value: row.Name, Label: row.Label}
		if !yours[i] {
			c.Disabled, c.Description = true, lockedRole
		}
		out = append(out, c)
	}
	return out
}

// saveRoles gives the person with this id the roles that were sent, as far as the visitor may.
// A form that sent no roles leaves them as they are.
func (s *Resource[T]) saveRoles(ctx context.Context, r *web.Request, user string) error {
	for _, f := range s.fields {
		if !f.forRoles || !r.IsJSON() {
			continue
		}
		body, err := r.JSON[map[string]json.RawMessage]()
		if err != nil {
			return err
		}
		raw, ok := body[f.Key]
		if !ok || string(raw) == "null" {
			return nil
		}
		var sent []string
		if json.Unmarshal(raw, &sent) != nil {
			return invalid(f.Key, "Choose roles from the list.")
		}
		return giveRoles(ctx, f.Key, user, sent)
	}
	return nil
}

func giveRoles(ctx context.Context, field, user string, sent []string) error {
	p := panelOf(ctx)
	if p == nil {
		return nil
	}
	rows, yours, err := allRoles(ctx)
	if err != nil {
		return err
	}
	before, err := RolesOf(ctx, user)
	if err != nil {
		return err
	}
	var give, take []string
	for i, row := range rows {
		had := slices.Contains(before, row.Name)
		// A role the visitor can't give stays as it was.
		if has := slices.Contains(sent, row.Name); yours[i] && has != had {
			if has {
				give = append(give, row.Name)
			} else {
				take = append(take, row.Name)
			}
		}
	}
	if len(give)+len(take) == 0 {
		return nil
	}
	if g, _ := ctx.Value(givenKey{}).(*granted); user == g.id {
		return invalid(field, "You can't change your own roles.")
	}
	for _, name := range give {
		if err := GiveRole(ctx, user, name); err != nil {
			return err
		}
	}
	for _, name := range take {
		if err := TakeRole(ctx, user, name); err != nil {
			return err
		}
	}
	return nil
}

func invalid(field, message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
}
