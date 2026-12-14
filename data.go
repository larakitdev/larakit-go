package larakit

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/larakitdev/larakit-go/action"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// DataScreen is a read/action table screen backed by a Go slice instead of a database model.
// [Data] creates one.
type DataScreen[Row any] struct {
	name, label string
	icon, group string
	load        func(ctx context.Context) ([]Row, error)
	rowKey      func(row *Row) string
	idPath      *path
	columns     []Column
	actions     []action.Action[Row]
	headers     []action.Action[None]
	tabs        []TableTab[Row]
	groups      []GroupBy
	groupPaths  map[string]path
	defGroup    string
	groupDir    string
	groupDirErr error
	global      bool
	view        func(ctx context.Context) bool
	gate        gate
	sort        string
	sizes       []int
	size        int
	table       tableLook
}

// Data starts a custom table screen backed by load instead of a database model. Row is a struct,
// whose keys are its fields as on a model, or a map with string keys, such as map[string]any
// from JSON, whose keys are its keys; a dot goes into a struct or a map inside it.
func Data[Row any](name, label string, load func(ctx context.Context) ([]Row, error)) *DataScreen[Row] {
	return &DataScreen[Row]{name: name, label: label, load: load}
}

// Columns sets the table columns.
func (d *DataScreen[Row]) Columns(c ...Column) *DataScreen[Row] {
	d.columns = slices.Clone(c)
	return d
}

// Icon sets the screen's icon in the menu.
func (d *DataScreen[Row]) Icon(name string) *DataScreen[Row] { d.icon = name; return d }

// Group puts the screen below a heading in the menu.
func (d *DataScreen[Row]) Group(heading string) *DataScreen[Row] { d.group = heading; return d }

// AllowView decides who may open the screen. The default is everyone in the panel.
func (d *DataScreen[Row]) AllowView(f func(ctx context.Context) bool) *DataScreen[Row] {
	d.view = f
	return d
}

// Actions sets row actions for the table.
func (d *DataScreen[Row]) Actions(a ...action.Action[Row]) *DataScreen[Row] {
	d.actions = slices.Clone(a)
	return d
}

// HeaderActions sets actions shown above the table.
func (d *DataScreen[Row]) HeaderActions(a ...action.Action[None]) *DataScreen[Row] {
	d.headers = slices.Clone(a)
	return d
}

// Tabs adds quick-filter tabs above the table.
func (d *DataScreen[Row]) Tabs(tabs ...TableTab[Row]) *DataScreen[Row] {
	d.tabs = slices.Clone(tabs)
	return d
}

// Groups lets users group the rows by a key, as on a resource.
func (d *DataScreen[Row]) Groups(groups ...GroupBy) *DataScreen[Row] {
	d.groups = slices.Clone(groups)
	return d
}

// DefaultGroup sets the group the table opens with and its direction, "asc" (the default) or "desc".
func (d *DataScreen[Row]) DefaultGroup(key string, dir ...string) *DataScreen[Row] {
	d.defGroup, d.groupDir, d.groupDirErr = key, "", nil
	if len(dir) > 0 {
		d.groupDir = dir[0]
	}
	if len(dir) > 1 {
		d.groupDirErr = fmt.Errorf("larakit: %s: DefaultGroup takes at most one direction", d.name)
	}
	return d
}

// Poll loads the table again every so often. The smallest interval is one second.
func (d *DataScreen[Row]) Poll(every time.Duration) *DataScreen[Row] {
	d.table.Poll = max(1, int(every.Seconds()))
	return d
}

// GloballySearchable shows the screen's rows in the panel's search. It needs a searchable column.
func (d *DataScreen[Row]) GloballySearchable() *DataScreen[Row] { d.global = true; return d }

// Exportable enables CSV export for the table.
func (d *DataScreen[Row]) Exportable() *DataScreen[Row] { d.table.Exportable = true; return d }

