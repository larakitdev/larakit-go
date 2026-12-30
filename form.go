package larakit

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
)

// What a form does.
const (
	Create = "create"
	Edit   = "edit"
)

var fieldTypes = []string{"text", "textarea", "rich", "select", "checkbox", "toggle", "radio", "checkboxes", "buttons", "date", "datetime", "time", "hidden", "file", "tags", "keyvalue", "repeater", "slider", "code", "markdown", "otp"}

// FieldLook is how a field looks and what it helps with. The methods of [Field] set it.
type FieldLook struct {
	Helper             string            `json:"helper,omitzero"`
	Hint               string            `json:"hint,omitzero"`
	Placeholder        string            `json:"placeholder,omitzero"`
	Prefix             string            `json:"prefix,omitzero"`
	Suffix             string            `json:"suffix,omitzero"`
	HiddenLabel        bool              `json:"hiddenLabel,omitzero"`
	InlineLabel        bool              `json:"inlineLabel,omitzero"`
	LabelAbove         bool              `json:"labelAbove,omitzero"`
	Autofocus          bool              `json:"autofocus,omitzero"`
	ReadOnly           bool              `json:"readOnly,omitzero"`
	Required           bool              `json:"required,omitzero"`
	Input              string            `json:"input,omitzero"`
	InputMode          string            `json:"inputMode,omitzero"`
	Autocomplete       string            `json:"autocomplete,omitzero"`
	Autocapitalize     string            `json:"autocapitalize,omitzero"`
	Mask               string            `json:"mask,omitzero"`
	Datalist           []string          `json:"datalist,omitempty"`
	Revealable         bool              `json:"revealable,omitzero"`
	Copyable           bool              `json:"copyable,omitzero"`
	Step               any               `json:"step,omitzero"`
	Min                any               `json:"min,omitzero"`
	Max                any               `json:"max,omitzero"`
	MinLength          int               `json:"minLength,omitzero"`
	MaxLength          int               `json:"maxLength,omitzero"`
	Rows               int               `json:"rows,omitzero"`
	Autosize           bool              `json:"autosize,omitzero"`
	Seconds            bool              `json:"seconds,omitzero"`
	Inline             bool              `json:"inline,omitzero"`
	Grouped            bool              `json:"grouped,omitzero"`
	SelectAll          bool              `json:"selectAll,omitzero"`
	ConfirmChanges     bool              `json:"confirmChanges,omitzero"`
	Columns            int               `json:"columns,omitzero"`
	Colors             map[string]string `json:"colors,omitempty"`
	Color              string            `json:"color,omitzero"`
	Variant            string            `json:"variant,omitzero"`
	Size               string            `json:"size,omitzero"`
	FullWidth          bool              `json:"fullWidth,omitzero"`
	OnColor            string            `json:"onColor,omitzero"`
	OffColor           string            `json:"offColor,omitzero"`
	Span               int               `json:"span,omitzero"` // -1 is the whole row
	Toolbar            []string          `json:"toolbar,omitempty"`
	MinHeight          int               `json:"minHeight,omitzero"`
	MaxHeight          int               `json:"maxHeight,omitzero"`
	Separator          string            `json:"separator,omitzero"`
	Suggestions        []string          `json:"suggestions,omitempty"`
	MinItems           int               `json:"minItems,omitzero"`
	MaxItems           int               `json:"maxItems,omitzero"`
	KeyLabel           string            `json:"keyLabel,omitzero"`
	ValueLabel         string            `json:"valueLabel,omitzero"`
	KeyPlaceholder     string            `json:"keyPlaceholder,omitzero"`
	ValuePlaceholder   string            `json:"valuePlaceholder,omitzero"`
	AddLabel           string            `json:"addLabel,omitzero"`
	EditableKeys       *bool             `json:"editableKeys,omitempty"`
	EditableValues     *bool             `json:"editableValues,omitempty"`
	Reorderable        bool              `json:"reorderable,omitzero"`
	Fields             []Field           `json:"fields,omitempty"`
	ItemLabel          string            `json:"itemLabel,omitzero"`
	Collapsible        bool              `json:"collapsible,omitzero"`
	Collapsed          bool              `json:"collapsed,omitzero"`
	Cloneable          bool              `json:"cloneable,omitzero"`
	Table              bool              `json:"table,omitzero"`
	Range              bool              `json:"range,omitzero"`
	Marks              bool              `json:"marks,omitzero"`
	Language           string            `json:"language,omitzero"`
	Wrap               bool              `json:"wrap,omitzero"`
	Length             int               `json:"length,omitzero"`
	Numeric            bool              `json:"numeric,omitzero"`
	SubmitOnCompletion bool              `json:"submitOnCompletion,omitzero"`
}

