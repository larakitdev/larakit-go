package larakit

import (
	"fmt"
	"slices"
)

// Layout changes how a panel's pages are arranged. Every part is optional.
// A plugin can go further and replace whole parts of the UI.
type Layout struct {
	// Nav is "side" (default) or "top".
	Nav string `json:"nav"`
	// Topbar is "on" (default) or "off". Without it, the user menu, the bell and the other buttons
	// are at the bottom of the side menu.
	Topbar string `json:"topbar"`
	// Width is "full" (default) or "narrow".
	Width string `json:"width"`
	// Form is "dialog" (default), in the middle of the page, "drawer", at its side, or "page": each
	// record has pages of its own to create, view and edit it, with addresses that can be shared.
	Form string `json:"form"`
	// Groups is "fixed" (default) or "collapsible": a click on a heading of the side menu folds its
	// group away, and the browser remembers it.
	Groups string `json:"groups"`
}

// Parts are what a plugin's script can replace. They are part of the protocol.
var Parts = []string{"nav", "topbar", "table", "form", "dashboard"}

func (l Layout) prepare() (Layout, error) {
	for _, o := range []struct {
		name  string
		value *string
		known []string
	}{
		{"nav", &l.Nav, []string{"side", "top"}},
		{"topbar", &l.Topbar, []string{"on", "off"}},
		{"width", &l.Width, []string{"full", "narrow"}},
		{"form", &l.Form, []string{"dialog", "drawer", "page"}},
		{"groups", &l.Groups, []string{"fixed", "collapsible"}},
	} {
		if *o.value == "" {
			*o.value = o.known[0]
		}
		if !slices.Contains(o.known, *o.value) {
			return l, fmt.Errorf("larakit: unknown layout %s %q", o.name, *o.value)
		}
	}
	return l, nil
}
