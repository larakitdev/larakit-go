package larakit_test

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/action"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"
	"go.laravel.com/webtest"
)

func withPosts(o *laravel.Options, edit func(posts *larakit.Resource[app.Post]) *larakit.Resource[app.Post]) *larakit.Panel {
	p := o.Packages[0].(*larakit.Panel)
	for i, s := range p.Screens {
		if posts, ok := s.(*larakit.Resource[app.Post]); ok {
			p.Screens[i] = edit(posts)
		}
	}
	return p
}

func TestTableTabsAndTabCounts(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		withPosts(o, func(posts *larakit.Resource[app.Post]) *larakit.Resource[app.Post] {
			return posts.Tabs(
				larakit.NewTab[app.Post]("all", "All").Icon("list").Color("primary").Default(),
				larakit.NewTab[app.Post]("drafts", "Drafts").Icon("edit").Color("warning").
					Query(func(_ context.Context, q *model.Builder[app.Post]) *model.Builder[app.Post] {
						return q.WhereEq("status", "draft")
					}),
				larakit.NewTab[app.Post]("published", "Published").Icon("check").Color("success").
					Query(func(_ context.Context, q *model.Builder[app.Post]) *model.Builder[app.Post] {
						return q.WhereEq("status", "published")
					}),
			)
		})
	})

	panel := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	if got := dig(panel, "resources.0.tabs.0.name"); got != "all" {
		t.Fatalf("tabs.0.name = %v, want all", got)
	}
	if got := dig(panel, "resources.0.tabs.0.default"); got != true {
		t.Fatalf("tabs.0.default = %v, want true", got)
	}

	all := c.GetJSON("/admin/api/posts").AssertOK().JSON[any]()
	if got := dig(all, "total"); got != float64(30) {
		t.Errorf("default tab total = %v, want 30", got)
	}
	if got := dig(all, "tabCounts.drafts"); got != float64(15) {
		t.Errorf("tabCounts.drafts = %v, want 15", got)
	}
	if got := dig(all, "tabCounts.published"); got != float64(15) {
		t.Errorf("tabCounts.published = %v, want 15", got)
	}

	drafts := c.GetJSON("/admin/api/posts?tab=drafts").AssertOK().JSON[any]()
	if got := dig(drafts, "total"); got != float64(15) {
		t.Errorf("drafts tab total = %v, want 15", got)
	}
	if got := dig(drafts, "data.0.cells.status"); got != "draft" {
		t.Errorf("drafts tab first status = %v, want draft", got)
	}
	// tabCounts stays across all tabs (search/filters minus active tab).
	if got := dig(drafts, "tabCounts.all"); got != float64(30) {
		t.Errorf("drafts tabCounts.all = %v, want 30", got)
	}

	// Search narrows tabCounts too.
	searched := c.GetJSON("/admin/api/posts?search=Post%2001&tab=published").AssertOK().JSON[any]()
	if got := dig(searched, "total"); got != float64(0) {
		t.Errorf("searched published total = %v, want 0", got)
	}
	if got := dig(searched, "tabCounts.drafts"); got != float64(1) {
		t.Errorf("searched tabCounts.drafts = %v, want 1", got)
	}
	if got := dig(searched, "tabCounts.published"); got != float64(0) {
		t.Errorf("searched tabCounts.published = %v, want 0", got)
	}

	c.GetJSON("/admin/api/posts?tab=unknown").AssertUnprocessable()
}

