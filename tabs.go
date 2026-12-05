package larakit

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"go.laravel.com/model"
)

// TableTab is a quick-filter tab shown above a resource or data table.
// [NewTab] creates one.
type TableTab[T any] struct {
	Name      string `json:"name"`
	Text      string `json:"label"`
	Symbol    string `json:"icon,omitempty"`
	Tone      string `json:"color,omitempty"`
	IsDefault bool   `json:"default,omitzero"`
	query     func(ctx context.Context, q *model.Builder[T]) *model.Builder[T]
	filter    func(ctx context.Context, row T) bool
}

// TabDef is an alias for [TableTab].
type TabDef[T any] = TableTab[T]

// NewTab creates a table tab with a URL name and a visible label.
func NewTab[T any](name, label string) TableTab[T] {
	return TableTab[T]{Name: name, Text: label}
}

// Icon sets the tab's icon.
func (t TableTab[T]) Icon(name string) TableTab[T] { t.Symbol = name; return t }

// Color sets the tab's badge color: gray, primary, info, success, warning, danger, etc.
func (t TableTab[T]) Color(tone string) TableTab[T] { t.Tone = tone; return t }

// Default marks the tab as active when no tab is chosen in the query string.
func (t TableTab[T]) Default() TableTab[T] { t.IsDefault = true; return t }

// Query narrows a [Resource] query when this tab is active.
func (t TableTab[T]) Query(fn func(ctx context.Context, q *model.Builder[T]) *model.Builder[T]) TableTab[T] {
	t.query = fn
	return t
}

// Filter keeps matching rows of a [Data] table when this tab is active.
func (t TableTab[T]) Filter(fn func(ctx context.Context, row T) bool) TableTab[T] {
	t.filter = fn
	return t
}

func validateTabs[T any](screen string, tabs []TableTab[T], allowQuery, allowFilter bool) error {
	var errs []error
	seen := make(map[string]bool, len(tabs))
	defaults := 0
	for _, t := range tabs {
		if !validName.MatchString(t.Name) || t.Text == "" || seen[t.Name] {
			errs = append(errs, fmt.Errorf("larakit: tab %q of %s needs a unique valid name and a label", t.Name, screen))
		}
		seen[t.Name] = true
		if t.Tone != "" && !slices.Contains(tones, t.Tone) {
			errs = append(errs, fmt.Errorf("larakit: tab %q of %s has no color %q", t.Name, screen, t.Tone))
		}
		if t.IsDefault {
			defaults++
		}
		if !allowQuery && t.query != nil {
			errs = append(errs, fmt.Errorf("larakit: tab %q of %s can't use Query on a Data screen", t.Name, screen))
		}
		if !allowFilter && t.filter != nil {
			errs = append(errs, fmt.Errorf("larakit: tab %q of %s can't use Filter on a Resource", t.Name, screen))
		}
	}
	if defaults > 1 {
		errs = append(errs, fmt.Errorf("larakit: %s can only have one default tab", screen))
	}
	return errors.Join(errs...)
}

func resolveTab[T any](tabs []TableTab[T], requested string) (*TableTab[T], error) {
	if len(tabs) == 0 {
		return nil, nil
	}
	if requested != "" {
		i := slices.IndexFunc(tabs, func(t TableTab[T]) bool { return t.Name == requested })
		if i < 0 {
			return nil, fmt.Errorf("There is no such tab.")
		}
		return &tabs[i], nil
	}
	if i := slices.IndexFunc(tabs, func(t TableTab[T]) bool { return t.IsDefault }); i >= 0 {
		return &tabs[i], nil
	}
	return nil, nil
}
