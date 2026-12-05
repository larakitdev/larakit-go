package larakit

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// People says where the panel finds the people that roles are given to. Every field may be
// left empty: the default is Laravel's users table, with its name and email.
type People struct {
	// Table holds the people. Its id is the one that [Roles.User] gives. Default "users".
	Table string
	// Name is the column with a person's name. Default "name".
	Name string
	// Detail is the column shown under the name, such as an email address. Default "email".
	Detail string
}

// Person is someone a role can be given to.
type Person struct {
	ID     string `json:"id" db:"id"`
	Name   string `json:"name" db:"name"`
	Detail string `json:"detail" db:"detail"`
}

var (
	validColumn   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	validRoleName = regexp.MustCompile(`^[a-z0-9-]{1,50}$`)
)

func (pp People) prepared() (People, error) {
	if pp.Table == "" {
		pp.Table = "users"
	}
	if pp.Name == "" {
		pp.Name = "name"
	}
	if pp.Detail == "" {
		pp.Detail = "email"
	}
	for _, name := range []string{pp.Table, pp.Name, pp.Detail} {
		if !validColumn.MatchString(name) {
			return pp, fmt.Errorf("larakit: Roles.People: %q is not a table or column name", name)
		}
	}
	return pp, nil
}

// rolesPermission opens the role screen.
const rolesPermission = "roles"

// seeing tells the permissions that only let someone look, for the "View only" button.
func seeing(name string) bool {
	switch {
	case strings.HasSuffix(name, ".view"), strings.HasPrefix(name, "widget."), name == "notifications":
		return true
	case strings.HasPrefix(name, "page."):
		return !strings.Contains(name, ".save") && !strings.Contains(name, ".action.")
	}
	return false
}

// screenOn says whether the visitor may use the role screen.
func (p *Panel) rolesScreen(ctx context.Context) bool {
	return p.Roles != nil && p.Roles.Screen && p.Roles.can(ctx, rolesPermission)
}

func (p *Panel) defineRoles(ctx context.Context) any {
	if !p.rolesScreen(ctx) {
		return nil
	}
	return map[string]any{"icon": "shield"}
}

// previewHeader names the role a visitor looks at the panel as. It counts only for someone who
// may use the Roles screen and has every permission of that role; anything else is ignored.
const previewHeader = "X-Larakit-As"

// previewAs is what the visitor may do while looking at the panel as a role, or nil when they
// don't. They get exactly that role's permissions, never more than their own.
func (p *Panel) previewAs(r *web.Request) *granted {
	name := r.Header.Get(previewHeader)
	if name == "" || !p.rolesScreen(r) {
		return nil
	}
	rows, err := db.Select[namedRole](r, "select id, name, label from "+rolesTable+" where name = ?", name)
	if err != nil || len(rows) == 0 {
		return nil
	}
	names, err := rolePermissions(r, rows[0].ID)
	if err != nil || !p.holdsAll(r, names) {
		return nil
	}
	g := &granted{names: make(map[string]bool, len(names)), panel: p, as: &rows[0]}
	if own, ok := r.Value(givenKey{}).(*granted); ok {
		g.id = own.id
	}
	for _, n := range names {
		g.names[n] = true
	}
	return g
}

func (p *Panel) definePreview(ctx context.Context) any {
	g, ok := ctx.Value(givenKey{}).(*granted)
	if !ok || g.as == nil {
		return nil
	}
	return map[string]any{"role": g.as.Name, "label": cmp.Or(g.as.Label, g.as.Name)}
}

func (p *Panel) rolesRoutes(route *routing.Router) {
	if p.Roles == nil || !p.Roles.Screen {
		return
	}
	at := p.Path + "/api/roles"
	route.Get(at, p.listRoles)
	route.Post(at, p.createRole)
	route.Get(at+"/people", p.findPeople)
	route.Get(at+"/person", p.personRoles)
	route.Put(at+"/{role}", p.updateRole)
	route.Delete(at+"/{role}", p.deleteRole)
	route.Get(at+"/{role}/users", p.roleUsers)
	route.Post(at+"/{role}/users", p.giveRole)
	route.Delete(at+"/{role}/users/{user}", p.takeRole)
}

