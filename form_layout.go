package larakit

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
)

// Condition is evaluated in the browser. Without values it asks whether the field has any.
type Condition struct {
	Field  string   `json:"field"`
	Values []string `json:"values,omitempty"`
	Not    bool     `json:"not,omitzero"`
}

// Item is what a form consists of: a [Field] or a [Group].
type Item interface{ item() }

// Group arranges fields. [Section], [Fieldset], [Grid], [Tabs], [Wizard] and [Callout] make one.
type Group struct {
	Type        string         `json:"type"`
	Heading     string         `json:"heading,omitzero"`
	Text        string         `json:"description,omitzero"`
	Symbol      string         `json:"icon,omitempty"`
	Tone        string         `json:"color,omitempty"`
	BadgeText   string         `json:"badge,omitempty"`
	BadgeTone   string         `json:"badgeColor,omitempty"`
	Grid        int            `json:"columns,omitzero"`
	Width       int            `json:"span,omitzero"`
	CanCollapse bool           `json:"collapsible,omitzero"`
	StartClosed bool           `json:"collapsed,omitzero"`
	IsAside     bool           `json:"aside,omitzero"`
	IsCompact   bool           `json:"compact,omitzero"`
	CanSkip     bool           `json:"skippable,omitzero"`
	Visible     []Condition    `json:"visibleWhen,omitempty"`
	Custom      string         `json:"component,omitempty"`
	Data        map[string]any `json:"props,omitempty"`
	Items       []any          `json:"items"`
	items       []Item
}

func (Group) item()         {}
func (Group) infolistItem() {}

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

// Callout shows a banner with a heading, optional description, icon and color.
func Callout(heading string) Group {
	return Group{Type: "callout", Heading: heading}
}

// Wizard guides users through one [Step] at a time.
func Wizard(steps ...Group) Group {
	items := make([]Item, len(steps))
	for i, s := range steps {
		items[i] = s
	}
	return Group{Type: "wizard", items: items}
}

// Step is one step of a [Wizard].
func Step(heading string, items ...Item) Group {
	return Group{Type: "step", Heading: heading, items: items}
}

// Description is small text below the heading of a section, callout or step.
func (g Group) Description(text string) Group { g.Text = text; return g }

// Icon sets an icon on a section, tab, callout or step.
func (g Group) Icon(name string) Group { g.Symbol = name; return g }

// Color sets the tone of a callout.
func (g Group) Color(tone string) Group { g.Tone = tone; return g }

// Badge shows a small badge on a tab or step.
func (g Group) Badge(text string) Group { g.BadgeText = text; return g }

// BadgeColor sets the tone of the badge.
func (g Group) BadgeColor(tone string) Group { g.BadgeTone = tone; return g }

// Component draws the section with the application's own React component instead of Larakit's:
// Component("OrderSection") is resources/js/larakit/components/OrderSection.tsx. The component gets the
// section's heading, its fields as children and [Group.Props] as data. larakit:doctor checks that the file is
// there.
func (g Group) Component(name string) Group { g.Custom = name; return g }

// Props is data for the section's [Group.Component], which gets it as data.
func (g Group) Props(data map[string]any) Group { g.Data = maps.Clone(data); return g }

// Skippable lets users jump to any step of a [Wizard].
func (g Group) Skippable() Group { g.CanSkip = true; return g }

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

