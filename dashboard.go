package larakit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/web"
)

// Widget is one box on the dashboard. [Stats], [BarChart], [LineChart], [ColumnChart],
// [DoughnutChart], [PieChart], [AreaChart] and [List] create one.
type Widget struct {
	name, label, kind string
	wide              bool
	screen            string
	links             []map[string]any
	poll              time.Duration
	empty             string
	filters           []FilterSpec
	deferFilters      bool
	assistive         string
	allow             func(ctx context.Context) bool
	gate              gate
	// sees says whether the visitor may see a screen of the panel, for a List that opens one.
	sees  func(ctx context.Context, screen string) bool
	check func(types map[string]bool) error
	load  func(ctx context.Context) (map[string]any, error)
	// component is the application's React component that draws a [ComponentWidget].
	component string
}

// FilterSpec describes a filter control attached to a dashboard widget.
type FilterSpec struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Options []Choice `json:"options,omitempty"`
	Default string   `json:"default,omitempty"`
}

type widgetFiltersKey struct{}

// WidgetFilter returns the active filter value for key during a widget refresh.
// It reads values from query parameters (`filter_<key>`, `filter.<key>`, or JSON `filters`)
// and falls back to the filter's configured [FilterSpec.Default].
func WidgetFilter(ctx context.Context, key string) string {
	if ctx == nil || key == "" {
		return ""
	}
	if vals, ok := ctx.Value(widgetFiltersKey{}).(map[string]string); ok {
		return vals[key]
	}
	if r, ok := ctx.(*web.Request); ok {
		return readWidgetFilters(r, nil)[key]
	}
	return ""
}

// Stat is one number on the dashboard.
type Stat struct {
	Label string
	// Value is a number, which the browser formats, or text.
	Value any
	// Note is small text under the value.
	Note string
	// Screen is the name of the screen the number links to.
	Screen string
	// Href is where the number links to instead of Screen: an address in the panel, such as
	// "orders/12" or "orders?filter.status=pending", or a full web address.
	Href string
	// Icon is shown beside the label.
	Icon string
	// Color colors the note and the chart: gray, primary, info, success, warning or danger.
	Color string
	// Chart is a small line under the number, oldest value first.
	Chart []float64
}

// Point is one bar of a bar chart, one point of a line chart or one slice of a doughnut.
type Point struct {
	Label string
	Value float64
	// Href is where the bar or slice links to: an address in the panel, such as
	// "orders?filter.status=cancelled", or a full web address.
	Href string
}

// Series is one line of a line chart, one area of an area chart, or one color of a bar chart.
// It has a value for each label.
type Series struct {
	Label  string
	Values []float64
	Color  string
	Fill   bool
	Smooth bool
	Stack  string
}

// Stats shows numbers. load runs each time the widget is shown.
func Stats(name, label string, load func(ctx context.Context) ([]Stat, error)) *Widget {
	w := &Widget{name: name, label: label, kind: "stats", check: given(load == nil, name)}
	w.load = func(ctx context.Context) (map[string]any, error) {
		stats, err := load(ctx)
		out := make([]map[string]any, 0, len(stats))
		for _, s := range stats {
			if s.Color != "" && !slices.Contains(tones, s.Color) {
				return nil, fmt.Errorf("larakit: widget %s: %q has the color %q, use one of %v", name, s.Label, s.Color, tones)
			}
			for _, v := range s.Chart {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					return nil, fmt.Errorf("larakit: widget %s: a chart value of %q is not a finite number", name, s.Label)
				}
			}
			out = append(out, map[string]any{"label": s.Label, "value": s.Value, "note": s.Note, "screen": s.Screen,
				"href": s.Href, "icon": s.Icon, "color": s.Color, "chart": append([]float64{}, s.Chart...)})
		}
		return map[string]any{"stats": out}, err
	}
	return w
}

// BarChart compares values side by side.
func BarChart(name, label string, load func(ctx context.Context) ([]Point, error)) *Widget {
	return chart("bar", name, label, load)
}

// LineChart shows how a value changes, oldest point first.
func LineChart(name, label string, load func(ctx context.Context) ([]Point, error)) *Widget {
	return chart("line", name, label, load)
}

// ColumnChart compares values in upright bars, often one for each day or month.
func ColumnChart(name, label string, load func(ctx context.Context) ([]Point, error)) *Widget {
	return chart("column", name, label, load)
}