func TestColumnSummaries(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		withPosts(o, func(posts *larakit.Resource[app.Post]) *larakit.Resource[app.Post] {
			return posts.Columns(
				larakit.Text("title", "Title").Sortable().Searchable(),
				larakit.Badge("status", "Status"),
				larakit.Text("priority", "Priority").
					Summarize(
						larakit.Sum().Label("Total").Money("USD").Cents(),
						larakit.Avg().Number(2),
						larakit.Min().Prefix("#"),
						larakit.Max().Suffix(" pts"),
						larakit.Count().HiddenLabel(),
					),
			)
		})
	})

	if _, err := db.Table("posts").WhereEq("id", 1).Update(c.Context(), db.Values{"priority": 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Table("posts").WhereEq("id", 2).Update(c.Context(), db.Values{"priority": 20}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Table("posts").WhereEq("id", 3).Update(c.Context(), db.Values{"priority": 30}); err != nil {
		t.Fatal(err)
	}

	panel := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	if got := dig(panel, "resources.0.columns.2.summaries.0.currency"); got != "USD" {
		t.Errorf("summary currency = %v, want USD", got)
	}
	if got := dig(panel, "resources.0.columns.2.summaries.0.cents"); got != true {
		t.Errorf("summary cents = %v, want true", got)
	}
	if got := dig(panel, "resources.0.columns.2.summaries.4.hiddenLabel"); got != true {
		t.Errorf("summary hiddenLabel = %v, want true", got)
	}

	all := c.GetJSON("/admin/api/posts").AssertOK().JSON[any]()
	if got := dig(all, "summaries.priority.sum"); got != float64(60) {
		t.Errorf("sum = %v, want 60", got)
	}
	if got := dig(all, "summaries.priority.avg"); got != float64(2) {
		t.Errorf("avg = %v, want 2", got)
	}
	if got := dig(all, "summaries.priority.min"); got != float64(0) {
		t.Errorf("min = %v, want 0", got)
	}
	if got := dig(all, "summaries.priority.max"); got != float64(30) {
		t.Errorf("max = %v, want 30", got)
	}
	if got := dig(all, "summaries.priority.count"); got != float64(30) {
		t.Errorf("count = %v, want 30", got)
	}

	// Filtered summary: drafts are odd IDs (1=10, 3=30 => sum 40, count 15).
	drafts := c.GetJSON("/admin/api/posts?filter.status=draft").AssertOK().JSON[any]()
	if got := dig(drafts, "summaries.priority.sum"); got != float64(40) {
		t.Errorf("draft sum = %v, want 40", got)
	}
	if got := dig(drafts, "summaries.priority.max"); got != float64(30) {
		t.Errorf("draft max = %v, want 30", got)
	}

	// Empty search yields zero sum/count and nil avg/min/max.
	empty := c.GetJSON("/admin/api/posts?search=doesnotexist").AssertOK().JSON[any]()
	if got := dig(empty, "summaries.priority.sum"); got != float64(0) {
		t.Errorf("empty sum = %v, want 0", got)
	}
	if got := dig(empty, "summaries.priority.avg"); got != nil {
		t.Errorf("empty avg = %v, want nil", got)
	}
}

func TestInlineEditableColumns(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		withPosts(o, func(posts *larakit.Resource[app.Post]) *larakit.Resource[app.Post] {
			return posts.Columns(
				larakit.TextInputColumn("title", "Title").Sortable().Searchable(),
				larakit.SelectColumn("status", "Status",
					larakit.Choice{Value: "draft", Label: "Draft"},
					larakit.Choice{Value: "published", Label: "Published"},
					larakit.Choice{Value: "archived", Label: "Archived", Disabled: true},
				),
				larakit.ToggleColumn("featured", "Featured"),
				larakit.Text("priority", "Priority").EditableNumber(),
				larakit.Text("note", "Note"),
			).
				AllowEditCell("title", func(_ context.Context, p *app.Post) bool {
					return p.ID != 2
				}).
				UpdateCell("priority", func(_ context.Context, p *app.Post, val any) error {
					n := int64(val.(float64))
					if n < 0 || n > 100 {
						return errors.New("priority out of range")
					}
					p.Priority = n
					return nil
				})
		})
	})

	// Row can.editColumns is emitted only when AllowEditCell is configured.
	list := c.GetJSON("/admin/api/posts?perPage=10").AssertOK().JSON[any]()
	if got := dig(list, "data.0.can.editColumns.title"); got != true {
		t.Errorf("row 1 editColumns.title = %v, want true", got)
	}
	if got := dig(list, "data.1.can.editColumns.title"); got != false {
		t.Errorf("row 2 editColumns.title = %v, want false", got)
	}

	// Valid toggle edit via reflection + model.Save.
	res := c.PatchJSON("/admin/api/posts/1/cell", map[string]any{"column": "featured", "value": true}).AssertOK().JSON[any]()
	if got := dig(res, "value"); got != true {
		t.Errorf("patched featured = %v, want true", got)
	}
	if got := dig(c.GetJSON("/admin/api/posts/1").AssertOK().JSON[any](), "cells.featured"); got != true {
		t.Errorf("persisted featured = %v, want true", got)
	}

	// Valid select edit.
	c.PatchJSON("/admin/api/posts/1/cell", map[string]any{"column": "status", "value": "published"}).AssertOK()
	if got := dig(c.GetJSON("/admin/api/posts/1").AssertOK().JSON[any](), "cells.status"); got != "published" {
		t.Errorf("persisted status = %v, want published", got)
	}

	// Valid custom UpdateCell on number column.
	c.PatchJSON("/admin/api/posts/1/cell", map[string]any{"column": "priority", "value": 42}).AssertOK()
	if got := dig(c.GetJSON("/admin/api/posts/1").AssertOK().JSON[any](), "cells.priority"); got != float64(42) {
		t.Errorf("persisted priority = %v, want 42", got)
	}

	// 422 validation errors.
	c.PatchJSON("/admin/api/posts/1/cell", map[string]any{"column": "featured", "value": "yes"}).AssertUnprocessable()
	c.PatchJSON("/admin/api/posts/1/cell", map[string]any{"column": "status", "value": "archived"}).AssertUnprocessable()
	c.PatchJSON("/admin/api/posts/1/cell", map[string]any{"column": "status", "value": "bogus"}).AssertUnprocessable()
	c.PatchJSON("/admin/api/posts/1/cell", map[string]any{"column": "priority", "value": "abc"}).AssertUnprocessable()
	c.PatchJSON("/admin/api/posts/1/cell", map[string]any{"column": "note", "value": "hello"}).AssertUnprocessable()

	// 403 when AllowEditCell denies.
	c.PatchJSON("/admin/api/posts/2/cell", map[string]any{"column": "title", "value": "Blocked"}).AssertForbidden()

	// 404 for missing or hidden record.
	c.PatchJSON("/admin/api/posts/9999/cell", map[string]any{"column": "title", "value": "Missing"}).AssertNotFound()
}

