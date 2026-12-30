package larakit

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/larakitdev/larakit-go/action"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

const (
	pageSize    = 25
	maxPageSize = 500
)

var widgetTypes = []string{"stats", "bar", "line", "column", "doughnut", "pie", "area", "list", "component"}

// Resource is a screen for one model.
type Resource[T any] struct {
	name, label     string
	icon, group     string
	columns         []Column
	fields          []Field
	actions         []action.Action[T]
	headers         []action.Action[None]
	with            []string
	read            func(r *web.Request, k *known) (func(m *T), error)
	input           reflect.Type // the In of the form
	copyErr         error        // why a Form without fill can't copy In to the model
	forgotten       func() []string
	update          func(ctx context.Context, m *T) bool
	create          func(ctx context.Context) bool
	noCreate        bool // Creatable(false)
	view            func(ctx context.Context) bool
	viewRecord      func(ctx context.Context, m *T) bool
	gate            gate
	query           func(ctx context.Context, q *model.Builder[T]) *model.Builder[T]
	filters         []Filter[T]
	bulkActions     []action.Bulk[T]
	sort            string
	sizes           []int
	size            int
	table           tableLook
	viewable        bool
	pageComponents  map[string]string
	ownPageList     []*ResourcePage[T] // of Pages
	global          bool
	deletable       bool
	mayDelete       func(ctx context.Context, m *T) bool
	items           []Item
	formColumns     int
	formWidth       string
	count           func(ctx context.Context) (int, error)
	pages           []*Page
	tabs            []TableTab[T]
	groups          []GroupBy
	groupPlaces     map[string]place
	defaultGroup    string
	defaultGroupDir string
	groupDirErr     error
	cellUpdaters    map[string]func(ctx context.Context, m *T, value any) error
	cellAllows      map[string]func(ctx context.Context, m *T) bool
	infolist        *InfolistSpec
	relations       []RelationSpec[T]
}

// tableLook is how the table looks.
type tableLook struct {
	Striped       bool          `json:"striped,omitzero"`
	IconActions   bool          `json:"iconActions,omitzero"`
	TextButtons   bool          `json:"textButtons,omitzero"`
	Poll          int           `json:"poll,omitzero"`
	Group         string        `json:"defaultGroup,omitzero"`
	GroupDir      string        `json:"defaultGroupDir,omitzero"`
	Empty         string        `json:"empty,omitzero"`
	Description   string        `json:"emptyDescription,omitzero"`
	View          *Button       `json:"viewButton,omitempty"`
	Edit          *Button       `json:"editButton,omitempty"`
	Reorderable   string        `json:"reorderable,omitzero"`
	Exportable    bool          `json:"exportable,omitzero"`
	Importable    *importConfig `json:"importable,omitempty"`
	DeferFilters  bool          `json:"deferFilters,omitzero"`
	FiltersLayout string        `json:"filtersLayout,omitzero"`
}

// Button changes a row's View or Edit button. Fields left empty keep what it has.
type Button struct {
	Label string `json:"label,omitempty"`
	Icon  string `json:"icon,omitempty"`
	// Color is the color of the icon and text: gray, primary, info, success, warning, danger, indigo, purple, rose, orange, teal or cyan.
	Color string `json:"color,omitempty"`
	// Variant is the button style: solid, soft, outline, ghost or link.
	Variant string `json:"variant,omitempty"`
	// Size is the button size: xs, sm, md or lg.
	Size string `json:"size,omitempty"`
	// IconOnly shows only the icon, with the label as its tooltip.
	IconOnly bool `json:"iconOnly,omitzero"`
	// NoIcon shows only the label.
	NoIcon bool `json:"noIcon,omitzero"`
	// InMenu puts the button in the row's ⋮ menu.
	InMenu bool `json:"inMenu,omitzero"`
}

func checkTone(subject, field, color string) error {
	if color != "" && !slices.Contains(tones, color) {
		return fmt.Errorf("larakit: %s has no %s %q", subject, field, color)
	}
	return nil
}

