package larakit

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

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

// larakit:doctor finds a plugin whose npm package the application doesn't have, doesn't import or has in another
// version.
func TestDoctorFindsPluginPackages(t *testing.T) {
	plugin := &Plugin{Manifest: []byte(`{"id":"stars","name":"Stars","version":"1.2.0","protocol":1,"languages":["go"],"npm":"@acme/stars","columns":["stars"]}`)}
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
	says := func(level int, words string) {
		t.Helper()
		got := pluginPackages(p, dir)
		if len(got) != 1 || got[0].level != level || !strings.Contains(got[0].message, words) {
			t.Fatalf("want %d %q, got %+v", level, words, got)
		}
	}
	says(1, "There is no package.json")
	write("package.json", `{"dependencies":{"react":"^19"}}`)
	says(2, "package.json doesn't have. Run npm install @acme/stars.")
	write("package.json", `{"devDependencies":{"@acme/stars":"^1.2.0"}}`)
	says(2, "No file in resources/js imports @acme/stars")
	write("resources/js/app.tsx", "import { larakit } from '@larakit/react';\nimport stars from '@acme/stars';\nlarakit({ plugins: [stars()] });\n")
	says(1, "not installed in node_modules")
	write("node_modules/@acme/stars/package.json", `{"version":"1.1.0"}`)
	says(1, "is version 1.1.0 in node_modules, the plugin Stars is 1.2.0")
	write("node_modules/@acme/stars/package.json", `{"version":"1.2.0"}`)
	says(0, "The npm package of the plugin is installed and imported.")
	if pluginPackages(&Panel{}, dir) != nil {
		t.Error("a panel without plugins has nothing to say")
	}
	plain := &Panel{Plugins: []*Plugin{{Manifest: []byte(`{"id":"themes","name":"Themes","version":"1","protocol":1,"languages":["go"],"script":"plugin.js","bars":["picker"]}`), Files: fstest.MapFS{"plugin.js": {}}}}}
	if _, _, err := plain.plugins(); err != nil {
		t.Fatal(err)
	}
	if got := pluginPackages(plain, dir); len(got) != 1 || got[0].level != 1 || !strings.Contains(got[0].message, "The plugin Themes draws with a plain script") {
		t.Errorf("got %+v", got)
	}
}
