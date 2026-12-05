package larakit

import (
	"net/http"

	"go.laravel.com/web"
)

// previewHeader asks to see the panel as a role, by its key. The Roles screen's "See the panel as
// this role" sends it.
const previewHeader = "X-Larakit-As"

// preview lets the visitor see the panel as a role: with that role's permissions, and nothing saved.
// It works only for someone who sees the Roles screen and has every permission of the role, so
// nobody sees more than they may. Rules in code still apply.
func (p *Panel) preview(r *web.Request, given *granted) (*granted, *web.Response) {
	name := r.Header.Get(previewHeader)
	if p.rolesScreen == nil || !p.rolesScreen.visible(r) {
		return nil, web.Abort(403)
	}
	rows, perms, _, err := loadRoleRows(r, TenantID(r))
	if err != nil {
		return nil, web.Fail(err)
	}
	for _, row := range rows {
		if row.Name != name {
			continue
		}
		if !p.holdsAll(r, perms[row.ID]) {
			return nil, web.Abort(403)
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			return nil, web.JSON(map[string]any{"message": say(r, "roles.previewOnly")}).WithStatus(403)
		}
		as := &granted{names: make(map[string]bool, len(perms[row.ID])), panel: p, id: given.id, preview: &previewed{Role: row.Name, Label: row.Label}}
		for _, n := range perms[row.ID] {
			as.names[n] = true
		}
		return as, nil
	}
	return nil, web.Abort(404)
}

// previewed is the role the panel is seen as.
type previewed struct {
	Role  string `json:"role"`
	Label string `json:"label"`
}
