package larakit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/validation"
	"go.laravel.com/web"
)

// AnyValue lets a select, radio, toggle buttons or checkbox list save a value that is not one of its choices, which
// the server refuses otherwise. The form's Rules must then check the value, since anyone can send any text.
func (f Field) AnyValue() Field { f.anyValue = true; return f }

// known is what the server itself knows about a form's values. A nil one knows nothing.
type known struct {
	// own are the fields whose value the server put in, so nobody chose it.
	own []string
	// now reads the values that the record or the page has, by the fields' keys. They may be sent back even when they
	// are no longer among the choices. It is asked once at most, and only when a value is not among them.
	now func() (map[string]any, error)
}

// knows makes what the server knows from the closed fields, whose values it put in itself.
func knows(r *web.Request, closed []Field, now func() (map[string]any, error)) *known {
	parent, _ := r.Context().Value(parentInputKey{}).(map[string]any)
	k := &known{own: slices.Collect(maps.Keys(parent)), now: now}
	for _, f := range closed {
		k.own = append(k.own, f.Key)
	}
	return k
}

// chosen is a value that the visitor sent for a field, or the values of one that takes several.
type chosen struct {
	path   string
	values []string
	// wrong says that what was sent can't be a choice at all, such as a list for a single value.
	wrong bool
}

// checkChosen refuses the values that are not among the choices of their field. The error is nil when all are, and a
// *web.InputError that names each wrong field when not.
func checkChosen(r *web.Request, fields []Field, k *known) error {
	if !slices.ContainsFunc(fields, func(f Field) bool {
		return f.chooses() || slices.ContainsFunc(f.Look.Fields, Field.chooses)
	}) {
		return nil
	}
	body, err := sentBody(r)
	if err != nil {
		return err
	}
	if k == nil {
		k = &known{}
	}
	var held map[string]any
	// now are the values that a field, or that field of any row, has already.
	now := func(key, row string) ([]string, error) {
		if held == nil {
			held = map[string]any{}
			if k.now != nil {
				if held, err = k.now(); err != nil {
					return nil, err
				}
			}
		}
		v, err := plainJSON(held[key])
		if err != nil || row == "" {
			return plainTexts(v), err
		}
		var list []string
		for _, e := range entries(v) {
			if m, ok := e.value.(map[string]any); ok {
				list = append(list, plainTexts(m[row])...)
			}
		}
		return list, nil
	}
	var wrong validation.Errors
	check := func(f Field, sent []chosen, now func() ([]string, error)) error {
		paths, err := f.refused(r, sent, now)
		for _, path := range paths {
			wrong = append(wrong, validation.FieldError{Field: path, Messages: []string{say(r, "server.notOption")}})
		}
		return err
	}
	for _, f := range fields {
		if slices.Contains(k.own, f.Key) {
			continue
		}
		if f.chooses() {
			sent := []chosen{f.sent(f.Key, body[f.Key])}
			if err := check(f, sent, func() ([]string, error) { return now(f.Key, "") }); err != nil {
				return err
			}
		}
		// The values of all rows are asked for together, so a field has one query however many rows there are.
		for _, sub := range f.Look.Fields {
			if !sub.chooses() {
				continue
			}
			var sent []chosen
			for _, e := range entries(body[f.Key]) {
				if row, ok := e.value.(map[string]any); ok {
					sent = append(sent, sub.sent(f.Key+"."+e.key+"."+sub.Key, row[sub.Key]))
				}
			}
			if err := check(sub, sent, func() ([]string, error) { return now(f.Key, sub.Key) }); err != nil {
				return err
			}
		}
	}
	if len(wrong) == 0 {
		return nil
	}
	return &web.InputError{Fields: wrong}
}

// chooses reports whether the values of the field must be among its choices.
func (f Field) chooses() bool { return hasOptions(f.Type) && !f.forRoles && !f.anyValue }

// sent reads what was sent for a field. Nothing chosen has no values: whether that is allowed is up to the rules.
func (f Field) sent(path string, v any) chosen {
	c := chosen{path: path}
	list := []any{v}
	if f.Choosing.Multiple {
		if items := entries(v); items != nil {
			list = list[:0]
			for _, e := range items {
				list = append(list, e.value)
			}
		}
	}
	for _, v := range list {
		switch v.(type) {
		case map[string]any, []any:
			c.wrong = true
		case nil:
		default:
			if text := fmt.Sprint(v); text != "" {
				c.values = append(c.values, text)
			}
		}
	}
	return c
}