// DoughnutChart shows how a whole is split. Values can't be below zero. Past 4 slices, the
// smallest are shown together as "Other".
func DoughnutChart(name, label string, load func(ctx context.Context) ([]Point, error)) *Widget {
	return chart("doughnut", name, label, load)
}

// PieChart shows how a whole is split into pie slices. Values can't be below zero.
func PieChart(name, label string, load func(ctx context.Context) ([]Point, error)) *Widget {
	return chart("pie", name, label, load)
}

// AreaChart shows how a value changes over time with a filled area, oldest point first.
func AreaChart(name, label string, load func(ctx context.Context) ([]Point, error)) *Widget {
	return chart("area", name, label, load)
}

// AreaSeries shows up to 4 filled or stacked area series over shared labels.
func AreaSeries(name, label string, load func(ctx context.Context) (labels []string, series []Series, err error)) *Widget {
	return seriesChart("area", name, label, load)
}

// ColumnSeries compares up to 4 values for each label in upright bars.
func ColumnSeries(name, label string, load func(ctx context.Context) (labels []string, series []Series, err error)) *Widget {
	return seriesChart("column", name, label, load)
}

// BarSeries compares up to 4 values for each label.
func BarSeries(name, label string, load func(ctx context.Context) (labels []string, series []Series, err error)) *Widget {
	return seriesChart("bar", name, label, load)
}

// LineSeries shows how up to 4 values change, oldest label first.
func LineSeries(name, label string, load func(ctx context.Context) (labels []string, series []Series, err error)) *Widget {
	return seriesChart("line", name, label, load)
}

func seriesChart(kind, name, label string, load func(ctx context.Context) ([]string, []Series, error)) *Widget {
	w := &Widget{name: name, label: label, kind: kind, check: given(load == nil, name)}
	w.load = func(ctx context.Context) (map[string]any, error) {
		labels, series, err := load(ctx)
		if err != nil {
			return nil, err
		}
		if len(series) > 4 {
			return nil, fmt.Errorf("larakit: widget %s has %d series, at most 4 can be told apart", name, len(series))
		}
		out := make([]map[string]any, 0, len(series))
		for _, s := range series {
			if len(s.Values) != len(labels) {
				return nil, fmt.Errorf("larakit: widget %s: %q has %d values for %d labels", name, s.Label, len(s.Values), len(labels))
			}
			for _, v := range s.Values {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					return nil, fmt.Errorf("larakit: widget %s: a value of %q is not a finite number", name, s.Label)
				}
			}
			item := map[string]any{"label": s.Label, "values": append([]float64{}, s.Values...)}
			if s.Color != "" {
				item["color"] = s.Color
			}
			if s.Fill {
				item["fill"] = true
			}
			if s.Smooth {
				item["smooth"] = true
			}
			if s.Stack != "" {
				item["stack"] = s.Stack
			}
			out = append(out, item)
		}
		return map[string]any{"labels": append([]string{}, labels...), "series": out}, nil
	}
	return w
}

func chart(kind, name, label string, load func(ctx context.Context) ([]Point, error)) *Widget {
	w := &Widget{name: name, label: label, kind: kind, check: given(load == nil, name)}
	w.load = func(ctx context.Context) (map[string]any, error) {
		points, err := load(ctx)
		out := make([]map[string]any, 0, len(points))
		for _, p := range points {
			if math.IsNaN(p.Value) || math.IsInf(p.Value, 0) {
				return nil, fmt.Errorf("larakit: widget %s: the value of %q is not a finite number", name, p.Label)
			}
			if (kind == "doughnut" || kind == "pie") && p.Value < 0 {
				return nil, fmt.Errorf("larakit: widget %s: the value of %q is below zero", name, p.Label)
			}
			out = append(out, map[string]any{"label": p.Label, "value": p.Value, "href": p.Href})
		}
		return map[string]any{"points": out}, err
	}
	return w
}

