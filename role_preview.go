package larakit

import (
	"go.laravel.com/web"
)

// previewHeader asks a JSON endpoint to answer as a role sees it, by the role's key.
const previewHeader = "X-Larakit-As"

// previewKey is where the session keeps the role whose eyes the panel is seen through. The Roles screen's "See the
// panel as this role" puts it there (POST {panel}/preview), so a reload, a new tab or a plain link sees the panel the
// same way; ending the preview (DELETE {panel}/preview) takes it away.
const previewKey = "larakit.preview"

// previewing is the role the request sees the panel as: the header of a JSON request, or the session's. kept says it
// came from the session.
func (p *Panel) previewing(r *web.Request, api bool) (role string, kept bool) {
	if as := r.Header.Get(previewHeader); api && as != "" {
		return as, false
	}
	if r.URL.Path == p.Path+"/preview" || r.URL.Path == p.Path+"/tenant" || !r.HasSession() {
		// Starting or ending a preview, or choosing a tenant (which ends it), is not a change the preview would refuse.
		return "", false
	}
	as, _ := r.Session().Get(previewKey).(string)
	return as, as != ""
}

// startPreview sees the panel as a role from now on, if the visitor may.
func (p *Panel) startPreview(r *web.Request) *web.Response {
	var body struct {
		Role string `json:"role"`
	}
	if err := r.BindInto(&body); err != nil {
		return web.Fail(err)
	}
	if p.Roles == nil {
		return web.Abort(404)
	}
	given, _ := r.Value(givenKey{}).(*granted)
	if given == nil {
		return web.Abort(403)
	}
	if _, resp := p.preview(r, given, body.Role); resp != nil {
		return resp
	}
	r.Session().Put(previewKey, body.Role)
	return web.JSON(map[string]any{"role": body.Role})
}

// endPreview sees the panel with the visitor's own permissions again.
func (p *Panel) endPreview(r *web.Request) *web.Response {
	if r.HasSession() {
		r.Session().Forget(previewKey)
	}
	return web.NoContent()
}

// preview lets the visitor see the panel as a role: with that role's permissions, and nothing saved.
// It works only for someone who sees the Roles screen and has every permission of the role, so
// nobody sees more than they may. Rules in code still apply.
func (p *Panel) preview(r *web.Request, given *granted, name string) (*granted, *web.Response) {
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
