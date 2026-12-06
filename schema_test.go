package larakit_test

import (
	"bytes"
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// schemaBase is where the protocol's schemas say they live, by their $id.
const schemaBase = "https://larakit.com/protocol/"

// schemaFiles are the protocol's schemas, which refer to each other.
var schemaFiles = []string{"panel.schema.json", "pages.schema.json", "endpoints.schema.json"}

var (
	compiled   = map[string]*jsonschema.Schema{}
	compiledMu sync.Mutex
	compiler   = sync.OnceValues(func() (*jsonschema.Compiler, error) {
		c := jsonschema.NewCompiler()
		for _, name := range schemaFiles {
			raw, err := os.ReadFile("../protocol/" + name)
			if err != nil {
				return nil, err
			}
			doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			if err := c.AddResource(schemaBase+name, doc); err != nil {
				return nil, err
			}
		}
		return c, nil
	})
)

// conforms checks a JSON answer against a schema of the protocol, named as in conformance files:
// "pages.schema.json" or "endpoints.schema.json#/$defs/upload".
func conforms(t *testing.T, ref string, body []byte) error {
	t.Helper()
	if _, err := protocolFile(t, "../protocol/pages.schema.json"); err != nil {
		t.Fatal(err)
	}
	c, err := compiler()
	if err != nil {
		t.Fatal(err)
	}
	compiledMu.Lock()
	sch, ok := compiled[ref]
	if !ok {
		if sch, err = c.Compile(schemaBase + ref); err != nil {
			compiledMu.Unlock()
			t.Fatalf("%s: %v", ref, err)
		}
		compiled[ref] = sch
	}
	compiledMu.Unlock()
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(body))
	if err != nil {
		return err
	}
	return sch.Validate(inst)
}

// The schemas compile, and what each one refers to is there.
func TestSchemasCompile(t *testing.T) {
	for _, name := range schemaFiles {
		_ = conforms(t, name, []byte("{}"))
	}
}
