package larakit

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/larakitdev/larakit-go/action"
	"go.laravel.com/db"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// RolesScreenOption configures the built-in roles & permissions management screen.
type RolesScreenOption func(*rolesScreen)

// RolesScreenSlug sets the URL slug of the roles screen (default "roles").
func RolesScreenSlug(slug string) RolesScreenOption {
	return func(s *rolesScreen) { s.name = slug }
}

// RolesScreenLabel sets the menu and page title of the roles screen (default "Roles").
func RolesScreenLabel(label string) RolesScreenOption {
	return func(s *rolesScreen) { s.label = label }
}

// RolesScreenIcon sets the menu icon of the roles screen (default "shield").
func RolesScreenIcon(icon string) RolesScreenOption {
	return func(s *rolesScreen) { s.icon = icon }
}

// RolesScreenGroup places the roles screen under a menu group heading.
func RolesScreenGroup(group string) RolesScreenOption {
	return func(s *rolesScreen) { s.group = group }
}

// RolesScreenAllow restricts who may access the roles screen in addition to the panel's gate.
func RolesScreenAllow(allow func(ctx context.Context) bool) RolesScreenOption {
	return func(s *rolesScreen) { s.allow = allow }
}

// RolesScreen adds a built-in roles & permissions management screen to the panel.
// It integrates natively with [Roles], [Panel.Permissions], and active tenant scoping.
func (p *Panel) RolesScreen(opts ...RolesScreenOption) *Panel {
	s := &rolesScreen{
		panel: p,
		name:  "roles",
		label: "Roles",
		icon:  "shield",
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	p.rolesScreen = s
	return p
}

type rolesScreen struct {
	panel *Panel
	name  string
	label string
	icon  string
	group string
	allow func(ctx context.Context) bool
	gate  gate
}

type roleInput struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Permissions []string `json:"permissions"`
}

func (s *rolesScreen) key() string { return s.name }

func (s *rolesScreen) prepare() error {
	if s.label == "" {
		return fmt.Errorf("larakit: roles screen %q needs a label", s.name)
	}
	return nil
}

func (s *rolesScreen) check(map[string]bool) error { return nil }

func (s *rolesScreen) bind(g gate) { s.gate = g }

func (s *rolesScreen) permissions() []Permission {
	return []Permission{
		{Name: s.name + ".view", Label: "View", Group: s.label},
		{Name: s.name + ".create", Label: "Create", Group: s.label},
		{Name: s.name + ".update", Label: "Update", Group: s.label},
		{Name: s.name + ".action.delete", Label: "Delete", Group: s.label},
	}
}

func (s *rolesScreen) visible(ctx context.Context) bool {
	return s.gate.allows(ctx, s.name+".view") && (s.allow == nil || s.allow(ctx))
}

func (s *rolesScreen) canCreate(ctx context.Context) bool {
	return s.visible(ctx) && s.gate.allows(ctx, s.name+".create")
}

func (s *rolesScreen) canUpdate(ctx context.Context) bool {
	return s.visible(ctx) && s.gate.allows(ctx, s.name+".update")
}

func (s *rolesScreen) canDelete(ctx context.Context) bool {
	return s.visible(ctx) && s.gate.allows(ctx, s.name+".action.delete")
}

func (s *rolesScreen) icons() []string { return []string{s.icon, "trash"} }

func (s *rolesScreen) lookup(*web.Request, string) (map[string]any, error) { return nil, nil }

func (s *rolesScreen) badge(context.Context) (int, error) { return 0, nil }

func (s *rolesScreen) menuGroup() string { return s.group }

func (s *rolesScreen) columns(ctx context.Context) []Column {
	return []Column{
		Text("name", say(ctx, "roles.key")).Sortable().Searchable(),
		Text("label", say(ctx, "roles.name")).Sortable().Searchable(),
		Badge("permissions_count", say(ctx, "roles.permissions")),
		Text("users_count", say(ctx, "roles.people")),
	}
}