// Field is one form field. Its key is a column of the model and a JSON name of the input.
type Field struct {
	Key      string      `json:"key"`
	Text     string      `json:"label"`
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
	Comp       string         `json:"component,omitempty"`
	PartName   string         `json:"partKey,omitempty"`
	Look       FieldLook      `json:"look,omitzero"`
	File       *FileSettings  `json:"file,omitempty"`
	see        func(ctx context.Context) bool
	change     func(ctx context.Context) bool
	from       *choices
	linked     func(v any) []any // the keys of a relationship that the form writes
	holds      reflect.Type
	path       path
	forRoles   bool // a RolesField, whose value is kept with the roles, not in the model
	fileErr    error
	anyValue   bool   // takes values that are not among the choices (see [Field.AnyValue])
	problem    string // a mistake found while the field was made, reported by the panel check
	made       bool   // the label was made from the key, so the visitor's language may have its own (see [labelIn])
}

func (Field) item() {}

// Label replaces the label made from the field's key. It is shown as it is written, in every language.
func (f Field) Label(text string) Field { f.Text, f.made = text, false; return f }

// inLanguage is the field with its made label in the visitor's language, and those of the fields inside it.
func (f Field) inLanguage(ctx context.Context) Field {
	if f.made {
		f.Text = labelIn(ctx, f.Key, f.Text)
	}
	if len(f.Look.Fields) > 0 {
		f.Look.Fields = fieldsIn(ctx, f.Look.Fields)
	}
	if f.Choosing.New != nil {
		f.Choosing.New = f.Choosing.New.copy()
		f.Choosing.New.Fields = fieldsIn(ctx, f.Choosing.New.Fields)
	}
	return f
}

// fieldsIn are the fields with their made labels in the visitor's language.
func fieldsIn(ctx context.Context, fields []Field) []Field {
	out := make([]Field, len(fields))
	for i, f := range fields {
		out[i] = f.inLanguage(ctx)
	}
	return out
}

// field makes a field with the label its constructor was given, if any.
func field(kind, key string, label []string) Field {
	f := Field{Key: key, Type: kind}
	f.Text, f.made, f.problem = labelFrom("a field", key, label)
	return f
}

// labelFrom is the label a constructor was given, or one made from the key without any. More than one is
// a problem of what noun names.
func labelFrom(noun, key string, label []string) (text string, made bool, problem string) {
	switch len(label) {
	case 0:
		return labelOf(key), true, ""
	case 1:
		return label[0], false, ""
	}
	return label[0], false, noun + " has one label"
}

// labelUnlessEmpty is the label of a constructor that always takes one, or none when it is empty.
func labelUnlessEmpty(label string) []string {
	if label == "" {
		return nil
	}
	return []string{label}
}

// TextInput edits a line of text. Its label is made from the key, as for every field: published_at is
// "Published at", or the panel's text labels.published_at in the visitor's language when there is one.
// [Field.Label] replaces it.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func TextInput(key string, label ...string) Field { return field("text", key, label) }

// Textarea edits several lines of text.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func Textarea(key string, label ...string) Field { return field("textarea", key, label) }

// RichEditor edits formatted prose (headings, lists, links, quotes, code) and sends sanitized HTML.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func RichEditor(key string, label ...string) Field { return field("rich", key, label) }

// Checkbox edits a true or false value.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func Checkbox(key string, label ...string) Field { return field("checkbox", key, label) }

// Toggle edits a true or false value with a switch.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func Toggle(key string, label ...string) Field { return field("toggle", key, label) }

