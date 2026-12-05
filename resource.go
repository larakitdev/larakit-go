package larakit

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/larakitdev/larakit-go/action"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

const (
	pageSize    = 25
	maxPageSize = 500
)

var (
	columnTypes = []string{"text", "badge", "boolean", "image", "color"}
	widgetTypes = []string{"stats", "bar", "line", "column", "doughnut", "list"}
)

// Column is one table column.
type Column struct {
	Key       string         `json:"key"`
	Label     string         `json:"label"`
	Type      string         `json:"type"`
	CanSort   bool           `json:"sortable"`
	CanSearch bool           `json:"searchable"`
	Settings  map[string]any `json:"props,omitempty"`
	Look      Look           `json:"look,omitzero"`
	path      path
	place     place
	below     string
	under     path
}

// Text shows a column, such as "title" or "user.name".
func Text(key, label string) Column { return Column{Key: key, Label: label, Type: "text"} }

// Badge shows a column as a badge.
func Badge(key, label string) Column { return Column{Key: key, Label: label, Type: "badge"} }

// Custom shows a column with a plugin's component. kind is "plugin/name".
func Custom(kind, key, label string) Column { return Column{Key: key, Label: label, Type: kind} }

// Props sets what the component gets besides the value.
func (c Column) Props(props map[string]any) Column { c.Settings = props; return c }

// Sortable lets users sort by the column.
func (c Column) Sortable() Column { c.CanSort = true; return c }

// Searchable includes the column in search.
func (c Column) Searchable() Column { c.CanSearch = true; return c }

// Resource is a screen for one model.
type Resource[T any] struct {
	name, label string
	icon, group string
	columns     []Column
	fields      []Field
	actions     []action.Action[T]
	headers     []action.Action[None]
	with        []string
	read        func(r *web.Request) (func(m *T), error)
	update      func(ctx context.Context, m *T) bool
	create      func(ctx context.Context) bool
	view        func(ctx context.Context) bool
	viewRecord  func(ctx context.Context, m *T) bool
	gate        gate
	query       func(ctx context.Context, q *model.Builder[T]) *model.Builder[T]
	filters     []Filter[T]
	bulkActions []action.Bulk[T]
	sort        string
	sizes       []int
	size        int
	table       tableLook
	viewable    bool
	global      bool
	deletable   bool
	mayDelete   func(ctx context.Context, m *T) bool
	items       []Item
	formColumns int
	formWidth   string
	count       func(ctx context.Context) (int, error)
	pages       []*Page
}

// tableLook is how the table looks.
type tableLook struct {
	Striped     bool    `json:"striped,omitzero"`
	IconActions bool    `json:"iconActions,omitzero"`
	TextButtons bool    `json:"textButtons,omitzero"`
	Poll        int     `json:"poll,omitzero"`
	Empty       string  `json:"empty,omitzero"`
	Description string  `json:"emptyDescription,omitzero"`
	View        *Button `json:"viewButton,omitempty"`
	Edit        *Button `json:"editButton,omitempty"`
}

// Button changes a row's View or Edit button. Fields left empty keep what it has.
type Button struct {
	Label string `json:"label,omitempty"`
	Icon  string `json:"icon,omitempty"`
	// Color is the color of the icon and text: gray, primary, info, success, warning or danger.
	Color string `json:"color,omitempty"`
	// IconOnly shows only the icon, with the label as its tooltip.
	IconOnly bool `json:"iconOnly,omitzero"`
	// NoIcon shows only the label.
	NoIcon bool `json:"noIcon,omitzero"`
	// InMenu puts the button in the row's ⋮ menu.
	InMenu bool `json:"inMenu,omitzero"`
}

func (b Button) check(name string) error {
	if b.Color != "" && !slices.Contains(tones, b.Color) {
		return fmt.Errorf("larakit: the %s button has no color %q", name, b.Color)
	}
	if b.IconOnly && b.NoIcon {
		return fmt.Errorf("larakit: the %s button can't be both an icon only and have no icon", name)
	}
	return nil
}