func checkButtonStyle(subject, color, variant, size string) error {
	if err := checkTone(subject, "color", color); err != nil {
		return err
	}
	if variant != "" && !slices.Contains(buttonVariants, variant) {
		return fmt.Errorf("larakit: %s has no variant %q", subject, variant)
	}
	if size != "" && !slices.Contains(buttonSizes, size) {
		return fmt.Errorf("larakit: %s has no size %q", subject, size)
	}
	return nil
}

func (b Button) check(name string) error {
	if err := checkButtonStyle("the "+name+" button", b.Color, b.Variant, b.Size); err != nil {
		return err
	}
	if b.IconOnly && b.NoIcon {
		return fmt.Errorf("larakit: the %s button can't be both an icon only and have no icon", name)
	}
	return nil
}

// looks checks how an action's button looks.
func looks(kind, name string, i action.Info) error {
	if err := checkCustom(fmt.Sprintf("%s %s", kind, name), i.Comp, i.PartName); err != nil {
		return err
	}
	if err := checkButtonStyle(fmt.Sprintf("%s %q", kind, name), i.Tone, i.Style, i.BtnSize); err != nil {
		return err
	}
	if i.Bare && i.Symbol == "" {
		return fmt.Errorf("larakit: %s %q shows only its icon, so it needs one", kind, name)
	}
	if i.Width != "" && !slices.Contains([]string{"sm", "md", "lg", "xl", "2xl", "full"}, i.Width) {
		return fmt.Errorf("larakit: %s %q has no modal width %q", kind, name, i.Width)
	}
	return nil
}

// For starts a resource. name is its URL segment.
func For[T any](name, label string) *Resource[T] {
	return &Resource[T]{name: name, label: label}
}

// Columns sets the table. Relationships in keys are loaded up front.
func (s *Resource[T]) Columns(c ...Column) *Resource[T] { s.columns = c; return s }

// Actions sets what users can do to one record.
func (s *Resource[T]) Actions(a ...action.Action[T]) *Resource[T] { s.actions = a; return s }

// BulkActions sets what users can do to several records at once.
func (s *Resource[T]) BulkActions(a ...action.Bulk[T]) *Resource[T] { s.bulkActions = a; return s }

// Filters sets how users can narrow the table down.
func (s *Resource[T]) Filters(f ...Filter[T]) *Resource[T] { s.filters = f; return s }

// Tabs adds quick-filter tabs above the table.
func (s *Resource[T]) Tabs(tabs ...TableTab[T]) *Resource[T] {
	s.tabs = slices.Clone(tabs)
	return s
}

// DeferFilters waits to apply filter changes until the user submits them.
func (s *Resource[T]) DeferFilters() *Resource[T] {
	s.table.DeferFilters = true
	return s
}

// FiltersLayout sets how filters are shown: "popover", "above", or "modal".
func (s *Resource[T]) FiltersLayout(layout string) *Resource[T] {
	s.table.FiltersLayout = layout
	return s
}

// UpdateCell sets a custom saver for an inline editable column.
func (s *Resource[T]) UpdateCell(column string, fn func(ctx context.Context, m *T, value any) error) *Resource[T] {
	if s.cellUpdaters == nil {
		s.cellUpdaters = map[string]func(ctx context.Context, m *T, value any) error{}
	}
	s.cellUpdaters[column] = fn
	return s
}

// AllowEditCell decides whether a visitor may edit a specific inline column on a row.
func (s *Resource[T]) AllowEditCell(column string, fn func(ctx context.Context, m *T) bool) *Resource[T] {
	if s.cellAllows == nil {
		s.cellAllows = map[string]func(ctx context.Context, m *T) bool{}
	}
	s.cellAllows[column] = fn
	return s
}