// refused are the paths among sent with a value that is neither a choice of f nor among those it has now.
func (f Field) refused(ctx context.Context, sent []chosen, now func() ([]string, error)) ([]string, error) {
	fine := map[string]bool{}
	rest := func() []string {
		var list []string
		seen := map[string]bool{}
		for _, c := range sent {
			for _, v := range c.values {
				if !fine[v] && !seen[v] {
					seen[v] = true
					list = append(list, v)
				}
			}
		}
		return list
	}
	allow := func(options []Choice) error {
		for _, o := range options {
			if o.Disabled {
				continue
			}
			v, err := plainJSON(o.Value)
			if err != nil {
				return err
			}
			fine[fmt.Sprint(v)] = true
		}
		return nil
	}
	if err := allow(f.Options); err != nil {
		return nil, err
	}
	if len(rest()) > 0 {
		has, err := now()
		if err != nil {
			return nil, err
		}
		for _, v := range has {
			fine[v] = true
		}
	}
	if asked := rest(); f.from != nil && len(asked) > 0 {
		found, err := f.from.find(ctx, asked)
		if err != nil {
			return nil, err
		}
		if err := allow(found); err != nil {
			return nil, err
		}
	}
	var paths []string
	for _, c := range sent {
		if c.wrong || slices.ContainsFunc(c.values, func(v string) bool { return !fine[v] }) {
			paths = append(paths, c.path)
		}
	}
	return paths, nil
}

// sentBody is the body as the validator reads it, with the numbers exactly as they were sent.
func sentBody(r *web.Request) (map[string]any, error) {
	if !r.IsJSON() {
		return r.Bind[map[string]any]()
	}
	raw, err := r.JSON[json.RawMessage]()
	if err != nil {
		return nil, err
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	// The validator reads nothing from a body that is not an object, and its rules say so.
	body, _ := v.(map[string]any)
	return body, nil
}

// plainJSON is v as the browser gets it.
func plainJSON(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out any
	err = dec.Decode(&out)
	return out, err
}

// plainTexts are the texts of a value, or of the items of a list.
func plainTexts(v any) []string {
	switch v := v.(type) {
	case nil:
		return nil
	case []any:
		return texts(v)
	}
	return []string{fmt.Sprint(v)}
}

type listItem struct {
	key   string
	value any
}

// entries are the items of a list with their places. The validator also reads an object whose keys are all places,
// such as {"0": "a"}, as a list, so it is one here too. It is nil for anything else.
func entries(v any) []listItem {
	list := []listItem{}
	switch v := v.(type) {
	case []any:
		for i, item := range v {
			list = append(list, listItem{strconv.Itoa(i), item})
		}
		return list
	case map[string]any:
		for key, item := range v {
			if n, err := strconv.Atoi(key); err != nil || n < 0 || strconv.Itoa(n) != key {
				return nil
			}
			list = append(list, listItem{key, item})
		}
		slices.SortFunc(list, func(a, b listItem) int {
			x, _ := strconv.Atoi(a.key)
			y, _ := strconv.Atoi(b.key)
			return x - y
		})
		return list
	}
	return nil
}

// withChosen puts the errors of the choices beside those of the input's rules. A field that the rules already refuse,
// or an item of it, keeps their words. Any other error, such as a refused visitor, comes alone.
func withChosen(rules, choices error) error {
	if rules == nil {
		return choices
	}
	var invalid, wrong *web.InputError
	if choices == nil || !errors.As(rules, &invalid) {
		return rules
	}
	if !errors.As(choices, &wrong) {
		return choices
	}
	list := slices.Clone(invalid.Fields)
	for _, e := range wrong.Fields {
		if !slices.ContainsFunc(invalid.Fields, func(had validation.FieldError) bool {
			return had.Field == e.Field || strings.HasPrefix(had.Field, e.Field+".")
		}) {
			list = append(list, e)
		}
	}
	return &web.InputError{Fields: list, Bag: invalid.Bag}
}
