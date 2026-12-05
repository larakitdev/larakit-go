package larakit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/web"
)

// What a form does.
const (
	Create = "create"
	Edit   = "edit"
)

var fieldTypes = []string{"text", "textarea", "rich", "select", "checkbox", "toggle", "radio", "checkboxes", "buttons", "date", "datetime", "time", "hidden", "file"}

// Condition is evaluated in the browser. Without values it asks whether the field has any.
type Condition struct {
	Field  string   `json:"field"`
	Values []string `json:"values,omitempty"`
	Not    bool     `json:"not,omitzero"`
}

// FieldLook is how a field looks and what it helps with. The methods of [Field] set it.
type FieldLook struct {
	Helper         string            `json:"helper,omitzero"`
	Hint           string            `json:"hint,omitzero"`
	Placeholder    string            `json:"placeholder,omitzero"`
	Prefix         string            `json:"prefix,omitzero"`
	Suffix         string            `json:"suffix,omitzero"`
	HiddenLabel    bool              `json:"hiddenLabel,omitzero"`
	InlineLabel    bool              `json:"inlineLabel,omitzero"`
	LabelAbove     bool              `json:"labelAbove,omitzero"`
	Autofocus      bool              `json:"autofocus,omitzero"`
	ReadOnly       bool              `json:"readOnly,omitzero"`
	Required       bool              `json:"required,omitzero"`
	Input          string            `json:"input,omitzero"`
	InputMode      string            `json:"inputMode,omitzero"`
	Autocomplete   string            `json:"autocomplete,omitzero"`
	Autocapitalize string            `json:"autocapitalize,omitzero"`
	Mask           string            `json:"mask,omitzero"`
	Datalist       []string          `json:"datalist,omitempty"`
	Revealable     bool              `json:"revealable,omitzero"`
	Copyable       bool              `json:"copyable,omitzero"`
	Step           any               `json:"step,omitzero"`
	Min            any               `json:"min,omitzero"`
	Max            any               `json:"max,omitzero"`
	MinLength      int               `json:"minLength,omitzero"`
	MaxLength      int               `json:"maxLength,omitzero"`
	Rows           int               `json:"rows,omitzero"`
	Autosize       bool              `json:"autosize,omitzero"`
	Seconds        bool              `json:"seconds,omitzero"`
	Inline         bool              `json:"inline,omitzero"`
	Grouped        bool              `json:"grouped,omitzero"`
	SelectAll      bool              `json:"selectAll,omitzero"`
	Columns        int               `json:"columns,omitzero"`
	Colors         map[string]string `json:"colors,omitempty"`
	OnColor        string            `json:"onColor,omitzero"`
	OffColor       string            `json:"offColor,omitzero"`
	Span           int               `json:"span,omitzero"` // -1 is the whole row
	Toolbar        []string          `json:"toolbar,omitempty"`
}

// Field is one form field. Its key is a column of the model and a JSON name of the input.
type Field struct {
	Key      string      `json:"key"`
	Label    string      `json:"label"`
	Type     string      `json:"type"`
	Options  []Choice    `json:"options,omitempty"`
	Choosing Choosing    `json:"select,omitzero"`
	Start    any         `json:"default,omitzero"`
	Visible  []Condition `json:"visibleWhen,omitempty"`
	Needed   []Condition `json:"requiredWhen,omitempty"`
	Locked   []Condition `json:"disabledWhen,omitempty"`
	// Where the form leaves the field out, or shows it without letting anyone change it.
	HiddenIn   []string       `json:"hiddenOn,omitempty"`
	DisabledIn []string       `json:"disabledOn,omitempty"`
	Settings   map[string]any `json:"props,omitempty"`
	Look       FieldLook      `json:"look,omitzero"`
	File       *FileSettings  `json:"file,omitempty"`
	see        func(ctx context.Context) bool
	change     func(ctx context.Context) bool
	from       *choices
	linked     func(v any) []any // the keys of a relationship that the form writes
	holds      reflect.Type
	path       path
	forRoles   bool // a RolesField, whose value is kept with the roles, not in the model
}

