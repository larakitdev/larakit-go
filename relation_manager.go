package larakit

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

type (
	routeParamKey       struct{}
	scopeKey[T any]     struct{ res *Resource[T] }
	storeHookKey[T any] struct{ res *Resource[T] }
)

func routeIDParam(ctx context.Context) string {
	if name, ok := ctx.Value(routeParamKey{}).(string); ok && name != "" {
		return name
	}
	return "id"
}

// RelationSpec attaches a child resource manager to a parent resource. [Relation] and [HasMany] create one.
type RelationSpec[Parent any] interface {
	relName() string
	relIcon() string
	relIcons() []string
	prepare(parentName string) error
	check(types map[string]bool) error
	bind(g gate)
	permissions() []Permission
	define(ctx context.Context) (map[string]any, bool)
	routes(route *routing.Router, base string, parent *Resource[Parent])
}

// RelationManager manages child records belonging to a parent record by reusing a child [Resource].
type RelationManager[Parent, Child any] struct {
	name             string
	label            string
	foreignKey       string
	icon             string
	child            *Resource[Child]
	fkPath           path
	prepareSetParent func(parentID string, m *Child)
	scope            func(ctx context.Context, q *model.Builder[Child], parent *Parent) *model.Builder[Child]
}

// Relation creates a relation manager for child records linked to Parent by foreignKey.
func Relation[Parent, Child any](name, label, foreignKey string, child *Resource[Child]) *RelationManager[Parent, Child] {
	return &RelationManager[Parent, Child]{
		name:       name,
		label:      label,
		foreignKey: foreignKey,
		child:      child,
	}
}

// HasMany creates a relation manager for child records linked to Parent by foreignKey.
func HasMany[Parent, Child any](name, label, foreignKey string, child *Resource[Child]) *RelationManager[Parent, Child] {
	return Relation[Parent, Child](name, label, foreignKey, child)
}

// Icon sets the icon shown for the relation tab or section.
func (rm *RelationManager[Parent, Child]) Icon(name string) *RelationManager[Parent, Child] {
	rm.icon = name
	return rm
}

// PrepareSetParent overrides how the parent foreign key is assigned onto a child model on create and update.
func (rm *RelationManager[Parent, Child]) PrepareSetParent(fn func(parentID string, m *Child)) *RelationManager[Parent, Child] {
	rm.prepareSetParent = fn
	return rm
}

// Scope applies an additional query constraint to child queries for the current parent record.
func (rm *RelationManager[Parent, Child]) Scope(fn func(ctx context.Context, q *model.Builder[Child], parent *Parent) *model.Builder[Child]) *RelationManager[Parent, Child] {
	rm.scope = fn
	return rm
}

// Relations attaches child relation managers to the resource.
func (s *Resource[T]) Relations(rels ...RelationSpec[T]) *Resource[T] {
	s.relations = slices.Clone(rels)
	return s
}

func (rm *RelationManager[Parent, Child]) relName() string { return rm.name }

func (rm *RelationManager[Parent, Child]) forgottenCopies() []string {
	if rm.child == nil {
		return nil
	}
	return rm.child.forgottenCopies()
}
func (rm *RelationManager[Parent, Child]) relIcon() string { return rm.icon }
func (rm *RelationManager[Parent, Child]) relIcons() []string {
	if rm.child == nil {
		return nil
	}
	return rm.child.icons()
}

func (rm *RelationManager[Parent, Child]) prepare(parentName string) error {
	if !validName.MatchString(rm.name) {
		return fmt.Errorf("larakit: relation %q of %s needs a name of lowercase letters, digits and dashes", rm.name, parentName)
	}
	if rm.label == "" {
		return fmt.Errorf("larakit: relation %q of %s needs a label", rm.name, parentName)
	}
	if rm.foreignKey == "" || strings.Contains(rm.foreignKey, ".") {
		return fmt.Errorf("larakit: relation %q of %s needs a foreignKey column", rm.name, parentName)
	}
	if rm.child == nil {
		return fmt.Errorf("larakit: relation %q of %s needs a child resource", rm.name, parentName)
	}
	if !validName.MatchString(rm.child.name) {
		return fmt.Errorf("larakit: relation %q of %s has invalid child resource name %q", rm.name, parentName, rm.child.name)
	}
	t := reflect.TypeFor[Child]()
	p, err := resolve(t, rm.foreignKey)
	if err != nil {
		return fmt.Errorf("larakit: relation %q of %s: %w", rm.name, parentName, err)
	}
	rm.fkPath = p
	if rm.prepareSetParent == nil {
		lt := p.leafType(t)
		for lt.Kind() == reflect.Pointer {
			lt = lt.Elem()
		}
		if lt.Kind() != reflect.String && (lt.Kind() < reflect.Int || lt.Kind() > reflect.Uint64) {
			return fmt.Errorf("larakit: relation %q of %s: foreignKey %q must be a string or integer field, or set PrepareSetParent", rm.name, parentName, rm.foreignKey)
		}
	}
	return rm.child.prepare()
}

func (rm *RelationManager[Parent, Child]) check(types map[string]bool) error {
	if rm.child == nil {
		return nil
	}
	return rm.child.check(types)
}

func (rm *RelationManager[Parent, Child]) bind(g gate) {
	if rm.child != nil {
		rm.child.bind(g)
	}
}

func (rm *RelationManager[Parent, Child]) permissions() []Permission {
	if rm.child == nil {
		return nil
	}
	return rm.child.permissions()
}