func (s *rolesScreen) fields(ctx context.Context) []Field {
	perms := s.panel.Permissions()
	choices := make([]Choice, 0, len(perms))
	for _, perm := range perms {
		choices = append(choices, Choice{
			Value:       perm.Name,
			Label:       word(ctx, perm.Label),
			Group:       word(ctx, perm.Group),
			Description: perm.Name,
		})
	}
	return []Field{
		TextInput("name").Label(say(ctx, "roles.key")).Required().DisabledOn(Edit),
		TextInput("label").Label(say(ctx, "roles.name")).Required(),
		CheckboxList("permissions").Label(say(ctx, "roles.permissions")).Choices(choices...).Searchable().SelectAll().ConfirmChanges().Columns(2),
	}
}

func (s *rolesScreen) define(ctx context.Context) map[string]any {
	fields := s.fields(ctx)
	items := make([]any, 0, len(fields))
	for _, f := range fields {
		items = append(items, map[string]any{"field": f.Key})
	}
	del := said(ctx, action.New("delete", "Delete", func(context.Context, *None) (string, error) { return "", nil }).
		Confirm("Delete this record? This can't be undone.").
		Danger().Icon("trash").Info)
	actions := []action.Info{}
	bulk := []action.Info{}
	if s.canDelete(ctx) {
		actions = append(actions, del)
		bulk = append(bulk, del)
	}
	return map[string]any{
		"name":          s.name,
		"label":         word(ctx, s.label),
		"icon":          s.icon,
		"group":         s.group,
		"canCreate":     s.canCreate(ctx),
		"view":          false,
		"columns":       s.columns(ctx),
		"fields":        fields,
		"form":          map[string]any{"fields": fields, "items": items, "columns": 1},
		"actions":       actions,
		"filters":       []Field{},
		"bulk":          bulk,
		"headerActions": []action.Info{},
		"sort":          "name",
		"perPage":       pageSize,
		"perPages":      []int{pageSize, 50, 100},
		"table":         tableLook{Empty: say(ctx, "roles.none")},
	}
}

func (s *rolesScreen) routes(route *routing.Router, prefix string) {
	base := prefix + "/api/" + s.name
	seen := func(h func(r *web.Request) *web.Response) func(r *web.Request) *web.Response {
		return func(r *web.Request) *web.Response {
			if !s.visible(r) {
				return web.Abort(403)
			}
			return h(r)
		}
	}
	route.Get(base, seen(s.index))
	route.Post(base, seen(s.store))
	route.Post(base+"/bulk/{action}", seen(s.bulk))
	route.Get(base+"/{id}", seen(s.show))
	route.Put(base+"/{id}", seen(s.edit))
	route.Post(base+"/{id}/actions/{action}", seen(s.act))
}

// rowCan says what the visitor may do with a role. A role that allows something the visitor may
// not do is only seen, so nobody gives more than they have.
func (s *rolesScreen) rowCan(ctx context.Context, name string, perms []string) map[string]any {
	actions := []string{}
	bulk := []string{}
	yours := s.panel.holdsAll(ctx, perms)
	if yours && s.canDelete(ctx) {
		actions = append(actions, "delete")
		bulk = append(bulk, "delete")
	}
	out := map[string]any{"update": yours && s.canUpdate(ctx), "actions": actions, "bulk": bulk}
	// The panel can be seen as a role the visitor fully has, but not from inside a preview.
	if g, ok := ctx.Value(givenKey{}).(*granted); yours && ok && g.preview == nil {
		out["preview"] = name
	}
	return out
}

func (s *rolesScreen) rowCells(r roleRow, permCount, userCount int) map[string]any {
	return map[string]any{
		"name":              r.Name,
		"label":             r.Label,
		"permissions_count": permCount,
		"users_count":       userCount,
	}
}

