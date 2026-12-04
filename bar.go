package larakit

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"time"

	"go.laravel.com/web"
)

// Icons are the built-in icons. They are part of the protocol. [Panel.Icons] adds more.
var Icons = []string{
	"archive", "arrow-left", "arrow-right", "bell", "book", "briefcase", "calendar", "cart", "chart", "check", "clock", "code", "copy", "credit-card",
	"database", "download", "edit", "eye", "file", "filter", "flag", "folder", "gear", "globe", "heart", "help", "home", "image", "inbox", "key", "link",
	"list", "lock", "logout", "mail", "map-pin", "message", "moon", "package", "phone", "plus", "refresh", "search", "send", "shield", "star", "sun",
	"tag", "trash", "truck", "upload", "user", "users", "warning", "x",
}

var (
	goodHref = regexp.MustCompile(`^(#/|/($|[^/\\])|https://)[^\s\\]*$`)
	goodIcon = regexp.MustCompile(`^[A-Za-z0-9 ,.\-]+$`)
)

// Visitor is the person who uses the panel.
type Visitor struct {
	Name string `json:"name"`
	// Detail is shown below the name, such as an email address.
	Detail string `json:"detail"`
	// Avatar is a picture's address. Without one, the initials are shown.
	Avatar string `json:"avatar"`
}

// Link is a button in the topbar or a line in the user menu.
type Link struct {
	Label string
	// Href is a path such as "/profile", a panel address such as "#/posts", or starts with https://.
	Href string
	Icon string
	// Post sends a POST request, such as for logging out. Href must then be a path on this site.
	Post bool
	// Allow decides who sees the link. The default is everyone in the panel.
	Allow func(ctx context.Context) bool
}

func (l Link) check(icons map[string]bool) error {
	if l.Label == "" || !goodHref.MatchString(l.Href) {
		return fmt.Errorf("larakit: the link %q needs a label, and an address that starts with /, #/ or https://", l.Label)
	}
	if l.Post && l.Href[0] != '/' {
		return fmt.Errorf("larakit: the link %q can only post to a path on this site", l.Label)
	}
	return checkIcon(icons, l.Icon)
}

func defineLinks(ctx context.Context, links []Link) []map[string]any {
	list := []map[string]any{}
	for _, l := range links {
		if l.Allow == nil || l.Allow(ctx) {
			list = append(list, map[string]any{"label": l.Label, "href": l.Href, "icon": l.Icon, "post": l.Post})
		}
	}
	return list
}

// Notification is one line behind the bell.
type Notification struct {
	ID    string    `json:"id"`
	Title string    `json:"title"`
	Body  string    `json:"body"`
	Icon  string    `json:"icon"`
	Color string    `json:"color"`
	Href  string    `json:"href"`
	At    time.Time `json:"at"`
	Read  bool      `json:"read"`
}

// Notifications puts a bell in the topbar. The application keeps the notifications.
type Notifications struct {
	// List gives the visitor's notifications, newest first. At most 100 are shown.
	List func(ctx context.Context) ([]Notification, error)
	// Read marks the visitor's notifications as read: these, or all of them when all is true.
	// It must not touch what belongs to other people.
	Read func(ctx context.Context, ids []string, all bool) error
	// Poll looks for new ones every so often. 0 looks only when the panel opens.
	Poll time.Duration
	gate gate
}

func (n *Notifications) allowed(ctx context.Context) bool {
	return n != nil && n.gate.allows(ctx, "notifications")
}

func (n *Notifications) define(ctx context.Context) any {
	if !n.allowed(ctx) {
		return nil
	}
	poll := 0
	if n.Poll > 0 {
		poll = max(1, int(n.Poll.Seconds()))
	}
	return map[string]any{"poll": poll}
}

func (n *Notifications) index(r *web.Request) *web.Response {
	if !n.allowed(r) {
		return web.Abort(403)
	}
	list, err := n.List(r)
	if err != nil {
		return web.Fail(err)
	}
	list = append([]Notification{}, list[:min(len(list), 100)]...)
	unread := 0
	for i := range list {
		if list[i].At.IsZero() {
			list[i].At = time.Now()
		}
		if !goodHref.MatchString(list[i].Href) {
			list[i].Href = ""
		}
		if !list[i].Read {
			unread++
		}
	}
	return web.JSON(map[string]any{"data": list, "unread": unread})
}

type readInput struct {
	IDs []string `json:"ids"`
	All bool     `json:"all"`
}

func (n *Notifications) read(r *web.Request) *web.Response {
	in, err := r.JSON[readInput]()
	if !n.allowed(r) {
		return web.Abort(403)
	}
	if err != nil || in.All == (len(in.IDs) > 0) || len(in.IDs) > 100 {
		return web.Abort(422)
	}
	if err := n.Read(r, in.IDs, in.All); err != nil {
		return web.Fail(err)
	}
	return n.index(r)
}

func checkIcon(icons map[string]bool, name string) error {
	if name != "" && !icons[name] && !slices.Contains(Icons, name) {
		return fmt.Errorf("larakit: unknown icon %q: use a built-in one, or add it to Panel.Icons", name)
	}
	return nil
}

// checkBar checks what the topbar and the menu show.
func (p *Panel) checkBar() error {
	icons := map[string]bool{}
	for name, path := range p.Icons {
		if !validName.MatchString(name) || !goodIcon.MatchString(path) {
			return fmt.Errorf("larakit: icon %q needs a name of lowercase letters, digits and dashes, and an SVG path for a 24 by 24 drawing", name)
		}
		icons[name] = true
	}
	for _, l := range slices.Concat(p.Links, p.UserMenu) {
		if err := l.check(icons); err != nil {
			return err
		}
	}
	if n := p.Notifications; n != nil && (n.List == nil || n.Read == nil || n.Poll < 0) {
		return fmt.Errorf("larakit: Notifications needs List and Read")
	}
	for _, path := range []string{p.Logo, p.LogoDark, p.Favicon} {
		if path != "" && !goodSheet.MatchString(path) {
			return fmt.Errorf("larakit: %q must be a path on this site, such as /img/logo.svg", path)
		}
	}
	for _, s := range p.screens {
		for _, name := range s.icons() {
			if err := checkIcon(icons, name); err != nil {
				return err
			}
		}
	}
	for _, page := range p.Pages {
		for _, name := range page.icons() {
			if err := checkIcon(icons, name); err != nil {
				return err
			}
		}
	}
	for _, plugin := range p.Plugins {
		for _, page := range plugin.Pages {
			if err := checkIcon(icons, page.icon); err != nil {
				return err
			}
		}
	}
	return nil
}
