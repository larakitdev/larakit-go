package larakit

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/validation"
	"go.laravel.com/web"
)

// rolesFieldType marks, among the panel's types, that the panel has a roles screen.
const rolesFieldType = "field larakit:roles"

// RolesField gives a person roles in their own form, such as on a users screen. It lists the
// roles of the database as checkboxes and saves them for the record's id, the same id that
// [Roles.User] gives. It needs [Panel.RolesScreen], and only someone who may edit roles there
// sees it. A role with a permission the visitor lacks can't be ticked or unticked, and nobody can
// change their own roles.
//
// The form's In needs no field for it, and fill leaves it alone.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func RolesField(label ...string) Field {
	allow := func(ctx context.Context) bool {
		p := panelOf(ctx)
		return p != nil && p.rolesScreen != nil && p.rolesScreen.canUpdate(ctx)
	}
	f := field("checkboxes", "roles", label).Multiple()
	f.forRoles, f.see, f.change = true, allow, allow
	return f
}

// mine says whether the visitor has a permission through their roles.
func mine(ctx context.Context, permission string) bool {
	g, ok := ctx.Value(givenKey{}).(*granted)
	return ok && (g.super || g.names[permission])
}

// holdsAll says whether the visitor has every one of these permissions that the panel knows.
func (p *Panel) holdsAll(ctx context.Context, names []string) bool {
	for _, n := range names {
		if p.known(n) && !p.gate.allows(ctx, n) {
			return false
		}
	}
	return true
}

func (p *Panel) known(name string) bool {
	return slices.ContainsFunc(p.permissions, func(perm Permission) bool { return perm.Name == name })
}

func rolePermissions(ctx context.Context, id int64) ([]string, error) {
	return db.Table(permissionsTable).Where("role_id", "=", id).OrderBy("permission").Pluck[string](ctx, "permission")
}

// samePerson compares ids as a database may: a database that ignores case or trailing spaces
// would take "7 " for "7", so nobody gets past the rule about their own roles that way.
func samePerson(a, b string) bool {
	return a != "" && strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// panelOf is the panel of a request that went through it with roles on.
func panelOf(ctx context.Context) *Panel {
	if g, ok := ctx.Value(givenKey{}).(*granted); ok {
		return g.panel
	}
	return nil
}

// allRoles lists the roles of the active tenant, and whether the visitor may give each.
func allRoles(ctx context.Context) ([]roleRow, []bool, error) {
	p := panelOf(ctx)
	rows, perms, _, err := loadRoleRows(ctx, TenantID(ctx))
	if err != nil || p == nil {
		return rows, make([]bool, len(rows)), err
	}
	yours := make([]bool, len(rows))
	for i, row := range rows {
		yours[i] = p.holdsAll(ctx, perms[row.ID])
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
			c.Disabled, c.Description = true, say(ctx, "roles.lockedRole")
		}
		out = append(out, c)
	}
	return out
}

// roleGrants say what each role gives (grants), every permission of the panel with its label and group
// (permissions), and the super admins by id (supers). The field shows with them what someone can do and
// which role gives it.
func roleGrants(ctx context.Context) map[string]any {
	p := panelOf(ctx)
	if p == nil {
		return nil
	}
	rows, perms, _, err := loadRoleRows(ctx, TenantID(ctx))
	if err != nil {
		return nil
	}
	grants := make(map[string][]string, len(rows))
	for _, row := range rows {
		mine := []string{}
		for _, name := range perms[row.ID] {
			if p.known(name) {
				mine = append(mine, name)
			}
		}
		grants[row.Name] = mine
	}
	permissions := make([]Permission, 0, len(p.permissions))
	for _, perm := range p.permissions {
		permissions = append(permissions, Permission{Name: perm.Name, Label: word(ctx, perm.Label), Group: word(ctx, perm.Group)})
	}
	supers := []string{}
	if p.Roles != nil {
		supers = append(supers, p.Roles.SuperAdmins...)
	}
	return map[string]any{"grants": grants, "permissions": permissions, "supers": supers}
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
			return invalid(f.Key, say(r, "roles.chooseFromList"))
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
	if g, _ := ctx.Value(givenKey{}).(*granted); g != nil && samePerson(user, g.id) {
		return invalid(field, say(ctx, "roles.ownRoles"))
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