func (s *rolesScreen) index(r *web.Request) *web.Response {
	q := r.URL.Query()
	sizes := []int{pageSize, 50, 100}
	size := pageSize
	if text := q.Get("perPage"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || !slices.Contains(sizes, n) {
			return web.Invalid("perPage", say(r, "server.notSize"))
		}
		size = n
	}
	pageNum := 1
	if text := q.Get("page"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 {
			return web.Invalid("page", say(r, "server.notPage"))
		}
		pageNum = n
	}
	sortParam := cmp.Or(q.Get("sort"), "name")
	sortKey, desc := strings.CutPrefix(sortParam, "-")
	if sortKey != "name" && sortKey != "label" {
		return web.Invalid("sort", say(r, "server.notSortable"))
	}
	rows, perms, users, err := loadRoleRows(r, TenantID(r))
	if err != nil {
		return web.Fail(err)
	}
	if searchText := strings.ToLower(strings.TrimSpace(q.Get("search"))); searchText != "" {
		rows = slices.DeleteFunc(rows, func(row roleRow) bool {
			return !strings.Contains(strings.ToLower(row.Name), searchText) &&
				!strings.Contains(strings.ToLower(row.Label), searchText)
		})
	}
	slices.SortStableFunc(rows, func(a, b roleRow) int {
		var c int
		if sortKey == "label" {
			c = cmp.Compare(a.Label, b.Label)
		} else {
			c = cmp.Compare(a.Name, b.Name)
		}
		if desc {
			return -c
		}
		return c
	})
	total := len(rows)
	lastPage := max(1, (total+size-1)/size)
	start := min((pageNum-1)*size, total)
	end := min(start+size, total)
	out := make([]map[string]any, 0, end-start)
	for _, row := range rows[start:end] {
		out = append(out, map[string]any{
			"id":    strconv.FormatInt(row.ID, 10),
			"cells": s.rowCells(row, len(perms[row.ID]), users[row.ID]),
			"can":   s.rowCan(r, row.Name, perms[row.ID]),
		})
	}
	return web.JSON(map[string]any{
		"data":     out,
		"total":    total,
		"page":     pageNum,
		"lastPage": lastPage,
	})
}

func (s *rolesScreen) findRole(ctx context.Context, idStr string) (roleRow, []string, int, *web.Response) {
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id < 1 {
		return roleRow{}, nil, 0, web.Abort(404)
	}
	q := scopeRoleTenant(db.Table(rolesTable).Select("id", "name", "label", "tenant").Where(rolesTable+".id", "=", id), TenantID(ctx))
	row, err := q.First[roleRow](ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return roleRow{}, nil, 0, web.Abort(404)
		}
		return roleRow{}, nil, 0, web.Fail(err)
	}
	perms, err := db.Table(permissionsTable).Where("role_id", "=", row.ID).OrderBy("permission").Pluck[string](ctx, "permission")
	if err != nil {
		return roleRow{}, nil, 0, web.Fail(err)
	}
	if perms == nil {
		perms = []string{}
	}
	usersCount, err := db.Table(membersTable).Where("role_id", "=", row.ID).Count(ctx)
	if err != nil {
		return roleRow{}, nil, 0, web.Fail(err)
	}
	return row, perms, usersCount, nil
}

func (s *rolesScreen) roleState(row roleRow, perms []string) (string, map[string]any, error) {
	if perms == nil {
		perms = []string{}
	}
	values := map[string]any{
		"name":        row.Name,
		"label":       row.Label,
		"permissions": perms,
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw)), values, nil
}

func (s *rolesScreen) show(r *web.Request) *web.Response {
	row, perms, usersCount, fail := s.findRole(r, r.PathValue("id"))
	if fail != nil {
		return fail
	}
	version, values, err := s.roleState(row, perms)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{
		"id":      strconv.FormatInt(row.ID, 10),
		"version": version,
		"values":  values,
		"cells":   s.rowCells(row, len(perms), usersCount),
		"can":     s.rowCan(r, row.Name, perms),
		// How many people a change to the role reaches, said before it is saved.
		"affects": usersCount,
	})
}