// Query limits which records the screen can reach at all: to list, edit, and run actions on.
func (s *Resource[T]) Query(query func(ctx context.Context, q *model.Builder[T]) *model.Builder[T]) *Resource[T] {
	s.query = query
	return s
}

// DefaultSort is a sortable column, with "-" in front for descending.
func (s *Resource[T]) DefaultSort(key string) *Resource[T] { s.sort = key; return s }

// PerPage lets users choose how many records a page has. It starts with the first.
func (s *Resource[T]) PerPage(sizes ...int) *Resource[T] { s.sizes = sizes; return s }

// DefaultPerPage is how many records a page has at first.
func (s *Resource[T]) DefaultPerPage(size int) *Resource[T] { s.size = size; return s }

// Viewable gives every row a button that shows the record in its form, read only.
// Visitors who may change it can go on to edit it.
func (s *Resource[T]) Viewable() *Resource[T] { s.viewable = true; return s }

// ResourcePages are a resource's own pages, which Pages can give to the application's own component.
var ResourcePages = []string{"list", "create", "edit", "view"}

// PageComponent draws one of the resource's own pages, list, create, edit or view, with the application's own
// React component, such as PageComponent("edit", "orders/Edit") for resources/js/larakit/components/orders/Edit.tsx.
// The component gets everything Larakit's page gets and Default, Larakit's own page, to wrap. Saving, validation,
// permissions and tenancy stay with the resource's routes. A custom create, edit or view page is always a page of
// its own, also when the panel's forms open as a dialog or a drawer over the list.
//
// Deprecated: Use Pages with ListPage, CreatePage, EditPage or ViewPage.
func (s *Resource[T]) PageComponent(page, component string) *Resource[T] {
	if s.pageComponents == nil {
		s.pageComponents = map[string]string{}
	}
	s.pageComponents[page] = component
	return s
}

// GloballySearchable lets the panel's search box find the screen's records, by its searchable
// columns. The first of them is the result's title, the others are below it.
func (s *Resource[T]) GloballySearchable() *Resource[T] { s.global = true; return s }

// Striped gives every second row a background.
func (s *Resource[T]) Striped() *Resource[T] { s.table.Striped = true; return s }

// Icon is the screen's picture in the menu.
func (s *Resource[T]) Icon(name string) *Resource[T] { s.icon = name; return s }

// NavigationBadge shows a number next to the screen in the menu, such as the posts that wait for
// review. The menu reads it when the panel opens and again on every new page. A 0 shows nothing.
func (s *Resource[T]) NavigationBadge(count func(ctx context.Context) (int, error)) *Resource[T] {
	s.count = count
	return s
}

func (s *Resource[T]) badge(ctx context.Context) (int, error) {
	if s.count == nil || !s.visible(ctx) {
		return 0, nil
	}
	return s.count(ctx)
}

// Group puts the screen below a heading in the menu.
func (s *Resource[T]) Group(heading string) *Resource[T] { s.group = heading; return s }

func (s *Resource[T]) menuGroup() string { return s.group }

// IconActions shows the buttons of a row as icons only. A button without an icon keeps its text.
func (s *Resource[T]) IconActions() *Resource[T] { s.table.IconActions = true; return s }

// TextButtons writes out the filter and column buttons, which are icons otherwise.
func (s *Resource[T]) TextButtons() *Resource[T] { s.table.TextButtons = true; return s }

// ViewButton changes the View button of each row, such as its color or whether it is in the ⋮ menu.
func (s *Resource[T]) ViewButton(b Button) *Resource[T] { s.table.View = &b; return s }

// EditButton changes the Edit button of each row, such as its color or whether it is in the ⋮ menu.
func (s *Resource[T]) EditButton(b Button) *Resource[T] { s.table.Edit = &b; return s }

