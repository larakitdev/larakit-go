package larakit

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/larakitdev/larakit-go/action"
	"go.laravel.com/web"
)

// Hooks are the canonical UI render hook slots supported by Larakit panels and plugins.
var Hooks = []string{
	"topbar.start", "topbar.before-search", "topbar.after-search", "topbar.end",
	"sidebar.header", "sidebar.nav.start", "sidebar.nav.end", "sidebar.footer",
	"content.start", "content.end",
	"page.header.actions.before", "page.header.actions.after",
	"table.toolbar.start", "table.toolbar.end", "table.before", "table.after",
	"form.before", "form.after",
	"infolist.before", "infolist.after",
	"body.start", "body.end",
	"auth.login.before", "auth.login.after",
}

// loginHooks are the render hooks around the panel's own sign-in form. Guests see them, so they are on the
// sign-in page and not in the definition of the panel.
var loginHooks = []string{"auth.login.before", "auth.login.after"}

// RenderHook attaches one or more native [HookItem] elements to a named UI render hook slot.
type RenderHook struct {
	Name  string
	Items []HookItem
}

// HookItem is one native element rendered inside a [RenderHook] slot.
// [HookButton], [HookAction], [HookBadge], [HookBanner] and [HookText] create one.
type HookItem struct {
	Type      string       `json:"type"`
	Label     string       `json:"label,omitempty"`
	Title     string       `json:"title,omitempty"`
	Text      string       `json:"text,omitempty"`
	Desc      string       `json:"description,omitempty"`
	Target    string       `json:"href,omitempty"`
	Symbol    string       `json:"icon,omitempty"`
	Tone      string       `json:"color,omitempty"`
	Style     string       `json:"variant,omitempty"`
	BtnSize   string       `json:"size,omitempty"`
	BadgeText string       `json:"badge,omitempty"`
	BadgeTone string       `json:"badgeColor,omitempty"`
	Bare      bool         `json:"iconOnly,omitzero"`
	IsPost    bool         `json:"post,omitzero"`
	Action    *action.Info `json:"action,omitempty"`

	act   *action.Action[None]
	allow func(ctx context.Context) bool
}

// HookButton creates a native link button for a render hook slot.
func HookButton(label, href string) HookItem {
	return HookItem{Type: "button", Label: label, Target: href}
}

// HookAction creates a native interactive action button for a render hook slot.
// Its permission name is hook.action.{name} and it executes via POST /api/hooks/actions/{name}.
func HookAction(a action.Action[None]) HookItem {
	info := a.Info
	act := a
	return HookItem{Type: "action", Action: &info, act: &act}
}

// HookBadge creates a native badge (optionally linked) for a render hook slot.
func HookBadge(label string) HookItem {
	return HookItem{Type: "badge", Label: label}
}

// HookBanner creates a native callout banner for a render hook slot.
func HookBanner(title string) HookItem {
	return HookItem{Type: "banner", Title: title}
}

// HookText creates a native inline text element for a render hook slot.
func HookText(text string) HookItem {
	return HookItem{Type: "text", Text: text}
}

// Icon sets the icon name for the hook item.
func (h HookItem) Icon(name string) HookItem { h.Symbol = name; return h }

// Color sets the color tone for the hook item.
func (h HookItem) Color(tone string) HookItem { h.Tone = tone; return h }

// Variant sets the button style variant: solid, soft, outline, ghost or link.
func (h HookItem) Variant(v string) HookItem { h.Style = v; return h }

// Solid, Soft, Outline, Ghost and Link set the button style variant.
func (h HookItem) Solid() HookItem   { h.Style = "solid"; return h }
func (h HookItem) Soft() HookItem    { h.Style = "soft"; return h }
func (h HookItem) Outline() HookItem { h.Style = "outline"; return h }
func (h HookItem) Ghost() HookItem   { h.Style = "ghost"; return h }
func (h HookItem) Link() HookItem    { h.Style = "link"; return h }

// Size sets the button size: xs, sm, md or lg.
func (h HookItem) Size(s string) HookItem { h.BtnSize = s; return h }

// Badge sets optional badge text shown on a hook button.
func (h HookItem) Badge(text string) HookItem { h.BadgeText = text; return h }

// BadgeColor sets the color tone of the badge on a hook button.
func (h HookItem) BadgeColor(tone string) HookItem { h.BadgeTone = tone; return h }

