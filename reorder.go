package larakit

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

// GroupBy describes one way to group rows in a table.
type GroupBy struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Collapsible bool   `json:"collapsible,omitzero"`
}

// Groups configures row grouping choices for the table.
func (s *Resource[T]) Groups(groups ...GroupBy) *Resource[T] {
	s.groups = slices.Clone(groups)
	return s
}

// DefaultGroup sets the initial grouping column and optional direction ("asc" or "desc").
func (s *Resource[T]) DefaultGroup(key string, dir ...string) *Resource[T] {
	s.defaultGroup = key
	if len(dir) > 0 {
		s.defaultGroupDir = dir[0]
		if len(dir) > 1 {
			s.groupDirErr = fmt.Errorf("larakit: %s: DefaultGroup takes at most one direction", s.name)
		}
	}
	return s
}

// Reorderable enables drag-and-drop row reordering backed by an integer column on T.
func (s *Resource[T]) Reorderable(column string) *Resource[T] {
	s.table.Reorderable = column
	return s
}

func (s *Resource[T]) checkGroups(t reflect.Type) error {
	var errs []error
	if s.groupDirErr != nil {
		errs = append(errs, s.groupDirErr)
	}
	if len(s.groups) > 0 {
		s.groupPlaces = make(map[string]place, len(s.groups))
	}
	seen := map[string]bool{}
	for _, g := range s.groups {
		if g.Key == "" || g.Label == "" || seen[g.Key] {
			errs = append(errs, fmt.Errorf("larakit: group %q of %s needs a unique key and a label", g.Key, s.name))
			continue
		}
		seen[g.Key] = true
		if _, err := resolve(t, g.Key); err != nil {
			errs = append(errs, fmt.Errorf("larakit: group %q of %s: %w", g.Key, s.name, err))
			continue
		}
		p, err := locate(t, g.Key)
		if err != nil {
			errs = append(errs, fmt.Errorf("larakit: group %q of %s: %w", g.Key, s.name, err))
			continue
		}
		s.groupPlaces[g.Key] = p
	}
	if s.defaultGroup != "" {
		if !seen[s.defaultGroup] {
			errs = append(errs, fmt.Errorf("larakit: %s: default group %q is not in Groups", s.name, s.defaultGroup))
		}
		if s.defaultGroupDir != "" && s.defaultGroupDir != "asc" && s.defaultGroupDir != "desc" {
			errs = append(errs, fmt.Errorf("larakit: %s: default group direction %q must be asc or desc", s.name, s.defaultGroupDir))
		}
	}
	return errors.Join(errs...)
}

func (s *Resource[T]) checkReorderable(t reflect.Type) error {
	col := s.table.Reorderable
	if col == "" {
		return nil
	}
	for f := range t.Fields() {
		if !f.IsExported() || columnName(f) != col || f.Tag.Get("model") != "" {
			continue
		}
		ft := f.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if ft.Kind() >= reflect.Int && ft.Kind() <= reflect.Uint64 {
			return nil
		}
		return fmt.Errorf("larakit: %s: reorderable column %q must be an integer column", s.name, col)
	}
	return fmt.Errorf("larakit: %s: reorderable column %q does not exist on %s", s.name, col, t)
}

type reorderInput struct {
	IDs []string `json:"ids"`
}

func (s *Resource[T]) reorder(r *web.Request) *web.Response {
	col := s.table.Reorderable
	if col == "" {
		return web.Abort(404)
	}
	in, err := r.JSON[reorderInput]()
	if err != nil {
		return web.Fail(err)
	}
	if len(in.IDs) == 0 {
		return web.Invalid("ids", "Choose at least one record.")
	}
	if len(in.IDs) > bulkNamed {
		return web.Invalid("ids", "Reorder at most 500 records at once.")
	}
	seen := make(map[string]bool, len(in.IDs))
	for _, recID := range in.IDs {
		if recID == "" || seen[recID] {
			return web.Invalid("ids", "Record IDs must be unique and non-empty.")
		}
		seen[recID] = true
	}
	if !s.gate.allows(r, s.name+".update") {
		return web.Abort(403)
	}
	keys := keysOf(reflect.TypeFor[T](), in.IDs)
	if len(keys) != len(in.IDs) {
		return web.Abort(404)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		items, err := s.scope(ctx).WhereIn(s.keyColumn(), keys).LockForUpdate().Get(ctx)
		if err != nil {
			return err
		}
		byID := make(map[string]*T, len(items))
		for i := range items {
			m := &items[i]
			if s.canViewRecord(ctx, m) {
				byID[id(m)] = m
			}
		}
		if len(byID) != len(in.IDs) {
			return web.Errorf(404, "")
		}
		for _, recID := range in.IDs {
			m := byID[recID]
			if !s.gate.allows(ctx, s.name+".update") || (s.update != nil && !s.update(ctx, m)) {
				return web.Errorf(403, "")
			}
		}
		for i, recID := range in.IDs {
			if err := model.Update(ctx, byID[recID], db.Values{col: i + 1}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"message": "Reordered.", "count": len(in.IDs)})
}

func (s *Resource[T]) applyGroupOrder(qGroup, qDir string, b *model.Builder[T]) (*model.Builder[T], *web.Response) {
	if len(s.groups) == 0 {
		return b, nil
	}
	key := cmp.Or(qGroup, s.defaultGroup)
	if key == "" {
		return b, nil
	}
	p, ok := s.groupPlaces[key]
	if !ok {
		return b, web.Invalid("group", "There is no such group.")
	}
	dir := cmp.Or(qDir, s.defaultGroupDir, "asc")
	if dir != "asc" && dir != "desc" {
		return b, web.Invalid("groupDir", "Direction must be asc or desc.")
	}
	return order(b, p, dir == "desc"), nil
}