func (rm *RelationManager[Parent, Child]) define(ctx context.Context) (map[string]any, bool) {
	if rm.child == nil || !rm.child.visible(ctx) {
		return nil, false
	}
	out := rm.child.define(ctx)
	out["name"] = rm.name
	out["label"] = rm.label
	out["foreignKey"] = rm.foreignKey
	out["relation"] = rm.name
	if rm.icon != "" {
		out["icon"] = rm.icon
	}
	return out, true
}

func (rm *RelationManager[Parent, Child]) routes(route *routing.Router, base string, parent *Resource[Parent]) {
	relBase := base + "/{id}/relations/" + rm.name
	wrap := func(h func(r *web.Request) *web.Response) func(r *web.Request) *web.Response {
		return func(r *web.Request) *web.Response {
			if !parent.visible(r) || !rm.child.visible(r) {
				return web.Abort(403)
			}
			p, err := parent.found(r)
			if err != nil {
				return web.Fail(err)
			}
			parentID := id(&p)
			parentKey := model.Keys([]Parent{p})[0]
			childTable := tableOf(reflect.TypeFor[Child]())
			ctx := context.WithValue(r.Context(), routeParamKey{}, "child")
			ctx = context.WithValue(ctx, scopeKey[Child]{res: rm.child}, func(ctx context.Context, q *model.Builder[Child]) *model.Builder[Child] {
				q = q.Where(childTable+"."+rm.foreignKey, "=", parentKey)
				if rm.scope != nil {
					q = rm.scope(ctx, q, &p)
				}
				return q
			})
			// The form's input gets the parent's key too, so an input type that needs it, such as the child's own
			// with a required customer_id, takes it from the page and not from the visitor.
			ctx = context.WithValue(ctx, parentInputKey{}, map[string]any{rm.foreignKey: parentKey})
			ctx = context.WithValue(ctx, parentRecordKey{}, any(&p))
			ctx = context.WithValue(ctx, storeHookKey[Child]{res: rm.child}, func(m *Child) {
				if rm.prepareSetParent != nil {
					rm.prepareSetParent(parentID, m)
					return
				}
				setForeignKey(rm.fkPath, m, parentID)
			})
			return h(r.WithContext(ctx))
		}
	}
	c := rm.child
	route.Get(relBase, wrap(c.index))
	route.Post(relBase, wrap(c.store))
	route.Get(relBase+"/export", wrap(c.export))
	route.Post(relBase+"/reorder", wrap(c.reorder))
	route.Get(relBase+"/filters/{filter}", wrap(c.filterChoices))
	route.Post(relBase+"/bulk/{action}", wrap(c.bulk))
	actionRoutes(route, relBase+"/actions/{action}", wrap(c.headerAct))
	route.Post(relBase+"/uploads/{field}", wrap(c.upload))
	route.Get(relBase+"/files/{field}", wrap(c.file))
	route.Get(relBase+"/options/{field}", wrap(c.choose))
	route.Post(relBase+"/options/{field}", wrap(c.addChoice))
	rowOptionRoutes(route, relBase+"/options", c.fields, wrap(c.choose), wrap(c.addChoice))
	route.Get(relBase+"/{child}", wrap(c.show))
	route.Put(relBase+"/{child}", wrap(c.edit))
	route.Patch(relBase+"/{child}/cell", wrap(c.editCell))
	actionRoutes(route, relBase+"/{child}/actions/{action}", wrap(c.act))
}

// parentInputKey holds what a relation manager adds to the child's form input: the parent's key.
type parentInputKey struct{}

// parentRecordKey holds the parent record of a relation manager's request.
type parentRecordKey struct{}

// ParentRecord is the parent record while a relation manager's request of the child is handled, such as in the
// child's form options, rules or actions. Outside one, or for another type, it is nil and false.
func ParentRecord[P any](ctx context.Context) (*P, bool) {
	p, ok := ctx.Value(parentRecordKey{}).(*P)
	return p, ok
}

func (s *Resource[T]) defineRelations(ctx context.Context) []map[string]any {
	if len(s.relations) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(s.relations))
	for _, rel := range s.relations {
		if def, ok := rel.define(ctx); ok {
			out = append(out, def)
		}
	}
	return out
}

func setForeignKey(p path, m any, parentID string) {
	v := reflect.ValueOf(m)
	for _, idx := range p.steps {
		for v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return
			}
			v = v.Elem()
		}
		v = v.Field(idx)
	}
	if !v.CanSet() {
		return
	}
	if v.Kind() == reflect.Pointer {
		elem := reflect.New(v.Type().Elem())
		if assignKeyString(elem.Elem(), parentID) {
			v.Set(elem)
		}
		return
	}
	assignKeyString(v, parentID)
}

func assignKeyString(v reflect.Value, val string) bool {
	switch k := v.Kind(); {
	case k == reflect.String:
		v.SetString(val)
		return true
	case k >= reflect.Int && k <= reflect.Int64:
		n, err := strconv.ParseInt(val, 10, 64)
		if err != nil || v.OverflowInt(n) {
			return false
		}
		v.SetInt(n)
		return true
	case k >= reflect.Uint && k <= reflect.Uint64:
		n, err := strconv.ParseUint(val, 10, 64)
		if err != nil || v.OverflowUint(n) {
			return false
		}
		v.SetUint(n)
		return true
	}
	return false
}
