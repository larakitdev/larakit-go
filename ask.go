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
//		larakit.Textarea("reason"))
func Ask[T, In any](name, label string, run func(ctx context.Context, m *T, in In) (string, error), fields ...Field) action.Action[T] {
	a := action.New(name, label, func(ctx context.Context, m *T) (string, error) {
		r, ok := ctx.(*web.Request)
		if !ok {
			return "", errors.New("larakit: an action with a form runs only for a request")
		}
		if err := checkActionFiles(r, fields); err != nil {
			return "", err
		}
		in, err := validated[In](r, fields, nil)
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
	seen := map[string]bool{}
	for _, f := range fields {
		if f.Key == "" {
			errs = append(errs, fmt.Errorf("larakit: action %s has a field without a key", name))
		} else if seen[f.Key] {
			errs = append(errs, fmt.Errorf("larakit: action %s has two fields named %s", name, f.Key))
		}
		seen[f.Key] = true
		errs = append(errs, checkFieldTypes(types, []Field{f}), f.checkLook(), f.checkChoices())
		if f.Choosing.Remote || f.Choosing.New != nil || f.Type == "hidden" {
			errs = append(errs, fmt.Errorf("larakit: action %s: a field of an action's form can't be remote, create options or be hidden", name))
		} else if i := slices.IndexFunc(f.Look.Fields, refusedInPlainForm); i >= 0 {
			errs = append(errs, fmt.Errorf("larakit: action %s: field %s.%s of an action's form can't be remote, create options or be hidden", name, f.Key, f.Look.Fields[i].Key))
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
	return execAction(r, s.headers, s.gate, s.name+".action", &None{})
}

func actionIcons(a action.Info) []string {
	names := []string{a.Symbol}
	if fields, ok := a.Form.([]Field); ok {
		names = append(names, fieldIcons(fields)...)
	}
	return names
}

func execAction[T any](r *web.Request, actions []action.Action[T], g gate, perm string, target *T) *web.Response {
	name := r.PathValue("action")
	if !g.allows(r, perm+"."+name) {
		return web.Abort(403)
	}
	i := slices.IndexFunc(actions, func(a action.Action[T]) bool { return a.Name() == name })
	if i < 0 {
		return web.Abort(404)
	}
	// The files of the action's form go to the action's own address, with the same checks as running it.
	if r.PathValue("field") != "" {
		if !actions[i].Allowed(r, target) {
			return web.Abort(403)
		}
		return actionFiles(r, name, formFields(actions[i].Form))
	}
	msg, err := action.Execute(r, actions, name, target)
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

// Call makes what a page's component runs on the server with run(name, payload), which is not a
// button: [Page.Calls] puts it on a page. run gets the payload, decoded and validated by the
// rules of In, and answers with a message, which the page shows:
//
//	larakit.Call("rename", "Rename", func(ctx context.Context, in Rename) (string, error) {...})
func Call[In any](name, label string, run func(ctx context.Context, in In) (string, error)) action.Action[None] {
	return action.New(name, label, func(ctx context.Context, _ *None) (string, error) {
		r, ok := ctx.(*web.Request)
		if !ok {
			return "", errors.New("larakit: a call runs only for a request")
		}
		in, err := validated[In](r, nil, nil)
		if err != nil {
			return "", err
		}
		return run(ctx, in)
	})
}
