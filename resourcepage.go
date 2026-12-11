package larakit

import (
	"context"
	"fmt"
	"maps"
)

// ResourcePage is one of a resource's own pages, list, create, edit or view, drawn by the application's own React
// component, with what its Load answers as data. Give it to [Resource.Pages].
type ResourcePage[T any] struct {
	page      string
	component string
	load      func(ctx context.Context, record *T) (map[string]any, error)
}

// ListPage draws the resource's list with the application's own component, such as ListPage[models.Post]("posts/List")
// for resources/js/larakit/components/posts/List.tsx.
func ListPage[T any](component string) *ResourcePage[T] {
	return &ResourcePage[T]{page: "list", component: component}
}

// CreatePage draws the resource's create page with the application's own component.
func CreatePage[T any](component string) *ResourcePage[T] {
	return &ResourcePage[T]{page: "create", component: component}
}

// EditPage draws the resource's edit page with the application's own component.
func EditPage[T any](component string) *ResourcePage[T] {
	return &ResourcePage[T]{page: "edit", component: component}
}

// ViewPage draws the resource's view page with the application's own component. The resource must be Viewable.
func ViewPage[T any](component string) *ResourcePage[T] {
	return &ResourcePage[T]{page: "view", component: component}
}

// Load answers the page's data, which the component gets as its data prop. On the edit and view pages record is
// the record the page shows, found as the page finds it, within the resource's Query, tenancy and who may see it;
// on the list and create pages it is nil. A partial reload of data runs Load again. An error fails the page.
func (p *ResourcePage[T]) Load(load func(ctx context.Context, record *T) (map[string]any, error)) *ResourcePage[T] {
	p.load = load
	return p
}

// Pages draws the resource's own pages, list, create, edit or view, with the application's own React components:
//
//	Pages(larakit.ListPage[models.Post]("posts/List"), larakit.EditPage[models.Post]("posts/Edit"))
//
// A component gets everything Larakit's page gets, Default, Larakit's own page, to wrap, and what the page's Load
// answers as data. Saving, validation, permissions and tenancy stay with the resource's routes. A custom create,
// edit or view page is always a page of its own, also when the panel's forms open as a dialog or a drawer over the
// list. Each call sets the pages anew.
func (s *Resource[T]) Pages(pages ...*ResourcePage[T]) *Resource[T] {
	s.ownPageList = pages
	return s
}

// ownPages are the components that draw the resource's own pages, by page: those of Pages and of PageComponent.
func (s *Resource[T]) ownPages() map[string]string {
	if len(s.ownPageList) == 0 {
		return s.pageComponents
	}
	out := maps.Clone(s.pageComponents)
	if out == nil {
		out = map[string]string{}
	}
	for _, p := range s.ownPageList {
		if p != nil {
			out[p.page] = p.component
		}
	}
	return out
}

// checkOwnPages checks that Pages and PageComponent give each page once.
func (s *Resource[T]) checkOwnPages() error {
	seen := map[string]bool{}
	for page := range s.pageComponents {
		seen[page] = true
	}
	for _, p := range s.ownPageList {
		if p == nil {
			return fmt.Errorf("larakit: %s: a page of Pages is nil", s.name)
		}
		if seen[p.page] {
			return fmt.Errorf("larakit: %s: page %s is given twice", s.name, p.page)
		}
		seen[p.page] = true
	}
	return nil
}

// ownPage is the page of Pages for page, or nil.
func (s *Resource[T]) ownPage(page string) *ResourcePage[T] {
	for _, p := range s.ownPageList {
		if p != nil && p.page == page {
			return p
		}
	}
	return nil
}

// loads reports whether the resource's page, list, create, edit or view, has a Load.
func (s *Resource[T]) loads(page string) bool {
	p := s.ownPage(page)
	return p != nil && p.load != nil
}

// pageData is what the Load of the resource's page answers. record is the *T the page shows, or nil.
func (s *Resource[T]) pageData(ctx context.Context, page string, record any) (map[string]any, error) {
	p := s.ownPage(page)
	if p == nil || p.load == nil {
		return map[string]any{}, nil
	}
	m, _ := record.(*T)
	data, err := p.load(ctx, m)
	if data == nil {
		data = map[string]any{}
	}
	return data, err
}