// List shows up to limit records. query chooses and orders them.
// Relationships in column keys are loaded up front.
func List[T any](name, label string, limit int, query func(ctx context.Context, q *model.Builder[T]) *model.Builder[T], columns ...Column) *Widget {
	columns = slices.Clone(columns)
	var with []string
	w := &Widget{name: name, label: label, kind: "list"}
	w.check = func(types map[string]bool) error {
		errs := []error{given(query == nil, name)(types)}
		if limit < 1 || limit > 100 {
			errs = append(errs, fmt.Errorf("larakit: widget %s: the limit must be from 1 to 100", name))
		}
		for i := range columns {
			c := &columns[i]
			errs = append(errs, c.prepare(reflect.TypeFor[T]()), checkType(types, columnTypes, "column", c.Type))
			for _, name := range c.relations() {
				if !slices.Contains(with, name) {
					with = append(with, name)
				}
			}
		}
		return errors.Join(errs...)
	}
	w.load = func(ctx context.Context) (map[string]any, error) {
		q := model.Query[T]()
		if len(with) > 0 {
			q = q.With(with...)
		}
		items, err := query(ctx, q).Limit(limit).Get(ctx)
		if err != nil {
			return nil, err
		}
		heads := make([]map[string]any, 0, len(columns))
		for _, c := range columnsIn(ctx, columns) {
			heads = append(heads, map[string]any{"key": c.Key, "label": c.Text, "type": c.Type, "props": c.Settings, "look": c.Look})
		}
		rows := make([]map[string]any, 0, len(items))
		for i := range items {
			cells := make(map[string]any, len(columns))
			for _, c := range columns {
				c.put(cells, &items[i])
			}
			rows = append(rows, map[string]any{"id": id(&items[i]), "cells": cells})
		}
		return map[string]any{"columns": heads, "rows": rows}, nil
	}
	return w
}

// CustomWidget shows data with a plugin's component. kind is "plugin/name".
func CustomWidget(kind, name, label string, load func(ctx context.Context) (map[string]any, error)) *Widget {
	return &Widget{name: name, label: label, kind: kind, check: given(load == nil, name), load: load}
}

// ComponentWidget is a widget that the application's own React component draws:
// ComponentWidget("revenue", "Revenue", "widgets/Revenue", load) is drawn by
// resources/js/larakit/components/widgets/Revenue.tsx, which gets load's answer as data, with reload. Larakit
// draws the card, the title, the links, the filters, loading and errors around it, and the widget takes every
// option of a widget, such as Wide, Poll, Filters, Link and Allow. Unlike [CustomWidget], whose type names a
// plugin's component (stars/average), it names a file of the application: its type is "component".
func ComponentWidget(name, label, component string, load func(ctx context.Context) (map[string]any, error)) *Widget {
	w := &Widget{name: name, label: label, kind: "component", component: component, load: load}
	w.check = func(map[string]bool) error {
		if load == nil {
			return fmt.Errorf("larakit: widget %s has no function to load it", name)
		}
		return checkCustom("widget "+name, component, "")
	}
	return w
}

func given(missing bool, name string) func(map[string]bool) error {
	return func(map[string]bool) error {
		if missing {
			return fmt.Errorf("larakit: widget %s has no function to load it", name)
		}
		return nil
	}
}

// Wide makes the widget as wide as the page.
func (w *Widget) Wide() *Widget { w.wide = true; return w }

// Screen makes the rows of a [List] open their records on that screen.
func (w *Widget) Screen(name string) *Widget { w.screen = name; return w }

// Link adds a link to the widget's top corner, such as "View all". href is an address in the
// panel, such as "orders" or "orders?filter.status=pending", or a full web address.
func (w *Widget) Link(label, href string) *Widget {
	w.links = append(w.links, map[string]any{"label": label, "href": href})
	return w
}

// Poll loads the widget again and again while the page is visible. The shortest time is 5 seconds.
func (w *Widget) Poll(every time.Duration) *Widget { w.poll = every; return w }

// Empty sets the message shown when the widget has no data to display.
func (w *Widget) Empty(msg string) *Widget { w.empty = msg; return w }

// Filters attaches filter controls to the widget. Read active values inside the widget's load
// function using [WidgetFilter].
func (w *Widget) Filters(filters ...FilterSpec) *Widget {
	w.filters = append(w.filters, filters...)
	return w
}

// DeferFilters waits to refresh the widget until the visitor clicks Apply on its filters.
func (w *Widget) DeferFilters(v ...bool) *Widget {
	if len(v) == 0 {
		w.deferFilters = true
	} else {
		w.deferFilters = v[0]
	}
	return w
}

// Assistive sets accessible helper or screen-reader descriptive text for the widget.
func (w *Widget) Assistive(text string) *Widget { w.assistive = text; return w }

// Allow decides who may see the widget. The default is everyone in the panel.
func (w *Widget) Allow(f func(ctx context.Context) bool) *Widget { w.allow = f; return w }

