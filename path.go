package larakit

import (
	"fmt"
	"reflect"
	"strings"
	"unicode"
)

// path reads a dotted column such as "user.name" from a model. keys go on through maps with
// string keys, such as the rows of a data screen that JSON decoded; only [resolveRow] makes them.
type path struct {
	steps []int
	keys  []string
}

func columnName(f reflect.StructField) string {
	if name, _, _ := strings.Cut(f.Tag.Get("db"), ","); name != "" {
		return name
	}
	var b strings.Builder
	rs := []rune(f.Name)
	for i, r := range rs {
		if unicode.IsUpper(r) && i > 0 && (unicode.IsLower(rs[i-1]) || (i+1 < len(rs) && unicode.IsLower(rs[i+1]))) {
			b.WriteByte('_')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// resolve checks key against t once, when the panel starts.
func resolve(t reflect.Type, key string) (path, error) { return resolveIn(t, key, false) }

// resolveRow is resolve for the rows of a data screen: a map with string keys, such as
// map[string]any, holds the rest of the key, a dot going into a map inside it.
func resolveRow(t reflect.Type, key string) (path, error) { return resolveIn(t, key, true) }

func resolveIn(t reflect.Type, key string, maps bool) (path, error) {
	var p path
	parts := strings.Split(key, ".")
	for n, part := range parts {
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if maps && t.Kind() == reflect.Map && t.Key().Kind() == reflect.String {
			p.keys = parts[n:]
			return p, nil
		}
		if t.Kind() != reflect.Struct {
			return p, fmt.Errorf("larakit: %q goes through %s, which is not a struct", key, t)
		}
		found := false
		for f := range t.Fields() {
			if f.IsExported() && columnName(f) == part {
				p.steps = append(p.steps, f.Index[0])
				t, found = f.Type, true
				break
			}
		}
		if !found {
			return p, fmt.Errorf("larakit: %s has no column %q (in %q)", t, part, key)
		}
	}
	return p, nil
}

func (p path) read(m any) any {
	v := reflect.Indirect(reflect.ValueOf(m))
	for _, i := range p.steps {
		v = reflect.Indirect(v)
		if !v.IsValid() {
			return nil
		}
		v = v.Field(i)
	}
	for _, k := range p.keys {
		for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) {
			v = v.Elem()
		}
		if !v.IsValid() || v.Kind() != reflect.Map || v.Type().Key().Kind() != reflect.String {
			return nil
		}
		v = v.MapIndex(reflect.ValueOf(k).Convert(v.Type().Key()))
	}
	if v = reflect.Indirect(v); !v.IsValid() {
		return nil
	}
	if v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil
		}
		return reflect.Indirect(v.Elem()).Interface()
	}
	return v.Interface()
}

// leafType returns the struct field type at the end of p on t.
func (p path) leafType(t reflect.Type) reflect.Type {
	for _, i := range p.steps {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		t = t.Field(i).Type
	}
	if len(p.keys) > 0 {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if len(p.keys) == 1 && t.Kind() == reflect.Map {
			return t.Elem()
		}
		return reflect.TypeFor[any]()
	}
	return t
}

// parent is the relationship in a key: "user" in "user.name".
func parent(key string) string {
	if at := strings.LastIndexByte(key, '.'); at > 0 {
		return key[:at]
	}
	return ""
}
