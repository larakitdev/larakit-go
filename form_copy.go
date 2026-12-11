package larakit

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
)

// copyField copies one field of a form's input to the model's field of the same name.
type copyField struct {
	in, model []int // the field's index in In and in the model
	name      string
	how       copyKind
}

type copyKind int

const (
	copySame        copyKind = iota // the same type
	copyToPointer                   // In has T, the model *T: the model gets a pointer to the value
	copyFromPointer                 // In has *T, the model T: nil is T's zero value
)

// inputField is a field of In with the name that it copies to: its json name, or without a json tag
// the column that its Go name makes.
type inputField struct {
	reflect.StructField
	index []int
	name  string
}

// inputFields are the fields of in that a request fills, as inputNames reads them.
func inputFields(in reflect.Type, at []int, out []inputField) []inputField {
	if in.Kind() == reflect.Pointer {
		in = in.Elem()
	}
	if in.Kind() != reflect.Struct {
		return out
	}
	for f := range in.Fields() {
		index := append(append([]int{}, at...), f.Index...)
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch {
		case tag == "-":
		case tag == "" && f.Anonymous:
			out = inputFields(f.Type, index, out)
		case !f.IsExported():
		case tag != "":
			out = append(out, inputField{f, index, tag})
		default:
			out = append(out, inputField{f, index, columnName(f)})
		}
	}
	return out
}

// modelField is the field of the model t whose column is name, as resolve finds it.
func modelField(t reflect.Type, name string) (reflect.StructField, bool) {
	for f := range t.Fields() {
		if f.IsExported() && columnName(f) == name {
			return f, true
		}
	}
	return reflect.StructField{}, false
}

// typeName is a type's name without its package, such as PostInput.
func typeName(t reflect.Type) string {
	if t.Name() != "" {
		return t.Name()
	}
	return t.String()
}

// copyPlan is what Form does without fill: every field of In goes to the model's field of the same
// name and type. A field that has none, a relationship, a password and the roles need a fill.
func copyPlan(where string, in, model reflect.Type, fields []Field) ([]copyField, error) {
	if in.Kind() != reflect.Struct || model.Kind() != reflect.Struct {
		return nil, fmt.Errorf("larakit: %s: a form without fill copies a struct to a struct, but In is %s; write fill", where, in)
	}
	inName, modelName := typeName(in), typeName(model)
	formField := func(name string) *Field {
		for i := range fields {
			if key, _, _ := strings.Cut(fields[i].Key, "."); key == name {
				return &fields[i]
			}
		}
		return nil
	}
	var plan []copyField
	var errs []error
	for _, f := range inputFields(in, nil, nil) {
		ff := formField(f.name)
		if ff != nil && ff.forRoles {
			continue // the roles are kept with the roles
		}
		at := fmt.Sprintf("%s.%s", inName, f.Name)
		m, found := modelField(model, f.name)
		switch {
		case ff != nil && ff.linked != nil, found && m.Tag.Get("model") != "":
			errs = append(errs, fmt.Errorf("larakit: %s: %s is for a relationship, which is not copied by itself; write fill to set it (with larakit.Related)", where, at))
			continue
		case ff != nil && ff.secret():
			errs = append(errs, fmt.Errorf("larakit: %s: %s is a password, which is not copied by itself; write fill to hash it", where, at))
			continue
		}
		how, ok := copyKind(0), false
		if found {
			how, ok = copyHow(f.Type, m.Type)
		}
		if !ok {
			errs = append(errs, fmt.Errorf("larakit: %s: %s has no field of the same name and type in %s; write fill to copy it", where, at, modelName))
			continue
		}
		plan = append(plan, copyField{in: f.index, model: m.Index, name: f.Name, how: how})
	}
	return plan, errors.Join(errs...)
}