// DefaultSort sets the initial sortable column, with "-" in front for descending.
func (d *DataScreen[Row]) DefaultSort(key string) *DataScreen[Row] { d.sort = key; return d }

// PerPage sets the available page sizes, starting with the first.
func (d *DataScreen[Row]) PerPage(sizes ...int) *DataScreen[Row] {
	d.sizes = slices.Clone(sizes)
	return d
}

// DefaultPerPage sets the initial page size.
func (d *DataScreen[Row]) DefaultPerPage(size int) *DataScreen[Row] { d.size = size; return d }

// Striped gives every second row a background.
func (d *DataScreen[Row]) Striped() *DataScreen[Row] { d.table.Striped = true; return d }

// IconActions shows row action buttons as icons only.
func (d *DataScreen[Row]) IconActions() *DataScreen[Row] { d.table.IconActions = true; return d }

// TextButtons writes out table toolbar buttons instead of showing icons only.
func (d *DataScreen[Row]) TextButtons() *DataScreen[Row] { d.table.TextButtons = true; return d }

// Empty sets the heading and description shown when no rows match.
func (d *DataScreen[Row]) Empty(heading, description string) *DataScreen[Row] {
	d.table.Empty, d.table.Description = heading, description
	return d
}

// Key sets a custom function returning the unique string ID of a row.
func (d *DataScreen[Row]) Key(fn func(row *Row) string) *DataScreen[Row] {
	d.rowKey = fn
	return d
}

func (d *DataScreen[Row]) key() string { return d.name }

func (d *DataScreen[Row]) visible(ctx context.Context) bool {
	return d.gate.allows(ctx, d.name+".view") && (d.view == nil || d.view(ctx))
}

func (d *DataScreen[Row]) bind(g gate) { d.gate = g }

func (d *DataScreen[Row]) permissions() []Permission {
	list := []Permission{{Name: d.name + ".view", Label: "View", Group: d.label}}
	for _, a := range d.actions {
		list = append(list, Permission{Name: d.name + ".action." + a.Name(), Label: a.Text, Group: d.label})
	}
	for _, a := range d.headers {
		list = append(list, Permission{Name: d.name + ".action." + a.Name(), Label: a.Text, Group: d.label})
	}
	return list
}

func (d *DataScreen[Row]) icons() []string {
	names := []string{d.icon}
	for _, c := range d.columns {
		names = append(names, c.Look.Icon)
	}
	for _, t := range d.tabs {
		names = append(names, t.Symbol)
	}
	for _, a := range d.actions {
		names = append(names, a.Symbol)
		if fields, ok := a.Form.([]Field); ok {
			names = append(names, fieldIcons(fields)...)
		}
	}
	for _, a := range d.headers {
		names = append(names, a.Symbol)
		if fields, ok := a.Form.([]Field); ok {
			names = append(names, fieldIcons(fields)...)
		}
	}
	return names
}

