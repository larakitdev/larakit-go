package larakit

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
)

// Column is one table column.
type Column struct {
	Key       string         `json:"key"`
	Text      string         `json:"label"`
	Type      string         `json:"type"`
	CanSort   bool           `json:"sortable"`
	CanSearch bool           `json:"searchable"`
	Settings  map[string]any `json:"props,omitempty"`
	Comp      string         `json:"component,omitempty"`
	PartName  string         `json:"partKey,omitempty"`
	Look      Look           `json:"look,omitzero"`
	Edit      *Editable      `json:"editable,omitempty"`
	Summaries []Summary      `json:"summaries,omitempty"`
	path      path
	place     place
	below     string
	under     path
	problem   string // a mistake found while the column was built, reported by the panel check
	wantsBool bool   // the column shows a yes or no, so its field must be a bool
	made      bool   // the label was made from the key, so the visitor's language may have its own (see [labelIn])
}

// TextColumn shows a column, such as "title" or "user.name", as text. Its label is made from the key:
// published_at is "Published at", or the panel's text labels.published_at in the visitor's language when
// there is one. [Column.Label] replaces it, and [Column.Badge] shows it as a badge.
func TextColumn(key string) Column {
	return Column{Key: key, Text: labelOf(key), Type: "text", made: true}
}

// IconColumn shows a bool column as a check or a cross. Its label is made from the key.
func IconColumn(key string) Column {
	return Column{Key: key, Text: labelOf(key), Type: "boolean", wantsBool: true, made: true}
}

// ImageColumn shows a column that holds the address of a picture. Its label is made from the key.
func ImageColumn(key string) Column {
	return Column{Key: key, Text: labelOf(key), Type: "image", made: true}
}

// ColorColumn shows a column that holds a CSS color, such as "#bef264". Its label is made from the key.
func ColorColumn(key string) Column {
	return Column{Key: key, Text: labelOf(key), Type: "color", made: true}
}

// labelOf is the label made from a key: "published_at" is "Published at" and "user.name" is "User name".
func labelOf(key string) string {
	return upperFirst(strings.NewReplacer("_", " ", ".", " ").Replace(key))
}

// Label replaces the column's label. It is shown as it is written, in every language.
func (c Column) Label(text string) Column { c.Text, c.made = text, false; return c }

// inLanguage is the column with its made label in the visitor's language.
func (c Column) inLanguage(ctx context.Context) Column {
	if c.made {
		c.Text = labelIn(ctx, c.Key, c.Text)
	}
	return c
}

// columnsIn are the columns with their made labels in the visitor's language.
func columnsIn(ctx context.Context, columns []Column) []Column {
	out := make([]Column, len(columns))
	for i, c := range columns {
		out[i] = c.inLanguage(ctx)
	}
	return out
}

// Badge shows a text column's value as a badge.
func (c Column) Badge() Column {
	if c.Type == "text" {
		c.Type = "badge"
	} else {
		c.problem = "only a text column is shown as a badge"
	}
	return c
}

// Text shows a column, such as "title" or "user.name".
func Text(key, label string) Column { return Column{Key: key, Text: label, Type: "text"} }

// Badge shows a column as a badge.
func Badge(key, label string) Column { return Column{Key: key, Text: label, Type: "badge"} }

// Custom shows a column with a plugin's component. kind is "plugin/name".
func Custom(kind, key, label string) Column { return Column{Key: key, Text: label, Type: kind} }

// Component draws the column's cells with the application's own React component instead of Larakit's:
// Component("OrderStatus") is resources/js/larakit/components/OrderStatus.tsx. The component gets the value, the
// row, [Column.Props] as data, and Larakit's drawing as Default. larakit:doctor checks that the file is there.
func (c Column) Component(name string) Column { c.Comp = name; return c }

// Props is data for the column's component, which gets it as data.
func (c Column) Props(props map[string]any) Column { c.Settings = maps.Clone(props); return c }

// PartKey is the column's data-key in the page, for CSS and tests. Without one it is the column's key.
func (c Column) PartKey(key string) Column { c.PartName = key; return c }

// Sortable lets users sort by the column.
func (c Column) Sortable() Column { c.CanSort = true; return c }

// Searchable includes the column in search.
func (c Column) Searchable() Column { c.CanSearch = true; return c }