// copyHow is how a value of type from goes to a field of type to: the same type, or a pointer to it
// on either side.
func copyHow(from, to reflect.Type) (copyKind, bool) {
	switch {
	case from.AssignableTo(to):
		return copySame, true
	case to.Kind() == reflect.Pointer && from.AssignableTo(to.Elem()):
		return copyToPointer, true
	case from.Kind() == reflect.Pointer && from.Elem().AssignableTo(to):
		return copyFromPointer, true
	}
	return 0, false
}

// copyInput copies in to m with plan.
func copyInput(plan []copyField, in, m reflect.Value) {
	for _, c := range plan {
		from, err := in.FieldByIndexErr(c.in)
		if err != nil {
			continue // in a nil embedded pointer
		}
		to := m.FieldByIndex(c.model)
		switch c.how {
		case copySame:
			to.Set(from)
		case copyToPointer:
			p := reflect.New(to.Type().Elem())
			p.Elem().Set(from)
			to.Set(p)
		case copyFromPointer:
			if from.IsNil() {
				to.SetZero()
			} else {
				to.Set(from.Elem())
			}
		}
	}
}

// checkFill calls fill once with every field of In set and a zero model, and says which fields of
// In whose model field has the same name fill leaves zero. A field that can't be set, such as an
// interface, isn't checked.
func checkFill(where string, in, model reflect.Type, fill func(in, m reflect.Value)) (out []string) {
	inName, modelName := typeName(in), typeName(model)
	if in.Kind() != reflect.Struct || model.Kind() != reflect.Struct {
		return nil
	}
	v := reflect.New(in).Elem()
	type check struct {
		field  string
		column []int
		name   string
	}
	var checks []check
	for _, f := range inputFields(in, nil, nil) {
		m, found := modelField(model, f.name)
		if !found {
			continue
		}
		at, err := v.FieldByIndexErr(f.index)
		if err != nil {
			continue
		}
		if !nonZero(at, 0) {
			continue
		}
		checks = append(checks, check{f.Name, m.Index, m.Name})
	}
	if len(checks) == 0 {
		return nil
	}
	m := reflect.New(model)
	defer func() {
		if r := recover(); r != nil {
			out = []string{fmt.Sprintf("larakit: %s: fill couldn't be checked: it panicked when every field of %s was set: %v", where, inName, r)}
		}
	}()
	fill(v, m)
	for _, c := range checks {
		if m.Elem().FieldByIndex(c.column).IsZero() {
			out = append(out, fmt.Sprintf("larakit: %s: fill never copies %s.%s to %s.%s", where, inName, c.field, modelName, c.name))
		}
	}
	return out
}

// nonZero sets v to a value that isn't zero, and says whether it could.
func nonZero(v reflect.Value, depth int) bool {
	if depth > 8 || !v.CanSet() {
		return false
	}
	if v.Type() == reflect.TypeFor[time.Time]() {
		v.Set(reflect.ValueOf(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)))
		return true
	}
	switch v.Kind() {
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(1)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		v.SetUint(1)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(1)
	case reflect.Complex64, reflect.Complex128:
		v.SetComplex(1)
	case reflect.String:
		v.SetString("x")
	case reflect.Pointer:
		p := reflect.New(v.Type().Elem())
		nonZero(p.Elem(), depth+1) // a pointer to a zero value is not nil
		v.Set(p)
	case reflect.Slice:
		s := reflect.MakeSlice(v.Type(), 1, 1)
		nonZero(s.Index(0), depth+1)
		v.Set(s)
	case reflect.Array:
		if v.Len() == 0 {
			return false
		}
		return nonZero(v.Index(0), depth+1)
	case reflect.Map:
		k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		nonZero(k, depth+1)
		nonZero(e, depth+1)
		m := reflect.MakeMapWithSize(v.Type(), 1)
		m.SetMapIndex(k, e)
		v.Set(m)
	case reflect.Struct:
		set := false
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() && nonZero(v.Field(i), depth+1) {
				set = true
			}
		}
		return set
	default:
		return false
	}
	return true
}
