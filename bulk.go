package larakit

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"

	"github.com/larakitdev/larakit-go/action"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

const (
	bulkNamed = 500  // how many records a request may name
	bulkLimit = 5000 // how many records a bulk action gets at once
)

var errRefused = errors.New("larakit: refused")

type chosenRecords struct {
	IDs []string `json:"ids"`
	// All is every record that the search and filters of the address find.
	All bool `json:"all"`
}

// keysOf turns texts into keys of T. A text that can't be a key belongs to no record.
func keysOf(t reflect.Type, texts []string) []any {
	id, err := model.KeyField(t)
	if err != nil {
		return nil
	}
	keys := make([]any, 0, len(texts))
	for _, v := range texts {
		if k := id.Type.Kind(); k < reflect.Int || k > reflect.Uint64 {
			keys = append(keys, v)
		} else if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			keys = append(keys, n)
		}
	}
	return keys
}

func (s *Resource[T]) bulk(r *web.Request) *web.Response {
	i := slices.IndexFunc(s.bulkActions, func(a action.Bulk[T]) bool { return a.Name() == r.PathValue("action") })
	if i < 0 {
		return web.Abort(404)
	}
	a := s.bulkActions[i]
	if !s.gate.allows(r, s.bulkPermission(a.Name())) {
		return web.Abort(403)
	}
	in, err := r.JSON[chosenRecords]()
	if err != nil {
		return web.Fail(err)
	}
	if !in.All && len(in.IDs) == 0 {
		return web.Invalid("ids", "Choose a record.")
	}
	if len(in.IDs) > bulkNamed {
		return web.Invalid("ids", "Choose at most 500 records, or all of them.")
	}
	var refused *web.Response
	var message string
	var done, skipped int
	// All of it happens or nothing, and nobody changes the records in between.
	err = db.Transaction(r, func(ctx context.Context) error {
		q := s.start(ctx)
		if in.All {
			var bad *web.Response
			if q, bad = s.narrow(ctx, r, q); bad != nil {
				refused = bad
				return errRefused
			}
		} else {
			q = q.WhereIn(s.keyColumn(), keysOf(reflect.TypeFor[T](), in.IDs))
		}
		items, err := q.OrderBy(s.keyColumn()).LockForUpdate().Limit(bulkLimit + 1).Get(ctx)
		if err != nil {
			return err
		}
		if len(items) > bulkLimit {
			refused = web.Invalid("ids", "These are more than 5000 records. Filter them first.")
			return errRefused
		}
		// Records the visitor may not see are left out as if they were not there.
		items = slices.DeleteFunc(items, func(m T) bool { return !s.canViewRecord(ctx, &m) })
		allowed := make([]*T, 0, len(items))
		for i := range items {
			if a.Allowed(ctx, &items[i]) {
				allowed = append(allowed, &items[i])
			}
		}
		done, skipped = len(allowed), len(items)-len(allowed)
		switch {
		case len(items) == 0:
			return web.Errorf(404, "")
		case done == 0:
			return web.Errorf(403, "")
		}
		message, err = a.Run(ctx, allowed)
		return err
	})
	if errors.Is(err, errRefused) {
		return refused
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"message": message, "done": done, "skipped": skipped})
}

func (s *Resource[T]) keyColumn() string {
	f, err := model.KeyField(reflect.TypeFor[T]())
	if err != nil {
		return "id"
	}
	return columnName(f)
}
