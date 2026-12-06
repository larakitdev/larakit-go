package larakit

import (
	"cmp"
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
}

// Role is a named set of permissions.
type Role struct {
	Name        string
	Label       string
	Permissions []string
	Tenant      string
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

// rolesTenantMigration scopes role uniqueness by tenant so different tenants can define
// roles with the same name while global (empty-tenant) roles remain unchanged.
var rolesTenantMigration = db.Migration{Name: "2026_12_05_000001_scope_larakit_roles_by_tenant", Run: func(ctx context.Context) error {
	if _, err := db.Table(rolesTable).WhereNull("tenant").Update(ctx, db.Values{"tenant": ""}); err != nil {
		return err
	}
	return schema.Alter(ctx, rolesTable, func(t *schema.Blueprint) {
		t.DropUnique("larakit_roles_name_unique")
		t.Unique("name", "tenant")
	})
}}

// granted is what one visitor may do. It is read once for each request.
type granted struct {
	super bool
	names map[string]bool
	panel *Panel
	id    string // the visitor's id, read once
	// preview is the role the panel is seen as, if any: then names are that role's.
	preview *previewed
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
	q := db.Table(permissionsTable).
		Join(membersTable, membersTable+".role_id", "=", permissionsTable+".role_id").
		Join(rolesTable, rolesTable+".id", "=", permissionsTable+".role_id").
		Where(membersTable+".user_id", "=", id)
	names, err := scopeRoleTenant(q, TenantID(ctx)).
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
// When role.Tenant is empty, it scopes the role to the active tenant in ctx (if any).
func SaveRole(ctx context.Context, role Role) error {
	if role.Name == "" {
		return errors.New("larakit: a role needs a name")
	}
	tenant := cmp.Or(role.Tenant, TenantID(ctx))
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := db.Table(rolesTable).Upsert(ctx, []db.Values{{"name": role.Name, "label": role.Label, "tenant": tenant}}, []string{"name", "tenant"}, []string{"label"}); err != nil {
			return err
		}
		id, err := roleID(ctx, role.Name, tenant)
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

// DeleteRole deletes a role in the active tenant (or global scope when tenancy is inactive).
// The people who had it lose what it gave.
func DeleteRole(ctx context.Context, name string) error {
	tenant := TenantID(ctx)
	return db.Transaction(ctx, func(ctx context.Context) error {
		id, err := roleID(ctx, name, tenant)
		if err != nil {
			if db.IsNotFound(err) {
				return nil
			}
			return err
		}
		return deleteRoleByID(ctx, id)
	})
}

func deleteRoleByID(ctx context.Context, id int64) error {
	if _, err := db.Table(permissionsTable).Where("role_id", "=", id).Delete(ctx); err != nil {
		return err
	}
	if _, err := db.Table(membersTable).Where("role_id", "=", id).Delete(ctx); err != nil {
		return err
	}
	_, err := db.Table(rolesTable).Where("id", "=", id).Delete(ctx)
	return err
}

// GiveRole gives a role in the active tenant to a user. It counts from their next request.
func GiveRole(ctx context.Context, user, role string) error {
	id, err := roleID(ctx, role, TenantID(ctx))
	if err != nil {
		return err
	}
	_, err = db.Table(membersTable).InsertOrIgnore(ctx, db.Values{"role_id": id, "user_id": user})
	return err
}

// TakeRole takes a role in the active tenant from a user. It counts from their next request.
func TakeRole(ctx context.Context, user, role string) error {
	id, err := roleID(ctx, role, TenantID(ctx))
	if err != nil {
		return err
	}
	_, err = db.Table(membersTable).Where("role_id", "=", id).Where("user_id", "=", user).Delete(ctx)
	return err
}

// RolesOf lists the names of a user's roles in the active tenant (or global scope).
func RolesOf(ctx context.Context, user string) ([]string, error) {
	q := db.Table(rolesTable).
		Join(membersTable, membersTable+".role_id", "=", rolesTable+".id").
		Where(membersTable+".user_id", "=", user)
	return scopeRoleTenant(q, TenantID(ctx)).
		OrderBy(rolesTable + ".name").
		Pluck[string](ctx, rolesTable+".name")
}

// ListRoles returns all roles and their permissions for the active tenant (or global scope).
func ListRoles(ctx context.Context) ([]Role, error) {
	rows, perms, _, err := loadRoleRows(ctx, TenantID(ctx))
	if err != nil {
		return nil, err
	}
	out := make([]Role, 0, len(rows))
	for _, r := range rows {
		tenant := ""
		if r.Tenant != nil {
			tenant = *r.Tenant
		}
		out = append(out, Role{
			Name:        r.Name,
			Label:       r.Label,
			Permissions: append([]string{}, perms[r.ID]...),
			Tenant:      tenant,
		})
	}
	return out, nil
}

// GetRole returns one role and its permissions for the active tenant (or global scope), or nil when there is none.
func GetRole(ctx context.Context, name string) (*Role, error) {
	all, err := ListRoles(ctx)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].Name == name {
			return &all[i], nil
		}
	}
	return nil, nil
}

type roleRow struct {
	ID     int64   `db:"id"`
	Name   string  `db:"name"`
	Label  string  `db:"label"`
	Tenant *string `db:"tenant"`
}

func scopeRoleTenant(q *db.Query, tenant string) *db.Query {
	if tenant != "" {
		return q.WhereEq(rolesTable+".tenant", tenant)
	}
	return q.WhereGroup(func(g *db.Query) *db.Query {
		return g.WhereEq(rolesTable+".tenant", "").OrWhereRaw(rolesTable + ".tenant IS NULL")
	})
}

func loadRoleRows(ctx context.Context, tenant string) ([]roleRow, map[int64][]string, map[int64]int, error) {
	rows, err := scopeRoleTenant(db.Table(rolesTable).Select("id", "name", "label", "tenant"), tenant).
		OrderBy("name").
		Get[roleRow](ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	perms := make(map[int64][]string, len(rows))
	users := make(map[int64]int, len(rows))
	if len(rows) == 0 {
		return rows, perms, users, nil
	}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	type permRow struct {
		RoleID     int64  `db:"role_id"`
		Permission string `db:"permission"`
	}
	permRows, err := db.Table(permissionsTable).Select("role_id", "permission").WhereIn("role_id", ids).OrderBy("permission").Get[permRow](ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, pr := range permRows {
		perms[pr.RoleID] = append(perms[pr.RoleID], pr.Permission)
	}
	type memberRow struct {
		RoleID int64 `db:"role_id"`
	}
	memberRows, err := db.Table(membersTable).Select("role_id").WhereIn("role_id", ids).Get[memberRow](ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, mr := range memberRows {
		users[mr.RoleID]++
	}
	return rows, perms, users, nil
}

func roleID(ctx context.Context, name, tenant string) (int64, error) {
	q := db.Table(rolesTable).Where(rolesTable+".name", "=", name)
	return scopeRoleTenant(q, tenant).Value[int64](ctx, rolesTable+".id")
}