// looks checks how an action's button looks.
func looks(kind, name string, i action.Info) error {
	if i.Tone != "" && !slices.Contains(tones, i.Tone) {
		return fmt.Errorf("larakit: %s %q has no color %q", kind, name, i.Tone)
	}
	if i.Bare && i.Symbol == "" {
		return fmt.Errorf("larakit: %s %q shows only its icon, so it needs one", kind, name)
	}
	return nil
}

// For starts a resource. name is its URL segment.
func For[T any](name, label string) *Resource[T] {
	return &Resource[T]{name: name, label: label}
}

// Columns sets the table. Relationships in keys are loaded up front.
func (s *Resource[T]) Columns(c ...Column) *Resource[T] { s.columns = c; return s }

// Actions sets what users can do to one record.
func (s *Resource[T]) Actions(a ...action.Action[T]) *Resource[T] { s.actions = a; return s }

// BulkActions sets what users can do to several records at once.
func (s *Resource[T]) BulkActions(a ...action.Bulk[T]) *Resource[T] { s.bulkActions = a; return s }

// Filters sets how users can narrow the table down.
func (s *Resource[T]) Filters(f ...Filter[T]) *Resource[T] { s.filters = f; return s }

// Query limits which records the screen can reach at all: to list, edit, and run actions on.
func (s *Resource[T]) Query(query func(ctx context.Context, q *model.Builder[T]) *model.Builder[T]) *Resource[T] {
	s.query = query
	return s
}

// DefaultSort is a sortable column, with "-" in front for descending.
func (s *Resource[T]) DefaultSort(key string) *Resource[T] { s.sort = key; return s }

// PerPage lets users choose how many records a page has. It starts with the first.
func (s *Resource[T]) PerPage(sizes ...int) *Resource[T] { s.sizes = sizes; return s }

// DefaultPerPage is how many records a page has at first.
func (s *Resource[T]) DefaultPerPage(size int) *Resource[T] { s.size = size; return s }

// Viewable gives every row a button that shows the record in its form, read only.
// Visitors who may change it can go on to edit it.
func (s *Resource[T]) Viewable() *Resource[T] { s.viewable = true; return s }

// GloballySearchable lets the panel's search box find the screen's records, by its searchable
// columns. The first of them is the result's title, the others are below it.
func (s *Resource[T]) GloballySearchable() *Resource[T] { s.global = true; return s }

// Striped gives every second row a background.
func (s *Resource[T]) Striped() *Resource[T] { s.table.Striped = true; return s }

// Icon is the screen's picture in the menu.
func (s *Resource[T]) Icon(name string) *Resource[T] { s.icon = name; return s }

// NavigationBadge shows a number next to the screen in the menu, such as the posts that wait for
// review. The menu reads it when the panel opens and again on every new page. A 0 shows nothing.
func (s *Resource[T]) NavigationBadge(count func(ctx context.Context) (int, error)) *Resource[T] {
	s.count = count
	return s
}

func (s *Resource[T]) badge(ctx context.Context) (int, error) {
	if s.count == nil || !s.visible(ctx) {
		return 0, nil
	}
	return s.count(ctx)
}

// Group puts the screen below a heading in the menu.
func (s *Resource[T]) Group(heading string) *Resource[T] { s.group = heading; return s }

// IconActions shows the buttons of a row as icons only. A button without an icon keeps its text.
func (s *Resource[T]) IconActions() *Resource[T] { s.table.IconActions = true; return s }

// TextButtons writes out the filter and column buttons, which are icons otherwise.
func (s *Resource[T]) TextButtons() *Resource[T] { s.table.TextButtons = true; return s }

// ViewButton changes the View button of each row, such as its color or whether it is in the ⋮ menu.
func (s *Resource[T]) ViewButton(b Button) *Resource[T] { s.table.View = &b; return s }