func (d *DataScreen[Row]) prepare() error {
	var errs []error
	if d.load == nil {
		errs = append(errs, fmt.Errorf("larakit: data screen %s needs a load function", d.name))
	}
	t := reflect.TypeFor[Row]()
	if p, err := resolveRow(t, "id"); err == nil {
		d.idPath = &p
	}
	for i := range d.columns {
		errs = append(errs, checkCustom("column "+d.columns[i].Key, d.columns[i].Comp, d.columns[i].PartName))
		errs = append(errs, d.columns[i].prepareWith(t, resolveRow))
	}
	if d.global && !slices.ContainsFunc(d.columns, func(c Column) bool { return c.CanSearch }) {
		errs = append(errs, fmt.Errorf("larakit: %s is globally searchable, so it needs a searchable column", d.name))
	}
	errs = append(errs, d.checkGroups(t))
	names := map[string]bool{}
	for _, a := range d.actions {
		if !a.Valid() || names[a.Name()] {
			errs = append(errs, fmt.Errorf("larakit: action %q of %s needs a unique name and a function", a.Name(), d.name))
		}
		names[a.Name()] = true
		errs = append(errs, looks("action", a.Name(), a.Info))
	}
	for _, a := range d.headers {
		if !a.Valid() || names[a.Name()] {
			errs = append(errs, fmt.Errorf("larakit: header action %q of %s needs a name that no other action has, and a function", a.Name(), d.name))
		}
		names[a.Name()] = true
		errs = append(errs, looks("header action", a.Name(), a.Info))
	}
	if key := strings.TrimPrefix(d.sort, "-"); key != "" && !slices.ContainsFunc(d.columns, func(c Column) bool { return c.CanSort && c.Key == key }) {
		errs = append(errs, fmt.Errorf("larakit: %s: the default sort %q is not a sortable column", d.name, key))
	}
	if len(d.sizes) == 0 {
		d.sizes = []int{cmp.Or(d.size, pageSize)}
	}
	d.size = cmp.Or(d.size, d.sizes[0])
	for _, n := range d.sizes {
		if n < 1 || n > maxPageSize {
			errs = append(errs, fmt.Errorf("larakit: %s: a page has from 1 to %d records", d.name, maxPageSize))
		}
	}
	if !slices.Contains(d.sizes, d.size) {
		errs = append(errs, fmt.Errorf("larakit: %s: PerPage does not have %d", d.name, d.size))
	}
	errs = append(errs, validateTabs(d.name, d.tabs, false, true))
	return errors.Join(errs...)
}

// checkGroups checks the groups as a resource does, finding their keys on the row.
func (d *DataScreen[Row]) checkGroups(t reflect.Type) error {
	errs := []error{d.groupDirErr}
	d.groupPaths = make(map[string]path, len(d.groups))
	for _, g := range d.groups {
		if _, taken := d.groupPaths[g.Key]; g.Key == "" || g.Label == "" || taken {
			errs = append(errs, fmt.Errorf("larakit: group %q of %s needs a unique key and a label", g.Key, d.name))
			continue
		}
		p, err := resolveRow(t, g.Key)
		if err != nil {
			errs = append(errs, fmt.Errorf("larakit: group %q of %s: %w", g.Key, d.name, err))
			continue
		}
		d.groupPaths[g.Key] = p
	}
	if d.defGroup != "" {
		if !slices.ContainsFunc(d.groups, func(g GroupBy) bool { return g.Key == d.defGroup }) {
			errs = append(errs, fmt.Errorf("larakit: %s: default group %q is not in Groups", d.name, d.defGroup))
		}
		if d.groupDir != "" && d.groupDir != "asc" && d.groupDir != "desc" {
			errs = append(errs, fmt.Errorf("larakit: %s: default group direction %q must be asc or desc", d.name, d.groupDir))
		}
	}
	return errors.Join(errs...)
}

func (d *DataScreen[Row]) check(types map[string]bool) error {
	var errs []error
	for _, c := range d.columns {
		errs = append(errs, checkType(types, columnTypes, "column", c.Type))
	}
	for _, a := range d.actions {
		errs = append(errs, checkAsk(a.Name(), a.Form, types))
	}
	for _, a := range d.headers {
		errs = append(errs, checkAsk(a.Name(), a.Form, types))
	}
	return errors.Join(errs...)
}