func TestGroupingAndReordering(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		withPosts(o, func(posts *larakit.Resource[app.Post]) *larakit.Resource[app.Post] {
			return posts.
				Groups(
					larakit.GroupBy{Key: "status", Label: "Status", Collapsible: true},
					larakit.GroupBy{Key: "user.name", Label: "Author"},
				).
				DefaultGroup("status", "desc").
				Reorderable("priority").
				AllowUpdate(func(_ context.Context, p *app.Post) bool { return p.ID != 4 })
		})
	})

	panel := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	if got := dig(panel, "resources.0.groups.0.key"); got != "status" {
		t.Errorf("groups.0.key = %v, want status", got)
	}
	if got := dig(panel, "resources.0.defaultGroup"); got != "status" {
		t.Errorf("defaultGroup = %v, want status", got)
	}
	if got := dig(panel, "resources.0.defaultGroupDir"); got != "desc" {
		t.Errorf("defaultGroupDir = %v, want desc", got)
	}
	if got := dig(panel, "resources.0.table.reorderable"); got != "priority" {
		t.Errorf("table.reorderable = %v, want priority", got)
	}

	// DefaultGroup("status", "desc") orders "published" before "draft".
	list := c.GetJSON("/admin/api/posts").AssertOK().JSON[any]()
	if got := dig(list, "data.0.cells.status"); got != "published" {
		t.Errorf("first grouped status = %v, want published", got)
	}

	// Reorder IDs 3, 1, 2 -> priority 1, 2, 3.
	c.PostJSON("/admin/api/posts/reorder", map[string]any{"ids": []string{"3", "1", "2"}}).AssertOK()
	for id, want := range map[int64]int64{3: 1, 1: 2, 2: 3} {
		p, err := model.Find[app.Post](c.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if p.Priority != want {
			t.Errorf("post %d priority = %d, want %d", id, p.Priority, want)
		}
	}

	// Validation errors and guards.
	c.PostJSON("/admin/api/posts/reorder", map[string]any{"ids": []string{}}).AssertUnprocessable()
	c.PostJSON("/admin/api/posts/reorder", map[string]any{"ids": []string{"1", "1"}}).AssertUnprocessable()
	c.PostJSON("/admin/api/posts/reorder", map[string]any{"ids": []string{"9999"}}).AssertNotFound()
	c.PostJSON("/admin/api/posts/reorder", map[string]any{"ids": []string{"4"}}).AssertForbidden()
}