func (Field) item() {}

// Item is what a form consists of: a [Field] or a [Group].
type Item interface{ item() }

// Group arranges fields. [Section], [Fieldset] and [Grid] make one.
type Group struct {
	Type        string      `json:"type"`
	Heading     string      `json:"heading,omitzero"`
	Text        string      `json:"description,omitzero"`
	Grid        int         `json:"columns,omitzero"`
	Width       int         `json:"span,omitzero"`
	CanCollapse bool        `json:"collapsible,omitzero"`
	StartClosed bool        `json:"collapsed,omitzero"`
	IsAside     bool        `json:"aside,omitzero"`
	IsCompact   bool        `json:"compact,omitzero"`
	Visible     []Condition `json:"visibleWhen,omitempty"`
	Items       []any       `json:"items"`
	items       []Item
}

func (Group) item() {}

// Section is a card with a heading.
func Section(heading string, items ...Item) Group {
	return Group{Type: "section", Heading: heading, items: items}
}

// Fieldset is a border with a label.
func Fieldset(label string, items ...Item) Group {
	return Group{Type: "fieldset", Heading: label, items: items}
}

// Tabs shows one [Tab] at a time.
func Tabs(tabs ...Group) Group {
	items := make([]Item, len(tabs))
	for i, t := range tabs {
		items[i] = t
	}
	return Group{Type: "tabs", items: items}
}

// Tab is one tab of [Tabs]. A tab with an error opens by itself.
func Tab(label string, items ...Item) Group {
	return Group{Type: "tab", Heading: label, items: items}
}

// Grid puts fields next to each other. On a phone they are below each other.
func Grid(columns int, items ...Item) Group {
	return Group{Type: "grid", Grid: columns, items: items}
}

// Description is small text below the heading of a section.
func (g Group) Description(text string) Group { g.Text = text; return g }

// Columns sets how many fields are next to each other.
func (g Group) Columns(n int) Group { g.Grid = n; return g }

// Span is how many columns of the form around it the group takes.
func (g Group) Span(n int) Group { g.Width = n; return g }

// SpanFull makes the group as wide as the form around it.
func (g Group) SpanFull() Group { g.Width = -1; return g }

// Collapsible lets users close a section.
func (g Group) Collapsible() Group { g.CanCollapse = true; return g }

// Collapsed closes a section at first. Users can open it.
func (g Group) Collapsed() Group { g.CanCollapse, g.StartClosed = true, true; return g }

// Aside puts the heading of a section next to its fields.
func (g Group) Aside() Group { g.IsAside = true; return g }

// Compact makes a section smaller.
func (g Group) Compact() Group { g.IsCompact = true; return g }

// VisibleWhen shows the group only while a field has one of the values, or any without values.
func (g Group) VisibleWhen(field string, values ...string) Group {
	g.Visible = append(slices.Clone(g.Visible), Condition{Field: field, Values: values})
	return g
}

// HiddenWhen hides the group while a field has one of the values, or any without values.
func (g Group) HiddenWhen(field string, values ...string) Group {
	g.Visible = append(slices.Clone(g.Visible), Condition{Field: field, Values: values, Not: true})
	return g
}

// layout gives the fields in order, and where each of them is.
func layout(items []Item) (fields []Field, places []any) {
	places = []any{}
	for _, it := range items {
		switch it := it.(type) {
		case Field:
			fields = append(fields, it)
			places = append(places, map[string]any{"field": it.Key})
		case Group:
			in, at := layout(it.items)
			fields = append(fields, in...)
			it.Items = at
			places = append(places, it)
		}
	}
	return fields, places
}

