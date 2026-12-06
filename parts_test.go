package larakit

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"testing"

	"go.laravel.com/web"
)

// The layout's parts are those of protocol/conformance/parts.json, which panel.schema.json lists too, and a panel
// with each set of parts starts, or doesn't, with the words Rust uses.
func TestLayoutPartsConform(t *testing.T) {
	raw, err := os.ReadFile("../protocol/conformance/parts.json")
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("the protocol files are in the Larakit repository")
	}
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Parts []string
		Cases []struct {
			Name  string
			Parts map[string]string
			Error *string
		}
		Plugins []struct {
			Name     string
			Replaces [][]string
			Error    *string
		}
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(LayoutParts, file.Parts) {
		t.Errorf("LayoutParts are %v, the protocol's %v", LayoutParts, file.Parts)
	}

	raw, err = os.ReadFile("../protocol/panel.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Defs struct {
			LayoutPart struct{ Enum []string } `json:"layoutPart"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(schema.Defs.LayoutPart.Enum, file.Parts) {
		t.Errorf("panel.schema.json's layoutPart is %v, parts.json's %v", schema.Defs.LayoutPart.Enum, file.Parts)
	}

	for _, c := range file.Cases {
		err := checkParts(c.Parts)
		switch {
		case c.Error == nil && err != nil:
			t.Errorf("%s: %v", c.Name, err)
		case c.Error != nil && (err == nil || err.Error() != *c.Error):
			t.Errorf("%s: got %v, want %s", c.Name, err, *c.Error)
		}
	}

	for _, c := range file.Plugins {
		panel := &Panel{Path: "/admin", Access: func(*web.Request) bool { return true }}
		for i, parts := range c.Replaces {
			id := fmt.Sprintf("p%d", i+1)
			replaces, _ := json.Marshal(parts)
			manifest := `{"id":"` + id + `","name":"P` + id[1:] + `","version":"1","protocol":1,"languages":["go","rust"],"npm":"@acme/` + id + `","replaces":` + string(replaces) + `}`
			panel.Plugins = append(panel.Plugins, &Plugin{Manifest: []byte(manifest)})
		}
		err := panel.Check()
		switch {
		case c.Error == nil && err != nil:
			t.Errorf("%s: %v", c.Name, err)
		case c.Error != nil && (err == nil || err.Error() != *c.Error):
			t.Errorf("%s: got %v, want %s", c.Name, err, *c.Error)
		}
	}
}