func TestCSVExportAndImport(t *testing.T) {
	var mu sync.Mutex
	var importedRows []map[string]string

	c := client(t, func(o *laravel.Options) {
		withPosts(o, func(posts *larakit.Resource[app.Post]) *larakit.Resource[app.Post] {
			return posts.
				Columns(
					larakit.Text("title", "Title").Sortable().Searchable(),
					larakit.Badge("status", "Status").Labels(map[string]string{"draft": "Draft Label", "published": "Published Label"}),
					larakit.Text("note", "Note"),
				).
				Exportable().
				Importable(
					[]larakit.ImportColumn{
						{Key: "title", Label: "Title", Required: true},
						{Key: "status", Label: "Status"},
					},
					func(_ context.Context, row map[string]string) error {
						if row["status"] == "invalid" {
							return errors.New("bad status")
						}
						mu.Lock()
						importedRows = append(importedRows, row)
						mu.Unlock()
						return nil
					},
				)
		})
	})

	panel := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	if got := dig(panel, "resources.0.table.exportable"); got != true {
		t.Errorf("table.exportable = %v, want true", got)
	}
	if got := dig(panel, "resources.0.table.importable.columns.0.required"); got != true {
		t.Errorf("table.importable.columns.0.required = %v, want true", got)
	}

	// Create posts testing every formula-injection prefix: = + - @ \t \r.
	for i, payload := range []string{"=CMD()", "+1+1", "-2+2", "@SUM(A1)", "\tTab", "\rCR"} {
		if _, err := db.Table("posts").WhereEq("id", i+1).Update(c.Context(), db.Values{"note": payload}); err != nil {
			t.Fatal(err)
		}
	}

	exp := c.Get("/admin/api/posts/export?ids=1,2,3,4,5,6&sort=title").AssertOK()
	if !strings.HasPrefix(exp.Body, "\xEF\xBB\xBF") {
		t.Fatalf("export missing UTF-8 BOM")
	}
	if !strings.Contains(exp.Body, "\r\n") {
		t.Errorf("export expected CRLF line endings")
	}
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(exp.Body, "\xEF\xBB\xBF"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 7 {
		t.Fatalf("export rows = %d, want 7 (1 header + 6 rows)", len(records))
	}
	if records[1][1] != "Draft Label" {
		t.Errorf("exported status label = %q, want Draft Label", records[1][1])
	}
	wantEscaped := []string{"'=CMD()", "'+1+1", "'-2+2", "'@SUM(A1)", "'\tTab", "'CR"}
	for i, want := range wantEscaped {
		if got := records[i+1][2]; got != want {
			t.Errorf("row %d note = %q, want %q", i+1, got, want)
		}
	}

	// Column subset export (?columns=title,status).
	sub := c.Get("/admin/api/posts/export?ids=1&columns=title,status").AssertOK()
	subRecs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(sub.Body, "\xEF\xBB\xBF"))).ReadAll()
	if err != nil || len(subRecs) != 2 || len(subRecs[0]) != 2 || subRecs[0][0] != "Title" || subRecs[1][1] != "Draft Label" {
		t.Errorf("subset export = %v, err = %v", subRecs, err)
	}

	// Import: missing required header => 422.
	c.WithHeader("Accept", "application/json").Upload("/admin/api/posts/import", nil, webtest.File{
		Field:   "file",
		Name:    "bad.csv",
		Content: []byte("Status\r\ndraft\r\n"),
	}).AssertUnprocessable()

	// Import: valid rows + one row missing required value + one callback error.
	csvBody := "\xEF\xBB\xBFTitle,Status\r\nFirst Import,draft\r\n,draft\r\nSecond Import,invalid\r\nThird Import,published\r\n"
	impRes := c.WithHeader("Accept", "application/json").Upload("/admin/api/posts/import", nil, webtest.File{
		Field:   "file",
		Name:    "posts.csv",
		Content: []byte(csvBody),
	}).AssertOK().JSON[any]()

	if got := dig(impRes, "imported"); got != float64(2) {
		t.Errorf("imported = %v, want 2", got)
	}
	if got := dig(impRes, "failed"); got != float64(2) {
		t.Errorf("failed = %v, want 2", got)
	}
	if got := dig(impRes, "errors.0.row"); got != float64(2) {
		t.Errorf("errors.0.row = %v, want 2", got)
	}
	if got := dig(impRes, "errors.1.row"); got != float64(3) {
		t.Errorf("errors.1.row = %v, want 3", got)
	}
	if got := dig(impRes, "errors.1.message"); got != "bad status" {
		t.Errorf("errors.1.message = %v, want bad status", got)
	}
	if len(importedRows) != 2 || importedRows[0]["title"] != "First Import" {
		t.Errorf("importedRows = %v", importedRows)
	}
}

