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

// Tenancy enables multi-tenancy on the panel. fn returns the tenants that the authenticated
// visitor may access. On authenticated panel API requests, Larakit resolves the active tenant
// from the X-Larakit-Tenant header (falling back to the "tenant" query parameter), defaults
// to the first tenant when none is specified, and responds with 403 Forbidden if an
// unauthorized or unknown tenant ID is requested.
func (p *Panel) Tenancy(fn func(ctx context.Context) ([]Tenant, error)) *Panel {
	p.tenancy = fn
	return p
}

// resolveTenancy resolves the visitor's allowed tenants and active tenant for an API request.
func (p *Panel) resolveTenancy(r *web.Request) (*web.Request, *web.Response) {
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
	requested := strings.TrimSpace(r.Header.Get("X-Larakit-Tenant"))
	if requested == "" && r.URL != nil {
		requested = strings.TrimSpace(r.URL.Query().Get("tenant"))
	}
	var active Tenant
	hasActive := false
	if requested != "" {
		for _, t := range tenants {
			if t.ID == requested {
				active = t
				hasActive = true
				break
			}
		}
		if !hasActive {
			return r, web.JSON(map[string]any{"message": "You do not have access to this tenant."}).WithStatus(403)
		}
	} else if len(tenants) > 0 {
		active = tenants[0]
		hasActive = true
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
