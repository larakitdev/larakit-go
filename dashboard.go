package larakit

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/web"
)

// Widget is one box on the dashboard. [Stats], [BarChart], [LineChart], [ColumnChart],
// [DoughnutChart] and [List] create one.
type Widget struct {
	name, label, kind string
	wide              bool
	screen            string
	links             []map[string]any
	poll              time.Duration
	allow             func(ctx context.Context) bool
	gate              gate
	// sees says whether the visitor may see a screen of the panel, for a List that opens one.
	sees  func(ctx context.Context, screen string) bool
	check func(types map[string]bool) error
	load  func(ctx context.Context) (map[string]any, error)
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

// Series is one line of a line chart, or one color of a bar chart. It has a value for each label.
type Series struct {
	Label  string
	Values []float64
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
			out = append(out, map[string]any{"label": s.Label, "values": append([]float64{}, s.Values...)})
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
			if kind == "doughnut" && p.Value < 0 {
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
		for _, c := range columns {
			heads = append(heads, map[string]any{"key": c.Key, "label": c.Label, "type": c.Type, "props": c.Settings, "look": c.Look})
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
		return fmt.Errorf("larakit: create widget %s with Stats, BarChart, LineChart, ColumnChart, DoughnutChart or List", w.name)
	}
	if w.screen != "" && w.kind != "list" {
		return fmt.Errorf("larakit: widget %s: only a List opens records of a screen", w.name)
	}
	if w.poll != 0 && w.poll < 5*time.Second {
		return fmt.Errorf("larakit: widget %s can't poll more often than every 5 seconds", w.name)
	}
	return errors.Join(checkType(types, widgetTypes, "widget", w.kind), w.check(types))
}

func (w *Widget) define() map[string]any {
	links := w.links
	if links == nil {
		links = []map[string]any{}
	}
	return map[string]any{"name": w.name, "label": w.label, "type": w.kind, "wide": w.wide, "poll": int(w.poll / time.Second), "screen": w.screen, "links": links}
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
	ctx := context.Context(r)
	if p.Dates > 0 {
		ctx = context.WithValue(ctx, datesKey{}, dates)
	}
	data, err := w.load(ctx)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(data)
}