// Look is how a column shows its value. The methods of [Column] set it.
type Look struct {
	Format      string            `json:"format,omitzero"`
	Decimals    int               `json:"decimals,omitzero"`
	Currency    string            `json:"currency,omitzero"`
	Cents       bool              `json:"cents,omitzero"`
	Prefix      string            `json:"prefix,omitzero"`
	Suffix      string            `json:"suffix,omitzero"`
	Limit       int               `json:"limit,omitzero"`
	Align       string            `json:"align,omitzero"`
	NoWrap      bool              `json:"noWrap,omitzero"`
	Copyable    bool              `json:"copyable,omitzero"`
	Description bool              `json:"description,omitzero"`
	Toggleable  bool              `json:"toggleable,omitzero"`
	Hidden      bool              `json:"hidden,omitzero"`
	Round       bool              `json:"round,omitzero"`
	Size        int               `json:"size,omitzero"`
	Tooltip     string            `json:"tooltip,omitzero"`
	Placeholder string            `json:"placeholder,omitzero"`
	Colors      map[string]string `json:"colors,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Icon        string            `json:"icon,omitzero"`
	IconAfter   bool              `json:"iconAfter,omitzero"`
	IconColors  map[string]string `json:"iconColors,omitempty"`
}

var (
	columnTypes    = []string{"text", "badge", "boolean", "image", "color"}
	tones          = []string{"gray", "primary", "info", "success", "warning", "danger", "indigo", "purple", "rose", "orange", "teal", "cyan"}
	buttonVariants = []string{"solid", "soft", "outline", "ghost", "link"}
	toggleVariants = []string{"solid", "soft", "outline"}
	buttonSizes    = []string{"xs", "sm", "md", "lg"}
	currency       = regexp.MustCompile(`^[A-Z]{3}$`)
)

// Bool shows a column as a check or a cross.
func Bool(key, label string) Column { return Column{Key: key, Text: label, Type: "boolean"} }

// Image shows a column that holds the address of a picture.
func Image(key, label string) Column { return Column{Key: key, Text: label, Type: "image"} }

// Color shows a column that holds a CSS color, such as "#bef264".
func Color(key, label string) Column { return Column{Key: key, Text: label, Type: "color"} }

// Date shows a time as a date, in the visitor's language and time zone.
func (c Column) Date() Column { c.Look.Format = "date"; return c }

// DateTime shows a time as a date and a time of day.
func (c Column) DateTime() Column { c.Look.Format = "datetime"; return c }

// Time shows the time of day.
func (c Column) Time() Column { c.Look.Format = "time"; return c }

// Since shows how long ago a time was, such as "3 days ago".
func (c Column) Since() Column { c.Look.Format = "since"; return c }

// Number shows a number in the visitor's language with this many decimals.
func (c Column) Number(decimals int) Column {
	c.Look.Format, c.Look.Decimals = "number", decimals
	return c
}

// Money shows an amount in a currency, such as "EUR".
func (c Column) Money(currency string) Column {
	c.Look.Format, c.Look.Currency = "money", currency
	return c
}

// Cents says that the amount of [Column.Money] is in cents, the smallest unit of its currency:
// 1999 is €19.99. The browser divides it by 100, or by what the currency has, such as 1 for JPY.
func (c Column) Cents() Column { c.Look.Cents = true; return c }

// Prefix is shown before a value.
func (c Column) Prefix(text string) Column { c.Look.Prefix = text; return c }

// Suffix is shown after a value.
func (c Column) Suffix(text string) Column { c.Look.Suffix = text; return c }

// Limit cuts a text after n letters. The whole text is in its tooltip.
func (c Column) Limit(n int) Column { c.Look.Limit = n; return c }

// Center puts the column in the middle.
func (c Column) Center() Column { c.Look.Align = "center"; return c }

// End puts the column at the end, which suits numbers.
func (c Column) End() Column { c.Look.Align = "end"; return c }

// NoWrap keeps a value on one line.
func (c Column) NoWrap() Column { c.Look.NoWrap = true; return c }

// Copyable copies the value when a user clicks it.
func (c Column) Copyable() Column { c.Look.Copyable = true; return c }

// Description shows another column of the model in small text below the value.
func (c Column) Description(key string) Column {
	c.Look.Description, c.below = true, key
	return c
}

// Toggleable lets users hide the column.
func (c Column) Toggleable() Column { c.Look.Toggleable = true; return c }

// Hidden hides the column until a user shows it.
func (c Column) Hidden() Column { c.Look.Toggleable, c.Look.Hidden = true, true; return c }

// Tooltip is shown when the mouse is on the value.
func (c Column) Tooltip(text string) Column { c.Look.Tooltip = text; return c }

// Placeholder is shown when there is no value.
func (c Column) Placeholder(text string) Column { c.Look.Placeholder = text; return c }

// Colors sets a badge's color for each value: gray, primary, info, success, warning or danger.
func (c Column) Colors(colors map[string]string) Column { c.Look.Colors = maps.Clone(colors); return c }

// Labels sets the text a badge shows for each value, such as Shipped for shipped.
// A badge of a field with options already shows their labels.
func (c Column) Labels(labels map[string]string) Column { c.Look.Labels = maps.Clone(labels); return c }

// Round shows a picture as a circle.
func (c Column) Round() Column { c.Look.Round = true; return c }

// Size is the height of a picture in pixels.
func (c Column) Size(pixels int) Column { c.Look.Size = pixels; return c }

// Icon shows an icon alongside the column value.
func (c Column) Icon(name string) Column { c.Look.Icon = name; return c }

// IconAfter places the column icon after the value instead of before it.
func (c Column) IconAfter() Column { c.Look.IconAfter = true; return c }

// IconColors sets the column icon's color for each value: gray, primary, info, success, warning, danger, etc.
func (c Column) IconColors(colors map[string]string) Column {
	c.Look.IconColors = maps.Clone(colors)
	return c
}

// Summarize attaches aggregate summary calculations to the column.
func (c Column) Summarize(s ...Summary) Column {
	c.Summaries = append(slices.Clone(c.Summaries), s...)
	return c
}

func (c *Column) prepare(t reflect.Type) error { return c.prepareWith(t, resolve) }

// prepareWith is prepare with the function that finds the column's key on t.
func (c *Column) prepareWith(t reflect.Type, find func(reflect.Type, string) (path, error)) (err error) {
	if c.path, err = find(t, c.Key); err != nil {
		return err
	}
	if c.below != "" {
		if c.under, err = find(t, c.below); err != nil {
			return err
		}
	}
	l := c.Look
	bad := func(problem string) error { return fmt.Errorf("larakit: column %s: %s", c.Key, problem) }
	var errs []error
	if c.problem != "" {
		errs = append(errs, bad(c.problem))
	}
	if c.wantsBool && !holdsBool(c.path.leafType(t)) {
		errs = append(errs, bad("an icon column shows a bool"))
	}
	if l.Format == "money" && !currency.MatchString(l.Currency) {
		errs = append(errs, bad("a currency has three capital letters, such as EUR"))
	}
	if l.Cents && l.Format != "money" {
		errs = append(errs, bad("only Money is in cents"))
	}
	if l.Decimals < 0 || l.Decimals > 20 {
		errs = append(errs, bad("the decimals must be from 0 to 20"))
	}
	if l.Limit < 0 || l.Size < 0 || l.Size > 1000 {
		errs = append(errs, bad("a limit or size can't be negative or over 1000 pixels"))
	}
	if (l.Round || l.Size > 0) && c.Type != "image" {
		errs = append(errs, bad("only a picture can be round or have a size"))
	}
	if l.Format != "" && c.Type != "text" && c.Type != "badge" {
		errs = append(errs, bad("only a text or a badge has a format"))
	}
	if l.Colors != nil && c.Type != "badge" {
		errs = append(errs, bad("only a badge has colors"))
	}
	if l.Labels != nil && c.Type != "badge" {
		errs = append(errs, bad("only a badge has labels"))
	}
	for _, color := range l.Colors {
		if !slices.Contains(tones, color) {
			errs = append(errs, bad(fmt.Sprintf("there is no color %q", color)))
		}
	}
	for _, color := range l.IconColors {
		if !slices.Contains(tones, color) {
			errs = append(errs, bad(fmt.Sprintf("there is no color %q", color)))
		}
	}
	if c.Edit != nil {
		errs = append(errs, checkEditable(c))
	}
	if len(c.Summaries) > 0 {
		errs = append(errs, checkSummaries(*c, c.path.leafType(t)))
	}
	return errors.Join(errs...)
}

// holdsBool says whether a field of type t may hold a bool: bool, *bool, or an interface, as a value of a map
// such as JSON gave may hold anything.
func holdsBool(t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t.Kind() == reflect.Bool || t.Kind() == reflect.Interface
}

// relations are the relationships that the column reads.
func (c Column) relations() []string {
	var names []string
	for _, key := range []string{c.Key, c.below} {
		if name := parent(key); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// put adds what the column shows of m to cells.
func (c Column) put(cells map[string]any, m any) {
	cells[c.Key] = c.path.read(m)
	if c.below != "" {
		cells[c.Key+":description"] = c.under.read(m)
	}
}