// mine says whether the visitor has a permission, so that they may give it.
func mine(ctx context.Context, permission string) bool {
	g, ok := ctx.Value(givenKey{}).(*granted)
	return ok && (g.super || g.names[permission])
}

type roleRow struct {
	ID    int64  `db:"id"`
	Name  string `db:"name"`
	Label string `db:"label"`
	Users int    `db:"users"`
}

func rolePermissions(ctx context.Context, id int64) ([]string, error) {
	return db.Select[string](ctx, "select permission from "+permissionsTable+" where role_id = ? order by permission", id)
}

func (p *Panel) listRoles(r *web.Request) *web.Response {
	if !p.rolesScreen(r) {
		return web.Abort(403)
	}
	rows, err := db.Select[roleRow](r, "select r.id, r.name, r.label, (select count(*) from "+membersTable+
		" u where u.role_id = r.id) as users from "+rolesTable+" r order by r.label, r.name")
	if err != nil {
		return web.Fail(err)
	}
	roles := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		names, err := rolePermissions(r, row.ID)
		if err != nil {
			return web.Fail(err)
		}
		roles = append(roles, map[string]any{"name": row.Name, "label": row.Label, "users": row.Users,
			"permissions": names, "yours": p.holdsAll(r, names)})
	}
	permissions := make([]map[string]any, 0, len(p.permissions))
	for _, perm := range p.permissions {
		permissions = append(permissions, map[string]any{"name": perm.Name, "label": word(r, perm.Label), "group": word(r, perm.Group),
			"view": seeing(perm.Name), "yours": mine(r, perm.Name)})
	}
	return web.JSON(map[string]any{"roles": roles, "permissions": permissions})
}

// holdsAll says whether the visitor has every permission of a role, which they need to change it.
// A permission the panel no longer has opens nothing, so it doesn't count.
func (p *Panel) holdsAll(ctx context.Context, names []string) bool {
	for _, n := range names {
		if p.known(n) && !mine(ctx, n) {
			return false
		}
	}
	return true
}

func (p *Panel) known(name string) bool {
	return slices.ContainsFunc(p.permissions, func(perm Permission) bool { return perm.Name == name })
}

type roleInput struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Permissions []string `json:"permissions"`
}

// merged is what a role keeps after the visitor saved it: the permissions they have come from
// what they sent, and the others stay as they were. Names the panel doesn't know are dropped.
func (p *Panel) merged(ctx context.Context, before, sent []string) []string {
	out := []string{}
	for _, perm := range p.permissions {
		has := slices.Contains(before, perm.Name)
		if mine(ctx, perm.Name) {
			has = slices.Contains(sent, perm.Name)
		}
		if has {
			out = append(out, perm.Name)
		}
	}
	return out
}

func checkRole(r *web.Request, in roleInput) *web.Response {
	in.Label = strings.TrimSpace(in.Label)
	switch {
	case in.Label == "":
		return web.Invalid("label", say(r, "roles.needsName"))
	case utf8.RuneCountInString(in.Label) > 100:
		return web.Invalid("label", say(r, "roles.nameTooLong"))
	case len(in.Permissions) > 5000:
		return web.Abort(422)
	}
	return nil
}

func (p *Panel) createRole(r *web.Request) *web.Response {
	if !p.rolesScreen(r) {
		return web.Abort(403)
	}
	in, err := r.JSON[roleInput]()
	if err != nil {
		return web.Abort(422)
	}
	if res := checkRole(r, in); res != nil {
		return res
	}
	if !validRoleName.MatchString(in.Name) {
		return web.Invalid("name", say(r, "roles.keyRule"))
	}
	if _, err := roleID(r, in.Name); err == nil {
		return web.Invalid("name", "A role has this name already.")
	}
	if err := SaveRole(r, Role{Name: in.Name, Label: strings.TrimSpace(in.Label), Permissions: p.merged(r, nil, in.Permissions)}); err != nil {
		return web.Fail(err)
	}
	return web.Created(map[string]any{"message": say(r, "roles.created")})
}