// Radio lets users choose one of a few options that are all in sight.
// [Field.Choices] gives it the options. The texts after the key, a label and options as for [Select], are
// deprecated from 0.6.0 and go in 0.7.0.
func Radio(key string, label ...string) Field { return offer("radio", key, label) }

// ToggleButtons lets users choose one of a few options that look like buttons.
// [Field.Choices] gives it the options. The texts after the key, a label and options as for [Select], are
// deprecated from 0.6.0 and go in 0.7.0.
func ToggleButtons(key string, label ...string) Field {
	return offer("buttons", key, label)
}

// CheckboxList lets users choose several options. The value is a list. For the records of a
// relationship, use [SelectMany] with [Field.AsCheckboxes].
// [Field.Choices] gives it the options. The texts after the key, a label and options as for [Select], are
// deprecated from 0.6.0 and go in 0.7.0.
func CheckboxList(key string, label ...string) Field {
	return offer("checkboxes", key, label).Multiple()
}

// DatePicker edits a day, sent as 2026-01-31. The column is a time.Time, a date.Date or text.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func DatePicker(key string, label ...string) Field { return field("date", key, label) }

// DateTimePicker edits a moment, sent as 2026-01-31T12:00:00Z and shown in the visitor's time zone.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func DateTimePicker(key string, label ...string) Field { return field("datetime", key, label) }

// TimePicker edits a time of day, sent as 12:00 or 12:00:30.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func TimePicker(key string, label ...string) Field { return field("time", key, label) }

// HiddenField sends a value that nobody sees. A visitor can still change it, so the form's Rules must check it.
func HiddenField(key string) Field { return Field{Key: key, Text: key, Type: "hidden"} }

// TagsInput edits a list of short text tags.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func TagsInput(key string, label ...string) Field { return field("tags", key, label) }

// KeyValue edits a map of string keys to string values.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func KeyValue(key string, label ...string) Field { return field("keyvalue", key, label) }

// Repeater edits a list of structured items, each with the given subfields. An empty label is made from the key.
func Repeater(key, label string, fields ...Field) Field {
	f := field("repeater", key, labelUnlessEmpty(label))
	f.Look.Fields = fields
	return f
}

// Slider chooses a number or numeric range along a track.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func Slider(key string, label ...string) Field { return field("slider", key, label) }

// CodeEditor edits source code with syntax highlighting.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func CodeEditor(key string, label ...string) Field { return field("code", key, label) }

// MarkdownEditor edits Markdown text with formatting and height controls.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func MarkdownEditor(key string, label ...string) Field { return field("markdown", key, label) }

// OneTimeCode edits a verification code split into character boxes.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func OneTimeCode(key string, label ...string) Field { return field("otp", key, label) }

// CustomField edits a value with a plugin's component. kind is "plugin/name".
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func CustomField(kind, key string, label ...string) Field { return field(kind, key, label) }