// IconOnly shows only the icon on a hook button, using the label as its tooltip.
func (h HookItem) IconOnly() HookItem { h.Bare = true; return h }

// Post configures a hook button to submit a POST request to a path on this site.
func (h HookItem) Post() HookItem { h.IsPost = true; return h }

// Href sets a link target on a hook badge.
func (h HookItem) Href(href string) HookItem { h.Target = href; return h }

// Description sets secondary body text on a hook banner.
func (h HookItem) Description(text string) HookItem { h.Desc = text; return h }

// Allow controls per-request visibility (and execution for [HookAction]) of the hook item.
func (h HookItem) Allow(fn func(ctx context.Context) bool) HookItem { h.allow = fn; return h }

// TopbarAction appends one or more native actions to the panel topbar.
func (p *Panel) TopbarAction(a ...action.Action[None]) *Panel {
	p.TopbarActions = append(p.TopbarActions, a...)
	return p
}

// RenderHook registers native items for the named UI render hook slot.
func (p *Panel) RenderHook(name string, items ...HookItem) *Panel {
	p.Hooks = append(p.Hooks, RenderHook{Name: name, Items: items})
	return p
}

// renderHooks are the panel's render hooks, then each plugin's in the order of the plugins.
func (p *Panel) renderHooks() []RenderHook {
	out := slices.Clone(p.Hooks)
	for _, plugin := range p.Plugins {
		out = append(out, plugin.Hooks...)
	}
	return out
}

func checkNoneAction(kind string, a action.Action[None], seen map[string]bool, types, icons map[string]bool) error {
	if !a.Valid() {
		return fmt.Errorf("larakit: %s %q needs a name and a function", kind, a.Name())
	}
	if seen[a.Name()] {
		return fmt.Errorf("larakit: %s %q is defined twice", kind, a.Name())
	}
	seen[a.Name()] = true
	var errs []error
	errs = append(errs, looks(kind, a.Name(), a.Info), checkAsk(a.Name(), a.Form, types))
	for _, icon := range actionIcons(a.Info) {
		errs = append(errs, checkIcon(icons, icon))
	}
	return errors.Join(errs...)
}

func (p *Panel) checkTopbarActions(types, icons map[string]bool) error {
	seen := map[string]bool{}
	var errs []error
	for _, a := range p.TopbarActions {
		errs = append(errs, checkNoneAction("topbar action", a, seen, types, icons))
	}
	return errors.Join(errs...)
}

func (p *Panel) checkHooks(types, icons map[string]bool) error {
	seenActions := map[string]bool{}
	errs := checkHookItems(p.Hooks, seenActions, types, icons)
	for _, plugin := range p.Plugins {
		for _, err := range checkHookItems(plugin.Hooks, seenActions, types, icons) {
			errs = append(errs, fmt.Errorf("larakit: plugin %s: %s", plugin.manifest.ID, strings.TrimPrefix(err.Error(), "larakit: ")))
		}
	}
	return errors.Join(errs...)
}

