// Package action runs named server actions on models. It knows nothing about
// panels or HTML, so other front ends can use it too.
package action

import (
	"context"
	"errors"
)

// ErrNotFound means no action has the requested name.
var ErrNotFound = errors.New("action: not found")

// ErrForbidden means the action's Authorize refused the model.
var ErrForbidden = errors.New("action: forbidden")

// Info is what a user interface needs to know about an action.
type Info struct {
	ID       string `json:"name"`
	Text     string `json:"label"`
	Question string `json:"confirm"`
	IsDanger bool   `json:"danger"`
	Symbol   string `json:"icon"`
	// Form holds the fields that a user fills in before the action runs, if any.
	Form any `json:"form,omitempty"`
}

// Name is the action's name.
func (i Info) Name() string { return i.ID }

type allow[T any] struct {
	check func(ctx context.Context, m *T) bool
}

// Allowed reports whether the action may run on m.
func (a allow[T]) Allowed(ctx context.Context, m *T) bool { return a.check == nil || a.check(ctx, m) }

// Action is a named operation on one model.
type Action[T any] struct {
	Info
	allow[T]
	run func(ctx context.Context, m *T) (string, error)
}

// New makes an action. run does the work and returns a message for the user.
func New[T any](name, label string, run func(ctx context.Context, m *T) (string, error)) Action[T] {
	return Action[T]{Info: Info{ID: name, Text: label}, run: run}
}

// Confirm asks a question before running.
func (a Action[T]) Confirm(question string) Action[T] { a.Question = question; return a }

// Danger marks an action that destroys something.
func (a Action[T]) Danger() Action[T] { a.IsDanger = true; return a }

// Icon is the picture on the button.
func (a Action[T]) Icon(name string) Action[T] { a.Symbol = name; return a }

// Authorize decides whether the action may run on a model. The default allows it.
func (a Action[T]) Authorize(check func(ctx context.Context, m *T) bool) Action[T] {
	a.check = check
	return a
}

// Valid reports whether the action has a name and a function.
func (a Action[T]) Valid() bool { return a.ID != "" && a.run != nil }

// Bulk is a named operation on several models.
type Bulk[T any] struct {
	Info
	allow[T]
	run func(ctx context.Context, items []*T) (string, error)
}

// NewBulk makes a bulk action. run gets only models that it may run on.
func NewBulk[T any](name, label string, run func(ctx context.Context, items []*T) (string, error)) Bulk[T] {
	return Bulk[T]{Info: Info{ID: name, Text: label}, run: run}
}

// Confirm asks a question before running.
func (a Bulk[T]) Confirm(question string) Bulk[T] { a.Question = question; return a }

// Danger marks an action that destroys something.
func (a Bulk[T]) Danger() Bulk[T] { a.IsDanger = true; return a }

// Icon is the picture on the button.
func (a Bulk[T]) Icon(name string) Bulk[T] { a.Symbol = name; return a }

// Authorize decides for each model whether the action may run on it. The others are skipped.
func (a Bulk[T]) Authorize(check func(ctx context.Context, m *T) bool) Bulk[T] {
	a.check = check
	return a
}

// Valid reports whether the action has a name and a function.
func (a Bulk[T]) Valid() bool { return a.ID != "" && a.run != nil }

// Run does the work. The caller has checked that it is allowed for every item.
func (a Bulk[T]) Run(ctx context.Context, items []*T) (string, error) { return a.run(ctx, items) }

// Execute finds the action by name, checks it, and runs it.
func Execute[T any](ctx context.Context, actions []Action[T], name string, m *T) (string, error) {
	for _, a := range actions {
		if a.ID != name {
			continue
		}
		if !a.Allowed(ctx, m) {
			return "", ErrForbidden
		}
		return a.run(ctx, m)
	}
	return "", ErrNotFound
}