// EditButton changes the Edit button of each row, such as its color or whether it is in the ⋮ menu.
func (s *Resource[T]) EditButton(b Button) *Resource[T] { s.table.Edit = &b; return s }

// icons are the names of the icons that the screen uses.
func (s *Resource[T]) icons() []string {
	names := []string{s.icon}
	for _, a := range s.actions {
		names = append(names, a.Symbol)
	}
	for _, a := range s.bulkActions {
		names = append(names, a.Symbol)
	}
	for _, a := range s.headers {
		names = append(names, a.Symbol)
	}
	for _, b := range []*Button{s.table.View, s.table.Edit} {
		if b != nil {
			names = append(names, b.Icon)
		}
	}
	for _, p := range s.pages {
		if p != nil {
			names = append(names, p.icons()...)
		}
	}
	return names
}

// Poll loads the table again every so often. The smallest interval is one second.
func (s *Resource[T]) Poll(every time.Duration) *Resource[T] {
	s.table.Poll = max(1, int(every.Seconds()))
	return s
}

// Empty sets what an empty table says.
func (s *Resource[T]) Empty(heading, description string) *Resource[T] {
	s.table.Empty, s.table.Description = heading, description
	return s
}

// scope starts every query of the screen.
func (s *Resource[T]) scope(ctx context.Context) *model.Builder[T] {
	q := model.Query[T]()
	if s.query != nil {
		q = s.query(ctx, q)
	}
	return q
}

// start also loads the relationships that the columns show.
func (s *Resource[T]) start(ctx context.Context) *model.Builder[T] {
	q := s.scope(ctx)
	if len(s.with) > 0 {
		q = q.With(s.with...)
	}
	return q
}

// Form sets the form. In is validated by its Rules, then fill copies it to the
// model. Without Form the resource is read-only.
func (s *Resource[T]) Form[In any](fill func(in In, m *T), items ...Item) *Resource[T] {
	s.items = items
	s.fields, _ = layout(items)
	fields := s.fields
	s.read = func(r *web.Request) (func(m *T), error) {
		cleanRichInput(r, fields)
		in, err := r.Validate[In]()
		return func(m *T) { fill(in, m) }, err
	}
	return s
}

// AllowCreate decides who may create. The default is everyone in the panel.
func (s *Resource[T]) AllowCreate(f func(ctx context.Context) bool) *Resource[T] {
	s.create = f
	return s
}

// AllowUpdate decides who may update a record. The default is everyone in the panel.
func (s *Resource[T]) AllowUpdate(f func(ctx context.Context, m *T) bool) *Resource[T] {
	s.update = f
	return s
}

// AllowView decides who may see the screen at all. The default is everyone in the panel.
// A visitor who may not is shown no menu entry, and every address of the screen refuses them.
func (s *Resource[T]) AllowView(f func(ctx context.Context) bool) *Resource[T] {
	s.view = f
	return s
}

// AllowViewRecord decides who may see a record. The default is everyone who sees the screen.
// A record they may not see is left out of the table and is not found when opened.
// It runs page by page: to keep records out of counts and pages too, use [Resource.Query].
func (s *Resource[T]) AllowViewRecord(f func(ctx context.Context, m *T) bool) *Resource[T] {
	s.viewRecord = f
	return s
}

func (s *Resource[T]) visible(ctx context.Context) bool {
	return s.gate.allows(ctx, s.name+".view") && (s.view == nil || s.view(ctx))
}

func (s *Resource[T]) bind(g gate) { s.gate = g; s.bindPages(g) }

// bulkPermission is the permission of a bulk action. One that has a single action of the
// same name, such as delete, shares its permission.
func (s *Resource[T]) bulkPermission(name string) string {
	if slices.ContainsFunc(s.actions, func(a action.Action[T]) bool { return a.Name() == name }) {
		return s.name + ".action." + name
	}
	return s.name + ".bulk." + name
}

