package larakit

import (
	"runtime/debug"
	"testing"
)

func TestModuleVersion(t *testing.T) {
	dep := func(v string, replace *debug.Module) *debug.Module {
		return &debug.Module{Path: modulePath, Version: v, Replace: replace}
	}
	cases := []struct {
		name string
		info debug.BuildInfo
		want string
	}{
		{"a dependency", debug.BuildInfo{Main: debug.Module{Path: "shop"}, Deps: []*debug.Module{{Path: "go.laravel.com"}, dep("v0.5.0", nil)}}, "0.5.0"},
		{"a pre-release", debug.BuildInfo{Deps: []*debug.Module{dep("v0.5.1-rc.1", nil)}}, "0.5.1-rc.1"},
		{"a local copy", debug.BuildInfo{Deps: []*debug.Module{dep("v0.5.0", &debug.Module{Path: "../larakit/go"})}}, "dev"},
		{"another version in its place", debug.BuildInfo{Deps: []*debug.Module{dep("v0.5.0", &debug.Module{Path: modulePath, Version: "v0.5.2"})}}, "0.5.2"},
		{"Larakit's own tests", debug.BuildInfo{Main: debug.Module{Path: modulePath, Version: "(devel)"}}, "dev"},
		{"no Larakit at all", debug.BuildInfo{Main: debug.Module{Path: "shop"}}, "dev"},
	}
	for _, c := range cases {
		if got := moduleVersion(&c.info); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	if got := Version(); got != "dev" {
		t.Errorf("Version() in Larakit's own tests: got %q, want dev", got)
	}
}
