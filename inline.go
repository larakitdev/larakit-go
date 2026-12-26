package larakit

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

// Editable describes how a table cell can be edited inline.
type Editable struct {
	Type    string   `json:"type"`
	Options []Choice `json:"options,omitempty"`
}

// ToggleColumn creates a boolean column that can be toggled inline.
func ToggleColumn(key, label string) Column {
	return Bool(key, label).EditableToggle()
}

// SelectColumn creates a text column that can be changed inline from choices.
func SelectColumn(key, label string, choices ...Choice) Column {
	return Text(key, label).EditableSelect(choices...)
}

// TextInputColumn creates a text column that can be edited inline.
func TextInputColumn(key, label string) Column {
	return Text(key, label).EditableText()
}

// Editable configures inline editing on the column.
func (c Column) Editable(spec Editable) Column {
	spec.Options = slices.Clone(spec.Options)
	c.Edit = &spec
	return c
}

// EditableToggle lets visitors flip a true/false column directly in the table.
func (c Column) EditableToggle() Column {
	return c.Editable(Editable{Type: "toggle"})
}

// EditableSelect lets visitors pick one of choices directly in the table.
func (c Column) EditableSelect(choices ...Choice) Column {
	return c.Editable(Editable{Type: "select", Options: choices})
}

// EditableText lets visitors edit a text column directly in the table.
func (c Column) EditableText() Column {
	return c.Editable(Editable{Type: "text"})
}

// EditableNumber lets visitors edit a numeric column directly in the table.
func (c Column) EditableNumber() Column {
	return c.Editable(Editable{Type: "number"})
}

func checkEditable(c *Column) error {
	bad := func(msg string) error { return fmt.Errorf("larakit: column %s: %s", c.Key, msg) }
	e := c.Edit
	switch e.Type {
	case "toggle", "text", "number":
		if len(e.Options) > 0 {
			return bad("only editable select has options")
		}
	case "select":
		if len(e.Options) == 0 {
			return bad("editable select needs at least one option")
		}
		for _, o := range e.Options {
			if o.Label == "" || o.Value == nil {
				return bad("each editable select option needs a value and a label")
			}
		}
	default:
		return bad(fmt.Sprintf("unknown editable type %q", e.Type))
	}
	return nil
}

func checkEditableModelType(c *Column, t reflect.Type, hasUpdater bool) error {
	if c.Edit == nil || hasUpdater {
		return nil
	}
	bad := func(msg string) error { return fmt.Errorf("larakit: column %s: %s", c.Key, msg) }
	if len(c.path.steps) > 1 {
		return bad("editing a related column requires Resource.UpdateCell")
	}
	lt := c.path.leafType(t)
	for lt.Kind() == reflect.Pointer {
		lt = lt.Elem()
	}
	k := lt.Kind()
	switch c.Edit.Type {
	case "toggle":
		if k != reflect.Bool {
			return bad("editable toggle requires a bool field")
		}
	case "text":
		if k != reflect.String {
			return bad("editable text requires a string field")
		}
	case "number":
		if !isNumericType(lt) {
			return bad("editable number requires a numeric field")
		}
	case "select":
		if k != reflect.String && k != reflect.Bool && !isNumericType(lt) {
			return bad("editable select requires a string, bool, or numeric field")
		}
	}
	return nil
}

type cellInput struct {
	Column string `json:"column"`
	Value  any    `json:"value"`
}

func coerceCellValue(edit *Editable, target reflect.Type, raw any) (any, *web.Response) {
	bad := func(msg string) (any, *web.Response) { return nil, web.Invalid("value", msg) }
	switch edit.Type {
	case "toggle":
		b, ok := raw.(bool)
		if !ok {
			return bad("This must be true or false.")
		}
		return b, nil
	case "text":
		s, ok := raw.(string)
		if !ok {
			return bad("This must be text.")
		}
		return s, nil
	case "number":
		f, ok := parseNumber(raw)
		if !ok {
			return bad("This must be a number.")
		}
		if target != nil {
			if errMsg := checkNumericFit(target, f); errMsg != "" {
				return bad(errMsg)
			}
		}
		return f, nil
	case "select":
		switch raw.(type) {
		case nil, map[string]any, []any:
			return bad("This is not one of the options.")
		}
		want := fmt.Sprint(raw)
		idx := slices.IndexFunc(edit.Options, func(o Choice) bool {
			return !o.Disabled && fmt.Sprint(o.Value) == want
		})
		if idx < 0 {
			return bad("This is not one of the options.")
		}
		val := edit.Options[idx].Value
		if target != nil {
			if f, ok := toFloat64(val); ok {
				if errMsg := checkNumericFit(target, f); errMsg != "" {
					return bad(errMsg)
				}
			}
		}
		return val, nil
	default:
		return bad("This column cannot be edited.")
	}
}

func parseNumber(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, !math.IsNaN(v) && !math.IsInf(v, 0)
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case string:
		if v == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(v, 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	default:
		return 0, false
	}
}

