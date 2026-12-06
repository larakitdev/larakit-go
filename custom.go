package larakit

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
)

// A section, a column, a field and an action can each be drawn by the application's own React component, given
// data, and named for CSS, with the same three calls: Component, Props and PartKey. A part of the layout goes to a
// component through Panel.Parts.

// componentsDir is where the application keeps the React components that Component names.
const componentsDir = "resources/js/larakit/components"

// LayoutParts are the parts of the panel's layout that Panel.Parts can give to the application's own component:
// the brand, every part a plugin can replace, and error, the body of larakit/Error (a page of the panel that is
// forbidden, not found or failed). They are part of the protocol (protocol/conformance/parts.json).
var LayoutParts = append(append([]string{"brand"}, Parts...), "error")

// componentName is whether name names a file under resources/js/larakit/components, such as OrderSection or
// orders/Header.
func componentName(name string) bool {
	if name == "" {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "" || part[0] > unicode.MaxASCII || !unicode.IsLetter(rune(part[0])) {
			return false
		}
		for _, c := range part {
			if c > unicode.MaxASCII || !(unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' || c == '-') {
				return false
			}
		}
	}
	return true
}

// checkCustom says what is wrong with a part's component or its key. what names the part, such as "column status".
func checkCustom(what, component, partKey string) error {
	if component != "" && !componentName(component) {
		return fmt.Errorf("larakit: %s: the component %q is not a path under %s, such as OrderSection or orders/Header", what, component, componentsDir)
	}
	for _, c := range partKey {
		if c > unicode.MaxASCII || !(unicode.IsLetter(c) || unicode.IsDigit(c) || c == '.' || c == '_' || c == '-') {
			return fmt.Errorf("larakit: %s: the key %q has letters, digits, dots, dashes and underscores only", what, partKey)
		}
	}
	return nil
}

// checkParts checks the panel's layout parts.
func checkParts(parts map[string]string) error {
	for _, part := range slices.Sorted(maps.Keys(parts)) {
		if !slices.Contains(LayoutParts, part) {
			return fmt.Errorf("larakit: there is no part %q of the layout; there are %s", part, strings.Join(LayoutParts, ", "))
		}
		if parts[part] == "" {
			return fmt.Errorf("larakit: part %s: name its component", part)
		}
		if err := checkCustom("part "+part, parts[part], ""); err != nil {
			return err
		}
	}
	return nil
}