func (w *Widget) allowed(ctx context.Context) bool {
	// A List that opens the records of a screen shows them only to those who may see that screen.
	if w.screen != "" && w.sees != nil && !w.sees(ctx, w.screen) {
		return false
	}
	return w.gate.allows(ctx, "widget."+w.name) && (w.allow == nil || w.allow(ctx))
}

func (w *Widget) prepare(types map[string]bool) error {
	if w.check == nil {
		return fmt.Errorf("larakit: create widget %s with Stats, BarChart, LineChart, ColumnChart, DoughnutChart, PieChart, AreaChart or List", w.name)
	}
	if w.kind == "component" && w.component == "" {
		return fmt.Errorf("larakit: widget %s: create a widget that the application draws with ComponentWidget", w.name)
	}
	if w.screen != "" && w.kind != "list" {
		return fmt.Errorf("larakit: widget %s: only a List opens records of a screen", w.name)
	}
	if w.poll != 0 && w.poll < 5*time.Second {
		return fmt.Errorf("larakit: widget %s can't poll more often than every 5 seconds", w.name)
	}
	errs := []error{checkType(types, widgetTypes, "widget", w.kind), w.check(types)}
	seen := map[string]bool{}
	for _, f := range w.filters {
		if f.Name == "" || f.Label == "" || seen[f.Name] {
			errs = append(errs, fmt.Errorf("larakit: widget %s: filter %q needs a unique name and a label", w.name, f.Name))
			continue
		}
		seen[f.Name] = true
		vals := map[string]bool{}
		for _, o := range f.Options {
			v := fmt.Sprint(o.Value)
			if v == "" || o.Label == "" || vals[v] {
				errs = append(errs, fmt.Errorf("larakit: widget %s: filter %s choice %q needs a unique value and a label", w.name, f.Name, v))
			}
			vals[v] = true
		}
	}
	return errors.Join(errs...)
}

func (w *Widget) define() map[string]any {
	links := w.links
	if links == nil {
		links = []map[string]any{}
	}
	out := map[string]any{"name": w.name, "label": w.label, "type": w.kind, "wide": w.wide, "poll": int(w.poll / time.Second), "screen": w.screen, "links": links}
	if w.empty != "" {
		out["empty"] = w.empty
	}
	if len(w.filters) > 0 {
		out["filters"] = slices.Clone(w.filters)
	}
	if w.deferFilters {
		out["deferFilters"] = true
	}
	if w.assistive != "" {
		out["assistive"] = w.assistive
	}
	if w.component != "" {
		out["component"] = w.component
	}
	return out
}

func readWidgetFilters(r *web.Request, specs []FilterSpec) map[string]string {
	vals := make(map[string]string, len(specs))
	for _, f := range specs {
		if f.Default != "" {
			vals[f.Name] = f.Default
		}
	}
	if r == nil || r.URL == nil {
		return vals
	}
	q := r.URL.Query()
	if raw := q.Get("filters"); raw != "" {
		var parsed map[string]any
		if json.Unmarshal([]byte(raw), &parsed) == nil {
			for k, v := range parsed {
				if v == nil {
					delete(vals, k)
				} else {
					vals[k] = fmt.Sprint(v)
				}
			}
		}
	}
	for k, vs := range q {
		if name, ok := strings.CutPrefix(k, "filter_"); ok && len(vs) > 0 {
			vals[name] = vs[0]
		} else if name, ok := strings.CutPrefix(k, "filter."); ok && len(vs) > 0 {
			vals[name] = vs[0]
		}
	}
	return vals
}

func (w *Widget) execute(r *web.Request, dates *DateRange) (map[string]any, error) {
	if dates != nil {
		r = r.WithContext(context.WithValue(r, datesKey{}, *dates))
	}
	if filters := readWidgetFilters(r, w.filters); len(filters) > 0 {
		r = r.WithContext(context.WithValue(r, widgetFiltersKey{}, filters))
	}
	return w.load(r)
}

func (p *Panel) widget(r *web.Request) *web.Response {
	name := r.PathValue("widget")
	i := slices.IndexFunc(p.widgets, func(w *Widget) bool { return w.name == name })
	if i < 0 {
		return web.Abort(404)
	}
	w := p.widgets[i]
	if !w.allowed(r) {
		return web.Abort(403)
	}
	dates, invalid := p.chosen(r)
	if invalid != nil {
		return invalid
	}
	var chosenDates *DateRange
	if p.Dates > 0 {
		chosenDates = &dates
	}
	data, err := w.execute(r, chosenDates)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(data)
}