func (d *DataScreen[Row]) define(ctx context.Context) map[string]any {
	actions := make([]action.Info, 0, len(d.actions))
	for _, a := range d.actions {
		actions = append(actions, said(ctx, a.Info))
	}
	headers := make([]action.Info, 0, len(d.headers))
	for _, a := range d.headers {
		if d.gate.allows(ctx, d.name+".action."+a.Name()) && a.Allowed(ctx, &None{}) {
			headers = append(headers, said(ctx, a.Info))
		}
	}
	out := map[string]any{
		"name": d.name, "label": d.label, "icon": d.icon, "group": d.group,
		"canCreate": false, "view": false,
		"columns": columnsIn(ctx, d.columns),
		"fields":  []Field{}, "form": map[string]any{"fields": []Field{}, "items": []any{}, "columns": 1},
		"actions": actions, "filters": []Field{}, "bulk": []action.Info{},
		"headerActions": headers, "sort": d.sort, "perPage": d.size, "perPages": d.sizes, "table": d.look(),
	}
	if d.global {
		out["globalSearch"] = true
	}
	if len(d.tabs) > 0 {
		out["tabs"] = d.tabs
	}
	if len(d.groups) > 0 {
		out["groups"] = d.groups
		if d.defGroup != "" {
			out["defaultGroup"] = d.defGroup
			out["defaultGroupDir"] = cmp.Or(d.groupDir, "asc")
		}
	}
	return out
}

// look is how the table looks, with the grouping it opens with.
func (d *DataScreen[Row]) look() tableLook {
	look := d.table
	if len(d.groups) > 0 && d.defGroup != "" {
		look.Group, look.GroupDir = d.defGroup, cmp.Or(d.groupDir, "asc")
	}
	return look
}

// lookup finds a few rows for the panel's search, in the order load gives them. It is nil when
// the screen is not searched or the visitor may not see it.
func (d *DataScreen[Row]) lookup(r *web.Request, text string) (map[string]any, error) {
	if !d.global || !d.visible(r) {
		return nil, nil
	}
	rows, err := d.load(r)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(text)
	results := []map[string]any{}
	for i := range rows {
		if len(results) == found {
			break
		}
		if !d.matches(&rows[i], needle) {
			continue
		}
		rowID := d.rowID(&rows[i], i)
		var said []string
		for _, c := range d.columns {
			if v := c.path.read(&rows[i]); c.CanSearch && v != nil && fmt.Sprint(v) != "" {
				said = append(said, fmt.Sprint(v))
			}
		}
		if len(said) == 0 {
			said = []string{"#" + rowID}
		}
		results = append(results, map[string]any{"id": rowID, "title": said[0], "details": said[1:]})
	}
	return map[string]any{"screen": d.name, "label": d.label, "results": results}, nil
}

func (d *DataScreen[Row]) badge(context.Context) (int, error) { return 0, nil }

func (d *DataScreen[Row]) menuGroup() string { return d.group }

func (d *DataScreen[Row]) routes(route *routing.Router, prefix string) {
	base := prefix + "/api/" + d.name
	seen := func(h func(r *web.Request) *web.Response) func(r *web.Request) *web.Response {
		return func(r *web.Request) *web.Response {
			if !d.visible(r) {
				return web.Abort(403)
			}
			return h(r)
		}
	}
	route.Get(base, seen(d.index))
	route.Get(base+"/export", seen(d.export))
	actionRoutes(route, base+"/actions/{action}", seen(d.headerAct))
	actionRoutes(route, base+"/{id}/actions/{action}", seen(d.act))
}

type indexedRow[Row any] struct {
	id  string
	row Row
}

func (d *DataScreen[Row]) rowID(row *Row, idx int) string {
	if d.rowKey != nil {
		return d.rowKey(row)
	}
	if d.idPath != nil {
		if v := d.idPath.read(row); v != nil {
			if s := fmt.Sprint(v); s != "" {
				return s
			}
		}
	}
	return strconv.Itoa(idx + 1)
}

func (d *DataScreen[Row]) loadSearched(r *web.Request) ([]indexedRow[Row], *web.Response) {
	rows, err := d.load(r)
	if err != nil {
		return nil, web.Fail(err)
	}
	searchText := strings.ToLower(r.URL.Query().Get("search"))
	out := make([]indexedRow[Row], 0, len(rows))
	for i := range rows {
		if searchText != "" && !d.matches(&rows[i], searchText) {
			continue
		}
		out = append(out, indexedRow[Row]{id: d.rowID(&rows[i], i), row: rows[i]})
	}
	return out, nil
}

