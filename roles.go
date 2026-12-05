package larakit

import (
	"context"
	"errors"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// Roles keeps roles and their permissions in the database. With it, a visitor may do only
// what one of their roles gives, and the rules in code still apply. A visitor without a role
// sees an empty panel. Their tables come with them, in the application's migrations.
type Roles struct {
	// User is the visitor's id, as kept with their roles. "" is nobody, who gets nothing.
	User func(ctx context.Context) string
	// Super says who may do everything. It comes from code, never from the database.
	// The rules in code still apply to them.
	Super func(ctx context.Context) bool
	// SuperAdmins may do everything too, by the id that User gives.
	SuperAdmins []string
	// Screen puts a Roles screen in the menu, where roles are made and given to people.
	// It needs the "roles" permission; super admins always have it.
	Screen bool
	// People says where the role screen finds people. The default is the users table.
	People People
	people People
}

// Role is a named set of permissions.
type Role struct {
	Name        string
	Label       string
	Permissions []string
}

const (
	rolesTable       = "larakit_roles"
	permissionsTable = "larakit_role_permissions"
	membersTable     = "larakit_role_users"
)

// rolesMigration creates the tables of [Roles]. The panel adds it when roles are on.
var rolesMigration = db.Migration{Name: "2026_12_04_000001_create_larakit_roles", Run: func(ctx context.Context) error {
	if err := schema.Create(ctx, rolesTable, func(t *schema.Blueprint) {
		t.ID()
		t.String("name").Unique()
		t.String("label")
		t.String("tenant").Nullable()
		t.Timestamps()
	}); err != nil {
		return err
	}
	if err := schema.Create(ctx, permissionsTable, func(t *schema.Blueprint) {
		t.ForeignID("role_id").References(rolesTable).CascadeOnDelete()
		t.String("permission")
		t.Unique("role_id", "permission")
	}); err != nil {
		return err
	}
	return schema.Create(ctx, membersTable, func(t *schema.Blueprint) {
		t.ForeignID("role_id").References(rolesTable).CascadeOnDelete()
		t.String("user_id").Index()
		t.Unique("role_id", "user_id")
	})
}}

// granted is what one visitor may do. It is read once for each request.
type granted struct {
	super bool
	names map[string]bool
	panel *Panel
	id    string // the visitor's id, read once
	// as is the role the visitor looks at the panel as, in a preview. Nothing is saved then.
	as *namedRole
}

type givenKey struct{}

// load reads the visitor's permissions with one query. If they can't be read, nothing is given.
func (rs *Roles) load(ctx context.Context) *granted {
	id := rs.User(ctx)
	if rs.Super != nil && rs.Super(ctx) || id != "" && slices.Contains(rs.SuperAdmins, id) {
		return &granted{super: true, id: id}
	}
	if id == "" {
		return &granted{}
	}
	names, err := db.Table(permissionsTable).
		Join(membersTable, membersTable+".role_id", "=", permissionsTable+".role_id").
		Where(membersTable+".user_id", "=", id).
		Pluck[string](ctx, permissionsTable+".permission")
	if err != nil {
		return &granted{}
	}
	g := &granted{names: make(map[string]bool, len(names)), id: id}
	for _, n := range names {
		g.names[n] = true
	}
	return g
}

// can answers for a request that went through the panel. Anything else gets nothing.
func (rs *Roles) can(ctx context.Context, permission string) bool {
	g, ok := ctx.Value(givenKey{}).(*granted)
	return ok && (g.super || g.names[permission])
}

// SaveRole creates a role or replaces its label and permissions.
func SaveRole(ctx context.Context, role Role) error {
	if role.Name == "" {
		return errors.New("larakit: a role needs a name")
	}
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := db.Table(rolesTable).Upsert(ctx, []db.Values{{"name": role.Name, "label": role.Label}}, []string{"name"}, []string{"label"}); err != nil {
			return err
		}
		id, err := roleID(ctx, role.Name)
		if err != nil {
			return err
		}
		if _, err := db.Table(permissionsTable).Where("role_id", "=", id).Delete(ctx); err != nil {
			return err
		}
		rows := make([]db.Values, 0, len(role.Permissions))
		for _, p := range role.Permissions {
			rows = append(rows, db.Values{"role_id": id, "permission": p})
		}
		if len(rows) == 0 {
			return nil
		}
		_, err = db.Table(permissionsTable).InsertOrIgnore(ctx, rows...)
		return err
	})
}

// DeleteRole deletes a role. The people who had it lose what it gave.
func DeleteRole(ctx context.Context, name string) error {
	_, err := db.Table(rolesTable).Where("name", "=", name).Delete(ctx)
	return err
}

// GiveRole gives a role to a user. It counts from their next request.
func GiveRole(ctx context.Context, user, role string) error {
	id, err := roleID(ctx, role)
	if err != nil {
		return err
	}
	_, err = db.Table(membersTable).InsertOrIgnore(ctx, db.Values{"role_id": id, "user_id": user})
	return err
}

// TakeRole takes a role from a user. It counts from their next request.
func TakeRole(ctx context.Context, user, role string) error {
	id, err := roleID(ctx, role)
	if err != nil {
		return err
	}
	_, err = db.Table(membersTable).Where("role_id", "=", id).Where("user_id", "=", user).Delete(ctx)
	return err
}

// RolesOf lists the names of a user's roles.
func RolesOf(ctx context.Context, user string) ([]string, error) {
	return db.Table(rolesTable).
		Join(membersTable, membersTable+".role_id", "=", rolesTable+".id").
		Where(membersTable+".user_id", "=", user).
		OrderBy(rolesTable + ".name").
		Pluck[string](ctx, rolesTable+".name")
}

func roleID(ctx context.Context, name string) (int64, error) {
	return db.Table(rolesTable).Where("name", "=", name).Value[int64](ctx, "id")
}