// role finds the role of the address and checks that the visitor may change it.
func (p *Panel) role(r *web.Request) (int64, []string, *web.Response) {
	if !p.rolesScreen(r) {
		return 0, nil, web.Abort(403)
	}
	id, err := roleID(r, r.PathValue("role"))
	if err != nil {
		return 0, nil, web.Abort(404)
	}
	names, err := rolePermissions(r, id)
	if err != nil {
		return 0, nil, web.Fail(err)
	}
	if !p.holdsAll(r, names) {
		return 0, nil, web.Abort(403)
	}
	return id, names, nil
}

func (p *Panel) updateRole(r *web.Request) *web.Response {
	_, before, res := p.role(r)
	if res != nil {
		return res
	}
	in, err := r.JSON[roleInput]()
	if err != nil {
		return web.Abort(422)
	}
	if res := checkRole(r, in); res != nil {
		return res
	}
	name := r.PathValue("role")
	if err := SaveRole(r, Role{Name: name, Label: strings.TrimSpace(in.Label), Permissions: p.merged(r, before, in.Permissions)}); err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"message": say(r, "roles.saved")})
}

func (p *Panel) deleteRole(r *web.Request) *web.Response {
	if _, _, res := p.role(r); res != nil {
		return res
	}
	if err := DeleteRole(r, r.PathValue("role")); err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"message": say(r, "roles.deleted")})
}

// peopleSQL selects people, with their id as text whatever its type.
func (p *Panel) peopleSQL(ctx context.Context) string {
	pp, dialect := p.Roles.people, db.From(ctx).Dialect()
	text := "char(64)"
	if dialect != db.MySQL {
		text = "text"
	}
	q := dialect.Quote
	return "select cast(" + q("id") + " as " + text + ") as id, " + q(pp.Name) + " as name, " + q(pp.Detail) + " as detail from " + q(pp.Table)
}

func (p *Panel) findPeople(r *web.Request) *web.Response {
	if !p.rolesScreen(r) {
		return web.Abort(403)
	}
	text := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(text) > 100 {
		return web.Invalid("q", say(r, "server.searchTooLong"))
	}
	sql, args, dialect := p.peopleSQL(r), []any{}, db.From(r).Dialect()
	if text != "" {
		pattern := like(text)
		name, a := fold(dialect, dialect.Quote(p.Roles.people.Name), pattern)
		detail, b := fold(dialect, dialect.Quote(p.Roles.people.Detail), pattern)
		sql += " where (" + name + ") or (" + detail + ")"
		args = append(append(args, a...), b...)
	}
	people, err := db.Select[Person](r, sql+" order by "+dialect.Quote(p.Roles.people.Name)+" limit 20", args...)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"people": people})
}

// person finds people by id. The ids are text in the roles' tables, so they are compared as text.
func (p *Panel) personByID(ctx context.Context, ids []string) ([]Person, error) {
	if len(ids) == 0 {
		return []Person{}, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(ids)), ", ")
	args := make([]any, len(ids))
	numbers := true
	for i, id := range ids {
		args[i] = id
		if _, err := strconv.ParseInt(id, 10, 64); err != nil {
			numbers = false
		}
	}
	// A number is compared as a number, so a database that keeps ids as numbers can use its index.
	if numbers {
		for i, id := range ids {
			args[i], _ = strconv.ParseInt(id, 10, 64)
		}
	}
	return db.Select[Person](ctx, p.peopleSQL(ctx)+" where "+db.From(ctx).Dialect().Quote("id")+" in ("+marks+")", args...)
}