// matches tells whether a searchable column of row holds needle, which is in lower case.
func (d *DataScreen[Row]) matches(row *Row, needle string) bool {
	return slices.ContainsFunc(d.columns, func(c Column) bool {
		v := c.path.read(row)
		return c.CanSearch && v != nil && strings.Contains(strings.ToLower(fmt.Sprint(v)), needle)
	})
}

// sortRows puts the rows in the order of the group, as a resource does, then of the sort.
func (d *DataScreen[Row]) sortRows(rows []indexedRow[Row], q url.Values) *web.Response {
	type by struct {
		p    path
		desc bool
	}
	var order []by
	if key := cmp.Or(q.Get("group"), d.defGroup); len(d.groups) > 0 && key != "" {
		p, ok := d.groupPaths[key]
		if !ok {
			return web.Invalid("group", "There is no such group.")
		}
		dir := cmp.Or(q.Get("groupDir"), d.groupDir, "asc")
		if dir != "asc" && dir != "desc" {
			return web.Invalid("groupDir", "Direction must be asc or desc.")
		}
		order = append(order, by{p, dir == "desc"})
	}
	if sort := cmp.Or(q.Get("sort"), d.sort); sort != "" {
		key, desc := strings.CutPrefix(sort, "-")
		i := slices.IndexFunc(d.columns, func(c Column) bool { return c.CanSort && c.Key == key })
		if i < 0 {
			return web.Invalid("sort", "This column can't be sorted.")
		}
		order = append(order, by{d.columns[i].path, desc})
	}
	if len(order) == 0 {
		return nil
	}
	slices.SortStableFunc(rows, func(a, b indexedRow[Row]) int {
		for _, o := range order {
			c := compareAny(o.p.read(&a.row), o.p.read(&b.row))
			if o.desc {
				c = -c
			}
			if c != 0 {
				return c
			}
		}
		return 0
	})
	return nil
}

func (d *DataScreen[Row]) can(ctx context.Context, m *Row) map[string]any {
	names := []string{}
	for _, a := range d.actions {
		if d.gate.allows(ctx, d.name+".action."+a.Name()) && a.Allowed(ctx, m) {
			names = append(names, a.Name())
		}
	}
	return map[string]any{"update": false, "actions": names, "bulk": []string{}}
}

func (d *DataScreen[Row]) index(r *web.Request) *web.Response {
	q := r.URL.Query()
	size := d.size
	if text := q.Get("perPage"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || !slices.Contains(d.sizes, n) {
			return web.Invalid("perPage", "This is not one of the sizes.")
		}
		size = n
	}
	pageNum := 1
	if text := q.Get("page"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 {
			return web.Invalid("page", "This is not a valid page.")
		}
		pageNum = n
	}
	tab, err := resolveTab(d.tabs, q.Get("tab"))
	if err != nil {
		return web.Invalid("tab", err.Error())
	}
	searched, bad := d.loadSearched(r)
	if bad != nil {
		return bad
	}
	var tabCounts map[string]int
	if len(d.tabs) > 0 {
		tabCounts = make(map[string]int, len(d.tabs))
		for _, t := range d.tabs {
			if t.filter == nil {
				tabCounts[t.Name] = len(searched)
				continue
			}
			count := 0
			for i := range searched {
				if t.filter(r, searched[i].row) {
					count++
				}
			}
			tabCounts[t.Name] = count
		}
	}
	filtered := searched
	if tab != nil && tab.filter != nil {
		filtered = make([]indexedRow[Row], 0, len(searched))
		for i := range searched {
			if tab.filter(r, searched[i].row) {
				filtered = append(filtered, searched[i])
			}
		}
	}
	var summaries map[string]any
	if slices.ContainsFunc(d.columns, func(c Column) bool { return len(c.Summaries) > 0 }) {
		raw := make([]Row, len(filtered))
		for i := range filtered {
			raw[i] = filtered[i].row
		}
		summaries = computeRowSummaries(d.columns, raw)
	}
	if bad := d.sortRows(filtered, q); bad != nil {
		return bad
	}
	total := len(filtered)
	lastPage := max(1, (total+size-1)/size)
	start := min((pageNum-1)*size, total)
	end := min(start+size, total)
	pageRows := filtered[start:end]
	outRows := make([]map[string]any, len(pageRows))
	for i := range pageRows {
		cells := make(map[string]any, len(d.columns))
		for _, c := range d.columns {
			c.put(cells, &pageRows[i].row)
		}
		outRows[i] = map[string]any{"id": pageRows[i].id, "cells": cells, "can": d.can(r, &pageRows[i].row)}
	}
	out := map[string]any{"data": outRows, "total": total, "page": pageNum, "lastPage": lastPage}
	if len(d.tabs) > 0 {
		out["tabCounts"] = tabCounts
	}
	if len(summaries) > 0 {
		out["summaries"] = summaries
	}
	// sortRows has checked the group, which the answer names as a resource's does.
	if key := cmp.Or(q.Get("group"), d.defGroup); len(d.groups) > 0 && key != "" {
		out["group"] = map[string]any{"key": key, "dir": cmp.Or(q.Get("groupDir"), d.groupDir, "asc")}
	}
	return web.JSON(out)
}