func checkLayout(items []Item, keys map[string]bool, parent string) error {
	var errs []error
	for _, it := range items {
		kind := "field"
		if g, ok := it.(Group); ok {
			kind = g.Type
		}
		if (parent == "tabs") != (kind == "tab") {
			errs = append(errs, errors.New("larakit: tabs hold tabs, and a tab is only in tabs"))
		}
		switch it := it.(type) {
		case Field:
			errs = append(errs, checkConditions(it.Key, keys, it.Visible, it.Needed, it.Locked))
		case Group:
			name := it.Type + " " + it.Heading
			if it.Grid < 0 || it.Grid > 12 || it.Width < -1 || it.Width > 12 {
				errs = append(errs, fmt.Errorf("larakit: %s: a form has from 1 to 12 columns", name))
			}
			if it.Type != "section" && (it.CanCollapse || it.IsAside || it.IsCompact || it.Text != "") {
				errs = append(errs, fmt.Errorf("larakit: %s: only a section can have a description, close, be aside or compact", name))
			}
			errs = append(errs, checkConditions(name, keys, it.Visible), checkLayout(it.items, keys, it.Type))
		}
	}
	return errors.Join(errs...)
}

func checkConditions(name string, keys map[string]bool, lists ...[]Condition) error {
	for _, c := range slices.Concat(lists...) {
		if !keys[c.Field] {
			return fmt.Errorf("larakit: field %s depends on %q, which is not a field of the form", name, c.Field)
		}
	}
	return nil
}

func TextInput(key, label string) Field { return Field{Key: key, Label: label, Type: "text"} }
func Textarea(key, label string) Field  { return Field{Key: key, Label: label, Type: "textarea"} }

// RichEditor edits formatted prose (headings, lists, links, quotes, code) and sends sanitized HTML.
func RichEditor(key, label string) Field { return Field{Key: key, Label: label, Type: "rich"} }

// Checkbox edits a true or false value.
func Checkbox(key, label string) Field { return Field{Key: key, Label: label, Type: "checkbox"} }

// Toggle edits a true or false value with a switch.
func Toggle(key, label string) Field { return Field{Key: key, Label: label, Type: "toggle"} }

// Radio lets users choose one of a few options that are all in sight.
func Radio(key, label string, options ...string) Field { return offer("radio", key, label, options) }

// ToggleButtons lets users choose one of a few options that look like buttons.
func ToggleButtons(key, label string, options ...string) Field {
	return offer("buttons", key, label, options)
}

// CheckboxList lets users choose several options. The value is a list. For the records of a
// relationship, use [SelectMany] with [Field.AsCheckboxes].
func CheckboxList(key, label string, options ...string) Field {
	return offer("checkboxes", key, label, options).Multiple()
}

// DatePicker edits a day, sent as 2026-01-31. The column is a time.Time, a date.Date or text.
func DatePicker(key, label string) Field { return Field{Key: key, Label: label, Type: "date"} }

// DateTimePicker edits a moment, sent as 2026-01-31T12:00:00Z and shown in the visitor's time zone.
func DateTimePicker(key, label string) Field { return Field{Key: key, Label: label, Type: "datetime"} }

// TimePicker edits a time of day, sent as 12:00 or 12:00:30.
func TimePicker(key, label string) Field { return Field{Key: key, Label: label, Type: "time"} }

// HiddenField sends a value that nobody sees. A visitor can still change it, so the form's Rules must check it.
func HiddenField(key string) Field { return Field{Key: key, Label: key, Type: "hidden"} }

// CustomField edits a value with a plugin's component. kind is "plugin/name".
func CustomField(kind, key, label string) Field { return Field{Key: key, Label: label, Type: kind} }

func offer(kind, key, label string, options []string) Field {
	f := Select(key, label, options...)
	f.Type = kind
	return f
}

// AsCheckboxes shows the options of a select with several values as checkboxes.
func (f Field) AsCheckboxes() Field { f.Type = "checkboxes"; return f }

// Boolean offers yes and no, as true and false, for a radio or buttons.
func (f Field) Boolean(yes, no string) Field {
	f.Options = []Choice{{Value: true, Label: yes}, {Value: false, Label: no}}
	return f
}

// Props sets what the component gets besides the value.
func (f Field) Props(props map[string]any) Field { f.Settings = props; return f }

