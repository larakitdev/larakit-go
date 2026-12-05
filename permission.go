package larakit

import (
	"cmp"
	"context"
	"slices"
)

// Permission is one thing that a person may be allowed to do, such as "posts.update".
// [Panel.Can] is asked about it by name.
type Permission struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	// Group is where the permission belongs, such as the label of its screen.
	Group string `json:"group"`
}

// gate is [Panel.Can]. Without it, every permission is given.
type gate func(ctx context.Context, permission string) bool

func (g gate) allows(ctx context.Context, permission string) bool {
	return g == nil || g(ctx, permission)
}

// Permissions lists every permission of the panel, in the order of the menu.
// They come from the screens, pages and widgets, so they always match the code.
// The list is ready once the panel is checked.
func (p *Panel) Permissions() []Permission {
	return append([]Permission{}, p.permissions...)
}

func (p *Panel) bindGate() {
	g := gate(p.Can)
	if p.Roles != nil {
		g = p.Roles.can
	}
	p.gate = g
	p.permissions = nil
	for _, s := range p.screens {
		s.bind(g)
		p.permissions = append(p.permissions, s.permissions()...)
	}
	for _, page := range p.Pages {
		p.permissions = append(p.permissions, page.bind(g)...)
	}
	for _, plugin := range p.Plugins {
		for _, page := range plugin.Pages {
			page.gate, page.permission = g, "page."+plugin.manifest.ID+"/"+page.name
			p.permissions = append(p.permissions, Permission{Name: page.permission, Label: page.label, Group: "Pages"})
		}
	}
	for _, page := range p.Pages {
		for _, w := range page.widgets {
			w.sees = p.sees
		}
	}
	for _, w := range p.widgets {
		w.gate, w.sees = g, p.sees
		p.permissions = append(p.permissions, Permission{Name: "widget." + w.name, Label: w.label, Group: "Dashboard"})
	}
	if n := p.Notifications; n != nil {
		n.gate = g
		p.permissions = append(p.permissions, Permission{Name: "notifications", Label: "Notifications", Group: "Topbar"})
	}
	for _, a := range p.TopbarActions {
		p.permissions = append(p.permissions, Permission{Name: "topbar.action." + a.Name(), Label: cmp.Or(a.Text, a.Name()), Group: "Topbar"})
	}
	for _, h := range p.Hooks {
		for _, item := range h.Items {
			if item.Type == "action" && item.act != nil {
				p.permissions = append(p.permissions, Permission{Name: "hook.action." + item.act.Name(), Label: cmp.Or(item.act.Text, item.act.Name()), Group: "Hooks"})
			}
		}
	}
	seen := make(map[string]bool, len(p.permissions))
	deduped := make([]Permission, 0, len(p.permissions))
	for _, perm := range p.permissions {
		if !seen[perm.Name] {
			seen[perm.Name] = true
			deduped = append(deduped, perm)
		}
	}
	p.permissions = deduped
}

// sees says whether the visitor may see a screen of the panel.
func (p *Panel) sees(ctx context.Context, name string) bool {
	i := slices.IndexFunc(p.screens, func(s Screen) bool { return s.key() == name })
	return i >= 0 && p.screens[i].visible(ctx)
}
