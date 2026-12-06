package larakit_test

import (
	"context"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/web"
)

func TestBarIsChecked(t *testing.T) {
	list := func(context.Context) ([]larakit.Notification, error) { return nil, nil }
	for name, panel := range map[string]larakit.Panel{
		"no label":    {Links: []larakit.Link{{Href: "/x"}}},
		"script":      {UserMenu: []larakit.Link{{Label: "x", Href: "javascript:alert(1)"}}},
		"other host":  {Links: []larakit.Link{{Label: "x", Href: "//evil.example"}}},
		"post away":   {UserMenu: []larakit.Link{{Label: "x", Href: "https://x.example", Post: true}}},
		"icon":        {Links: []larakit.Link{{Label: "x", Href: "/x", Icon: "nope"}}},
		"screen icon": {Screens: []larakit.Screen{app.Posts().Icon("nope")}, Plugins: []*larakit.Plugin{star()}},
		"own icon":    {Icons: map[string]string{"x": `M0 0"><script>`}},
		"logo":        {Logo: "//evil.example/x.png"},
		"half a bell": {Notifications: &larakit.Notifications{List: list}},
		"topbar":      {Layout: larakit.Layout{Topbar: "maybe"}},
		"reserved":    {Screens: []larakit.Screen{larakit.For[app.Post]("notifications", "")}},
	} {
		panel.Path, panel.Access = "/admin", func(*web.Request) bool { return true }
		if panel.Check() == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	good := larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, Icons: map[string]string{"rocket": "M4 4l8-8"}, Links: []larakit.Link{{Label: "x", Href: "/", Icon: "rocket"}}, Logo: "/logo.svg"}
	if err := good.Check(); err != nil {
		t.Error(err)
	}
}

func TestBarCanBeEmpty(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.User, p.UserMenu, p.Links, p.Favicon = nil, nil, nil, "/a&b.png"
		p.Notifications.List = func(context.Context) ([]larakit.Notification, error) {
			return []larakit.Notification{{ID: "1", Href: "javascript:alert(1)"}}, nil
		}
	})
	body := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	if dig(body, "user") != nil || len(dig(body, "links").([]any)) != 0 {
		t.Error(body)
	}
	if got := dig(c.GetJSON("/admin/api/notifications").AssertOK().JSON[any](), "data.0.href"); got != "" {
		t.Error(got)
	}
	if page := string(c.Get("/admin/embedded").AssertOK().Body); !strings.Contains(page, `<link rel="icon" href="/a&amp;b.png">`) {
		t.Error(page)
	}
}

func TestTheApplicationsLogout(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Auth = larakit.AppAuth("/login").Logout("/logout")
	})
	menu := dig(c.GetJSON("/admin/api/panel").AssertOK().JSON[any](), "userMenu").([]any)
	last := menu[len(menu)-1].(map[string]any)
	if last["label"] != "Log out" || last["href"] != "/logout" || last["post"] != true {
		t.Errorf("last line: %v", last)
	}
	// The application signs people out, so the panel has no route of its own for it.
	c.PostJSON("/admin/logout", nil).AssertNotFound()
	// Without its sign-out route, the menu has no "Log out".
	c = client(t, func(o *laravel.Options) { o.Packages[0].(*larakit.Panel).Auth = larakit.AppAuth("/login") })
	for _, line := range dig(c.GetJSON("/admin/api/panel").AssertOK().JSON[any](), "userMenu").([]any) {
		if line.(map[string]any)["icon"] == "logout" {
			t.Errorf("a line to log out: %v", line)
		}
	}
}