func offer(kind, key string, label []string) Field {
	f := Select(key, label...)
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

// Component draws the field's input with the application's own React component instead of Larakit's:
// Component("MoneyInput") is resources/js/larakit/components/MoneyInput.tsx. Larakit keeps the label and the
// error; the component gets the value, a function to set it, [Field.Props] as data, and Larakit's input as
// Default. larakit:doctor checks that the file is there.
func (f Field) Component(name string) Field { f.Comp = name; return f }

// Props is data for the field's component, which gets it as data.
func (f Field) Props(props map[string]any) Field { f.Settings = maps.Clone(props); return f }

// PartKey is the field's data-key in the page, for CSS and tests. Without one it is the field's key.
func (f Field) PartKey(key string) Field { f.PartName = key; return f }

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

// Numeric sends a number, or restricts a [OneTimeCode] field to digits.
func (f Field) Numeric() Field {
	if f.Type == "otp" {
		f.Look.Numeric = true
		return f
	}
	f.Look.Input = "number"
	return f
}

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

// ConfirmChanges asks before an edit form saves a change to a checkbox list: it lists the options that
// were added and taken away, by group.
func (f Field) ConfirmChanges() Field { f.Look.ConfirmChanges = true; return f }

// Columns spreads options over columns.
func (f Field) Columns(n int) Field { f.Look.Columns = n; return f }

// Colors colors chosen toggle buttons: gray, primary, info, success, warning, danger, indigo, purple, rose, orange, teal or cyan.
func (f Field) Colors(colors map[string]string) Field { f.Look.Colors = colors; return f }

// Variant sets how toggle buttons look when chosen: solid, soft or outline.
func (f Field) Variant(style string) Field { f.Look.Variant = style; return f }

// Solid, Soft and Outline set the chosen style of toggle buttons.
func (f Field) Solid() Field   { f.Look.Variant = "solid"; return f }
func (f Field) Soft() Field    { f.Look.Variant = "soft"; return f }
func (f Field) Outline() Field { f.Look.Variant = "outline"; return f }

// Size sets how large toggle buttons are: xs, sm, md or lg.
func (f Field) Size(size string) Field { f.Look.Size = size; return f }

// OnColor and OffColor are the colors of a toggle.
func (f Field) OnColor(color string) Field  { f.Look.OnColor = color; return f }
func (f Field) OffColor(color string) Field { f.Look.OffColor = color; return f }

// Span is how many columns of the form the field takes.
func (f Field) Span(n int) Field { f.Look.Span = n; return f }

// SpanFull makes the field as wide as the form.
func (f Field) SpanFull() Field { f.Look.Span = -1; return f }

// Tone sets the accent color of a [TagsInput] or [Slider].
func (f Field) Tone(color string) Field { f.Look.Color = color; return f }

// FullWidth stretches [ToggleButtons] across the available width.
func (f Field) FullWidth() Field { f.Look.FullWidth = true; return f }

// MinHeight sets the minimum height in pixels of a [RichEditor] or [MarkdownEditor].
func (f Field) MinHeight(px int) Field { f.Look.MinHeight = px; return f }

// MaxHeight sets the maximum height in pixels of a [RichEditor] or [MarkdownEditor].
func (f Field) MaxHeight(px int) Field { f.Look.MaxHeight = px; return f }

// Separator sets a delimiter that commits a tag as the user types in a [TagsInput].
func (f Field) Separator(s string) Field { f.Look.Separator = s; return f }

// Suggestions sets autocomplete tag suggestions for a [TagsInput].
func (f Field) Suggestions(s ...string) Field { f.Look.Suggestions = s; return f }

// MinItems sets the minimum number of items in a [TagsInput] or [Repeater].
func (f Field) MinItems(n int) Field { f.Look.MinItems = n; return f }

// KeyLabel sets the key column header in a [KeyValue] field.
func (f Field) KeyLabel(s string) Field { f.Look.KeyLabel = s; return f }

// ValueLabel sets the value column header in a [KeyValue] field.
func (f Field) ValueLabel(s string) Field { f.Look.ValueLabel = s; return f }

// KeyPlaceholder sets the placeholder for key inputs in a [KeyValue] field.
func (f Field) KeyPlaceholder(s string) Field { f.Look.KeyPlaceholder = s; return f }

// ValuePlaceholder sets the placeholder for value inputs in a [KeyValue] field.
func (f Field) ValuePlaceholder(s string) Field { f.Look.ValuePlaceholder = s; return f }

// AddLabel sets the text of the add button in a [KeyValue] or [Repeater].
func (f Field) AddLabel(s string) Field { f.Look.AddLabel = s; return f }

// DisableEditingKeys prevents users from changing existing keys in a [KeyValue] field.
func (f Field) DisableEditingKeys() Field {
	v := false
	f.Look.EditableKeys = &v
	return f
}

// DisableEditingValues prevents users from changing existing values in a [KeyValue] field.
func (f Field) DisableEditingValues() Field {
	v := false
	f.Look.EditableValues = &v
	return f
}

// Reorderable lets users drag items to reorder them in a [KeyValue] or [Repeater].
func (f Field) Reorderable() Field { f.Look.Reorderable = true; return f }

// ItemLabel sets which subfield key labels each collapsed row of a [Repeater].
func (f Field) ItemLabel(fieldKey string) Field { f.Look.ItemLabel = fieldKey; return f }

// Collapsible lets users collapse individual rows of a [Repeater].
func (f Field) Collapsible() Field { f.Look.Collapsible = true; return f }

// Collapsed starts every row of a [Repeater] collapsed.
func (f Field) Collapsed() Field { f.Look.Collapsible, f.Look.Collapsed = true, true; return f }

// Cloneable lets users duplicate a row of a [Repeater].
func (f Field) Cloneable() Field { f.Look.Cloneable = true; return f }

// Table displays a [Repeater] as a compact table instead of stacked cards.
func (f Field) Table() Field { f.Look.Table = true; return f }

// Range turns a [Slider] into a two-thumb range selector.
func (f Field) Range() Field { f.Look.Range = true; return f }

// Marks shows tick marks along a [Slider].
func (f Field) Marks() Field { f.Look.Marks = true; return f }

// Language sets the syntax highlighting language for a [CodeEditor].
func (f Field) Language(lang string) Field { f.Look.Language = lang; return f }

// Wrap wraps long lines in a [CodeEditor].
func (f Field) Wrap() Field { f.Look.Wrap = true; return f }

// Length sets how many character boxes a [OneTimeCode] field shows.
func (f Field) Length(n int) Field { f.Look.Length = n; return f }

// SubmitOnCompletion submits the form as soon as all boxes of a [OneTimeCode] field are filled.
func (f Field) SubmitOnCompletion() Field { f.Look.SubmitOnCompletion = true; return f }

func (f Field) checkLook() error {
	if err := checkCustom("field "+f.Key, f.Comp, f.PartName); err != nil {
		return err
	}
	if f.fileErr != nil {
		return f.fileErr
	}
	l := f.Look
	fail := func(text string) error { return fmt.Errorf("larakit: field %s: %s", f.Key, text) }
	if f.problem != "" {
		return fail(f.problem)
	}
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
	if l.Autosize && f.Type != "textarea" {
		return fail("only a textarea has autosize")
	}
	if l.Rows != 0 && f.Type != "textarea" && f.Type != "code" {
		return fail("only a textarea or code editor has rows")
	}
	if l.Rows < 0 {
		return fail("rows must be positive")
	}
	if len(l.Toolbar) > 0 && f.Type != "rich" {
		return fail("only a rich editor has a toolbar")
	}
	if l.Variant != "" && f.Type != "buttons" {
		return fail("only toggle buttons have a variant")
	}
	if l.Variant != "" && !slices.Contains(toggleVariants, l.Variant) {
		return fail("there is no toggle button variant " + l.Variant)
	}
	if l.Size != "" && f.Type != "buttons" {
		return fail("only toggle buttons have a size")
	}
	if l.Size != "" && !slices.Contains(buttonSizes, l.Size) {
		return fail("there is no size " + l.Size)
	}
	if l.FullWidth && f.Type != "buttons" {
		return fail("only toggle buttons can be full width")
	}
	if l.Color != "" && f.Type != "tags" && f.Type != "slider" {
		return fail("only a tags input or slider has a tone color")
	}
	if l.Color != "" && !slices.Contains(tones, l.Color) {
		return fail("there is no color " + l.Color)
	}
	if (l.MinHeight != 0 || l.MaxHeight != 0) && f.Type != "rich" && f.Type != "markdown" {
		return fail("only a rich or markdown editor has min or max height")
	}
	if l.MinHeight < 0 || l.MaxHeight < 0 {
		return fail("height cannot be negative")
	}
	if l.MaxHeight > 0 && l.MinHeight > l.MaxHeight {
		return fail("minHeight cannot exceed maxHeight")
	}
	if (l.Separator != "" || len(l.Suggestions) > 0) && f.Type != "tags" {
		return fail("only a tags input has separator or suggestions")
	}
	if (l.MinItems != 0 || l.MaxItems != 0) && f.Type != "tags" && f.Type != "repeater" {
		return fail("only a tags input or repeater has minItems or maxItems")
	}
	if l.MinItems < 0 || l.MaxItems < 0 {
		return fail("minItems and maxItems cannot be negative")
	}
	if l.MaxItems > 0 && l.MinItems > l.MaxItems {
		return fail("minItems cannot exceed maxItems")
	}
	if (l.KeyLabel != "" || l.ValueLabel != "" || l.KeyPlaceholder != "" || l.ValuePlaceholder != "" || l.EditableKeys != nil || l.EditableValues != nil) && f.Type != "keyvalue" {
		return fail("only a key-value field has key/value labels or editing options")
	}
	if (l.AddLabel != "" || l.Reorderable) && f.Type != "keyvalue" && f.Type != "repeater" {
		return fail("only a key-value or repeater field has addLabel or reorderable")
	}
	if (l.ItemLabel != "" || l.Collapsible || l.Collapsed || l.Cloneable || l.Table || len(l.Fields) > 0) && f.Type != "repeater" {
		return fail("only a repeater has itemLabel, collapsible, collapsed, cloneable, table or subfields")
	}
	if f.Type == "repeater" {
		if len(l.Fields) == 0 {
			return fail("repeater must have at least one field")
		}
		seen := map[string]bool{}
		for _, sub := range l.Fields {
			if sub.Key == "" || seen[sub.Key] {
				return fail("repeater fields must have unique non-empty keys")
			}
			seen[sub.Key] = true
			if sub.Type == "repeater" || sub.Type == "file" {
				return fail("repeater cannot contain a nested repeater or file field")
			}
			if sub.linked != nil {
				return fmt.Errorf("larakit: field %s.%s in a repeater's row can't choose from a relationship", f.Key, sub.Key)
			}
			// Rows are read and saved whole. A row that was moved, added or taken out has no old one to take a value back
			// from, so the server can't hold a visitor to a rule about one field of them.
			if sub.see != nil || sub.change != nil || len(sub.HiddenIn)+len(sub.DisabledIn) > 0 {
				return fmt.Errorf("larakit: field %s.%s in a repeater's row can't have AllowSee, AllowChange, Hidden, HiddenOn, VisibleOn, Disabled or DisabledOn: rows are read and saved whole, so give the rule to %s", f.Key, sub.Key, f.Key)
			}
			if err := errors.Join(sub.checkLook(), sub.checkChoices()); err != nil {
				return err
			}
		}
	}
	if (l.Range || l.Marks) && f.Type != "slider" {
		return fail("only a slider has range or marks")
	}
	if (l.Language != "" || l.Wrap) && f.Type != "code" {
		return fail("only a code editor has language or wrap")
	}
	if (l.Length != 0 || l.Numeric || l.SubmitOnCompletion) && f.Type != "otp" {
		return fail("only a one-time code field has length, numeric or submitOnCompletion")
	}
	if f.Type == "otp" && l.Length != 0 && (l.Length < 2 || l.Length > 12) {
		return fail("one-time code length must be between 2 and 12")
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

func checkFieldTypes(types map[string]bool, fields []Field) error {
	var errs []error
	for _, f := range fields {
		errs = append(errs, checkType(types, fieldTypes, "field", f.Type))
		if f.Choosing.New != nil {
			errs = append(errs, checkFieldTypes(types, f.Choosing.New.Fields))
		}
		if len(f.Look.Fields) > 0 {
			errs = append(errs, checkFieldTypes(types, f.Look.Fields))
		}
	}
	return errors.Join(errs...)
}

func fieldIcons(fields []Field) []string {
	var names []string
	for _, f := range fields {
		for _, o := range f.Options {
			if o.Icon != "" {
				names = append(names, o.Icon)
			}
		}
		if f.Choosing.New != nil {
			names = append(names, fieldIcons(f.Choosing.New.Fields)...)
		}
		if len(f.Look.Fields) > 0 {
			names = append(names, fieldIcons(f.Look.Fields)...)
		}
	}
	return names
}

func (f Field) secret() bool { return f.Look.Input == "password" }

// checkRowSecrets refuses a password in a repeater's row, in a form that starts with saved values: the rows are sent
// whole, the password with them.
func (f Field) checkRowSecrets() error {
	if i := slices.IndexFunc(f.Look.Fields, Field.secret); i >= 0 {
		return fmt.Errorf("larakit: field %s.%s in a repeater's row can't be a password: rows are sent to the form whole", f.Key, f.Look.Fields[i].Key)
	}
	return nil
}

func hasOptions(kind string) bool {
	return kind == "select" || kind == "radio" || kind == "checkboxes" || kind == "buttons"
}