// validatePermissions checks the permissions sent for a role. Those the visitor doesn't have are
// left out, so nobody makes a role stronger than themselves.
func (s *rolesScreen) validatePermissions(ctx context.Context, perms []string) ([]string, *web.Response) {
	allowed := map[string]bool{}
	for _, p := range s.panel.Permissions() {
		allowed[p.Name] = true
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(perms))
	for _, p := range perms {
		if !allowed[p] {
			return nil, web.Invalid("permissions", say(ctx, "roles.unknownPermission", "name", p))
		}
		if !seen[p] && s.panel.holdsAll(ctx, []string{p}) {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out, nil
}

func (s *rolesScreen) store(r *web.Request) *web.Response {
	if !s.canCreate(r) {
		return web.Abort(403)
	}
	in, err := r.JSON[roleInput]()
	if err != nil {
		return web.Fail(err)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return web.Invalid("name", say(r, "roles.needsName"))
	}
	label := strings.TrimSpace(in.Label)
	if label == "" {
		return web.Invalid("label", say(r, "roles.needsLabel"))
	}
	perms, bad := s.validatePermissions(r, in.Permissions)
	if bad != nil {
		return bad
	}
	tenant := TenantID(r)
	if _, err := roleID(r, name, tenant); err == nil {
		return web.Invalid("name", say(r, "roles.nameTaken"))
	} else if !db.IsNotFound(err) {
		return web.Fail(err)
	}
	if err := SaveRole(r, Role{Name: name, Label: label, Permissions: perms, Tenant: tenant}); err != nil {
		return web.Fail(err)
	}
	id, err := roleID(r, name, tenant)
	if err != nil {
		return web.Fail(err)
	}
	return web.Created(map[string]any{"id": strconv.FormatInt(id, 10)})
}

func (s *rolesScreen) edit(r *web.Request) *web.Response {
	if !s.canUpdate(r) {
		return web.Abort(403)
	}
	row, currentPerms, _, fail := s.findRole(r, r.PathValue("id"))
	if fail != nil {
		return fail
	}
	if !s.panel.holdsAll(r, currentPerms) {
		return web.Abort(403)
	}
	had := r.Header.Get("X-Larakit-Version")
	if had == "" {
		return web.Abort(428)
	}
	now, values, err := s.roleState(row, currentPerms)
	if err != nil {
		return web.Fail(err)
	}
	if had != now {
		return web.JSON(map[string]any{"message": say(r, "server.changed"), "version": now, "values": values}).WithStatus(409)
	}
	in, err := r.JSON[roleInput]()
	if err != nil {
		return web.Fail(err)
	}
	label := strings.TrimSpace(in.Label)
	if label == "" {
		return web.Invalid("label", say(r, "roles.needsLabel"))
	}
	perms, bad := s.validatePermissions(r, in.Permissions)
	if bad != nil {
		return bad
	}
	if err := SaveRole(r, Role{Name: row.Name, Label: label, Permissions: perms, Tenant: TenantID(r)}); err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"id": strconv.FormatInt(row.ID, 10)})
}

func (s *rolesScreen) act(r *web.Request) *web.Response {
	if r.PathValue("action") != "delete" {
		return web.Abort(404)
	}
	if !s.canDelete(r) {
		return web.Abort(403)
	}
	row, perms, _, fail := s.findRole(r, r.PathValue("id"))
	if fail != nil {
		return fail
	}
	if !s.panel.holdsAll(r, perms) {
		return web.Abort(403)
	}
	if err := DeleteRole(r, row.Name); err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"message": say(r, "server.deleted")})
}

func (s *rolesScreen) bulk(r *web.Request) *web.Response {
	if r.PathValue("action") != "delete" {
		return web.Abort(404)
	}
	if !s.canDelete(r) {
		return web.Abort(403)
	}
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return web.Abort(422)
	}
	if len(body.IDs) == 0 {
		return web.Invalid("ids", say(r, "server.chooseRecord"))
	}
	if len(body.IDs) > 500 {
		return web.Invalid("ids", say(r, "server.chooseAtMost"))
	}
	ids := make([]int64, 0, len(body.IDs))
	for _, raw := range body.IDs {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return web.JSON(map[string]any{"message": say(r, "server.deletedCount", "count", 0)})
	}
	var deleted int
	err := db.Transaction(r, func(ctx context.Context) error {
		matched, err := scopeRoleTenant(db.Table(rolesTable).WhereIn(rolesTable+".id", ids), TenantID(ctx)).
			Pluck[int64](ctx, rolesTable+".id")
		if err != nil {
			return err
		}
		for _, id := range matched {
			perms, err := rolePermissions(ctx, id)
			if err != nil {
				return err
			}
			// A role that allows more than the visitor may do stays.
			if !s.panel.holdsAll(ctx, perms) {
				continue
			}
			if err := deleteRoleByID(ctx, id); err != nil {
				return err
			}
			deleted++
		}
		return nil
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"message": say(r, "server.deletedCount", "count", deleted)})
}
