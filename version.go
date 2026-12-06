package larakit

import (
	"runtime/debug"
	"strings"
)

const modulePath = "github.com/larakitdev/larakit-go"

// Version is the version of Larakit the application is built with, such as "0.5.0". It is "dev" when Go doesn't
// know it: Larakit's own tests, or a module replaced by a local copy.
func Version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	return moduleVersion(info)
}

func moduleVersion(info *debug.BuildInfo) string {
	found := &info.Main
	for _, dep := range info.Deps {
		if dep.Path == modulePath {
			found = dep
			break
		}
	}
	if found.Path != modulePath {
		return "dev"
	}
	if found.Replace != nil {
		found = found.Replace
	}
	v := strings.TrimPrefix(found.Version, "v")
	if v == "" || v == "(devel)" {
		return "dev"
	}
	return v
}
