package larakit

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/larakitdev/larakit-go/action"
)

func shipAction() action.Action[team] {
	return action.New("ship", "Ship", func(context.Context, *team) (string, error) { return "", nil })
}

// A group, a column, a field and an action take the same three calls, and say them in their JSON.
func TestEveryPartTakesAComponent(t *testing.T) {
	type input struct{ Name string }
	r := For[team]("teams", "Teams").
		Columns(Text("name", "Name").Component("teams/Name").Props(map[string]any{"icon": "truck"}).PartKey("teams.name")).
		Form(func(in input, m *team) { m.Name = in.Name },
			Section("Team", TextInput("name", "Name").Component("MoneyInput").Props(map[string]any{"currency": "TRY"})).
				Component("teams/Header").Props(map[string]any{"image": "/a.svg"}).PartKey("teams.header"),
		).
		Actions(shipAction().Component("ShipButton").PartKey("teams.ship"))
	g := r.formLayout()["items"].([]any)[0].(Group)
	got, _ := json.Marshal(map[string]any{"group": g, "column": r.columns[0], "field": r.fields[0], "action": r.actions[0].Info})
	for _, want := range []string{
		`"component":"teams/Header","props":{"image":"/a.svg"},"partKey":"teams.header"`,
		`"props":{"icon":"truck"},"component":"teams/Name","partKey":"teams.name"`,
		`"props":{"currency":"TRY"},"component":"MoneyInput"`,
		`"component":"ShipButton","partKey":"teams.ship"`,
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("%s does not have %s", got, want)
		}
	}
	if got := r.components(); strings.Join(got, ",") != "MoneyInput,ShipButton,teams/Header,teams/Name" {
		t.Errorf("components are %v", got)
	}
	if err := checkGroupLook(Fieldset("F").Component("A"), map[string]bool{}); err != nil {
		t.Errorf("any group takes a component: %v", err)
	}

	for _, tc := range []struct {
		err  error
		want string
	}{
		{checkGroupLook(Section("S").Component("../secret"), map[string]bool{}), "section S: the component"},
		{checkGroupLook(Section("S").PartKey("a b"), map[string]bool{}), "the key"},
		{TextInput("total", "Total").Component("a b").checkLook(), "field total: the component"},
		{looks("action", "ship", shipAction().PartKey("a b").Info), "action ship: the key"},
		{checkParts(map[string]string{"sidebar": "Side"}), `there is no part "sidebar"`},
		{checkParts(map[string]string{"brand": "../Brand"}), "part brand: the component"},
	} {
		if tc.err == nil || !strings.Contains(tc.err.Error(), tc.want) {
			t.Errorf("got %v, want %q", tc.err, tc.want)
		}
	}
	if err := checkParts(map[string]string{"brand": "PanelBrand"}); err != nil {
		t.Error(err)
	}
	for _, ok := range []string{"OrderSection", "orders/Header", "my-thing_2"} {
		if !componentName(ok) {
			t.Errorf("%s is a component name", ok)
		}
	}
}

