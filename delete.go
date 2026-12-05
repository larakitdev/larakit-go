package larakit

import (
	"context"
	"slices"

	"github.com/larakitdev/larakit-go/action"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Deletable gives every row a Delete button and the table a bulk Delete. It asks first,
// and removes the record's links of [SelectMany] fields with it, in one transaction.
// [Resource.AllowDelete] decides which records may go. The permission is {screen}.action.delete.
func (s *Resource[T]) Deletable() *Resource[T] { s.deletable = true; return s }

// AllowDelete decides whether a record may be deleted. The default allows it.
func (s *Resource[T]) AllowDelete(f func(ctx context.Context, m *T) bool) *Resource[T] {
	s.mayDelete = f
	return s
}

// remove deletes a record and its links, and its files once that is saved.
func (s *Resource[T]) remove(ctx context.Context, m *T) error {
	files := s.stored(m)
	return db.Transaction(ctx, func(ctx context.Context) error {
		for _, f := range s.fields {
			if f.linked == nil {
				continue
			}
			if _, err := model.Sync(ctx, m, f.Key, []any{}); err != nil {
				return err
			}
		}
		if err := model.Delete(ctx, m); err != nil {
			return err
		}
		// Within a bulk delete, this waits until all of it is saved.
		return db.AfterCommit(ctx, func(ctx context.Context) error { s.letGo(ctx, files, nil); return nil })
	})
}

// addDelete puts the delete actions after the others, unless the screen has its own.
func (s *Resource[T]) addDelete() {
	if !s.deletable {
		return
	}
	allow := func(ctx context.Context, m *T) bool { return s.mayDelete == nil || s.mayDelete(ctx, m) }
	if !slices.ContainsFunc(s.actions, func(a action.Action[T]) bool { return a.Name() == "delete" }) {
		one := action.New("delete", "Delete", func(ctx context.Context, m *T) (string, error) {
			return say(ctx, "server.deleted"), s.remove(ctx, m)
		}).Confirm("Delete this record? This can't be undone.").Danger().Icon("trash").Authorize(allow)
		s.actions = append(s.actions, one)
	}
	if !slices.ContainsFunc(s.bulkActions, func(a action.Bulk[T]) bool { return a.Name() == "delete" }) {
		many := action.NewBulk("delete", "Delete", func(ctx context.Context, items []*T) (string, error) {
			for _, m := range items {
				if err := s.remove(ctx, m); err != nil {
					return "", err
				}
			}
			return say(ctx, "server.deletedCount", "count", len(items)), nil
		}).Confirm("Delete the chosen records? This can't be undone.").Danger().Icon("trash").Authorize(allow)
		s.bulkActions = append(s.bulkActions, many)
	}
}
