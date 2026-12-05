// Package action runs named server actions on models. It knows nothing about
// panels or HTML, so other front ends can use it too.
package action

import (
	"context"
	"errors"
	"maps"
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
	// Tone is the color of the button: gray, primary, info, success, warning, danger, indigo, purple, rose, orange, teal or cyan.
	Tone string `json:"color,omitempty"`
	// Style is the button look: solid, soft, outline, ghost or link.
	Style string `json:"variant,omitempty"`
	// BtnSize is the button size: xs, sm, md or lg.
	BtnSize string `json:"size,omitempty"`
	// Bare shows only the icon, with the label as its tooltip.
	Bare bool `json:"iconOnly,omitzero"`
	// Place is "menu" or "row" for an action of a row. Empty lets the table decide:
	// a row with more than one such action puts them in a menu.
	Place string `json:"place,omitempty"`
	// Form holds the fields that a user fills in before the action runs, if any.
	Form any `json:"form,omitempty"`
	// Eyebrow is small text shown above the modal title.
	Eyebrow string `json:"eyebrow,omitempty"`
	// Desc is explanatory text shown below the modal title.
	Desc string `json:"description,omitempty"`
	// Slide opens the action modal as a slide-over drawer.
	Slide bool `json:"slideOver,omitzero"`
	// Width sets the modal width: sm, md, lg, xl, 2xl or full.
	Width string `json:"modalWidth,omitempty"`
	// Submit overrides the confirm/submit button label in the modal.
	Submit string `json:"submitLabel,omitempty"`
	// Cancel overrides the cancel button label in the modal.
	Cancel string `json:"cancelLabel,omitempty"`
	// Comp is the application's React component that draws the button, Data what it gets as data, and PartName
	// the button's data-key in the page.
	Comp     string         `json:"component,omitempty"`
	Data     map[string]any `json:"props,omitempty"`
	PartName string         `json:"partKey,omitempty"`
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

// Icon is the picture on the button. Without one, the button shows its label only.
func (a Action[T]) Icon(name string) Action[T] { a.Symbol = name; return a }

// Color sets the button's color: gray, primary, info, success, warning, danger, indigo, purple, rose, orange, teal or cyan.
func (a Action[T]) Color(tone string) Action[T] { a.Tone = tone; return a }

// Variant sets the button's style: solid, soft, outline, ghost or link.
func (a Action[T]) Variant(style string) Action[T] { a.Style = style; return a }

// Solid, Soft, Outline, Ghost and Link set the button's style variant.
func (a Action[T]) Solid() Action[T]   { a.Style = "solid"; return a }
func (a Action[T]) Soft() Action[T]    { a.Style = "soft"; return a }
func (a Action[T]) Outline() Action[T] { a.Style = "outline"; return a }
func (a Action[T]) Ghost() Action[T]   { a.Style = "ghost"; return a }
func (a Action[T]) Link() Action[T]    { a.Style = "link"; return a }

// Size sets the button's size: xs, sm, md or lg.
func (a Action[T]) Size(size string) Action[T] { a.BtnSize = size; return a }

// IconOnly shows only the icon, with the label as its tooltip.
func (a Action[T]) IconOnly() Action[T] { a.Bare = true; return a }

// InMenu puts the action of a row in its ⋮ menu.
func (a Action[T]) InMenu() Action[T] { a.Place = "menu"; return a }

// Outside keeps the action of a row out of its ⋮ menu, as a button of its own.
func (a Action[T]) Outside() Action[T] { a.Place = "row"; return a }

// ModalEyebrow sets small text shown above the action modal title.
func (a Action[T]) ModalEyebrow(s string) Action[T] { a.Eyebrow = s; return a }

// ModalDescription sets explanatory text shown below the action modal title.
func (a Action[T]) ModalDescription(s string) Action[T] { a.Desc = s; return a }

// SlideOver opens the action modal as a slide-over drawer.
func (a Action[T]) SlideOver() Action[T] { a.Slide = true; return a }

// ModalWidth sets the action modal width: sm, md, lg, xl, 2xl or full.
func (a Action[T]) ModalWidth(w string) Action[T] { a.Width = w; return a }

// ModalSubmitLabel overrides the action modal submit button label.
func (a Action[T]) ModalSubmitLabel(s string) Action[T] { a.Submit = s; return a }

// ModalCancelLabel overrides the action modal cancel button label.
func (a Action[T]) ModalCancelLabel(s string) Action[T] { a.Cancel = s; return a }

// Component draws the button with the application's own React component instead of Larakit's:
// Component("ShipButton") is resources/js/larakit/components/ShipButton.tsx. The component gets the action, the
// row, a function that runs it, [Action.Props] as data, and Larakit's button as Default.
func (a Action[T]) Component(name string) Action[T] { a.Comp = name; return a }

// Props is data for the button's component, which gets it as data.
func (a Action[T]) Props(data map[string]any) Action[T] { a.Data = maps.Clone(data); return a }

// PartKey is the button's data-key in the page, for CSS and tests. Without one it is the action's name.
func (a Action[T]) PartKey(key string) Action[T] { a.PartName = key; return a }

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

// Icon is the picture on the button. Without one, the button shows its label only.
func (a Bulk[T]) Icon(name string) Bulk[T] { a.Symbol = name; return a }

// Color sets the bulk button's color: gray, primary, info, success, warning, danger, indigo, purple, rose, orange, teal or cyan.
func (a Bulk[T]) Color(tone string) Bulk[T] { a.Tone = tone; return a }

// Variant sets the bulk button's style: solid, soft, outline, ghost or link.
func (a Bulk[T]) Variant(style string) Bulk[T] { a.Style = style; return a }

// Solid, Soft, Outline, Ghost and Link set the bulk button's style variant.
func (a Bulk[T]) Solid() Bulk[T]   { a.Style = "solid"; return a }
func (a Bulk[T]) Soft() Bulk[T]    { a.Style = "soft"; return a }
func (a Bulk[T]) Outline() Bulk[T] { a.Style = "outline"; return a }
func (a Bulk[T]) Ghost() Bulk[T]   { a.Style = "ghost"; return a }
func (a Bulk[T]) Link() Bulk[T]    { a.Style = "link"; return a }

// Size sets the bulk button's size: xs, sm, md or lg.
func (a Bulk[T]) Size(size string) Bulk[T] { a.BtnSize = size; return a }

// IconOnly shows only the icon, with the label as its tooltip.
func (a Bulk[T]) IconOnly() Bulk[T] { a.Bare = true; return a }

// ModalEyebrow sets small text shown above the bulk modal title.
func (a Bulk[T]) ModalEyebrow(s string) Bulk[T] { a.Eyebrow = s; return a }

// ModalDescription sets explanatory text shown below the bulk modal title.
func (a Bulk[T]) ModalDescription(s string) Bulk[T] { a.Desc = s; return a }

// SlideOver opens the bulk modal as a slide-over drawer.
func (a Bulk[T]) SlideOver() Bulk[T] { a.Slide = true; return a }

// ModalWidth sets the bulk modal width: sm, md, lg, xl, 2xl or full.
func (a Bulk[T]) ModalWidth(w string) Bulk[T] { a.Width = w; return a }

// ModalSubmitLabel overrides the bulk modal submit button label.
func (a Bulk[T]) ModalSubmitLabel(s string) Bulk[T] { a.Submit = s; return a }

// ModalCancelLabel overrides the bulk modal cancel button label.
func (a Bulk[T]) ModalCancelLabel(s string) Bulk[T] { a.Cancel = s; return a }

// Component draws the button with the application's own React component; see [Action.Component].
func (a Bulk[T]) Component(name string) Bulk[T] { a.Comp = name; return a }

// Props is data for the button's component, which gets it as data.
func (a Bulk[T]) Props(data map[string]any) Bulk[T] { a.Data = maps.Clone(data); return a }

// PartKey is the button's data-key in the page, for CSS and tests.
func (a Bulk[T]) PartKey(key string) Bulk[T] { a.PartName = key; return a }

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