func (s *Resource[T]) permissions() []Permission {
	s.addDelete()
	list := []Permission{{Name: s.name + ".view", Label: "View", Group: s.label}}
	if s.read != nil {
		list = append(list, Permission{Name: s.name + ".create", Label: "Create", Group: s.label}, Permission{Name: s.name + ".update", Label: "Update", Group: s.label})
	}
	for _, a := range s.actions {
		list = append(list, Permission{Name: s.name + ".action." + a.Name(), Label: a.Text, Group: s.label})
	}
	for _, a := range s.headers {
		list = append(list, Permission{Name: s.name + ".action." + a.Name(), Label: a.Text, Group: s.label})
	}
	for _, a := range s.bulkActions {
		if name := s.bulkPermission(a.Name()); !slices.ContainsFunc(list, func(p Permission) bool { return p.Name == name }) {
			list = append(list, Permission{Name: name, Label: a.Text, Group: s.label})
		}
	}
	return append(list, s.bindPages(s.gate)...)
}

func (s *Resource[T]) canViewRecord(ctx context.Context, m *T) bool {
	return s.viewRecord == nil || s.viewRecord(ctx, m)
}

// found reads the record of the address, as long as the visitor may see it.
func (s *Resource[T]) found(r *web.Request) (T, error) {
	q := s.scope(r)
	m, err := q.FromRoute(r, "id")
	if err == nil && !s.canViewRecord(r, &m) {
		var none T
		return none, web.Errorf(404, "")
	}
	return m, err
}

func (s *Resource[T]) canCreate(ctx context.Context) bool {
	return s.read != nil && s.gate.allows(ctx, s.name+".create") && (s.create == nil || s.create(ctx))
}

func (s *Resource[T]) canUpdate(ctx context.Context, m *T) bool {
	return s.read != nil && s.gate.allows(ctx, s.name+".update") && (s.update == nil || s.update(ctx, m))
}

