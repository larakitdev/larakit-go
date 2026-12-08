package larakit

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// inputNames adds the names that a request's input gives the fields of t, as Laravel Go reads
// them: the json tag, or the Go name without one. The fields of an untagged embedded struct
// belong to t.
func inputNames(t reflect.Type, names map[string]bool) {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return
	}
	for f := range t.Fields() {
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if tag == "-" {
			continue
		}
		if tag != "" {
			if f.IsExported() {
				names[tag] = true
			}
			continue
		}
		if f.Anonymous {
			inputNames(f.Type, names)
			continue
		}
		if f.IsExported() {
			names[f.Name] = true
		}
	}
}

// checkInput makes sure that In takes every field of a form, so that nothing typed in one is
// dropped without a word. A field that no form lets anyone change, and the roles, which are kept
// with the roles, need no place in In.
func checkInput(where string, in reflect.Type, fields []Field) error {
	if in.Kind() == reflect.Pointer {
		in = in.Elem()
	}
	if in.Kind() != reflect.Struct {
		return nil
	}
	names := map[string]bool{}
	inputNames(in, names)
	var errs []error
	for _, f := range fields {
		if f.forRoles || slices.Contains(f.DisabledIn, Create) && slices.Contains(f.DisabledIn, Edit) {
			continue
		}
		key, _, _ := strings.Cut(f.Key, ".")
		if !names[key] {
			errs = append(errs, fmt.Errorf("larakit: %s: %s has no field for the form's field %q (add one with `json:%q`), so what is typed in it is never saved", where, in, f.Key, key))
		}
	}
	return errors.Join(errs...)
}
