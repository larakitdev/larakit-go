package larakit_test

import (
	"slices"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/web"

	larakit "github.com/larakitdev/larakit-go"
)

// menuGroupsOf is the group of each entry of the menu on the panel's first page, in order.
func menuGroupsOf(t *testing.T, change func(p *larakit.Panel)) []string {
	t.Helper()
	c := client(t, func(o *laravel.Options) {
		withInertia(o)
		change(o.Packages[0].(*larakit.Panel))
	})
	page := c.WithHeader("X-Inertia", "true").Get("/admin").AssertOK().JSON[map[string]any]()
	menu, _ := dig(page, "props.larakit.menu").([]any)
	groups := make([]string, 0, len(menu))
	for _, entry := range menu {
		groups = append(groups, entry.(map[string]any)["group"].(string))
	}
	return groups
}

func TestMenuGroupsOrderTheMenu(t *testing.T) {
	got := menuGroupsOf(t, func(p *larakit.Panel) {
		p.Pages[0].Group("Setup")
		p.MenuGroups = []string{"Setup", "Content"}
	})
	// A page's group comes before a screen's, and the entries without a group stay first.
	first := slices.Index(got, "Setup")
	if got[0] != "" || first < 0 || first > slices.Index(got, "Content") {
		t.Errorf("the menu's groups are %q, want those without a group, then Setup, then Content", got)
	}
	if !slices.IsSortedFunc(got, func(a, b string) int { return rank(a) - rank(b) }) {
		t.Errorf("the menu's groups are %q, want each group together", got)
	}
}

// The server orders the menu itself, so the panel's JSON stays as the protocol defines it.
func TestMenuGroupsStayOutOfThePanelsJSON(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Pages[0].Group("Setup")
		p.MenuGroups = []string{"Setup"}
	})
	body := c.GetJSON("/admin/api/panel").AssertOK().JSON[map[string]any]()
	if _, ok := body["menuGroups"]; ok {
		t.Errorf("the panel's JSON carries menuGroups: %v", body["menuGroups"])
	}
}

func rank(group string) int {
	return map[string]int{"": 0, "Setup": 1, "Content": 2}[group]
}

// Without MenuGroups the server sends the menu in the order of code, as before, and the browser groups it.
func TestWithoutMenuGroupsTheMenuIsInTheOrderOfCode(t *testing.T) {
	got := menuGroupsOf(t, func(*larakit.Panel) {})
	if slices.IsSortedFunc(got, func(a, b string) int { return rank(a) - rank(b) }) {
		t.Errorf("the menu's groups are %q, want the order of code, where Content comes between entries without a group", got)
	}
}

func TestMenuGroupsAreChecked(t *testing.T) {
	for name, groups := range map[string][]string{
		"unused": {"Contnet"},
		"twice":  {"Content", "Content"},
		"empty":  {""},
	} {
		p := &larakit.Panel{Name: "Admin", Path: "/admin", Access: func(*web.Request) bool { return true },
			Pages: []*larakit.Page{larakit.NewPage("reports", "Reports").Group("Content")}, MenuGroups: groups}
		if err := p.Check(); err == nil {
			t.Errorf("%s: MenuGroups %q passes the check", name, groups)
		}
	}
	p := &larakit.Panel{Name: "Admin", Path: "/admin", Access: func(*web.Request) bool { return true },
		Pages: []*larakit.Page{larakit.NewPage("reports", "Reports").Group("Content")}, MenuGroups: []string{"Content"}}
	if err := p.Check(); err != nil {
		t.Errorf("a heading that a page has: %v", err)
	}
}
