package larakit

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// found is how many records of a screen the panel's search shows.
const found = 5

// found reads the record of the address, as long as the visitor may see it.
func (s *Resource[T]) found(r *web.Request) (T, error) {
	q := s.scope(r)
	m, err := q.FromRoute(r, routeIDParam(r))
	if err == nil && !s.canViewRecord(r, &m) {
		var none T
		return none, web.Errorf(404, "")
	}
	return m, err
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
	out := map[string]any{"update": s.canUpdate(ctx, m), "actions": names, "bulk": bulk}
	if len(s.cellAllows) > 0 {
		editCols := make(map[string]bool)
		for _, c := range s.columns {
			if c.Edit != nil {
				editCols[c.Key] = s.canEditCell(ctx, m, c.Key)
			}
		}
		out["editColumns"] = editCols
	}
	return out
}

func id[T any](m *T) string { return fmt.Sprint(model.Keys([]T{*m})[0]) }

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
	tab, err := resolveTab(s.tabs, q.Get("tab"))
	if err != nil {
		return web.Invalid("tab", err.Error())
	}
	b, bad := s.narrow(r, r, s.start(r))
	if bad != nil {
		return bad
	}
	var tabCounts map[string]int
	var aggBase *model.Builder[T]
	if len(s.tabs) > 0 || slices.ContainsFunc(s.columns, func(c Column) bool { return len(c.Summaries) > 0 }) {
		aggBase, bad = s.narrow(r, r, s.scope(r))
		if bad != nil {
			return bad
		}
	}
	if len(s.tabs) > 0 {
		tabCounts = make(map[string]int, len(s.tabs))
		for _, t := range s.tabs {
			tq := aggBase
			if t.query != nil {
				tq = t.query(r, tq)
			}
			n, err := tq.Count(r)
			if err != nil {
				return web.Fail(err)
			}
			tabCounts[t.Name] = n
		}
	}
	if tab != nil && tab.query != nil {
		b = tab.query(r, b)
		if aggBase != nil {
			aggBase = tab.query(r, aggBase)
		}
	}
	var summaries map[string]any
	if aggBase != nil {
		summaries, err = computeSummaries(r, s.columns, aggBase, s.keyColumn())
		if err != nil {
			return web.Fail(err)
		}
	}
	b, bad = s.applyGroupOrder(q.Get("group"), q.Get("groupDir"), b)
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
	out := map[string]any{"data": rows, "total": page.Total(), "page": page.CurrentPage(), "lastPage": page.LastPage()}
	if len(s.tabs) > 0 {
		out["tabCounts"] = tabCounts
	}
	if len(summaries) > 0 {
		out["summaries"] = summaries
	}
	return web.JSON(out)
}

func (s *Resource[T]) show(r *web.Request) *web.Response {
	_, res := s.shown(r)
	return res
}

// shown is show's answer and the record itself, a *T, which is nil when the answer is a failure.
func (s *Resource[T]) shown(r *web.Request) (any, *web.Response) {
	m, err := s.start(r).FromRoute(r, routeIDParam(r))
	if err != nil {
		return nil, web.Fail(err)
	}
	if !s.canViewRecord(r, &m) {
		return nil, web.Abort(404)
	}
	if err := s.loadLinks(r, &m); err != nil {
		return nil, web.Fail(err)
	}
	version, values, err := s.state(r, &m)
	if err != nil {
		return nil, web.Fail(err)
	}
	// The cells show it as the table does, such as on a view page.
	cells := make(map[string]any, len(s.columns))
	for _, c := range s.columns {
		c.put(cells, &m)
	}
	out := map[string]any{"id": id(&m), "version": version, "values": values, "cells": cells, "can": s.can(r, &m)}
	if s.infolist != nil {
		out["infolist"] = s.infolist.values(r, &m)
	}
	return &m, web.JSON(out)
}

func (s *Resource[T]) store(r *web.Request) *web.Response {
	if s.noCreate {
		// A resource that never creates has no create address.
		return web.Abort(404)
	}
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
	fill, err := s.read(own, knows(r, fields, nil))
	if err != nil {
		return web.Fail(err)
	}
	fill(&m)
	if hook, ok := r.Context().Value(storeHookKey[T]{res: s}).(func(*T)); ok && hook != nil {
		hook(&m)
	}
	if err := db.Transaction(r, func(ctx context.Context) error {
		if err := model.Create(ctx, &m); err != nil {
			return err
		}
		if err := s.saveLinks(ctx, &m); err != nil {
			return err
		}
		return s.saveRoles(ctx, own, id(&m))
	}); err != nil {
		return s.fail(r, Create, err)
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
	fill, err := s.read(own, knows(r, fields, func() (map[string]any, error) { return s.chosenNow(r, m) }))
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
		if hook, ok := ctx.Value(storeHookKey[T]{res: s}).(func(*T)); ok && hook != nil {
			hook(&m)
		}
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
		return s.fail(r, Edit, err)
	}
	if stale {
		return web.JSON(map[string]any{"message": say(r, "server.changed"), "version": now, "values": values}).WithStatus(409)
	}
	return web.JSON(map[string]any{"id": id(&m)})
}

// chosenNow are the values of the record's fields that have choices, and of its repeaters.
func (s *Resource[T]) chosenNow(ctx context.Context, m T) (map[string]any, error) {
	if err := s.loadLinks(ctx, &m); err != nil {
		return nil, err
	}
	values := map[string]any{}
	for _, f := range s.fields {
		if f.chooses() || f.Type == "repeater" {
			values[f.Key] = f.value(&m)
		}
	}
	return values, nil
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
	return execAction(r, s.actions, s.gate, s.name+".action", &m)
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
	route.Get(base+"/export", seen(s.export))
	route.Post(base+"/import", seen(s.importCSV))
	route.Post(base+"/reorder", seen(s.reorder))
	route.Get(base+"/filters/{filter}", seen(s.filterChoices))
	route.Post(base+"/bulk/{action}", seen(s.bulk))
	actionRoutes(route, base+"/actions/{action}", seen(s.headerAct))
	route.Post(base+"/uploads/{field}", seen(s.upload))
	route.Get(base+"/files/{field}", seen(s.file))
	route.Get(base+"/options/{field}", seen(s.choose))
	route.Post(base+"/options/{field}", seen(s.addChoice))
	rowOptionRoutes(route, base+"/options", s.fields, seen(s.choose), seen(s.addChoice))
	route.Get(base+"/{id}", seen(s.show))
	route.Put(base+"/{id}", seen(s.edit))
	route.Patch(base+"/{id}/cell", seen(s.editCell))
	actionRoutes(route, base+"/{id}/actions/{action}", seen(s.act))
	for _, p := range s.pages {
		at := base + "/{id}/pages/" + p.name
		route.Get(at+"/widgets/{widget}", seen(s.onRecord(p, (*Page).widget)))
		actionRoutes(route, at+"/actions/{action}", seen(s.onRecord(p, (*Page).act)))
	}
	for _, rel := range s.relations {
		rel.routes(route, base, s)
	}
}