// icons are the names of the icons that the screen uses.
func (s *Resource[T]) icons() []string {
	names := []string{s.icon}
	for _, c := range s.columns {
		names = append(names, c.Look.Icon)
		if c.Edit != nil {
			for _, o := range c.Edit.Options {
				names = append(names, o.Icon)
			}
		}
	}
	for _, t := range s.tabs {
		names = append(names, t.Symbol)
	}
	for _, a := range s.actions {
		names = append(names, a.Symbol)
		if fields, ok := a.Form.([]Field); ok {
			names = append(names, fieldIcons(fields)...)
		}
	}
	for _, a := range s.bulkActions {
		names = append(names, a.Symbol)
	}
	for _, a := range s.headers {
		names = append(names, a.Symbol)
		if fields, ok := a.Form.([]Field); ok {
			names = append(names, fieldIcons(fields)...)
		}
	}
	for _, b := range []*Button{s.table.View, s.table.Edit} {
		if b != nil {
			names = append(names, b.Icon)
		}
	}
	names = append(names, itemIcons(s.items)...)
	if s.infolist != nil {
		names = append(names, infolistItemIcons(s.infolist.items)...)
	}
	for _, rel := range s.relations {
		if rel != nil {
			names = append(names, rel.relIcon())
			names = append(names, rel.relIcons()...)
		}
	}
	for _, p := range s.pages {
		if p != nil {
			names = append(names, p.icons()...)
		}
	}
	return names
}

// Poll loads the table again every so often. The smallest interval is one second.
func (s *Resource[T]) Poll(every time.Duration) *Resource[T] {
	s.table.Poll = max(1, int(every.Seconds()))
	return s
}

// Empty sets what an empty table says.
func (s *Resource[T]) Empty(heading, description string) *Resource[T] {
	s.table.Empty, s.table.Description = heading, description
	return s
}

// scope starts every query of the screen.
func (s *Resource[T]) scope(ctx context.Context) *model.Builder[T] {
	q := model.Query[T]()
	if s.query != nil {
		q = s.query(ctx, q)
	}
	if extra, ok := ctx.Value(scopeKey[T]{res: s}).(func(context.Context, *model.Builder[T]) *model.Builder[T]); ok && extra != nil {
		q = extra(ctx, q)
	}
	return q
}

// start also loads the relationships that the columns show.
func (s *Resource[T]) start(ctx context.Context) *model.Builder[T] {
	q := s.scope(ctx)
	if len(s.with) > 0 {
		q = q.With(s.with...)
	}
	return q
}

// Form sets the form. In is validated by its Rules, then fill copies it to the
// model. With a nil fill, Larakit copies each field of In to the model's field of
// the same name (the column of its json name) and type, or a pointer to it on either
// side; the panel doesn't start when a field has none, or is a relationship or a
// password, which need fill. Without Form the resource is read-only.
func (s *Resource[T]) Form[In any](fill func(in In, m *T), items ...Item) *Resource[T] {
	s.items = items
	s.input = reflect.TypeFor[In]()
	s.fields, _ = layout(items)
	s.copyErr, s.forgotten = nil, nil
	fields := s.fields
	if fill == nil {
		plan, err := copyPlan(s.name, s.input, reflect.TypeFor[T](), fields)
		s.copyErr = err
		fill = func(in In, m *T) { copyInput(plan, reflect.ValueOf(in), reflect.ValueOf(m).Elem()) }
	} else {
		s.forgotten = func() []string {
			return checkFill(s.name, s.input, reflect.TypeFor[T](), func(in, m reflect.Value) {
				fill(in.Interface().(In), m.Interface().(*T))
			})
		}
	}
	s.read = func(r *web.Request, k *known) (func(m *T), error) {
		in, err := validated[In](r, fields, k)
		return func(m *T) { fill(in, m) }, err
	}
	return s
}

// forgottenCopies are larakit:doctor's warnings about the fields of In that fill never copies.
func (s *Resource[T]) forgottenCopies() []string {
	var out []string
	if s.forgotten != nil {
		out = s.forgotten()
	}
	for _, rel := range s.relations {
		if rel, ok := rel.(interface{ forgottenCopies() []string }); ok {
			out = append(out, rel.forgottenCopies()...)
		}
	}
	return out
}