func checkNumericFit(target reflect.Type, f float64) string {
	for target.Kind() == reflect.Pointer {
		target = target.Elem()
	}
	k := target.Kind()
	if k >= reflect.Int && k <= reflect.Uint64 {
		if math.Trunc(f) != f {
			return "This must be a whole number."
		}
		if k >= reflect.Uint && f < 0 {
			return "This cannot be negative."
		}
		if k >= reflect.Int && k <= reflect.Int64 {
			if f < math.MinInt64 || f > float64(math.MaxInt64) {
				return "This number is out of range."
			}
		}
	}
	return ""
}

func writeField(p path, m any, val any) error {
	v := reflect.ValueOf(m)
	for _, idx := range p.steps {
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return fmt.Errorf("nil pointer along path")
			}
			v = v.Elem()
		}
		v = v.Field(idx)
	}
	if v.Kind() == reflect.Pointer {
		if val == nil {
			v.Set(reflect.Zero(v.Type()))
			return nil
		}
		elem := reflect.New(v.Type().Elem())
		if err := assignScalar(elem.Elem(), val); err != nil {
			return err
		}
		v.Set(elem)
		return nil
	}
	if val == nil {
		return fmt.Errorf("This value cannot be empty.")
	}
	return assignScalar(v, val)
}

func assignScalar(v reflect.Value, val any) error {
	switch v.Kind() {
	case reflect.Bool:
		b, ok := val.(bool)
		if !ok {
			return fmt.Errorf("This must be true or false.")
		}
		v.SetBool(b)
	case reflect.String:
		s, ok := val.(string)
		if !ok {
			return fmt.Errorf("This must be text.")
		}
		v.SetString(s)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		f, ok := toFloat64(val)
		if !ok || math.Trunc(f) != f {
			return fmt.Errorf("This must be a whole number.")
		}
		n := int64(f)
		if v.OverflowInt(n) {
			return fmt.Errorf("This number is out of range.")
		}
		v.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		f, ok := toFloat64(val)
		if !ok || math.Trunc(f) != f || f < 0 {
			return fmt.Errorf("This must be a non-negative whole number.")
		}
		n := uint64(f)
		if v.OverflowUint(n) {
			return fmt.Errorf("This number is out of range.")
		}
		v.SetUint(n)
	case reflect.Float32, reflect.Float64:
		f, ok := toFloat64(val)
		if !ok || v.OverflowFloat(f) {
			return fmt.Errorf("This number is out of range.")
		}
		v.SetFloat(f)
	default:
		return fmt.Errorf("This column cannot be edited.")
	}
	return nil
}

func (s *Resource[T]) canEditCell(ctx context.Context, m *T, col string) bool {
	if !s.gate.allows(ctx, s.name+".update") || (s.update != nil && !s.update(ctx, m)) {
		return false
	}
	if fn := s.cellAllows[col]; fn != nil {
		return fn(ctx, m)
	}
	return true
}

func (s *Resource[T]) editCell(r *web.Request) *web.Response {
	in, err := r.JSON[cellInput]()
	if err != nil {
		return web.Fail(err)
	}
	idx := slices.IndexFunc(s.columns, func(c Column) bool { return c.Key == in.Column && c.Edit != nil })
	if idx < 0 {
		return web.Invalid("column", "This column cannot be edited.")
	}
	c := s.columns[idx]
	m, err := s.found(r)
	if err != nil {
		return web.Fail(err)
	}
	if !s.canEditCell(r, &m, c.Key) {
		return web.Abort(403)
	}
	var targetType reflect.Type
	if s.cellUpdaters[c.Key] == nil {
		targetType = c.path.leafType(reflect.TypeFor[T]())
	}
	val, bad := coerceCellValue(c.Edit, targetType, in.Value)
	if bad != nil {
		return bad
	}
	key := model.Keys([]T{m})[0]
	var refused *web.Response
	err = db.Transaction(r, func(ctx context.Context) error {
		locked, err := s.scope(ctx).LockForUpdate().Find(ctx, key)
		if err != nil {
			return err
		}
		if !s.canViewRecord(ctx, &locked) {
			return web.Errorf(404, "")
		}
		if !s.canEditCell(ctx, &locked, c.Key) {
			return web.Errorf(403, "")
		}
		if fn := s.cellUpdaters[c.Key]; fn != nil {
			if err := fn(ctx, &locked, val); err != nil {
				return err
			}
		} else if err := writeField(c.path, &locked, val); err != nil {
			refused = web.Invalid("value", err.Error())
			return errRefused
		}
		if err := model.Save(ctx, &locked); err != nil {
			return err
		}
		m = locked
		return nil
	})
	if refused != nil {
		return refused
	}
	if takenIndex(r, tableOf(reflect.TypeFor[T]()), err) != nil {
		return web.Invalid("value", say(r, "server.taken"))
	}
	if err != nil {
		return web.Fail(err)
	}
	if len(s.with) > 0 {
		reloaded, err := s.start(r).Find(r, key)
		if err != nil {
			return web.Fail(err)
		}
		m = reloaded
	}
	cells := make(map[string]any, len(s.columns))
	for _, col := range s.columns {
		col.put(cells, &m)
	}
	return web.JSON(map[string]any{"value": cells[c.Key], "cells": cells})
}