func (p *Panel) roleUsers(r *web.Request) *web.Response {
	if !p.rolesScreen(r) {
		return web.Abort(403)
	}
	id, err := roleID(r, r.PathValue("role"))
	if err != nil {
		return web.Abort(404)
	}
	ids, err := db.Select[string](r, "select user_id from "+membersTable+" where role_id = ? order by user_id", id)
	if err != nil {
		return web.Fail(err)
	}
	found, err := p.personByID(r, ids)
	if err != nil {
		return web.Fail(err)
	}
	byID := map[string]Person{}
	for _, f := range found {
		byID[f.ID] = f
	}
	users := make([]Person, 0, len(ids))
	for _, id := range ids {
		// Someone who is no longer among the people still has the role, so they are shown by id.
		person, ok := byID[id]
		if !ok {
			person = Person{ID: id, Name: id}
		}
		users = append(users, person)
	}
	slices.SortStableFunc(users, func(a, b Person) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return web.JSON(map[string]any{"users": users, "you": p.Roles.User(r)})
}

type memberInput struct {
	User string `json:"user"`
}

// member checks that the visitor may give or take the role of the address from someone else.
func (p *Panel) member(r *web.Request, user string) *web.Response {
	if _, _, res := p.role(r); res != nil {
		return res
	}
	if user == "" {
		return web.Invalid("user", say(r, "roles.chooseSomeone"))
	}
	if samePerson(user, p.Roles.User(r)) {
		return web.JSON(map[string]any{"message": say(r, "roles.ownRoles")}).WithStatus(403)
	}
	return nil
}

func (p *Panel) giveRole(r *web.Request) *web.Response {
	in, err := r.JSON[memberInput]()
	if err != nil {
		return web.Abort(422)
	}
	if res := p.member(r, in.User); res != nil {
		return res
	}
	found, err := p.personByID(r, []string{in.User})
	if err != nil {
		return web.Fail(err)
	}
	if len(found) == 0 {
		return web.Invalid("user", say(r, "roles.noPerson"))
	}
	if err := GiveRole(r, in.User, r.PathValue("role")); err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"message": say(r, "roles.given")})
}

func (p *Panel) takeRole(r *web.Request) *web.Response {
	if res := p.member(r, r.PathValue("user")); res != nil {
		return res
	}
	if err := TakeRole(r, r.PathValue("user"), r.PathValue("role")); err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"message": say(r, "roles.taken")})
}

// personRoles says what someone can do and why: whether they are a super admin, and their roles
// with the permissions of each.
func (p *Panel) personRoles(r *web.Request) *web.Response {
	if !p.rolesScreen(r) {
		return web.Abort(403)
	}
	user := r.URL.Query().Get("id")
	if user == "" {
		return web.Abort(404)
	}
	type held struct {
		ID    int64  `db:"id" json:"-"`
		Name  string `db:"name" json:"name"`
		Label string `db:"label" json:"label"`
		// Permissions are the role's own, also those the panel no longer has.
		Permissions []string `db:"-" json:"permissions"`
	}
	roles, err := db.Select[held](r, "select "+rolesTable+".id, "+rolesTable+".name, "+rolesTable+".label from "+rolesTable+
		" join "+membersTable+" on "+membersTable+".role_id = "+rolesTable+".id where "+membersTable+".user_id = ? order by "+rolesTable+".label, "+rolesTable+".name", user)
	if err != nil {
		return web.Fail(err)
	}
	for i := range roles {
		if roles[i].Permissions, err = rolePermissions(r, roles[i].ID); err != nil {
			return web.Fail(err)
		}
	}
	// A super admin by the list is known for anyone; by Super only for the visitor.
	super := slices.Contains(p.Roles.SuperAdmins, user)
	if g, ok := r.Value(givenKey{}).(*granted); ok && g.id == user && g.super {
		super = true
	}
	found, err := p.personByID(r, []string{user})
	if err != nil {
		return web.Fail(err)
	}
	if len(found) == 0 {
		if len(roles) == 0 && !super {
			return web.Abort(404)
		}
		// Someone who is no longer among the people still has their roles, so they are shown by id.
		found = []Person{{ID: user, Name: user}}
	}
	return web.JSON(map[string]any{"person": found[0], "super": super, "roles": roles})
}

// samePerson compares ids as a database may: a database that ignores case or trailing spaces
// would take "7 " for "7", so nobody gets past the rule about their own roles that way.
func samePerson(a, b string) bool {
	return a != "" && strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