func TestFiltersLayoutAndColumnIcons(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		withPosts(o, func(posts *larakit.Resource[app.Post]) *larakit.Resource[app.Post] {
			return posts.
				DeferFilters().
				FiltersLayout("above").
				Columns(
					larakit.Text("title", "Title").Icon("file"),
					larakit.Badge("status", "Status").
						Icon("check").
						IconAfter().
						IconColors(map[string]string{"published": "success", "draft": "warning"}),
				)
		})
	})

	panel := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	if got := dig(panel, "resources.0.table.deferFilters"); got != true {
		t.Errorf("deferFilters = %v, want true", got)
	}
	if got := dig(panel, "resources.0.table.filtersLayout"); got != "above" {
		t.Errorf("filtersLayout = %v, want above", got)
	}
	if got := dig(panel, "resources.0.columns.1.look.icon"); got != "check" {
		t.Errorf("columns.1.look.icon = %v, want check", got)
	}
	if got := dig(panel, "resources.0.columns.1.look.iconAfter"); got != true {
		t.Errorf("columns.1.look.iconAfter = %v, want true", got)
	}
	if got := dig(panel, "resources.0.columns.1.look.iconColors.published"); got != "success" {
		t.Errorf("iconColors.published = %v, want success", got)
	}
}

func TestValidationRejectsInvalidTablePowerConfigs(t *testing.T) {
	checkErr := func(name string, s larakit.Screen) {
		t.Helper()
		p := &larakit.Panel{
			Path:    "/admin",
			Access:  func(*web.Request) bool { return true },
			Screens: []larakit.Screen{s},
		}
		if err := p.Check(); err == nil || !strings.HasPrefix(err.Error(), "larakit: ") {
			t.Errorf("%s: got err=%v, want larakit error", name, err)
		}
	}

	checkErr("bad filtersLayout", larakit.For[app.Post]("posts", "Posts").FiltersLayout("sidebar"))
	checkErr("bad column icon", larakit.For[app.Post]("posts", "Posts").Columns(larakit.Text("title", "Title").Icon("not-an-icon")))
	checkErr("bad column iconColor", larakit.For[app.Post]("posts", "Posts").Columns(larakit.Text("title", "Title").IconColors(map[string]string{"a": "neon"})))
	checkErr("bad tab color", larakit.For[app.Post]("posts", "Posts").Tabs(larakit.NewTab[app.Post]("a", "A").Color("neon")))
	checkErr("bad tab icon", larakit.For[app.Post]("posts", "Posts").Tabs(larakit.NewTab[app.Post]("a", "A").Icon("nope")))
	checkErr("duplicate tabs", larakit.For[app.Post]("posts", "Posts").Tabs(larakit.NewTab[app.Post]("a", "A"), larakit.NewTab[app.Post]("a", "A2")))
	checkErr("two default tabs", larakit.For[app.Post]("posts", "Posts").Tabs(larakit.NewTab[app.Post]("a", "A").Default(), larakit.NewTab[app.Post]("b", "B").Default()))
	checkErr("sum on text column", larakit.For[app.Post]("posts", "Posts").Columns(larakit.Text("title", "Title").Summarize(larakit.Sum())))
	checkErr("reorder non-int column", larakit.For[app.Post]("posts", "Posts").Reorderable("title"))
	checkErr("reorder missing column", larakit.For[app.Post]("posts", "Posts").Reorderable("nope"))
	checkErr("bad defaultGroup", larakit.For[app.Post]("posts", "Posts").Groups(larakit.GroupBy{Key: "status", Label: "Status"}).DefaultGroup("title"))
	checkErr("bad defaultGroupDir", larakit.For[app.Post]("posts", "Posts").Groups(larakit.GroupBy{Key: "status", Label: "Status"}).DefaultGroup("status", "sideways"))
}