// AllowCreate decides who may create. The default is everyone in the panel.
func (s *Resource[T]) AllowCreate(f func(ctx context.Context) bool) *Resource[T] {
	s.create = f
	return s
}

// Creatable(false) makes a resource with a form edit its records but never create one: it has no New button,
// no create page and no create permission, and its create addresses are not found. The default is true.
func (s *Resource[T]) Creatable(creatable bool) *Resource[T] {
	s.noCreate = !creatable
	return s
}

func (s *Resource[T]) creatable() bool { return !s.noCreate }

// AllowUpdate decides who may update a record. The default is everyone in the panel.
func (s *Resource[T]) AllowUpdate(f func(ctx context.Context, m *T) bool) *Resource[T] {
	s.update = f
	return s
}

// AllowView decides who may see the screen at all. The default is everyone in the panel.
// A visitor who may not is shown no menu entry, and every address of the screen refuses them.
func (s *Resource[T]) AllowView(f func(ctx context.Context) bool) *Resource[T] {
	s.view = f
	return s
}

// AllowViewRecord decides who may see a record. The default is everyone who sees the screen.
// A record they may not see is left out of the table and is not found when opened.
// It runs page by page: to keep records out of counts and pages too, use [Resource.Query].
func (s *Resource[T]) AllowViewRecord(f func(ctx context.Context, m *T) bool) *Resource[T] {
	s.viewRecord = f
	return s
}

func (s *Resource[T]) visible(ctx context.Context) bool {
	return s.gate.allows(ctx, s.name+".view") && (s.view == nil || s.view(ctx))
}

func (s *Resource[T]) bind(g gate) {
	s.gate = g
	s.bindPages(g)
	for _, rel := range s.relations {
		if rel != nil {
			rel.bind(g)
		}
	}
}

// bulkPermission is the permission of a bulk action. One that has a single action of the
// same name, such as delete, shares its permission.
func (s *Resource[T]) bulkPermission(name string) string {
	if slices.ContainsFunc(s.actions, func(a action.Action[T]) bool { return a.Name() == name }) {
		return s.name + ".action." + name
	}
	return s.name + ".bulk." + name
}

func (s *Resource[T]) hasEditable() bool {
	return slices.ContainsFunc(s.columns, func(c Column) bool { return c.Edit != nil })
}

func (s *Resource[T]) permissions() []Permission {
	s.addDelete()
	list := []Permission{{Name: s.name + ".view", Label: "View", Group: s.label}}
	if s.read != nil {
		if !s.noCreate {
			list = append(list, Permission{Name: s.name + ".create", Label: "Create", Group: s.label})
		}
		list = append(list, Permission{Name: s.name + ".update", Label: "Update", Group: s.label})
	} else if s.hasEditable() || s.table.Reorderable != "" {
		list = append(list, Permission{Name: s.name + ".update", Label: "Update", Group: s.label})
	}
	for _, a := range s.actions {
		list = append(list, Permission{Name: s.name + ".action." + a.Name(), Label: a.Text, Group: s.label})
	}
	for _, a := range s.headers {
		list = append(list, Permission{Name: s.name + ".action." + a.Name(), Label: a.Text, Group: s.label})
	}
	for _, a := range s.bulkActions {
		if name := s.bulkPermission(a.Name()); !slices.ContainsFunc(list, func(p Permission) bool { return p.Name == name }) {
			list = append(list, Permission{Name: name, Label: a.Text, Group: s.label})
		}
	}
	list = append(list, s.bindPages(s.gate)...)
	for _, rel := range s.relations {
		if rel != nil {
			list = append(list, rel.permissions()...)
		}
	}
	return list
}

func (s *Resource[T]) canViewRecord(ctx context.Context, m *T) bool {
	return s.viewRecord == nil || s.viewRecord(ctx, m)
}

