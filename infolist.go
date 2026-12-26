package larakit

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"time"

	"go.laravel.com/date"
)

var entryTypes = []string{"text", "badge", "boolean", "icon", "image", "color", "keyvalue", "markdown", "rich", "code", "repeatable"}

// InfolistItem is what an infolist consists of: an [Entry] or a [Group].
type InfolistItem interface{ infolistItem() }

// EntryLook is how an infolist entry looks. The methods of [Entry] set it.
type EntryLook struct {
	Format      string            `json:"format,omitzero"`
	Decimals    int               `json:"decimals,omitzero"`
	Currency    string            `json:"currency,omitzero"`
	Cents       bool              `json:"cents,omitzero"`
	Prefix      string            `json:"prefix,omitzero"`
	Suffix      string            `json:"suffix,omitzero"`
	Limit       int               `json:"limit,omitzero"`
	Copyable    bool              `json:"copyable,omitzero"`
	Placeholder string            `json:"placeholder,omitzero"`
	Tooltip     string            `json:"tooltip,omitzero"`
	Colors      map[string]string `json:"colors,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Round       bool              `json:"round,omitzero"`
	Size        int               `json:"size,omitzero"`
	Icons       map[string]string `json:"icons,omitempty"`
	Icon        string            `json:"icon,omitzero"`
	IconColor   string            `json:"iconColor,omitzero"`
	Color       string            `json:"color,omitzero"`
	Span        int               `json:"span,omitzero"` // -1 is the whole row
	Columns     int               `json:"columns,omitzero"`
	Bulleted    bool              `json:"bulleted,omitzero"`
	Fields      []Entry           `json:"fields,omitempty"`
}

// Entry is one read-only infolist entry. Its key is a column or dotted relation path of the model.
type Entry struct {
	Key      string         `json:"key"`
	Text     string         `json:"label"`
	Type     string         `json:"type"`
	Visible  []Condition    `json:"visibleWhen,omitempty"`
	Settings map[string]any `json:"props,omitempty"`
	Look     EntryLook      `json:"look,omitzero"`
	see      func(ctx context.Context) bool
	path     path
	problem  string // a mistake found while the entry was made, reported by the panel check
	made     bool   // the label was made from the key, so the visitor's language may have its own (see [labelIn])
}

func (Entry) infolistItem() {}
func (Entry) item()         {}

// Label replaces the label made from the entry's key. It is shown as it is written, in every language.
func (e Entry) Label(text string) Entry { e.Text, e.made = text, false; return e }

// inLanguage is the entry with its made label in the visitor's language, and those of the entries inside it.
func (e Entry) inLanguage(ctx context.Context) Entry {
	if e.made {
		e.Text = labelIn(ctx, e.Key, e.Text)
	}
	if len(e.Look.Fields) > 0 {
		e.Look.Fields = entriesIn(ctx, e.Look.Fields)
	}
	return e
}

// entriesIn are the entries that this visitor sees, with their made labels in the visitor's language.
func entriesIn(ctx context.Context, entries []Entry) []Entry {
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if e.seen(ctx) {
			out = append(out, e.inLanguage(ctx))
		}
	}
	return out
}

// entry makes an entry with the label its constructor was given, if any.
func entry(kind, key string, label []string) Entry {
	e := Entry{Key: key, Type: kind}
	e.Text, e.made, e.problem = labelFrom("an entry", key, label)
	return e
}

// TextEntry shows a plain or formatted text value. Its label is made from the key, as for every entry:
// user.name is "User name", or the panel's text labels.user.name in the visitor's language when there is one.
// [Entry.Label] replaces it.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Entry.Label].
func TextEntry(key string, label ...string) Entry { return entry("text", key, label) }

// BadgeEntry shows a value as a status badge.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Entry.Label].
func BadgeEntry(key string, label ...string) Entry { return entry("badge", key, label) }

// BoolEntry shows a boolean value as a check or cross icon.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Entry.Label].
func BoolEntry(key string, label ...string) Entry { return entry("boolean", key, label) }

// IconEntry shows a named icon for the entry value.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Entry.Label].
func IconEntry(key string, label ...string) Entry { return entry("icon", key, label) }

// ImageEntry shows an image from a URL or stored path.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Entry.Label].
func ImageEntry(key string, label ...string) Entry { return entry("image", key, label) }

// ColorEntry shows a CSS color swatch.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Entry.Label].
func ColorEntry(key string, label ...string) Entry { return entry("color", key, label) }

// KeyValueEntry shows a map of key/value pairs.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Entry.Label].
func KeyValueEntry(key string, label ...string) Entry { return entry("keyvalue", key, label) }

// MarkdownEntry renders Markdown text.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Entry.Label].
func MarkdownEntry(key string, label ...string) Entry { return entry("markdown", key, label) }

// RichEntry renders sanitized rich HTML prose.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Entry.Label].
func RichEntry(key string, label ...string) Entry { return entry("rich", key, label) }

// CodeEntry renders syntax-highlighted source code.
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Entry.Label].
func CodeEntry(key string, label ...string) Entry { return entry("code", key, label) }

// RepeatableEntry shows a list of structured items using nested entries. An empty label is made from the key.
func RepeatableEntry(key, label string, entries ...Entry) Entry {
	e := entry("repeatable", key, labelUnlessEmpty(label))
	e.Look.Fields = slices.Clone(entries)
	return e
}

// Props sets custom properties passed to the entry component.
func (e Entry) Props(props map[string]any) Entry { e.Settings = maps.Clone(props); return e }

// Date formats a time value as a date.
func (e Entry) Date() Entry { e.Look.Format = "date"; return e }

// DateTime formats a time value as a date and time.
func (e Entry) DateTime() Entry { e.Look.Format = "datetime"; return e }

// Time formats a time value as a time of day.
func (e Entry) Time() Entry { e.Look.Format = "time"; return e }

// Since formats a time value relative to now, such as "3 days ago".
func (e Entry) Since() Entry { e.Look.Format = "since"; return e }

// Number formats a numeric value with decimals decimal places.
func (e Entry) Number(decimals int) Entry {
	e.Look.Format, e.Look.Decimals = "number", decimals
	return e
}

// Money formats a numeric amount in currency, such as "EUR".
func (e Entry) Money(currency string) Entry {
	e.Look.Format, e.Look.Currency = "money", currency
	return e
}

// Cents marks a Money entry's value as denominated in minor currency units.
func (e Entry) Cents() Entry { e.Look.Cents = true; return e }

// Prefix shows text before the entry value.
func (e Entry) Prefix(text string) Entry { e.Look.Prefix = text; return e }

// Suffix shows text after the entry value.
func (e Entry) Suffix(text string) Entry { e.Look.Suffix = text; return e }

// Limit truncates text after n characters, showing the full text in a tooltip.
func (e Entry) Limit(n int) Entry { e.Look.Limit = n; return e }

// Copyable lets users copy the entry value to the clipboard.
func (e Entry) Copyable() Entry { e.Look.Copyable = true; return e }

// Placeholder sets fallback text when the entry value is empty.
func (e Entry) Placeholder(text string) Entry { e.Look.Placeholder = text; return e }

// Tooltip sets help text shown when hovering over the entry value.
func (e Entry) Tooltip(text string) Entry { e.Look.Tooltip = text; return e }

// Colors sets badge colors by value for a [BadgeEntry].
func (e Entry) Colors(colors map[string]string) Entry {
	e.Look.Colors = maps.Clone(colors)
	return e
}

// Labels sets display labels by value for a [BadgeEntry].
func (e Entry) Labels(labels map[string]string) Entry {
	e.Look.Labels = maps.Clone(labels)
	return e
}

// Round crops an [ImageEntry] into a circle.
func (e Entry) Round() Entry { e.Look.Round = true; return e }

// Size sets the pixel height of an [ImageEntry].
func (e Entry) Size(pixels int) Entry { e.Look.Size = pixels; return e }

// Icon shows an icon alongside the entry value.
func (e Entry) Icon(name string) Entry { e.Look.Icon = name; return e }

// IconColor sets the color tone of the entry's icon.
func (e Entry) IconColor(tone string) Entry { e.Look.IconColor = tone; return e }

// Tone sets the accent color tone of the entry.
func (e Entry) Tone(tone string) Entry { e.Look.Color = tone; return e }

// Span sets how many grid columns the entry spans.
func (e Entry) Span(n int) Entry { e.Look.Span = n; return e }

// SpanFull stretches the entry across all columns of its row.
func (e Entry) SpanFull() Entry { e.Look.Span = -1; return e }

// Columns sets the number of sub-columns inside a [RepeatableEntry].
func (e Entry) Columns(n int) Entry { e.Look.Columns = n; return e }

// Bulleted displays a list of values as bullet points.
func (e Entry) Bulleted() Entry { e.Look.Bulleted = true; return e }

// TrueIcon overrides the icon shown when a [BoolEntry] is true.
func (e Entry) TrueIcon(name string) Entry {
	e.Look.Icons = maps.Clone(e.Look.Icons)
	if e.Look.Icons == nil {
		e.Look.Icons = map[string]string{}
	}
	e.Look.Icons["true"] = name
	return e
}

// FalseIcon overrides the icon shown when a [BoolEntry] is false.
func (e Entry) FalseIcon(name string) Entry {
	e.Look.Icons = maps.Clone(e.Look.Icons)
	if e.Look.Icons == nil {
		e.Look.Icons = map[string]string{}
	}
	e.Look.Icons["false"] = name
	return e
}

// VisibleWhen shows the entry only while another entry has one of the values, or any without values.
func (e Entry) VisibleWhen(field string, values ...string) Entry {
	e.Visible = append(slices.Clone(e.Visible), Condition{Field: field, Values: values})
	return e
}

// HiddenWhen hides the entry while another entry has one of the values, or any without values.
func (e Entry) HiddenWhen(field string, values ...string) Entry {
	e.Visible = append(slices.Clone(e.Visible), Condition{Field: field, Values: values, Not: true})
	return e
}

// AllowSee decides for each request who sees the entry. Hidden entries are omitted from the API response.
func (e Entry) AllowSee(allow func(ctx context.Context) bool) Entry { e.see = allow; return e }

func (e Entry) seen(ctx context.Context) bool {
	return e.see == nil || e.see(ctx)
}

func (e Entry) checkLook() error {
	if !slices.Contains(entryTypes, e.Type) {
		return fmt.Errorf("larakit: entry %s: unknown entry type %q", e.Key, e.Type)
	}
	l := e.Look
	fail := func(problem string) error { return fmt.Errorf("larakit: entry %s: %s", e.Key, problem) }
	var errs []error
	if e.problem != "" {
		errs = append(errs, fail(e.problem))
	}
	if l.Format == "money" && !currency.MatchString(l.Currency) {
		errs = append(errs, fail("a currency has three capital letters, such as EUR"))
	}
	if l.Cents && l.Format != "money" {
		errs = append(errs, fail("only Money is in cents"))
	}
	if l.Decimals < 0 || l.Decimals > 20 {
		errs = append(errs, fail("the decimals must be from 0 to 20"))
	}
	if l.Limit < 0 || l.Size < 0 || l.Size > 1000 {
		errs = append(errs, fail("a limit or size can't be negative or over 1000 pixels"))
	}
	if (l.Round || l.Size > 0) && e.Type != "image" {
		errs = append(errs, fail("only an image entry can be round or have a size"))
	}
	if l.Format != "" && e.Type != "text" && e.Type != "badge" {
		errs = append(errs, fail("only a text or badge entry has a format"))
	}
	if l.Colors != nil && e.Type != "badge" && e.Type != "icon" && e.Type != "boolean" {
		errs = append(errs, fail("only a badge, icon, or boolean entry has colors"))
	}
	if l.Labels != nil && e.Type != "badge" && e.Type != "icon" && e.Type != "boolean" {
		errs = append(errs, fail("only a badge, icon, or boolean entry has labels"))
	}
	for _, c := range l.Colors {
		if !slices.Contains(tones, c) {
			errs = append(errs, fail(fmt.Sprintf("there is no color %q", c)))
		}
	}
	if l.Color != "" && e.Type != "badge" && e.Type != "icon" {
		errs = append(errs, fail("only a badge or icon entry has a tone"))
	}
	if l.Bulleted && e.Type != "text" && e.Type != "badge" {
		errs = append(errs, fail("only a text or badge entry can be bulleted"))
	}
	if l.Color != "" && !slices.Contains(tones, l.Color) {
		errs = append(errs, fail(fmt.Sprintf("there is no color %q", l.Color)))
	}
	if l.IconColor != "" && !slices.Contains(tones, l.IconColor) {
		errs = append(errs, fail(fmt.Sprintf("there is no color %q", l.IconColor)))
	}
	if l.Span < -1 || l.Span > 12 || l.Columns < 0 || l.Columns > 12 {
		errs = append(errs, fail("there are from 1 to 12 columns"))
	}
	if len(l.Icons) > 0 && e.Type != "boolean" && e.Type != "icon" {
		errs = append(errs, fail("only a boolean or icon entry has a true or false icon"))
	}
	if len(l.Fields) > 0 && e.Type != "repeatable" {
		errs = append(errs, fail("only a repeatable entry has sub-entries"))
	}
	if e.Type == "repeatable" {
		if len(l.Fields) == 0 {
			errs = append(errs, fail("repeatable entry must have at least one entry"))
		}
		seen := map[string]bool{}
		for _, sub := range l.Fields {
			if sub.Key == "" || seen[sub.Key] {
				errs = append(errs, fail("repeatable entries must have unique non-empty keys"))
			}
			seen[sub.Key] = true
		}
		for _, sub := range l.Fields {
			if sub.Type == "repeatable" {
				errs = append(errs, fail("repeatable entry cannot contain a nested repeatable entry"))
			}
			errs = append(errs, sub.checkLook(), checkConditions(sub.Key, seen, sub.Visible))
		}
	}
	return errors.Join(errs...)
}

func (e Entry) value(ctx context.Context, m any) any {
	return formatEntryValue(ctx, e, e.path.read(m))
}

func formatEntryValue(ctx context.Context, e Entry, v any) any {
	if v == nil {
		return nil
	}
	switch at := v.(type) {
	case time.Time:
		if at.IsZero() {
			return nil
		}
		return at.UTC().Format(time.RFC3339)
	case date.Date:
		if at.IsZero() {
			return nil
		}
		return at
	}
	if e.Type == "repeatable" {
		return repeaterEntryValues(ctx, e.Look.Fields, v)
	}
	return v
}

func repeaterEntryValues(ctx context.Context, entries []Entry, v any) any {
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Slice {
		return v
	}
	rows := make([]map[string]any, 0, rv.Len())
	for i := range rv.Len() {
		elem := rv.Index(i)
		for elem.Kind() == reflect.Pointer {
			if elem.IsNil() {
				break
			}
			elem = elem.Elem()
		}
		switch elem.Kind() {
		case reflect.Map:
			row := make(map[string]any, len(entries))
			for _, sub := range entries {
				if !sub.seen(ctx) {
					continue
				}
				mv := elem.MapIndex(reflect.ValueOf(sub.Key))
				if mv.IsValid() {
					row[sub.Key] = formatEntryValue(ctx, sub, mv.Interface())
				}
			}
			rows = append(rows, row)
		case reflect.Struct:
			row := make(map[string]any, len(entries))
			for _, sub := range entries {
				if !sub.seen(ctx) {
					continue
				}
				if p, err := resolve(elem.Type(), sub.Key); err == nil {
					row[sub.Key] = formatEntryValue(ctx, sub, p.read(elem.Interface()))
				}
			}
			rows = append(rows, row)
		default:
			return v
		}
	}
	return rows
}

// InfolistSpec describes a standalone read-only infolist layout and its entries.
type InfolistSpec struct {
	Grid    int     `json:"columns,omitzero"`
	Items   []any   `json:"items"`
	Entries []Entry `json:"entries"`
	items   []InfolistItem
	entries []Entry
}

// NewInfolist builds an infolist specification from entries and layout groups.
func NewInfolist(items ...InfolistItem) *InfolistSpec {
	spec := &InfolistSpec{items: slices.Clone(items)}
	spec.entries, spec.Items = infolistLayout(nil, spec.items)
	spec.Entries = spec.entries
	return spec
}

// Columns sets how many entries sit next to each other in the infolist.
func (in *InfolistSpec) Columns(n int) *InfolistSpec { in.Grid = n; return in }

// Infolist sets the standalone read-only infolist for the resource and enables viewing records.
func (s *Resource[T]) Infolist(items ...InfolistItem) *Resource[T] {
	return s.WithInfolist(NewInfolist(items...))
}

// InfolistColumns sets how many entries sit next to each other in the infolist.
func (s *Resource[T]) InfolistColumns(n int) *Resource[T] {
	if s.infolist == nil {
		s.infolist = &InfolistSpec{}
	}
	s.infolist.Grid = n
	return s
}

// WithInfolist sets a pre-built [InfolistSpec] on the resource and enables viewing records.
func (s *Resource[T]) WithInfolist(spec *InfolistSpec) *Resource[T] {
	s.infolist = spec
	if spec != nil {
		s.viewable = true
	}
	return s
}

func infolistLayout(ctx context.Context, items []InfolistItem) ([]Entry, []any) {
	entries := []Entry{}
	places := []any{}
	for _, it := range items {
		switch it := it.(type) {
		case Entry:
			if ctx != nil && !it.seen(ctx) {
				continue
			}
			entries = append(entries, it)
			places = append(places, map[string]any{"entry": it.Key})
		case Group:
			subItems := make([]InfolistItem, 0, len(it.items))
			for _, child := range it.items {
				if sub, ok := child.(InfolistItem); ok {
					subItems = append(subItems, sub)
				}
			}
			subEntries, at := infolistLayout(ctx, subItems)
			entries = append(entries, subEntries...)
			it.Items = at
			places = append(places, it)
		}
	}
	return entries, places
}

func checkInfolistItems(items []Item, keys map[string]bool, parent string) error {
	var errs []error
	for _, it := range items {
		switch it := it.(type) {
		case Field:
			errs = append(errs, fmt.Errorf("larakit: infolist cannot contain form field %q", it.Key))
		case Entry:
			errs = append(errs, checkLayoutKind(parent, "entry"), checkConditions(it.Key, keys, it.Visible))
		case Group:
			errs = append(errs, checkLayoutKind(parent, it.Type), checkGroupLook(it, keys), checkInfolistItems(it.items, keys, it.Type))
		}
	}
	return errors.Join(errs...)
}

func entryIcons(entries []Entry) []string {
	var names []string
	for _, e := range entries {
		names = append(names, e.Look.Icon)
		for _, icon := range e.Look.Icons {
			names = append(names, icon)
		}
		if len(e.Look.Fields) > 0 {
			names = append(names, entryIcons(e.Look.Fields)...)
		}
	}
	return names
}

func infolistItemIcons(items []InfolistItem) []string {
	var names []string
	for _, it := range items {
		switch it := it.(type) {
		case Entry:
			names = append(names, entryIcons([]Entry{it})...)
		case Group:
			if it.Symbol != "" {
				names = append(names, it.Symbol)
			}
			for _, child := range it.items {
				if sub, ok := child.(InfolistItem); ok {
					names = append(names, infolistItemIcons([]InfolistItem{sub})...)
				}
			}
		}
	}
	return names
}

func (in *InfolistSpec) prepare(t reflect.Type, resourceName string) ([]string, error) {
	entries, places := infolistLayout(nil, in.items)
	in.entries, in.Entries, in.Items = entries, entries, places
	var errs []error
	var with []string
	withSeen := map[string]bool{}
	keys := map[string]bool{}
	for i := range in.entries {
		e := &in.entries[i]
		if e.Key == "" {
			errs = append(errs, fmt.Errorf("larakit: %s has an infolist entry without a key", resourceName))
			continue
		}
		if keys[e.Key] {
			errs = append(errs, fmt.Errorf("larakit: %s has two infolist entries named %s", resourceName, e.Key))
		}
		keys[e.Key] = true
		var err error
		if e.path, err = resolve(t, e.Key); err != nil {
			errs = append(errs, err)
		} else if rel := parent(e.Key); rel != "" && !withSeen[rel] {
			withSeen[rel] = true
			with = append(with, rel)
		}
		errs = append(errs, e.checkLook())
	}
	if in.Grid < 0 || in.Grid > 12 {
		errs = append(errs, fmt.Errorf("larakit: %s: an infolist has from 1 to 12 columns", resourceName))
	}
	rawItems := make([]Item, 0, len(in.items))
	for _, it := range in.items {
		if item, ok := it.(Item); ok {
			rawItems = append(rawItems, item)
		}
	}
	errs = append(errs, checkInfolistItems(rawItems, keys, ""))
	return with, errors.Join(errs...)
}

func (in *InfolistSpec) define(ctx context.Context) map[string]any {
	entries, places := infolistLayout(ctx, in.items)
	out := map[string]any{
		"items":   places,
		"entries": entriesIn(ctx, entries),
	}
	if in.Grid > 0 {
		out["columns"] = in.Grid
	}
	return out
}

func (in *InfolistSpec) values(ctx context.Context, m any) map[string]any {
	out := make(map[string]any, len(in.entries))
	for _, e := range in.entries {
		if !e.seen(ctx) {
			continue
		}
		out[e.Key] = e.value(ctx, m)
	}
	return out
}