func (d *DataScreen[Row]) export(r *web.Request) *web.Response {
	if !d.table.Exportable {
		return web.Abort(404)
	}
	q := r.URL.Query()
	tab, err := resolveTab(d.tabs, q.Get("tab"))
	if err != nil {
		return web.Invalid("tab", err.Error())
	}
	searched, bad := d.loadSearched(r)
	if bad != nil {
		return bad
	}
	filtered := searched
	if tab != nil && tab.filter != nil {
		filtered = make([]indexedRow[Row], 0, len(searched))
		for i := range searched {
			if tab.filter(r, searched[i].row) {
				filtered = append(filtered, searched[i])
			}
		}
	}
	if rawIDs := strings.TrimSpace(q.Get("ids")); rawIDs != "" {
		want := map[string]bool{}
		for part := range strings.SplitSeq(rawIDs, ",") {
			if part = strings.TrimSpace(part); part != "" {
				want[part] = true
			}
		}
		if len(want) > bulkLimit {
			return web.Invalid("ids", "These are more than 5000 records. Filter them first.")
		}
		if len(want) > 0 {
			filtered = slices.DeleteFunc(filtered, func(item indexedRow[Row]) bool { return !want[item.id] })
		}
	}
	if len(filtered) > bulkLimit {
		return web.Invalid("ids", "These are more than 5000 records. Filter them first.")
	}
	if bad := d.sortRows(filtered, q); bad != nil {
		return bad
	}
	items := make([]Row, len(filtered))
	for i := range filtered {
		items[i] = filtered[i].row
	}
	cols := columnsIn(r, exportColumns(d.columns, cmp.Or(q.Get("columns"), q.Get("shown"))))
	return web.StreamDownload(d.name+".csv", func(w io.Writer) error {
		return writeCSV(w, cols, items)
	}).WithHeader("Content-Type", "text/csv; charset=utf-8")
}

func (d *DataScreen[Row]) headerAct(r *web.Request) *web.Response {
	return execAction(r, d.headers, d.gate, d.name+".action", &None{})
}

func (d *DataScreen[Row]) act(r *web.Request) *web.Response {
	rows, err := d.load(r)
	if err != nil {
		return web.Fail(err)
	}
	targetID := r.PathValue("id")
	for i := range rows {
		if d.rowID(&rows[i], i) == targetID {
			return execAction(r, d.actions, d.gate, d.name+".action", &rows[i])
		}
	}
	return web.Abort(404)
}