func (s *Resource[T]) canCreate(ctx context.Context) bool {
	return s.read != nil && !s.noCreate && s.gate.allows(ctx, s.name+".create") && (s.create == nil || s.create(ctx))
}

func (s *Resource[T]) canUpdate(ctx context.Context, m *T) bool {
	return s.read != nil && s.gate.allows(ctx, s.name+".update") && (s.update == nil || s.update(ctx, m))
}

func (s *Resource[T]) prepare() error {
	s.addDelete()
	t := reflect.TypeFor[T]()
	errs := []error{s.checkPageComponents()}
	s.with = nil
	seen := map[string]bool{}
	for i := range s.columns {
		c := &s.columns[i]
		errs = append(errs, checkCustom("column "+c.Key, c.Comp, c.PartName))
		err := c.prepare(t)
		errs = append(errs, err)
		if err != nil {
			continue
		}
		if c.CanSort || c.CanSearch || len(c.Summaries) > 0 {
			c.place, err = locate(t, c.Key)
			if err == nil && c.CanSearch && !c.place.text {
				err = fmt.Errorf("larakit: %q is not text, so it can't be searched", c.Key)
			}
			errs = append(errs, err)
		}
		if c.Edit != nil {
			errs = append(errs, checkEditableModelType(c, t, s.cellUpdaters[c.Key] != nil))
		}
		for _, rel := range c.relations() {
			if !seen[rel] {
				seen[rel] = true
				s.with = append(s.with, rel)
			}
		}
	}
	for key, fn := range s.cellUpdaters {
		if fn == nil || !slices.ContainsFunc(s.columns, func(c Column) bool { return c.Key == key && c.Edit != nil }) {
			errs = append(errs, fmt.Errorf("larakit: %s: UpdateCell %q must name an editable column with a non-nil function", s.name, key))
		}
	}
	for key, fn := range s.cellAllows {
		if fn == nil || !slices.ContainsFunc(s.columns, func(c Column) bool { return c.Key == key && c.Edit != nil }) {
			errs = append(errs, fmt.Errorf("larakit: %s: AllowEditCell %q must name an editable column with a non-nil function", s.name, key))
		}
	}
	for i := range s.fields {
		var err error
		// A password is never read, so it needs no column of its own.
		// A password is never read, and roles are kept with the roles.
		if !s.fields[i].secret() && !s.fields[i].forRoles {
			s.fields[i].path, err = resolve(t, s.fields[i].Key)
		}
		errs = append(errs, err, s.fields[i].checkChoices(), s.fields[i].checkLinked(t))
	}
	errs = append(errs, s.checkForm())
	if s.noCreate && s.create != nil {
		errs = append(errs, fmt.Errorf("larakit: %s: it is not creatable, so AllowCreate has nothing to decide", s.name))
	}
	if s.noCreate && s.table.Importable != nil {
		errs = append(errs, fmt.Errorf("larakit: %s: it is not creatable, so it can't be Importable", s.name))
	}
	if s.input != nil {
		errs = append(errs, checkInput(s.name, s.input, s.fields))
		errs = append(errs, s.copyErr)
	}
	if s.infolist != nil {
		with, err := s.infolist.prepare(t, s.name)
		errs = append(errs, err)
		for _, rel := range with {
			if !seen[rel] {
				seen[rel] = true
				s.with = append(s.with, rel)
			}
		}
	}
	if s.global && !slices.ContainsFunc(s.columns, func(c Column) bool { return c.CanSearch }) {
		errs = append(errs, fmt.Errorf("larakit: %s is globally searchable, so it needs a searchable column", s.name))
	}
	if s.viewable && len(s.fields) == 0 && s.infolist == nil {
		errs = append(errs, fmt.Errorf("larakit: %s is viewable, so it needs a form or an infolist", s.name))
	}
	names := map[string]bool{}
	for _, a := range s.actions {
		if !a.Valid() || names[a.Name()] {
			errs = append(errs, fmt.Errorf("larakit: action %q of %s needs a unique name and a function", a.Name(), s.name))
		}
		names[a.Name()] = true
		errs = append(errs, looks("action", a.Name(), a.Info))
	}
	for _, a := range s.headers {
		if !a.Valid() || names[a.Name()] {
			errs = append(errs, fmt.Errorf("larakit: header action %q of %s needs a name that no other action has, and a function", a.Name(), s.name))
		}
		names[a.Name()] = true
		errs = append(errs, looks("header action", a.Name(), a.Info))
	}
	clear(names)
	for _, a := range s.bulkActions {
		if !a.Valid() || names[a.Name()] {
			errs = append(errs, fmt.Errorf("larakit: bulk action %q of %s needs a unique name and a function", a.Name(), s.name))
		}
		names[a.Name()] = true
		errs = append(errs, looks("bulk action", a.Name(), a.Info))
	}
	if s.table.View != nil {
		errs = append(errs, s.table.View.check("view"))
	}
	if s.table.Edit != nil {
		errs = append(errs, s.table.Edit.check("edit"))
	}
	clear(names)
	for i := range s.filters {
		f := &s.filters[i]
		errs = append(errs, f.prepare())
		if names[f.field.Key] {
			errs = append(errs, fmt.Errorf("larakit: %s has two filters named %s", s.name, f.field.Key))
		}
		names[f.field.Key] = true
	}
	if key := strings.TrimPrefix(s.sort, "-"); key != "" && !slices.ContainsFunc(s.columns, func(c Column) bool { return c.CanSort && c.Key == key }) {
		errs = append(errs, fmt.Errorf("larakit: %s: the default sort %q is not a sortable column", s.name, key))
	}
	if len(s.sizes) == 0 {
		s.sizes = []int{cmp.Or(s.size, pageSize)}
	}
	s.size = cmp.Or(s.size, s.sizes[0])
	for _, n := range s.sizes {
		if n < 1 || n > maxPageSize {
			errs = append(errs, fmt.Errorf("larakit: %s: a page has from 1 to %d records", s.name, maxPageSize))
		}
	}
	if !slices.Contains(s.sizes, s.size) {
		errs = append(errs, fmt.Errorf("larakit: %s: PerPage does not have %d", s.name, s.size))
	}
	if s.table.FiltersLayout != "" && !slices.Contains([]string{"popover", "above", "modal"}, s.table.FiltersLayout) {
		errs = append(errs, fmt.Errorf("larakit: %s: unknown filters layout %q", s.name, s.table.FiltersLayout))
	}
	errs = append(errs, validateTabs(s.name, s.tabs, true, false), s.checkGroups(t), s.checkReorderable(t), s.checkImportable())
	seenRels := map[string]bool{}
	for _, rel := range s.relations {
		if rel == nil {
			errs = append(errs, fmt.Errorf("larakit: %s has a nil relation manager", s.name))
			continue
		}
		if seenRels[rel.relName()] {
			errs = append(errs, fmt.Errorf("larakit: %s has two relations named %q", s.name, rel.relName()))
			continue
		}
		seenRels[rel.relName()] = true
		errs = append(errs, rel.prepare(s.name))
	}
	return errors.Join(errs...)
}

