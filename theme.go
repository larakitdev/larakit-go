package larakit

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
)

// Theme changes how a panel looks. Every part is optional.
type Theme struct {
	// Preset is the starting look: "ink" (default), "petrol", "cobalt", "savanna", "ocean", "forest", "mono" or "contrast".
	Preset string `json:"preset"`
	// Mode is "system" (default), "light" or "dark".
	Mode string `json:"mode"`
	// Tokens override the preset in both modes, such as {"primary": "#7c3aed", "radius": "0"}.
	Tokens map[string]string `json:"tokens"`
	// Light and Dark override Tokens in one mode.
	Light map[string]string `json:"light"`
	Dark  map[string]string `json:"dark"`
	// Stylesheets are loaded after Larakit's own, for anything tokens can't reach.
	Stylesheets []string `json:"stylesheets"`
}

// Presets and TokenNames are part of the protocol: see protocol/theme.json.
var (
	Presets    = []string{"ink", "petrol", "cobalt", "savanna", "ocean", "forest", "mono", "contrast"}
	TokenNames = []string{
		"bg", "surface", "surface-2", "text", "muted", "border", "ring", "shadow",
		"primary", "on-primary", "accent", "on-accent", "info", "success", "warning", "danger",
		"sidebar-bg", "sidebar-text", "sidebar-border", "topbar-bg", "topbar-border",
		"chart", "chart-2", "chart-3", "chart-4",
		"radius", "btn-radius", "input-radius", "card-radius", "badge-radius",
		"font", "font-mono", "space",
	}
	badToken   = regexp.MustCompile(`[;{}<>]|(?i:url\()`)
	goodSheet  = regexp.MustCompile(`^/[^/\\]`)
)

func (t Theme) prepare(plugins map[string]Preset) (Theme, error) {
	if t.Preset == "" {
		t.Preset = Presets[0]
	}
	if t.Mode == "" {
		t.Mode = "system"
	}
	preset, found := plugins[t.Preset]
	if !found && !slices.Contains(Presets, t.Preset) {
		return t, fmt.Errorf("larakit: unknown theme preset %q", t.Preset)
	}
	if !slices.Contains([]string{"system", "light", "dark"}, t.Mode) {
		return t, fmt.Errorf("larakit: unknown theme mode %q", t.Mode)
	}
	// The order is preset, Tokens, then Light or Dark, so a plugin's preset is spelled out per mode.
	if found {
		merge := func(parts ...map[string]string) map[string]string {
			all := map[string]string{}
			for _, part := range parts {
				maps.Copy(all, part)
			}
			return all
		}
		t.Light = merge(preset.Tokens, preset.Light, t.Tokens, t.Light)
		t.Dark = merge(preset.Tokens, preset.Dark, t.Tokens, t.Dark)
	}
	for _, m := range []*map[string]string{&t.Tokens, &t.Light, &t.Dark} {
		if *m == nil {
			*m = map[string]string{}
		}
		for _, k := range slices.Sorted(maps.Keys(*m)) {
			if !slices.Contains(TokenNames, k) {
				return t, fmt.Errorf("larakit: unknown theme token %q", k)
			}
			if badToken.MatchString((*m)[k]) {
				return t, fmt.Errorf("larakit: theme token %q has an invalid value", k)
			}
		}
	}
	for _, s := range t.Stylesheets {
		if !goodSheet.MatchString(s) {
			return t, fmt.Errorf("larakit: stylesheet %q must be a path on this site, such as /css/panel.css", s)
		}
	}
	if t.Stylesheets == nil {
		t.Stylesheets = []string{}
	}
	return t, nil
}