// componentName is whether name names a file under resources/js/larakit/components, such as OrderSection or
// orders/Header.
func componentName(name string) bool {
	if name == "" {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "" || !unicode.IsLetter(rune(part[0])) || part[0] > unicode.MaxASCII {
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

// components gives the application's components that the groups name with Component.
func components(items []Item) []string {
	var out []string
	for _, it := range items {
		if g, ok := it.(Group); ok {
			if g.Custom != "" {
				out = append(out, g.Custom)
			}
			out = append(out, components(g.items)...)
		}
	}
	return out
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

func checkLayoutKind(parent, kind string) error {
	var errs []error
	if (parent == "tabs") != (kind == "tab") {
		errs = append(errs, errors.New("larakit: tabs hold tabs, and a tab is only in tabs"))
	}
	if (parent == "wizard") != (kind == "step") {
		errs = append(errs, errors.New("larakit: a wizard holds steps, and a step is only in a wizard"))
	}
	return errors.Join(errs...)
}

func checkGroupLook(it Group, keys map[string]bool) error {
	var errs []error
	name := it.Type + " " + it.Heading
	if it.Grid < 0 || it.Grid > 12 || it.Width < -1 || it.Width > 12 {
		errs = append(errs, fmt.Errorf("larakit: %s: a form has from 1 to 12 columns", name))
	}
	if it.Type != "section" && (it.CanCollapse || it.IsAside || it.IsCompact) {
		errs = append(errs, fmt.Errorf("larakit: %s: only a section can close, be aside or compact", name))
	}
	if it.Text != "" && it.Type != "section" && it.Type != "callout" && it.Type != "step" {
		errs = append(errs, fmt.Errorf("larakit: %s: only a section, callout or step can have a description", name))
	}
	if (it.Custom != "" || it.Data != nil) && it.Type != "section" {
		errs = append(errs, fmt.Errorf("larakit: %s: only a section has a component or props", name))
	}
	if it.Custom != "" && !componentName(it.Custom) {
		errs = append(errs, fmt.Errorf("larakit: %s: the component %q is not a path under resources/js/larakit/components, such as OrderSection or orders/Header", name, it.Custom))
	}
	if it.Data != nil && it.Custom == "" {
		errs = append(errs, fmt.Errorf("larakit: %s: props go to a component, which the section doesn't have", name))
	}
	if it.CanSkip && it.Type != "wizard" {
		errs = append(errs, fmt.Errorf("larakit: %s: only a wizard can be skippable", name))
	}
	if it.Tone != "" && it.Type != "callout" {
		errs = append(errs, fmt.Errorf("larakit: %s: only a callout has a color", name))
	}
	if it.Tone != "" && !slices.Contains(tones, it.Tone) {
		errs = append(errs, fmt.Errorf("larakit: %s: there is no color %s", name, it.Tone))
	}
	if it.BadgeTone != "" && !slices.Contains(tones, it.BadgeTone) {
		errs = append(errs, fmt.Errorf("larakit: %s: there is no color %s", name, it.BadgeTone))
	}
	errs = append(errs, checkConditions(name, keys, it.Visible))
	return errors.Join(errs...)
}

func checkLayout(items []Item, keys map[string]bool, parent string) error {
	var errs []error
	for _, it := range items {
		kind := "field"
		if g, ok := it.(Group); ok {
			kind = g.Type
		}
		errs = append(errs, checkLayoutKind(parent, kind))
		switch it := it.(type) {
		case Field:
			errs = append(errs, checkConditions(it.Key, keys, it.Visible, it.Needed, it.Locked))
		case Entry:
			errs = append(errs, fmt.Errorf("larakit: form cannot contain infolist entry %q", it.Key))
		case Group:
			errs = append(errs, checkGroupLook(it, keys), checkLayout(it.items, keys, it.Type))
		}
	}
	return errors.Join(errs...)
}

func itemIcons(items []Item) []string {
	var names []string
	for _, it := range items {
		switch it := it.(type) {
		case Field:
			names = append(names, fieldIcons([]Field{it})...)
		case Group:
			if it.Symbol != "" {
				names = append(names, it.Symbol)
			}
			names = append(names, itemIcons(it.items)...)
		}
	}
	return names
}

func checkConditions(name string, keys map[string]bool, lists ...[]Condition) error {
	for _, c := range slices.Concat(lists...) {
		if !keys[c.Field] {
			return fmt.Errorf("larakit: field %s depends on %q, which is not a field of the form", name, c.Field)
		}
	}
	return nil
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

func (s *Resource[T]) components() []string { return components(s.items) }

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