// checkPageComponents checks the components that draw the resource's own pages.
func (s *Resource[T]) checkPageComponents() error {
	if err := s.checkOwnPages(); err != nil {
		return err
	}
	own := s.ownPages()
	for _, page := range slices.Sorted(maps.Keys(own)) {
		if !slices.Contains(ResourcePages, page) {
			return fmt.Errorf("larakit: %s: there is no page %q of a resource; there are %s", s.name, page, strings.Join(ResourcePages, ", "))
		}
		if own[page] == "" {
			return fmt.Errorf("larakit: %s: page %s: name its component", s.name, page)
		}
		if err := checkCustom(s.name+": page "+page, own[page], ""); err != nil {
			return err
		}
		if page == "create" && s.noCreate {
			return fmt.Errorf("larakit: %s: page create: the resource is not creatable", s.name)
		}
		if page == "view" && !s.viewable {
			return fmt.Errorf("larakit: %s: page view: the resource has no view page; make it Viewable", s.name)
		}
	}
	return nil
}

func (s *Resource[T]) check(types map[string]bool) error {
	errs := []error{s.checkPages(types)}
	for _, rel := range s.relations {
		if rel != nil {
			errs = append(errs, rel.check(types))
		}
	}
	for _, c := range s.columns {
		errs = append(errs, checkType(types, columnTypes, "column", c.Type))
	}
	for _, a := range s.actions {
		errs = append(errs, checkAsk(a.Name(), a.Form, types))
	}
	for _, a := range s.headers {
		errs = append(errs, checkAsk(a.Name(), a.Form, types))
	}
	errs = append(errs, checkFieldTypes(types, s.fields))
	for _, f := range s.fields {
		if f.forRoles && !types[rolesFieldType] {
			errs = append(errs, fmt.Errorf("larakit: %s: the roles field needs Roles and the roles screen", s.name))
		}
	}
	return errors.Join(errs...)
}