// Default is what a new record starts with: a list with Multiple, true or false for a checkbox.
func (f Field) Default(v any) Field { f.Start = v; return f }

// VisibleWhen shows the field only while another field has one of the values, or any without
// values. Several conditions must all be true. It runs in the browser and is not a permission.
func (f Field) VisibleWhen(field string, values ...string) Field {
	f.Visible = append(slices.Clone(f.Visible), Condition{Field: field, Values: values})
	return f
}

// HiddenWhen hides the field while another field has one of the values, or any without values.
func (f Field) HiddenWhen(field string, values ...string) Field {
	f.Visible = append(slices.Clone(f.Visible), Condition{Field: field, Values: values, Not: true})
	return f
}

// RequiredWhen marks the field as required while another field has one of the values, or any
// without values. The form's Rules must still check it.
func (f Field) RequiredWhen(field string, values ...string) Field {
	f.Needed = append(slices.Clone(f.Needed), Condition{Field: field, Values: values})
	return f
}

// DisabledWhen stops users from changing the field while another field has one of the values, or
// any without values. It runs in the browser and is not a permission.
func (f Field) DisabledWhen(field string, values ...string) Field {
	f.Locked = append(slices.Clone(f.Locked), Condition{Field: field, Values: values})
	return f
}

// Hidden leaves the field out of the form. The server keeps its value.
func (f Field) Hidden() Field { return f.HiddenOn(Create, Edit) }

// HiddenOn leaves the field out when the form is for [Create] or [Edit]. The server keeps its value.
func (f Field) HiddenOn(forms ...string) Field { f.HiddenIn = forms; return f }

// VisibleOn leaves the field out of every other form.
func (f Field) VisibleOn(forms ...string) Field {
	return f.HiddenOn(slices.DeleteFunc([]string{Create, Edit}, func(s string) bool { return slices.Contains(forms, s) })...)
}

// Disabled shows the field, but nobody can change it. The server keeps its value, whatever is sent.
func (f Field) Disabled() Field { return f.DisabledOn(Create, Edit) }

// DisabledOn is Disabled when the form is for [Create] or [Edit].
func (f Field) DisabledOn(forms ...string) Field { f.DisabledIn = forms; return f }

// AllowSee decides for each request who sees the field. Others can't read or change its value.
func (f Field) AllowSee(allow func(ctx context.Context) bool) Field { f.see = allow; return f }

// AllowChange decides for each request who may change the field. For others it is disabled.
func (f Field) AllowChange(allow func(ctx context.Context) bool) Field { f.change = allow; return f }

// Required marks the field. The form's Rules must still check it.
func (f Field) Required() Field { f.Look.Required = true; return f }

// Helper is small text below the field.
func (f Field) Helper(text string) Field { f.Look.Helper = text; return f }

// Hint is small text at the end of the label's line.
func (f Field) Hint(text string) Field { f.Look.Hint = text; return f }

// Placeholder is shown while the field is empty.
func (f Field) Placeholder(text string) Field {
	if f.Type == "select" {
		f.Choosing.Placeholder = text
	} else {
		f.Look.Placeholder = text
	}
	return f
}

// HiddenLabel hides the label, but not from screen readers.
func (f Field) HiddenLabel() Field { f.Look.HiddenLabel = true; return f }

// InlineLabel puts the label in front of the field.
func (f Field) InlineLabel() Field { f.Look.InlineLabel = true; return f }

// LabelAbove puts the label of a checkbox or toggle above it.
func (f Field) LabelAbove() Field { f.Look.LabelAbove = true; return f }

// Autofocus puts the cursor here when the form opens.
func (f Field) Autofocus() Field { f.Look.Autofocus = true; return f }

// ReadOnly shows the text without letting users type. It is not a permission; [Field.Disabled] is.
func (f Field) ReadOnly() Field { f.Look.ReadOnly = true; return f }

// Email, Tel, URL and Search are for the right keyboard on a phone. The form's Rules must check the text.
func (f Field) Email() Field  { f.Look.Input = "email"; return f }
func (f Field) Tel() Field    { f.Look.Input = "tel"; return f }
func (f Field) URL() Field    { f.Look.Input = "url"; return f }
func (f Field) Search() Field { f.Look.Input = "search"; return f }

