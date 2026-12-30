package larakit

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/validation"
	"go.laravel.com/web"
)

// validated validates the form's input as In: the rich editors among fields are cleaned first,
// an error of a field inside a list, such as a repeater's row, names the field by its label, and
// a value that is not among the choices of its field is refused. k may be nil.
func validated[In any](r *web.Request, fields []Field, k *known) (In, error) {
	cleanRichInput(r, fields)
	in, err := r.Validate[In]()
	var invalid *web.InputError
	if err != nil && !errors.As(err, &invalid) {
		return in, err
	}
	return in, withChosen(labelNested(r, err, fields), checkChosen(r, fields, k))
}

// labelNested puts the label of a field inside a list, in the visitor's language, in its messages,
// where the validator wrote the field's path: "The items.1.sku field is required." becomes "The SKU
// field is required.".
// The validator names such a field by its path unless the input's rules give it a label, and
// then its messages hold no path, so they stay as they are. Fields at the top keep their
// messages too: the validator already words their names ("last name").
func labelNested(ctx context.Context, err error, fields []Field) error {
	var invalid *web.InputError
	if !errors.As(err, &invalid) {
		return err
	}
	fields = fieldsIn(ctx, fields)
	changed := false
	list := make(validation.Errors, len(invalid.Fields))
	for i, e := range invalid.Fields {
		list[i] = e
		label := nestedLabel(fields, e.Field)
		if label == "" {
			continue
		}
		swap := strings.NewReplacer(e.Field, label, upperFirst(e.Field), upperFirst(label), strings.ToUpper(e.Field), strings.ToUpper(label))
		list[i].Messages = make([]string, len(e.Messages))
		for j, m := range e.Messages {
			list[i].Messages[j] = swap.Replace(m)
		}
		changed = true
	}
	if !changed {
		return err
	}
	return &web.InputError{Fields: list, Bag: invalid.Bag}
}

// nestedLabel is the label of the field at path when the path goes into a list, such as
// items.1.sku (a repeater's subfield) or tags.0 (an item of a multiple select): the label of the
// last field that the path names. It is "" when the path holds no list position or names
// something that is not a field of the form.
func nestedLabel(fields []Field, path string) string {
	parts := strings.Split(path, ".")
	inList := false
	label := ""
	for _, part := range parts {
		if _, err := strconv.ParseUint(part, 10, 64); err == nil {
			inList = true
			continue
		}
		i := -1
		for j, f := range fields {
			if f.Key == part {
				i = j
				break
			}
		}
		if i < 0 {
			return ""
		}
		label, fields = fields[i].Text, fields[i].Look.Fields
	}
	if !inList {
		return ""
	}
	return label
}

func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}