// larakit:doctor finds a component that a screen or a layout part names but the application doesn't have.
func TestDoctorFindsMissingComponents(t *testing.T) {
	type input struct{ Name string }
	p := &Panel{Parts: map[string]string{"brand": "PanelBrand"}}
	p.screens = append(p.screens, For[team]("teams", "Teams").
		Columns(Text("name", "Name").Component("teams/Name")).
		Form(func(in input, m *team) {}, Section("Team", TextInput("name", "Name")).Component("Team")))
	dir := t.TempDir()
	got := componentFiles(p, dir)
	if len(got) != 3 || got[0].level != 2 || !strings.Contains(got[0].message, filepath.Join(dir, "Team")+".tsx is missing") {
		t.Fatalf("got %+v", got)
	}
	if err := os.MkdirAll(filepath.Join(dir, "teams"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"Team.tsx", "teams/Name.jsx", "PanelBrand.tsx"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("export default () => null"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got = componentFiles(p, dir)
	if len(got) != 1 || got[0].level != 0 || !strings.Contains(got[0].message, "3 components") {
		t.Fatalf("got %+v", got)
	}
	if componentFiles(&Panel{}, dir) != nil {
		t.Error("a panel without components has nothing to say")
	}
}

// larakit:doctor finds a plugin whose ui the application hasn't copied, has copied in another version or doesn't
// import.
func TestDoctorFindsPluginCopies(t *testing.T) {
	plugin := &Plugin{Manifest: []byte(`{"id":"stars","name":"Stars","version":"1.2.0","protocol":1,"languages":["go"],"ui":"ui","columns":["stars"]}`)}
	p := &Panel{Plugins: []*Plugin{plugin, {Manifest: []byte(`{"id":"plain","name":"Plain","version":"1","protocol":1,"languages":["go"]}`)}}}
	if _, _, err := p.plugins(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(path, body string) {
		t.Helper()
		path = filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	says := func(want ...string) {
		t.Helper()
		got := pluginCopies(p, dir)
		if len(got) != len(want) {
			t.Fatalf("want %q, got %+v", want, got)
		}
		for i, w := range want {
			level := int(w[0] - '0')
			if got[i].level != level || !strings.Contains(got[i].message, w[2:]) {
				t.Fatalf("want %q, got %+v", want, got)
			}
		}
	}
	says("1 The plugin Stars has no copy of its ui at resources/js/larakit/plugins/stars. Copy its ui folder there, with its larakit.json beside it: npx larakit plugin update stars")
	write("resources/js/larakit/plugins/stars/index.tsx", "export default function stars() {}\n")
	says("1 The plugin Stars has no copy of its ui")
	write("resources/js/larakit/plugins/stars/larakit.json", `{"id":"other","version":"1.2.0"}`)
	says("1 resources/js/larakit/plugins/stars/larakit.json is not the plugin Stars's.")
	write("resources/js/larakit/plugins/stars/larakit.json", `{"id":"stars","version":"1.1.0"}`)
	// The copy's own files don't count as importing it.
	write("resources/js/larakit/plugins/stars/more.tsx", "import x from '../../plugins/stars';\n")
	says("1 is version 1.1.0, the plugin is 1.2.0", "2 No file in resources/js imports ./larakit/plugins/stars")
	write("resources/js/larakit/plugins/stars/larakit.json", `{"id":"stars","version":"1.2.0"}`)
	write("resources/js/app.tsx", "import { larakit } from '@larakit/react';\nimport stars from './larakit/plugins/stars';\nlarakit({ plugins: [stars()] });\n")
	says("0 The ui of the plugin is copied and imported.")
	write("resources/js/app.tsx", "import stars from \"./larakit/plugins/stars/index.tsx\";\n")
	says("0 The ui of the plugin is copied and imported.")
	write("resources/js/app.tsx", "import stars from './larakit/plugins/starsx';\n")
	says("2 No file in resources/js imports ./larakit/plugins/stars")
	if pluginCopies(&Panel{}, dir) != nil {
		t.Error("a panel without plugins has nothing to say")
	}
}

// A page with a component is drawn by the application: it loads data and has calls, but no widgets or form, and its
// component is a path under resources/js/larakit/components. A page without one loads nothing and has no calls.
func TestPageWithAComponentIsChecked(t *testing.T) {
	load := func(context.Context) (map[string]any, error) { return map[string]any{"n": 1}, nil }
	call := HeaderAction("go", "Go", func(context.Context) (string, error) { return "", nil })
	widget := Stats("n", "N", func(context.Context) ([]Stat, error) { return nil, nil })
	form := NewPageForm(func(context.Context) (struct{}, error) { return struct{}{}, nil },
		func(context.Context, struct{}) (string, error) { return "", nil }, TextInput("a", "A"))
	for _, tc := range []struct {
		page *Page
		want string
	}{
		{NewPage("p", "P").Component("pages/P").Load(load).Calls(call), ""},
		{NewPage("p", "P").Component("pages/P"), ""},
		{NewPage("p", "P").Component("../P"), `page p: the component "../P" is not a path under resources/js/larakit/components`},
		{NewPage("p", "P").Component("pages/P").Widgets(widget), "has a component, which draws all of it, so it can't have widgets or a form"},
		{NewPage("p", "P").Component("pages/P").Form(form), "has a component, which draws all of it, so it can't have widgets or a form"},
		{NewPage("p", "P").Load(load), "loads data, which only a page with a component can show"},
		{NewPage("p", "P").Calls(call), "has calls, which only a page with a component runs"},
		{NewPage("p", "P").Component("pages/P").Actions(call).Calls(call), "the page p has two actions named go"},
	} {
		err := tc.page.prepare(map[string]bool{})
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("got %v, want %q", err, tc.want)
		}
	}
	// A widget that the application draws names its file the same way, and only ComponentWidget makes one.
	if err := ComponentWidget("v", "V", "../V", load).prepare(map[string]bool{}); err == nil || !strings.Contains(err.Error(), `widget v: the component "../V" is not a path`) {
		t.Errorf("got %v", err)
	}
	if err := CustomWidget("component", "v", "V", load).prepare(map[string]bool{}); err == nil || !strings.Contains(err.Error(), "with ComponentWidget") {
		t.Errorf("got %v", err)
	}
	if got := ComponentWidget("v", "V", "widgets/V", load).define(); got["type"] != "component" || got["component"] != "widgets/V" {
		t.Errorf("the definition is %v", got)
	}
	def := NewPage("p", "P").Component("pages/P").define(context.Background())
	if def["component"] != "pages/P" {
		t.Errorf("the definition is %v", def)
	}
}

// larakit:doctor says when the file of a page's component is missing.
func TestDoctorFindsAPageComponent(t *testing.T) {
	p := &Panel{Pages: []*Page{NewPage("test", "Test").Component("pages/Test")}}
	dir := t.TempDir()
	got := componentFiles(p, dir)
	if len(got) != 1 || got[0].level != 2 || !strings.Contains(got[0].message, "pages/Test.tsx is missing, which draws the page test.") {
		t.Fatalf("got %+v", got)
	}
	_ = os.MkdirAll(filepath.Join(dir, "pages"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "pages", "Test.tsx"), []byte("export default () => null"), 0o644)
	if got := componentFiles(p, dir); len(got) != 1 || got[0].level != 0 {
		t.Fatalf("got %+v", got)
	}
}

// A resource's own pages can each be drawn by the application's component, named like a part's.
func TestResourcePageComponentsAreChecked(t *testing.T) {
	type note struct{ ID int }
	for _, tc := range []struct {
		res  *Resource[note]
		want string
	}{
		{For[note]("notes", "Notes").PageComponent("list", "notes/List").PageComponent("edit", "notes/Edit").PageComponent("create", "notes/Create"), ""},
		{For[note]("notes", "Notes").Viewable().PageComponent("view", "notes/View"), ""},
		{For[note]("notes", "Notes").PageComponent("index", "notes/List"), `notes: there is no page "index" of a resource; there are list, create, edit, view`},
		{For[note]("notes", "Notes").PageComponent("edit", ""), "notes: page edit: name its component"},
		{For[note]("notes", "Notes").PageComponent("edit", "../Edit"), `notes: page edit: the component "../Edit" is not a path under resources/js/larakit/components`},
		{For[note]("notes", "Notes").PageComponent("view", "notes/View"), "notes: page view: the resource has no view page; make it Viewable"},
	} {
		err := tc.res.checkPageComponents()
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("got %v, want %q", err, tc.want)
		}
	}
	def := For[note]("notes", "Notes").PageComponent("edit", "notes/Edit").define(context.Background())
	if got, _ := def["pageComponents"].(map[string]string); got["edit"] != "notes/Edit" {
		t.Errorf("the definition is %v", def["pageComponents"])
	}
	if _, ok := For[note]("notes", "Notes").define(context.Background())["pageComponents"]; ok {
		t.Error("a resource without page components says so")
	}
}

// larakit:doctor says when the file of a resource page's component is missing.
func TestDoctorFindsAResourcePageComponent(t *testing.T) {
	type note struct{ ID int }
	p := &Panel{screens: []Screen{For[note]("notes", "Notes").PageComponent("edit", "notes/Edit")}}
	got := componentFiles(p, t.TempDir())
	if len(got) != 1 || got[0].level != 2 || !strings.Contains(got[0].message, "notes/Edit.tsx is missing, which draws the edit page of notes.") {
		t.Fatalf("got %+v", got)
	}
}

// Pages fills the same page components as PageComponent, which larakit:doctor finds.
func TestResourcePagesFillPageComponents(t *testing.T) {
	type note struct{ ID int }
	res := For[note]("notes", "Notes").Viewable().Pages(ListPage[note]("notes/List"), ViewPage[note]("notes/View")).
		PageComponent("edit", "notes/Edit")
	got, _ := res.define(context.Background())["pageComponents"].(map[string]string)
	if got["list"] != "notes/List" || got["view"] != "notes/View" || got["edit"] != "notes/Edit" || len(got) != 3 {
		t.Errorf("the definition is %v", got)
	}
	// Each call sets the pages anew.
	res.Pages(CreatePage[note]("notes/Create"))
	got, _ = res.define(context.Background())["pageComponents"].(map[string]string)
	if got["create"] != "notes/Create" || got["list"] != "" || len(got) != 2 {
		t.Errorf("the definition is %v", got)
	}
	p := &Panel{screens: []Screen{For[note]("notes", "Notes").Pages(EditPage[note]("notes/Edit"))}}
	found := componentFiles(p, t.TempDir())
	if len(found) != 1 || found[0].level != 2 || !strings.Contains(found[0].message, "notes/Edit.tsx is missing, which draws the edit page of notes.") {
		t.Fatalf("got %+v", found)
	}
}

// Pages is checked as PageComponent is, and a page may be given once.
func TestResourcePagesAreChecked(t *testing.T) {
	type note struct{ ID int }
	for _, tc := range []struct {
		res  *Resource[note]
		want string
	}{
		{For[note]("notes", "Notes").Pages(ListPage[note]("notes/List"), EditPage[note]("notes/Edit"), CreatePage[note]("notes/Create")), ""},
		{For[note]("notes", "Notes").Viewable().Pages(ViewPage[note]("notes/View")), ""},
		{For[note]("notes", "Notes").Pages(EditPage[note]("")), "notes: page edit: name its component"},
		{For[note]("notes", "Notes").Pages(EditPage[note]("../Edit")), `notes: page edit: the component "../Edit" is not a path under resources/js/larakit/components`},
		{For[note]("notes", "Notes").Pages(ViewPage[note]("notes/View")), "notes: page view: the resource has no view page; make it Viewable"},
		{For[note]("notes", "Notes").Pages(EditPage[note]("notes/Edit"), EditPage[note]("notes/Other")), "larakit: notes: page edit is given twice"},
		{For[note]("notes", "Notes").PageComponent("edit", "notes/Edit").Pages(EditPage[note]("notes/Other")), "larakit: notes: page edit is given twice"},
	} {
		err := tc.res.checkPageComponents()
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("got %v, want %q", err, tc.want)
		}
	}
}