// Numeric sends a number.
func (f Field) Numeric() Field { f.Look.Input = "number"; return f }

// Integer sends a whole number.
func (f Field) Integer() Field { f.Look.Input, f.Look.Step = "number", 1; return f }

// Password hides what is typed. The server never sends the value, so an empty one should mean "unchanged".
func (f Field) Password() Field {
	f.Look.Input, f.Look.Autocomplete = "password", "new-password"
	return f
}

// Color picks a hex color with a visual swatch and text value.
func (f Field) Color() Field { f.Look.Input = "color"; return f }

// Toolbar sets which formatting buttons appear in a [RichEditor].
func (f Field) Toolbar(buttons ...string) Field { f.Look.Toolbar = buttons; return f }

// Revealable adds a button that shows a password.
func (f Field) Revealable() Field { f.Look.Revealable = true; return f }

// Copyable adds a button that copies the text.
func (f Field) Copyable() Field { f.Look.Copyable = true; return f }

// Prefix and Suffix are text around what users type. They are not part of the value.
func (f Field) Prefix(text string) Field { f.Look.Prefix = text; return f }
func (f Field) Suffix(text string) Field { f.Look.Suffix = text; return f }

// Mask shapes what is typed: 9 is a digit, a is a letter, * is either, the rest is text.
func (f Field) Mask(pattern string) Field { f.Look.Mask = pattern; return f }

// Datalist suggests texts.
func (f Field) Datalist(texts ...string) Field { f.Look.Datalist = texts; return f }

// Autocomplete is the browser's, such as "email" or "off".
func (f Field) Autocomplete(kind string) Field { f.Look.Autocomplete = kind; return f }

// Autocapitalize is the phone keyboard's, such as "words".
func (f Field) Autocapitalize(kind string) Field { f.Look.Autocapitalize = kind; return f }

// InputMode is the phone keyboard, such as "decimal".
func (f Field) InputMode(mode string) Field { f.Look.InputMode = mode; return f }

// Min, Max and Step limit a number, date or time in the browser. The form's Rules must still check it.
func (f Field) Min(v any) Field  { f.Look.Min = v; return f }
func (f Field) Max(v any) Field  { f.Look.Max = v; return f }
func (f Field) Step(v any) Field { f.Look.Step = v; return f }

// MinLength and MaxLength limit a text in the browser. The form's Rules must still check it.
func (f Field) MinLength(n int) Field { f.Look.MinLength = n; return f }
func (f Field) MaxLength(n int) Field { f.Look.MaxLength = n; return f }

// Rows is how tall a textarea is.
func (f Field) Rows(n int) Field { f.Look.Rows = n; return f }

// Autosize lets a textarea grow with its text.
func (f Field) Autosize() Field { f.Look.Autosize = true; return f }

// Seconds lets users choose the seconds of a time.
func (f Field) Seconds() Field { f.Look.Seconds = true; return f }

// Inline puts the options of a radio next to each other.
func (f Field) Inline() Field { f.Look.Inline = true; return f }

// Grouped joins toggle buttons.
func (f Field) Grouped() Field { f.Look.Grouped = true; return f }

// SelectAll adds buttons to a checkbox list that choose all or none.
func (f Field) SelectAll() Field { f.Look.SelectAll = true; return f }

// Columns spreads options over columns.
func (f Field) Columns(n int) Field { f.Look.Columns = n; return f }

// Colors colors chosen toggle buttons: value to gray, primary, info, success, warning or danger.
func (f Field) Colors(colors map[string]string) Field { f.Look.Colors = colors; return f }

// OnColor and OffColor are the colors of a toggle.
func (f Field) OnColor(color string) Field  { f.Look.OnColor = color; return f }
func (f Field) OffColor(color string) Field { f.Look.OffColor = color; return f }

