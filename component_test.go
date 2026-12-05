package larakit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A section can be drawn by the application's own component, which gets props as data.
func TestSectionComponent(t *testing.T) {
	type input struct{ Name string }
	r := For[team]("teams", "Teams").Form(func(in input, m *team) { m.Name = in.Name },
		Section("Team", TextInput("name", "Name")).Component("teams/Header").Props(map[string]any{"image": "/a.svg"}),
	)
	items := r.formLayout()["items"].([]any)
	g := items[0].(Group)
	if g.Custom != "teams/Header" || g.Data["image"] != "/a.svg" {
		t.Fatalf("the section is %+v", g)
	}
	if got := r.components(); len(got) != 1 || got[0] != "teams/Header" {
		t.Fatalf("components are %v", got)
	}

	for _, tc := range []struct {
		group Group
		want  string
	}{
		{Fieldset("F").Component("A"), "only a section has a component"},
		{Section("S").Component("../secret"), "is not a path"},
		{Section("S").Component("a b"), "is not a path"},
		{Section("S").Props(map[string]any{"a": 1}), "props go to a component"},
	} {
		err := checkGroupLook(tc.group, map[string]bool{})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: got %v, want %q", tc.group, err, tc.want)
		}
	}
	for _, ok := range []string{"OrderSection", "orders/Header", "my-thing_2"} {
		if !componentName(ok) {
			t.Errorf("%s is a component name", ok)
		}
	}
}

// larakit:doctor finds a component that a screen names but the application doesn't have.
func TestDoctorFindsMissingComponents(t *testing.T) {
	type input struct{ Name string }
	p := &Panel{}
	p.screens = append(p.screens, For[team]("teams", "Teams").Form(func(in input, m *team) {},
		Section("Team", TextInput("name", "Name")).Component("Team"),
		Section("More", TextInput("other", "Other")).Component("teams/More"),
	))
	dir := t.TempDir()
	got := componentFiles(p, dir)
	if len(got) != 2 || got[0].level != 2 || !strings.Contains(got[0].message, filepath.Join(dir, "Team")+".tsx is missing") {
		t.Fatalf("got %+v", got)
	}
	if err := os.MkdirAll(filepath.Join(dir, "teams"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"Team.tsx", "teams/More.jsx"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("export default () => null"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got = componentFiles(p, dir)
	if len(got) != 1 || got[0].level != 0 || !strings.Contains(got[0].message, "2 components") {
		t.Fatalf("got %+v", got)
	}
	if componentFiles(&Panel{}, dir) != nil {
		t.Error("a panel without components has nothing to say")
	}
}