type metricRow struct {
	ID     string
	Name   string
	Status string
	Count  int
}

func TestDataScreen(t *testing.T) {
	rows := []metricRow{
		{ID: "m1", Name: "Alpha", Status: "ok", Count: 10},
		{ID: "m2", Name: "Beta", Status: "warn", Count: 25},
		{ID: "m3", Name: "=Gamma", Status: "ok", Count: 15},
	}

	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		ds := larakit.Data[metricRow]("metrics", "Metrics", func(context.Context) ([]metricRow, error) {
			return rows, nil
		}).
			Icon("chart").
			Group("System").
			Striped().
			Exportable().
			DefaultSort("-count").
			PerPage(2, 5).
			Columns(
				larakit.Text("name", "Name").Sortable().Searchable(),
				larakit.Badge("status", "Status").Sortable(),
				larakit.Text("count", "Count").Sortable().Summarize(larakit.Sum(), larakit.Avg(), larakit.Min(), larakit.Max(), larakit.Count()),
			).
			Tabs(
				larakit.NewTab[metricRow]("all", "All").Default(),
				larakit.NewTab[metricRow]("ok", "OK").Filter(func(_ context.Context, r metricRow) bool { return r.Status == "ok" }),
			).
			Actions(action.New("ping", "Ping", func(_ context.Context, r *metricRow) (string, error) {
				return fmt.Sprintf("Pinged %s", r.Name), nil
			}).Icon("bell")).
			HeaderActions(larakit.HeaderAction("refresh", "Refresh", func(context.Context) (string, error) {
				return "Refreshed", nil
			}).Icon("refresh"))
		p.Screens = append(p.Screens, ds)
	})

	panel := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	if got := dig(panel, "resources.1.name"); got != "metrics" {
		t.Fatalf("data screen name = %v, want metrics", got)
	}
	if got := dig(panel, "resources.1.table.striped"); got != true {
		t.Errorf("data screen striped = %v, want true", got)
	}

	// Default sort -count => Beta (25), =Gamma (15) on page 1 of size 2.
	page1 := c.GetJSON("/admin/api/metrics").AssertOK().JSON[any]()
	if got := dig(page1, "total"); got != float64(3) {
		t.Errorf("total = %v, want 3", got)
	}
	if got := dig(page1, "lastPage"); got != float64(2) {
		t.Errorf("lastPage = %v, want 2", got)
	}
	if got := dig(page1, "data.0.cells.name"); got != "Beta" {
		t.Errorf("page1 row 0 = %v, want Beta", got)
	}
	if got := dig(page1, "tabCounts.ok"); got != float64(2) {
		t.Errorf("tabCounts.ok = %v, want 2", got)
	}
	if got := dig(page1, "summaries.count.sum"); got != float64(50) {
		t.Errorf("summaries.count.sum = %v, want 50", got)
	}
	if got := dig(page1, "summaries.count.min"); got != float64(10) {
		t.Errorf("summaries.count.min = %v, want 10", got)
	}
	if got := dig(page1, "summaries.count.max"); got != float64(25) {
		t.Errorf("summaries.count.max = %v, want 25", got)
	}

	// Tab + search + page 2.
	okTab := c.GetJSON("/admin/api/metrics?tab=ok&sort=count").AssertOK().JSON[any]()
	if got := dig(okTab, "total"); got != float64(2) {
		t.Errorf("ok tab total = %v, want 2", got)
	}
	if got := dig(okTab, "summaries.count.sum"); got != float64(25) {
		t.Errorf("ok tab sum = %v, want 25", got)
	}
	if got := dig(okTab, "data.0.cells.name"); got != "Alpha" {
		t.Errorf("ok tab sorted row 0 = %v, want Alpha", got)
	}

	// Actions & HeaderActions.
	act := c.PostJSON("/admin/api/metrics/m1/actions/ping", map[string]any{}).AssertOK().JSON[any]()
	if got := dig(act, "message"); got != "Pinged Alpha" {
		t.Errorf("action message = %v, want Pinged Alpha", got)
	}
	hdr := c.PostJSON("/admin/api/metrics/actions/refresh", map[string]any{}).AssertOK().JSON[any]()
	if got := dig(hdr, "message"); got != "Refreshed" {
		t.Errorf("header action message = %v, want Refreshed", got)
	}

	// Export CSV with formula protection.
	exp := c.Get("/admin/api/metrics/export?tab=ok&sort=count").AssertOK()
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(exp.Body, "\xEF\xBB\xBF"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 || records[2][0] != "'=Gamma" {
		t.Errorf("exported records = %v", records)
	}
}