// Span is how many columns of the form the field takes.
func (f Field) Span(n int) Field { f.Look.Span = n; return f }

// SpanFull makes the field as wide as the form.
func (f Field) SpanFull() Field { f.Look.Span = -1; return f }

func (f Field) checkLook() error {
	l := f.Look
	fail := func(text string) error { return fmt.Errorf("larakit: field %s: %s", f.Key, text) }
	if f.Type != "text" && (l.Input != "" || l.Mask != "" || l.Copyable) {
		return fail("only a text input can have a type, a mask or a copy button")
	}
	if l.Revealable && l.Input != "password" {
		return fail("Revealable needs Password")
	}
	if l.Input == "password" && (l.Copyable || f.Start != nil) {
		return fail("a password can't be copied or have a default")
	}
	if l.Span < -1 || l.Span > 12 || l.Columns < 0 || l.Columns > 12 {
		return fail("there are from 1 to 12 columns")
	}
	if (l.Autosize || l.Rows != 0) && f.Type != "textarea" {
		return fail("only a textarea has rows")
	}
	if len(l.Toolbar) > 0 && f.Type != "rich" {
		return fail("only a rich editor has a toolbar")
	}
	for _, c := range l.Colors {
		if !slices.Contains(tones, c) {
			return fail("there is no color " + c)
		}
	}
	for _, c := range []string{l.OnColor, l.OffColor} {
		if c != "" && !slices.Contains(tones, c) {
			return fail("there is no color " + c)
		}
	}
	for _, form := range slices.Concat(f.HiddenIn, f.DisabledIn) {
		if form != Create && form != Edit {
			return fail("a form is for " + Create + " or " + Edit)
		}
	}
	return nil
}

func (f Field) secret() bool { return f.Look.Input == "password" }

// seen reports whether this visitor sees the field in a form.
func (f Field) seen(ctx context.Context, form string) bool {
	return !slices.Contains(f.HiddenIn, form) && (f.see == nil || f.see(ctx))
}

// open reports whether this visitor may change the field in a form.
func (f Field) open(ctx context.Context, form string) bool {
	return f.seen(ctx, form) && !slices.Contains(f.DisabledIn, form) && (f.change == nil || f.change(ctx))
}

// formFields are the fields as this user may see them.
func (s *Resource[T]) formFields(ctx context.Context) []Field {
	list := []Field{}
	for _, f := range s.fields {
		see, change := []string{}, []string{}
		for _, form := range []string{Create, Edit} {
			if !f.seen(ctx, form) {
				see = append(see, form)
			} else if !f.open(ctx, form) {
				change = append(change, form)
			}
		}
		if len(see) == 2 {
			continue
		}
		f.HiddenIn, f.DisabledIn = see, change
		if f.forRoles {
			f.Options = roleChoices(ctx)
		}
		if !f.Choosing.New.allowed(ctx) {
			f.Choosing.New = nil
		}
		list = append(list, f)
	}
	return list
}

// value reads a field as the form sends it.
func (f Field) value(m any) any {
	v := f.path.read(m)
	if f.linked != nil {
		return f.linked(v)
	}
	switch at := v.(type) {
	case nil:
		if f.Type == "text" && f.Look.Input != "number" || f.Type == "textarea" || f.Type == "rich" {
			return ""
		}
	case time.Time:
		if at.IsZero() {
			return nil
		}
		switch f.Type {
		case "date":
			return at.UTC().Format(time.DateOnly)
		case "datetime":
			return at.UTC().Format(time.RFC3339)
		case "time":
			return at.UTC().Format(time.TimeOnly)
		}
	case date.Date:
		if at.IsZero() {
			return nil
		}
	}
	return v
}

// guarded are the fields that this visitor may not change here.
func (s *Resource[T]) guarded(ctx context.Context, form string) []Field {
	var list []Field
	for _, f := range s.fields {
		if !f.open(ctx, form) {
			list = append(list, f)
		}
	}
	return list
}