func (s *Resource[T]) prepare() error {
	s.addDelete()
	t := reflect.TypeFor[T]()
	var errs []error
	seen := map[string]bool{}
	for i := range s.columns {
		c := &s.columns[i]
		err := c.prepare(t)
		errs = append(errs, err)
		if err != nil {
			continue
		}
		if c.CanSort || c.CanSearch {
			c.place, err = locate(t, c.Key)
			if err == nil && c.CanSearch && !c.place.text {
				err = fmt.Errorf("larakit: %q is not text, so it can't be searched", c.Key)
			}
			errs = append(errs, err)
		}
		for _, rel := range c.relations() {
			if !seen[rel] {
				seen[rel] = true
				s.with = append(s.with, rel)
			}
		}
	}
	for i := range s.fields {
		var err error
		// A password is never read, so it needs no column of its own.
		// A password is never read, and roles are kept with the roles.
		if !s.fields[i].secret() && !s.fields[i].forRoles {
			s.fields[i].path, err = resolve(t, s.fields[i].Key)
		}
		errs = append(errs, err, s.fields[i].checkChoices(), s.fields[i].checkLinked(t))
	}
	errs = append(errs, s.checkForm())
	if s.global && !slices.ContainsFunc(s.columns, func(c Column) bool { return c.CanSearch }) {
		errs = append(errs, fmt.Errorf("larakit: %s is globally searchable, so it needs a searchable column", s.name))
	}
	if s.viewable && len(s.fields) == 0 {
		errs = append(errs, fmt.Errorf("larakit: %s is viewable, so it needs a form", s.name))
	}
	names := map[string]bool{}
	for _, a := range s.actions {
		if !a.Valid() || names[a.Name()] {
			errs = append(errs, fmt.Errorf("larakit: action %q of %s needs a unique name and a function", a.Name(), s.name))
		}
		names[a.Name()] = true
		errs = append(errs, looks("action", a.Name(), a.Info))
	}
	for _, a := range s.headers {
		if !a.Valid() || names[a.Name()] {
			errs = append(errs, fmt.Errorf("larakit: header action %q of %s needs a name that no other action has, and a function", a.Name(), s.name))
		}
		names[a.Name()] = true
		errs = append(errs, looks("header action", a.Name(), a.Info))
	}
	clear(names)
	for _, a := range s.bulkActions {
		if !a.Valid() || names[a.Name()] {
			errs = append(errs, fmt.Errorf("larakit: bulk action %q of %s needs a unique name and a function", a.Name(), s.name))
		}
		names[a.Name()] = true
		errs = append(errs, looks("bulk action", a.Name(), a.Info))
	}
	if s.table.View != nil {
		errs = append(errs, s.table.View.check("view"))
	}
	if s.table.Edit != nil {
		errs = append(errs, s.table.Edit.check("edit"))
	}
	clear(names)
	for i := range s.filters {
		f := &s.filters[i]
		errs = append(errs, f.prepare())
		if names[f.field.Key] {
			errs = append(errs, fmt.Errorf("larakit: %s has two filters named %s", s.name, f.field.Key))
		}
		names[f.field.Key] = true
	}
	if key := strings.TrimPrefix(s.sort, "-"); key != "" && !slices.ContainsFunc(s.columns, func(c Column) bool { return c.CanSort && c.Key == key }) {
		errs = append(errs, fmt.Errorf("larakit: %s: the default sort %q is not a sortable column", s.name, key))
	}
	if len(s.sizes) == 0 {
		s.sizes = []int{cmp.Or(s.size, pageSize)}
	}
	s.size = cmp.Or(s.size, s.sizes[0])
	for _, n := range s.sizes {
		if n < 1 || n > maxPageSize {
			errs = append(errs, fmt.Errorf("larakit: %s: a page has from 1 to %d records", s.name, maxPageSize))
		}
	}
	if !slices.Contains(s.sizes, s.size) {
		errs = append(errs, fmt.Errorf("larakit: %s: PerPage does not have %d", s.name, s.size))
	}
	return errors.Join(errs...)
}

func (s *Resource[T]) check(types map[string]bool) error {
	errs := []error{s.checkPages(types)}
	for _, c := range s.columns {
		errs = append(errs, checkType(types, columnTypes, "column", c.Type))
	}
	for _, a := range s.actions {
		errs = append(errs, checkAsk(a.Name(), a.Form, types))
	}
	for _, a := range s.headers {
		errs = append(errs, checkAsk(a.Name(), a.Form, types))
	}
	for _, f := range s.fields {
		errs = append(errs, checkType(types, fieldTypes, "field", f.Type))
		if f.forRoles && !types[rolesFieldType] {
			errs = append(errs, fmt.Errorf("larakit: %s: the roles field needs Roles with Screen", s.name))
		}
		if n := f.Choosing.New; n != nil {
			for _, f := range n.Fields {
				errs = append(errs, checkType(types, fieldTypes, "field", f.Type))
			}
		}
	}
	return errors.Join(errs...)
}

func (s *Resource[T]) define(ctx context.Context) map[string]any {
	actions := make([]action.Info, 0, len(s.actions))
	for _, a := range s.actions {
		actions = append(actions, said(ctx, a.Info))
	}
	bulk := make([]action.Info, 0, len(s.bulkActions))
	for _, a := range s.bulkActions {
		bulk = append(bulk, said(ctx, a.Info))
	}
	filters := make([]Field, 0, len(s.filters))
	for _, f := range s.filters {
		field := f.field
		field.Options = slices.Clone(field.Options)
		for i := range field.Options {
			field.Options[i].Label = word(ctx, field.Options[i].Label)
		}
		filters = append(filters, field)
	}
	out := map[string]any{
		"name": s.name, "label": s.label, "icon": s.icon, "group": s.group, "canCreate": s.canCreate(ctx), "view": s.viewable,
		"columns": append([]Column{}, s.columns...), "fields": s.formFields(ctx), "form": s.formLayout(), "actions": actions,
		"filters": filters, "bulk": bulk, "headerActions": s.headerInfo(ctx), "sort": s.sort, "perPage": s.size, "perPages": s.sizes, "table": s.table,
	}
	if s.global {
		out["globalSearch"] = true
	}
	if s.count != nil {
		out["badge"] = true
	}
	if len(s.pages) > 0 {
		out["pages"] = s.definePages(ctx)
	}
	return out
}