func TestFormlessInlineReorderAndImportPermissions(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Can = func(_ context.Context, perm string) bool {
			return perm != "topics.create"
		}
		p.Screens = []larakit.Screen{
			larakit.For[app.Post]("items", "Items").
				Columns(
					larakit.TextInputColumn("title", "Title"),
					larakit.ToggleColumn("featured", "Featured"),
				).
				Reorderable("priority"),
			larakit.For[app.Topic]("topics", "Topics").
				Columns(larakit.Text("name", "Name")).
				Importable([]larakit.ImportColumn{{Key: "name", Label: "Name", Required: true}}, func(context.Context, map[string]string) error {
					return nil
				}),
		}
	})

	// Without AllowEditCell, row.can.editColumns is omitted.
	list := c.GetJSON("/admin/api/items").AssertOK().JSON[any]()
	if got := dig(list, "data.0.can.editColumns"); got != nil {
		t.Errorf("editColumns should be omitted without AllowEditCell, got %v", got)
	}

	// Inline edit and reorder work even without Form().
	c.PatchJSON("/admin/api/items/1/cell", map[string]any{"column": "title", "value": "Updated Without Form"}).AssertOK()
	if got := dig(c.GetJSON("/admin/api/items/1").AssertOK().JSON[any](), "cells.title"); got != "Updated Without Form" {
		t.Errorf("title = %v, want Updated Without Form", got)
	}
	c.PostJSON("/admin/api/items/reorder", map[string]any{"ids": []string{"2", "1"}}).AssertOK()

	// Import refused when create permission is denied.
	c.WithHeader("Accept", "application/json").Upload("/admin/api/topics/import", nil, webtest.File{
		Field:   "file",
		Name:    "topics.csv",
		Content: []byte("Name\r\nGo\r\n"),
	}).AssertForbidden()
}
