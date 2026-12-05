package larakit

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/larakitdev/larakit-go/action"
	"go.laravel.com/web"
)

// None is the model of an action above the table, which is about no record.
type None struct{}

// Ask makes an action with a form. The user fills in fields first; run gets what
// they typed, validated by the rules of In:
//
//	larakit.Ask("reject", "Reject", func(ctx context.Context, p *Post, in Reason) (string, error) {...},
//		larakit.Textarea("reason", "Reason"))
func Ask[T, In any](name, label string, run func(ctx context.Context, m *T, in In) (string, error), fields ...Field) action.Action[T] {
	a := action.New(name, label, func(ctx context.Context, m *T) (string, error) {
		r, ok := ctx.(*web.Request)
		if !ok {
			return "", errors.New("larakit: an action with a form runs only for a request")
		}
		cleanRichInput(r, fields)
		in, err := r.Validate[In]()
		if err != nil {
			return "", err
		}
		return run(ctx, m, in)
	})
	a.Form = append([]Field{}, fields...)
	return a
}

// HeaderAction makes an action above the table, such as an import.
func HeaderAction(name, label string, run func(ctx context.Context) (string, error)) action.Action[None] {
	return action.New(name, label, func(ctx context.Context, _ *None) (string, error) { return run(ctx) })
}

// HeaderAsk makes an action above the table with a form, as [Ask] does.
func HeaderAsk[In any](name, label string, run func(ctx context.Context, in In) (string, error), fields ...Field) action.Action[None] {
	return Ask(name, label, func(ctx context.Context, _ *None, in In) (string, error) { return run(ctx, in) }, fields...)
}

// HeaderActions puts buttons above the table, next to New. Their permissions are
// {screen}.action.{name}, as for the actions of a row, so the names must differ from those.
func (s *Resource[T]) HeaderActions(a ...action.Action[None]) *Resource[T] { s.headers = a; return s }

func checkAsk(name string, form any, types map[string]bool) error {
	fields, _ := form.([]Field)
	var errs []error
	for _, f := range fields {
		errs = append(errs, checkType(types, fieldTypes, "field", f.Type), f.checkChoices())
		if f.Choosing.Remote || f.Choosing.New != nil || f.Type == "hidden" || f.Type == "file" {
			errs = append(errs, fmt.Errorf("larakit: action %s: a field of an action's form can't be remote, create options, be hidden or upload files", name))
		}
		if f.see != nil || f.change != nil || len(f.HiddenIn)+len(f.DisabledIn) > 0 {
			errs = append(errs, fmt.Errorf("larakit: action %s: a field of an action's form is for everyone who may run it, so it can't have AllowSee, AllowChange, HiddenOn or DisabledOn", name))
		}
	}
	return errors.Join(errs...)
}

func (s *Resource[T]) headerInfo(ctx context.Context) []action.Info {
	list := []action.Info{}
	for _, a := range s.headers {
		if s.gate.allows(ctx, s.name+".action."+a.Name()) && a.Allowed(ctx, &None{}) {
			list = append(list, said(ctx, a.Info))
		}
	}
	return list
}

func (s *Resource[T]) headerAct(r *web.Request) *web.Response {
	name := r.PathValue("action")
	if !slices.ContainsFunc(s.headers, func(a action.Action[None]) bool { return a.Name() == name }) {
		return web.Abort(404)
	}
	if !s.gate.allows(r, s.name+".action."+name) {
		return web.Abort(403)
	}
	msg, err := action.Execute(r, s.headers, name, &None{})
	switch {
	case errors.Is(err, action.ErrForbidden):
		return web.Abort(403)
	case err != nil:
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"message": msg})
}
