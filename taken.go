package larakit

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/schema"
	"go.laravel.com/web"
)

// takenIndex is the unique index of the table that a write broke, or nil when the error is another one, or is of
// another table, such as one that a hook of the application writes to. PostgreSQL and MySQL name the index in the
// message, and SQLite its columns.
func takenIndex(ctx context.Context, table string, err error) *db.IndexInfo {
	if !db.IsUniqueViolation(err) {
		return nil
	}
	failed, _ := errors.AsType[*db.QueryError](err)
	said := failed.Err.Error()
	indexes, err := schema.Indexes(ctx, table)
	if err != nil {
		return nil
	}
	var found *db.IndexInfo
	end, size := -1, 0
	for i, index := range indexes {
		if !index.Unique && !index.Primary || len(index.Columns) == 0 {
			continue
		}
		for _, name := range []string{index.Name, table + "." + strings.Join(index.Columns, ", "+table+".")} {
			// MySQL's message has the value before the index, and a name may begin or end as another does.
			at := strings.LastIndex(said, name)
			if name == "" || at < 0 {
				continue
			}
			if at+len(name) > end || at+len(name) == end && len(name) > size {
				found, end, size = &indexes[i], at+len(name), len(name)
			}
		}
	}
	return found
}

// fail answers a write that went wrong. A value that a unique index has already is an error of its field, as when the
// input's rules find it: without such a rule, or when two people save the same value at once, only the database can
// tell. The error is of the form when the visitor sees no field of the index.
func (s *Resource[T]) fail(r *web.Request, form string, err error) *web.Response {
	index := takenIndex(r, tableOf(reflect.TypeFor[T]()), err)
	if index == nil {
		return web.Fail(err)
	}
	said := say(r, "server.taken")
	wrong := map[string][]string{}
	for _, f := range s.fields {
		if slices.Contains(index.Columns, f.Key) && f.seen(r, form) {
			wrong[f.Key] = []string{said}
		}
	}
	if len(wrong) == 0 {
		wrong["form"] = []string{said}
	}
	return web.JSON(map[string]any{"message": said, "errors": wrong}).WithStatus(422)
}