func (s *Resource[T]) can(ctx context.Context, m *T) map[string]any {
	names := []string{}
	for _, a := range s.actions {
		if s.gate.allows(ctx, s.name+".action."+a.Name()) && a.Allowed(ctx, m) {
			names = append(names, a.Name())
		}
	}
	bulk := []string{}
	for _, a := range s.bulkActions {
		if s.gate.allows(ctx, s.bulkPermission(a.Name())) && a.Allowed(ctx, m) {
			bulk = append(bulk, a.Name())
		}
	}
	return map[string]any{"update": s.canUpdate(ctx, m), "actions": names, "bulk": bulk}
}

func id[T any](m *T) string { return fmt.Sprint(model.Keys([]T{*m})[0]) }

// found is how many records of a screen the panel's search shows.
const found = 5

// lookup finds a few records for the panel's search, newest first. It is nil when the screen is
// not searched or the visitor may not see it.
func (s *Resource[T]) lookup(r *web.Request, text string) (map[string]any, error) {
	if !s.global || !s.visible(r) {
		return nil, nil
	}
	pattern, dialect := like(text), db.From(r).Dialect()
	b := s.start(r).WhereGroup(func(g *model.Builder[T]) *model.Builder[T] {
		for _, c := range s.columns {
			if c.CanSearch {
				g = search(g, c.place, dialect, pattern)
			}
		}
		return g
	})
	items, err := b.OrderByDesc(s.keyColumn()).Limit(found).Get(r)
	if err != nil {
		return nil, err
	}
	results := make([]map[string]any, 0, len(items))
	for i := range items {
		m := &items[i]
		if !s.canViewRecord(r, m) {
			continue
		}
		cells := map[string]any{}
		var said []string
		for _, c := range s.columns {
			if c.CanSearch {
				c.put(cells, m)
				if v := cells[c.Key]; v != nil && fmt.Sprint(v) != "" {
					said = append(said, fmt.Sprint(v))
				}
			}
		}
		if len(said) == 0 {
			said = []string{"#" + id(m)}
		}
		results = append(results, map[string]any{"id": id(m), "title": said[0], "details": said[1:]})
	}
	return map[string]any{"screen": s.name, "label": s.label, "results": results}, nil
}

func (s *Resource[T]) index(r *web.Request) *web.Response {
	q := r.URL.Query()
	size := s.size
	if text := q.Get("perPage"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || !slices.Contains(s.sizes, n) {
			return web.Invalid("perPage", say(r, "server.notSize"))
		}
		size = n
	}
	b, bad := s.narrow(r, r, s.start(r))
	if bad != nil {
		return bad
	}
	desc := false
	if sort := cmp.Or(q.Get("sort"), s.sort); sort != "" {
		var key string
		key, desc = strings.CutPrefix(sort, "-")
		i := slices.IndexFunc(s.columns, func(c Column) bool { return c.CanSort && c.Key == key })
		if i < 0 {
			return web.Invalid("sort", say(r, "server.notSortable"))
		}
		b = order(b, s.columns[i].place, desc)
	}
	// The key makes the order, and so the pages, stable. It goes the same way, so one index serves both.
	if desc {
		b = b.OrderByDesc(s.keyColumn())
	} else {
		b = b.OrderBy(s.keyColumn())
	}
	page, err := b.Paginate(r, r.Page(size))
	if err != nil {
		return web.Fail(err)
	}
	rows := make([]map[string]any, 0, size)
	items := page.Items()
	for i := range items {
		m := &items[i]
		if !s.canViewRecord(r, m) {
			continue
		}
		cells := make(map[string]any, len(s.columns))
		for _, c := range s.columns {
			c.put(cells, m)
		}
		rows = append(rows, map[string]any{"id": id(m), "cells": cells, "can": s.can(r, m)})
	}
	return web.JSON(map[string]any{"data": rows, "total": page.Total(), "page": page.CurrentPage(), "lastPage": page.LastPage()})
}