func (s *Resource[T]) define(ctx context.Context) map[string]any {
	actions := make([]action.Info, 0, len(s.actions))
	for _, a := range s.actions {
		actions = append(actions, said(ctx, a.Info))
	}
	bulk := make([]action.Info, 0, len(s.bulkActions))
	for _, a := range s.bulkActions {
		bulk = append(bulk, said(ctx, a.Info))
	}
	filters := make([]Field, 0, len(s.filters))
	for _, f := range s.filters {
		field := f.field
		field.Options = slices.Clone(field.Options)
		for i := range field.Options {
			field.Options[i].Label = word(ctx, field.Options[i].Label)
		}
		filters = append(filters, field)
	}
	out := map[string]any{
		"name": s.name, "label": s.label, "icon": s.icon, "group": s.group, "canCreate": s.canCreate(ctx), "view": s.viewable,
		"columns": columnsIn(ctx, s.columns), "fields": s.formFields(ctx), "form": s.formLayout(), "actions": actions,
		"filters": filters, "bulk": bulk, "headerActions": s.headerInfo(ctx), "sort": s.sort, "perPage": s.size, "perPages": s.sizes, "table": s.look(),
	}
	if s.global {
		out["globalSearch"] = true
	}
	if s.count != nil {
		out["badge"] = true
	}
	if len(s.pages) > 0 {
		out["pages"] = s.definePages(ctx)
	}
	if len(s.tabs) > 0 {
		out["tabs"] = s.tabs
	}
	if len(s.groups) > 0 {
		out["groups"] = s.groups
		if s.defaultGroup != "" {
			out["defaultGroup"] = s.defaultGroup
			out["defaultGroupDir"] = cmp.Or(s.defaultGroupDir, "asc")
		}
	}
	if s.infolist != nil {
		out["infolist"] = s.infolist.define(ctx)
	}
	if own := s.ownPages(); len(own) > 0 {
		out["pageComponents"] = maps.Clone(own)
	}
	if rels := s.defineRelations(ctx); len(rels) > 0 {
		out["relations"] = rels
	}
	return out
}

func (s *Resource[T]) key() string { return s.name }

// look is how the table looks, with the grouping it opens with.
func (s *Resource[T]) look() tableLook {
	look := s.table
	if len(s.groups) > 0 && s.defaultGroup != "" {
		look.Group, look.GroupDir = s.defaultGroup, cmp.Or(s.defaultGroupDir, "asc")
	}
	return look
}

// pagesOfRecord are the pages each record has, such as /admin/posts/7/history.
func (s *Resource[T]) pagesOfRecord() []*Page { return s.pages }
