package larakit

import (
	"context"
	"slices"
	"strings"

	"go.laravel.com/web"
)

// Tenant represents one tenant workspace in a multi-tenant panel.
type Tenant struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Slug   string `json:"slug,omitempty"`
	Avatar string `json:"avatar,omitempty"`
	Color  string `json:"color,omitempty"`
}

// TenancyMeta describes the panel's multi-tenancy state in /api/panel.
type TenancyMeta struct {
	Enabled bool     `json:"enabled"`
	Tenants []Tenant `json:"tenants"`
	Active  string   `json:"active,omitempty"`
}

type (
	tenantKey      struct{}
	tenantsListKey struct{}
)

// WithTenant returns a copy of ctx carrying the active tenant.
func WithTenant(ctx context.Context, tenant Tenant) context.Context {
	return context.WithValue(ctx, tenantKey{}, tenant)
}

// CurrentTenant returns the active tenant stored in ctx, if any.
func CurrentTenant(ctx context.Context) (Tenant, bool) {
	if ctx == nil {
		return Tenant{}, false
	}
	t, ok := ctx.Value(tenantKey{}).(Tenant)
	return t, ok && t.ID != ""
}

// TenantID returns the active tenant's ID from ctx, or "" when tenancy is inactive.
func TenantID(ctx context.Context) string {
	t, _ := CurrentTenant(ctx)
	return t.ID
}

// tenantKeyInSession is where the session keeps the tenant the visitor chose with the tenant switcher
// (POST {panel}/tenant), so pages, a reload, a new tab and the JSON endpoints all show the same tenant.
const tenantKeyInSession = "larakit.tenant"

// Tenancy enables multi-tenancy on the panel. fn returns the tenants that the authenticated
// visitor may access. On every authenticated panel request, pages included, Larakit resolves the
// active tenant: the one chosen with the tenant switcher and kept in the session (POST {panel}/tenant),
// or the first tenant when none was chosen or the chosen one is no longer allowed. A JSON request
// under {panel}/api/ may name another tenant with the X-Larakit-Tenant header (or the "tenant" query
// parameter); an unauthorized or unknown tenant ID named that way is answered with 403 Forbidden.
func (p *Panel) Tenancy(fn func(ctx context.Context) ([]Tenant, error)) *Panel {
	p.tenancy = fn
	return p
}

// resolveTenancy resolves the visitor's allowed tenants and active tenant for a panel request. Only a JSON
// request (api) may name a tenant itself; otherwise the session's choice holds.
func (p *Panel) resolveTenancy(r *web.Request, api bool) (*web.Request, *web.Response) {
	if p.tenancy == nil {
		return r, nil
	}
	tenants, err := p.tenancy(r)
	if err != nil {
		return r, web.Fail(err)
	}
	if tenants == nil {
		tenants = []Tenant{}
	}
	find := func(id string) (Tenant, bool) {
		i := slices.IndexFunc(tenants, func(t Tenant) bool { return id != "" && t.ID == id })
		if i < 0 {
			return Tenant{}, false
		}
		return tenants[i], true
	}
	requested := ""
	if api {
		requested = strings.TrimSpace(r.Header.Get("X-Larakit-Tenant"))
		if requested == "" && r.URL != nil {
			requested = strings.TrimSpace(r.URL.Query().Get("tenant"))
		}
	}
	var active Tenant
	hasActive := false
	switch {
	case requested != "":
		if active, hasActive = find(requested); !hasActive {
			return r, web.JSON(map[string]any{"message": "You do not have access to this tenant."}).WithStatus(403)
		}
	case r.HasSession():
		// The switcher's choice, while the visitor may still see that tenant.
		chosen, _ := r.Session().Get(tenantKeyInSession).(string)
		active, hasActive = find(chosen)
	}
	if !hasActive && len(tenants) > 0 {
		active, hasActive = tenants[0], true
	}
	ctx := context.WithValue(r, tenantsListKey{}, slices.Clone(tenants))
	if hasActive {
		ctx = WithTenant(ctx, active)
	}
	return r.WithContext(ctx), nil
}

// tenancyMeta builds the optional tenancy metadata for /api/panel when tenancy is enabled.
func (p *Panel) tenancyMeta(ctx context.Context) *TenancyMeta {
	if p.tenancy == nil {
		return nil
	}
	tenants, _ := ctx.Value(tenantsListKey{}).([]Tenant)
	if tenants == nil {
		tenants = []Tenant{}
	}
	return &TenancyMeta{
		Enabled: true,
		Tenants: slices.Clone(tenants),
		Active:  TenantID(ctx),
	}
}

// chooseTenant keeps the tenant the visitor chose in the session, if they may see it. Roles belong to a tenant,
// so a role's preview ends with it.
func (p *Panel) chooseTenant(r *web.Request) *web.Response {
	if p.tenancy == nil {
		return web.Abort(404)
	}
	var body struct {
		Tenant string `json:"tenant"`
	}
	if err := r.BindInto(&body); err != nil {
		return web.Fail(err)
	}
	tenants, _ := r.Value(tenantsListKey{}).([]Tenant)
	if body.Tenant == "" || !slices.ContainsFunc(tenants, func(t Tenant) bool { return t.ID == body.Tenant }) {
		return web.JSON(map[string]any{"message": "You do not have access to this tenant."}).WithStatus(403)
	}
	r.Session().Put(tenantKeyInSession, body.Tenant)
	r.Session().Forget(previewKey)
	return web.JSON(map[string]any{"tenant": body.Tenant})
}