func (s *Resource[T]) show(r *web.Request) *web.Response {
	m, err := s.found(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := s.loadLinks(r, &m); err != nil {
		return web.Fail(err)
	}
	version, values, err := s.state(r, &m)
	if err != nil {
		return web.Fail(err)
	}
	// The cells show it as the table does, such as on a view page.
	cells := make(map[string]any, len(s.columns))
	if len(s.with) > 0 {
		shown, err := s.start(r).FromRoute(r, "id")
		if err != nil {
			return web.Fail(err)
		}
		m = shown
	}
	for _, c := range s.columns {
		c.put(cells, &m)
	}
	return web.JSON(map[string]any{"id": id(&m), "version": version, "values": values, "cells": cells, "can": s.can(r, &m)})
}

func (s *Resource[T]) store(r *web.Request) *web.Response {
	if !s.canCreate(r) {
		return web.Abort(403)
	}
	var m T
	if bad := s.checkFiles(r, nil); bad != nil {
		return bad
	}
	fields := s.guarded(r, Create)
	own, err := guard(r, fields, starts(fields), s.fields)
	if err != nil {
		return web.Fail(err)
	}
	fill, err := s.read(own)
	if err != nil {
		return web.Fail(err)
	}
	fill(&m)
	if err := db.Transaction(r, func(ctx context.Context) error {
		if err := model.Create(ctx, &m); err != nil {
			return err
		}
		if err := s.saveLinks(ctx, &m); err != nil {
			return err
		}
		return s.saveRoles(ctx, own, id(&m))
	}); err != nil {
		return web.Fail(err)
	}
	return web.Created(map[string]any{"id": id(&m)})
}

func (s *Resource[T]) edit(r *web.Request) *web.Response {
	m, err := s.found(r)
	if err != nil {
		return web.Fail(err)
	}
	if !s.canUpdate(r, &m) {
		return web.Abort(403)
	}
	had := r.Header.Get("X-Larakit-Version")
	if had == "" {
		return web.Abort(428)
	}
	if bad := s.checkFiles(r, &m); bad != nil {
		return bad
	}
	fields := s.guarded(r, Edit)
	if len(fields) > 0 {
		if err := s.loadLinks(r, &m); err != nil {
			return web.Fail(err)
		}
	}
	kept, before, err := held(r, fields, &m, id(&m))
	if err != nil {
		return web.Fail(err)
	}
	own, err := guard(r, fields, kept, s.fields)
	if err != nil {
		return web.Fail(err)
	}
	// Validation reads the body, so it must not run while the row is locked.
	fill, err := s.read(own)
	if err != nil {
		return web.Fail(err)
	}
	var now string
	var values map[string]any
	stale := false
	key := m
	// The lock keeps other writers out between the check and the write.
	err = db.Transaction(r, func(ctx context.Context) error {
		m, err := s.scope(ctx).LockForUpdate().Find(ctx, model.Keys([]T{key})[0])
		if err != nil {
			return err
		}
		if !s.canViewRecord(ctx, &m) {
			return web.Errorf(404, "")
		}
		if !s.canUpdate(ctx, &m) {
			return web.Errorf(403, "")
		}
		if err := s.loadLinks(ctx, &m); err != nil {
			return err
		}
		_, after, err := held(ctx, fields, &m, id(&m))
		if err != nil {
			return err
		}
		now, values, err = s.state(ctx, &m)
		// The kept values are written back, so they must still be the same.
		if stale = now != had || after != before; err != nil || stale {
			return err
		}
		files := s.stored(&m)
		fill(&m)
		if err := model.Save(ctx, &m); err != nil {
			return err
		}
		if err := s.saveLinks(ctx, &m); err != nil {
			return err
		}
		if err := s.saveRoles(ctx, own, id(&m)); err != nil {
			return err
		}
		// Files the record let go of are deleted once the change is saved.
		return db.AfterCommit(ctx, func(ctx context.Context) error { s.letGo(ctx, files, &m); return nil })
	})
	if err != nil {
		return web.Fail(err)
	}
	if stale {
		return web.JSON(map[string]any{"message": say(r, "server.changed"), "version": now, "values": values}).WithStatus(409)
	}
	return web.JSON(map[string]any{"id": id(&m)})
}

// state reads the form values that this visitor sees, and a version that changes with them.
func (s *Resource[T]) state(ctx context.Context, m *T) (string, map[string]any, error) {
	values := make(map[string]any, len(s.fields))
	for _, f := range s.fields {
		if f.forRoles && f.seen(ctx, Edit) {
			roles, err := RolesOf(ctx, id(m))
			if err != nil {
				return "", nil, err
			}
			values[f.Key] = roles
		} else if f.seen(ctx, Edit) && !f.secret() {
			values[f.Key] = f.value(m)
		}
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw)), values, nil
}

