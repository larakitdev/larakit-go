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

// Widget is one box on the dashboard. [Stats], [BarChart], [LineChart] and [List] create one.
type Widget struct {
	name, label, kind string
	wide              bool
	poll              time.Duration
	allow             func(ctx context.Context) bool
	gate              gate
	check             func(types map[string]bool) error
	load              func(ctx context.Context) (map[string]any, error)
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
}

// Point is one bar of a bar chart, or one point of a line chart.
type Point struct {
	Label string
	Value float64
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
			out = append(out, map[string]any{"label": s.Label, "value": s.Value, "note": s.Note, "screen": s.Screen})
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
			out = append(out, map[string]any{"label": p.Label, "value": p.Value})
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

// Poll loads the widget again and again while the page is visible. The shortest time is 5 seconds.
func (w *Widget) Poll(every time.Duration) *Widget { w.poll = every; return w }

// Allow decides who may see the widget. The default is everyone in the panel.
func (w *Widget) Allow(f func(ctx context.Context) bool) *Widget { w.allow = f; return w }

func (w *Widget) allowed(ctx context.Context) bool {
	return w.gate.allows(ctx, "widget."+w.name) && (w.allow == nil || w.allow(ctx))
}

func (w *Widget) prepare(types map[string]bool) error {
	if w.check == nil {
		return fmt.Errorf("larakit: create widget %s with Stats, BarChart, LineChart or List", w.name)
	}
	if w.poll != 0 && w.poll < 5*time.Second {
		return fmt.Errorf("larakit: widget %s can't poll more often than every 5 seconds", w.name)
	}
	return errors.Join(checkType(types, widgetTypes, "widget", w.kind), w.check(types))
}

func (w *Widget) define() map[string]any {
	return map[string]any{"name": w.name, "label": w.label, "type": w.kind, "wide": w.wide, "poll": int(w.poll / time.Second)}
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