func checkHookItems(hooks []RenderHook, seenActions, types, icons map[string]bool) []error {
	var errs []error
	for _, h := range hooks {
		if !slices.Contains(Hooks, h.Name) {
			errs = append(errs, fmt.Errorf("larakit: unknown render hook %q", h.Name))
			continue
		}
		for _, item := range h.Items {
			if err := item.check(h.Name, seenActions, types, icons); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errs
}

func (h HookItem) check(hookName string, seenActions map[string]bool, types, icons map[string]bool) error {
	switch h.Type {
	case "button":
		return checkLinkSpec("hook button", h.Label, h.Target, h.IsPost, h.Tone, h.Style, h.BtnSize, h.BadgeTone, h.Symbol, icons)
	case "action":
		if h.act == nil {
			return fmt.Errorf("larakit: hook %q has a nil action", hookName)
		}
		if slices.Contains(loginHooks, hookName) {
			return fmt.Errorf("larakit: hook %q can't have an action, since nobody is signed in there", hookName)
		}
		return checkNoneAction("hook action", *h.act, seenActions, types, icons)
	case "badge":
		if h.Label == "" {
			return fmt.Errorf("larakit: hook %q has a badge without a label", hookName)
		}
		if h.Target != "" && !goodHref.MatchString(h.Target) {
			return fmt.Errorf("larakit: hook badge %q needs an address that starts with / or https://", h.Label)
		}
		return errors.Join(
			checkTone(fmt.Sprintf("hook badge %q", h.Label), "color", h.Tone),
			checkIcon(icons, h.Symbol),
		)
	case "banner":
		if h.Title == "" {
			return fmt.Errorf("larakit: hook %q has a banner without a title", hookName)
		}
		return errors.Join(
			checkTone(fmt.Sprintf("hook banner %q", h.Title), "color", h.Tone),
			checkIcon(icons, h.Symbol),
		)
	case "text":
		if h.Text == "" {
			return fmt.Errorf("larakit: hook %q has a text item without text", hookName)
		}
		return errors.Join(
			checkTone(fmt.Sprintf("hook text %q", h.Text), "color", h.Tone),
			checkIcon(icons, h.Symbol),
		)
	default:
		return fmt.Errorf("larakit: hook %q has unknown item type %q", hookName, h.Type)
	}
}

func (h HookItem) visible(ctx context.Context, g gate) bool {
	if h.Type == "action" && h.act != nil {
		if !g.allows(ctx, "hook.action."+h.act.Name()) || !h.act.Allowed(ctx, &None{}) {
			return false
		}
	}
	return h.allow == nil || h.allow(ctx)
}

func (p *Panel) defineTopbarActions(ctx context.Context) []action.Info {
	var out []action.Info
	for _, a := range p.TopbarActions {
		if p.gate.allows(ctx, "topbar.action."+a.Name()) && a.Allowed(ctx, &None{}) {
			out = append(out, said(ctx, a.Info))
		}
	}
	return out
}

func (p *Panel) defineHooks(ctx context.Context) map[string][]HookItem {
	out := map[string][]HookItem{}
	for _, h := range p.renderHooks() {
		if slices.Contains(loginHooks, h.Name) {
			continue
		}
		for _, item := range h.Items {
			if item.visible(ctx, p.gate) {
				if item.Action != nil {
					info := said(ctx, *item.Action)
					item.Action = &info
				}
				out[h.Name] = append(out[h.Name], item)
			}
		}
	}
	return out
}

// guestHooks are the items around the sign-in form that this guest may see, and those of the panel's own icons
// that they name.
func (p *Panel) guestHooks(r *web.Request) (hooks map[string][]HookItem, icons map[string]string) {
	hooks, icons = map[string][]HookItem{}, map[string]string{}
	for _, h := range p.renderHooks() {
		if !slices.Contains(loginHooks, h.Name) {
			continue
		}
		for _, item := range h.Items {
			if !item.visible(r, p.gate) {
				continue
			}
			hooks[h.Name] = append(hooks[h.Name], item)
			if path, ok := p.Icons[item.Symbol]; ok {
				icons[item.Symbol] = path
			}
		}
	}
	return hooks, icons
}

// guestPlugins are the plugins whose React draws around the sign-in form: their ids and which of the two hooks,
// and nothing else about them.
func (p *Panel) guestPlugins() []map[string]any {
	var out []map[string]any
	for _, plugin := range p.Plugins {
		var hooks []string
		for _, hook := range plugin.manifest.Hooks {
			if slices.Contains(loginHooks, hook) {
				hooks = append(hooks, hook)
			}
		}
		if len(hooks) > 0 {
			out = append(out, map[string]any{"id": plugin.manifest.ID, "hooks": hooks})
		}
	}
	return out
}

func (p *Panel) hookActions() []action.Action[None] {
	var out []action.Action[None]
	for _, h := range p.renderHooks() {
		for _, item := range h.Items {
			if item.Type == "action" && item.act != nil {
				out = append(out, *item.act)
			}
		}
	}
	return out
}

func (p *Panel) findHookAction(name string) (HookItem, bool) {
	for _, h := range p.renderHooks() {
		for _, item := range h.Items {
			if item.Type == "action" && item.act != nil && item.act.Name() == name {
				return item, true
			}
		}
	}
	return HookItem{}, false
}

func (p *Panel) topbarAct(r *web.Request) *web.Response {
	return execAction(r, p.TopbarActions, p.gate, "topbar.action", &None{})
}

func (p *Panel) hookAct(r *web.Request) *web.Response {
	name := r.PathValue("action")
	if !p.gate.allows(r, "hook.action."+name) {
		return web.Abort(403)
	}
	if item, ok := p.findHookAction(name); ok && item.allow != nil && !item.allow(r) {
		return web.Abort(403)
	}
	return execAction(r, p.hookActions(), nil, "hook.action", &None{})
}