// held is what the record holds in these fields, to notice that it has changed.
func held(ctx context.Context, fields []Field, m any, key string) (map[string]any, string, error) {
	values := map[string]any{}
	for _, f := range fields {
		if f.forRoles {
			roles, err := RolesOf(ctx, key)
			if err != nil {
				return nil, "", err
			}
			values[f.Key] = roles
		} else if !f.secret() {
			values[f.Key] = f.value(m)
		}
	}
	raw, err := json.Marshal(values)
	return values, string(raw), err
}

// guard puts the server's own values in place of what was sent for these fields. A field without
// a value is as if nothing had been sent. Keys that are no field of the form are dropped, so
// nothing the form doesn't show reaches the input.
func guard(r *web.Request, fields []Field, values map[string]any, all []Field) (*web.Request, error) {
	if !r.IsJSON() {
		return nil, web.Errorf(415, "%s", say(r, "server.notJson"))
	}
	raw, err := r.JSON[map[string]json.RawMessage]()
	if err != nil {
		return nil, err
	}
	stranger := false
	for key := range raw {
		if !slices.ContainsFunc(all, func(f Field) bool { return f.Key == key }) {
			delete(raw, key)
			stranger = true
		}
	}
	if len(fields) == 0 && !stranger {
		return r, nil
	}
	// Middleware may have changed texts, such as by trimming them. Numbers stay exactly as sent.
	sent, err := r.Bind[map[string]any]()
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for key, v := range raw {
		if len(v) > 0 && (v[0] == '"' || v[0] == 'n') {
			body[key] = sent[key]
		} else {
			body[key] = v
		}
	}
	for _, f := range fields {
		delete(body, f.Key)
		if v, ok := values[f.Key]; ok {
			body[f.Key] = v
		}
	}
	out, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	h := r.Request.Clone(r.Context())
	h.Body, h.ContentLength = io.NopCloser(bytes.NewReader(out)), int64(len(out))
	h.Header.Del("Transfer-Encoding")
	// The application, such as its database, comes with the context.
	own := web.NewRequest(h).WithContext(r)
	own.SetRoute(r.Route())
	own.SetLimits(r.Limits())
	if r.HasSession() {
		own.SetSession(r.Session())
	}
	return own, nil
}

// starts are the defaults of these fields.
func starts(fields []Field) map[string]any {
	values := map[string]any{}
	for _, f := range fields {
		if f.Start != nil {
			values[f.Key] = f.Start
		}
	}
	return values
}

// FormColumns sets how many fields of the form are next to each other. On a phone there is one.
func (s *Resource[T]) FormColumns(n int) *Resource[T] { s.formColumns = n; return s }

// FormWidth is how wide the form is: sm, md, lg, xl or full.
func (s *Resource[T]) FormWidth(width string) *Resource[T] { s.formWidth = width; return s }

func (s *Resource[T]) checkForm() error {
	var errs []error
	keys := map[string]bool{}
	for _, f := range s.fields {
		if keys[f.Key] {
			errs = append(errs, fmt.Errorf("larakit: %s has two fields named %s", s.name, f.Key))
		}
		keys[f.Key] = true
		errs = append(errs, f.checkLook())
	}
	if s.formColumns < 0 || s.formColumns > 12 {
		errs = append(errs, fmt.Errorf("larakit: %s: a form has from 1 to 12 columns", s.name))
	}
	if s.formWidth != "" && !slices.Contains([]string{"sm", "md", "lg", "xl", "full"}, s.formWidth) {
		errs = append(errs, fmt.Errorf("larakit: %s: there is no form width %s", s.name, s.formWidth))
	}
	return errors.Join(append(errs, checkLayout(s.items, keys, ""))...)
}

func (s *Resource[T]) formLayout() map[string]any {
	_, places := layout(s.items)
	form := map[string]any{"items": places}
	if s.formColumns > 0 {
		form["columns"] = s.formColumns
	}
	if s.formWidth != "" {
		form["width"] = s.formWidth
	}
	return form
}

func hasOptions(kind string) bool {
	return kind == "select" || kind == "radio" || kind == "checkboxes" || kind == "buttons"
}