func (s *Resource[T]) act(r *web.Request) *web.Response {
	m, err := s.found(r)
	if err != nil {
		return web.Fail(err)
	}
	name := r.PathValue("action")
	if !s.gate.allows(r, s.name+".action."+name) && slices.ContainsFunc(s.actions, func(a action.Action[T]) bool { return a.Name() == name }) {
		return web.Abort(403)
	}
	msg, err := action.Execute(r, s.actions, name, &m)
	switch {
	case errors.Is(err, action.ErrNotFound):
		return web.Abort(404)
	case errors.Is(err, action.ErrForbidden):
		return web.Abort(403)
	case err != nil:
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"message": msg})
}

func (s *Resource[T]) routes(route *routing.Router, prefix string) {
	base := prefix + "/api/" + s.name
	// Every address of the screen is closed to those who may not see it.
	seen := func(h func(r *web.Request) *web.Response) func(r *web.Request) *web.Response {
		return func(r *web.Request) *web.Response {
			if !s.visible(r) {
				return web.Abort(403)
			}
			return h(r)
		}
	}
	route.Get(base, seen(s.index))
	route.Post(base, seen(s.store))
	route.Get(base+"/filters/{filter}", seen(s.filterChoices))
	route.Post(base+"/bulk/{action}", seen(s.bulk))
	route.Post(base+"/actions/{action}", seen(s.headerAct))
	route.Post(base+"/uploads/{field}", seen(s.upload))
	route.Get(base+"/files/{field}", seen(s.file))
	route.Get(base+"/options/{field}", seen(s.choose))
	route.Post(base+"/options/{field}", seen(s.addChoice))
	route.Get(base+"/{id}", seen(s.show))
	route.Put(base+"/{id}", seen(s.edit))
	route.Post(base+"/{id}/actions/{action}", seen(s.act))
	for _, p := range s.pages {
		at := base + "/{id}/pages/" + p.name
		route.Get(at+"/widgets/{widget}", seen(s.onRecord(p, (*Page).widget)))
		route.Post(at+"/actions/{action}", seen(s.onRecord(p, (*Page).act)))
	}
}

func (s *Resource[T]) key() string { return s.name }
