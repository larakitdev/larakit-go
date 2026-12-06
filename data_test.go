package larakit_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	larakit "github.com/larakitdev/larakit-go"
	laravel "go.laravel.com"
	"go.laravel.com/web"
)

type jobRow struct {
	ID     string
	Queue  string
	Status string
	Took   *int
}

func dataPanelCheck(t *testing.T, s larakit.Screen) error {
	t.Helper()
	p := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, Screens: []larakit.Screen{s}}
	return p.Check()
}

func TestDataScreenGroupsPollAndGlobalSearch(t *testing.T) {
	one, three := 1, 3
	rows := []jobRow{
		{ID: "j1", Queue: "mail", Status: "done", Took: &three},
		{ID: "j2", Queue: "default", Status: "failed"},
		{ID: "j3", Queue: "mail", Status: "failed", Took: &one},
		{ID: "j4", Queue: "default", Status: "done"},
	}
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Screens = append(p.Screens, larakit.Data[jobRow]("jobs", "Jobs", func(context.Context) ([]jobRow, error) {
			return rows, nil
		}).
			Columns(
				larakit.Text("queue", "Queue").Sortable().Searchable(),
				larakit.Badge("status", "Status").Searchable(),
				larakit.Text("took", "Took").Sortable().Summarize(larakit.Count(), larakit.Sum()),
			).
			Groups(larakit.GroupBy{Key: "queue", Label: "Queue"}, larakit.GroupBy{Key: "status", Label: "Status"}).
			DefaultGroup("queue", "desc").
			DefaultSort("took").
			Poll(10*time.Second).
			IconActions().
			TextButtons().
			GloballySearchable())
	})

	panel := c.GetJSON("/admin/api/panel").AssertOK().JSON[any]()
	var jobs any
	for _, r := range dig(panel, "resources").([]any) {
		if dig(r, "name") == "jobs" {
			jobs = r
		}
	}
	for path, want := range map[string]any{
		"table.poll": float64(10), "table.iconActions": true, "table.textButtons": true,
		"table.defaultGroup": "queue", "table.defaultGroupDir": "desc", "groups.1.key": "status", "globalSearch": true,
	} {
		if got := dig(jobs, path); got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}

	// The default group (queue, descending) comes first, then the sort (took): mail j3, j1, then default.
	list := c.GetJSON("/admin/api/jobs").AssertOK().JSON[any]()
	var ids []string
	for _, row := range dig(list, "data").([]any) {
		ids = append(ids, dig(row, "id").(string))
	}
	// Within "default", took is empty for both, so they keep their order: j2, j4.
	if got := strings.Join(ids, ","); got != "j3,j1,j2,j4" {
		t.Errorf("order = %s, want j3,j1,j2,j4", got)
	}
	// Count counts the values, not the rows.
	if got := dig(list, "summaries.took.count"); got != float64(2) {
		t.Errorf("count = %v, want 2", got)
	}
	if got := dig(list, "summaries.took.sum"); got != float64(4) {
		t.Errorf("sum = %v, want 4", got)
	}
	asc := c.GetJSON("/admin/api/jobs?group=status&groupDir=asc").AssertOK().JSON[any]()
	if got := dig(asc, "group.dir"); got != "asc" {
		t.Errorf("group.dir = %v, want asc", got)
	}
	if got := dig(asc, "data.0.cells.status"); got != "done" {
		t.Errorf("grouped by status, first = %v, want done", got)
	}
	c.GetJSON("/admin/api/jobs?group=nope").AssertStatus(422)
	c.GetJSON("/admin/api/jobs?groupDir=sideways").AssertStatus(422)

	found := c.GetJSON("/admin/api/search?q=fail").AssertOK().JSON[any]()
	var group any
	for _, g := range dig(found, "groups").([]any) {
		if dig(g, "screen") == "jobs" {
			group = g
		}
	}
	if got := len(dig(group, "results").([]any)); got != 2 {
		t.Fatalf("search results = %d, want 2", got)
	}
	if got := dig(group, "results.0.id"); got != "j2" {
		t.Errorf("first result = %v, want j2", got)
	}
	if got := dig(group, "results.0.title"); got != "default" {
		t.Errorf("first title = %v, want default", got)
	}
}

func TestDataScreenMapRows(t *testing.T) {
	var rows []map[string]any
	if err := json.Unmarshal([]byte(`[
		{"id": "a", "queue": "mail", "attempts": 3, "meta": {"host": "web-1"}},
		{"id": "b", "queue": "default", "attempts": 1, "meta": {"host": "web-2"}},
		{"id": "c", "queue": "mail", "meta": null}
	]`), &rows); err != nil {
		t.Fatal(err)
	}
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Screens = append(p.Screens, larakit.Data[map[string]any]("queue", "Queue", func(context.Context) ([]map[string]any, error) {
			return rows, nil
		}).
			Columns(
				larakit.Text("queue", "Queue").Searchable(),
				larakit.Text("attempts", "Attempts").Sortable().Summarize(larakit.Sum(), larakit.Count()),
				larakit.Text("meta.host", "Host").Searchable(),
			).
			DefaultSort("-attempts").
			Groups(larakit.GroupBy{Key: "queue", Label: "Queue"}))
	})
	list := c.GetJSON("/admin/api/queue").AssertOK().JSON[any]()
	if got := dig(list, "data.0.id"); got != "a" {
		t.Errorf("first id = %v, want a", got)
	}
	if got := dig(list, "data.0.cells.meta.host"); got != "web-1" {
		t.Errorf("host = %v, want web-1", got)
	}
	if got := dig(list, "summaries.attempts.sum"); got != float64(4) {
		t.Errorf("sum = %v, want 4", got)
	}
	if got := dig(list, "summaries.attempts.count"); got != float64(2) {
		t.Errorf("count = %v, want 2", got)
	}
	searched := c.GetJSON("/admin/api/queue?search=WEB-2").AssertOK().JSON[any]()
	if got := dig(searched, "total"); got != float64(1) {
		t.Errorf("searched total = %v, want 1", got)
	}
}

func TestDataScreenChecks(t *testing.T) {
	load := func(context.Context) ([]jobRow, error) { return nil, nil }
	for name, s := range map[string]larakit.Screen{
		"global without a searchable column": larakit.Data[jobRow]("jobs", "Jobs", load).Columns(larakit.Text("queue", "Queue")).GloballySearchable(),
		"group not on the row":               larakit.Data[jobRow]("jobs", "Jobs", load).Groups(larakit.GroupBy{Key: "nope", Label: "Nope"}),
		"two groups with one key":            larakit.Data[jobRow]("jobs", "Jobs", load).Groups(larakit.GroupBy{Key: "queue", Label: "A"}, larakit.GroupBy{Key: "queue", Label: "B"}),
		"default group not in groups":        larakit.Data[jobRow]("jobs", "Jobs", load).Groups(larakit.GroupBy{Key: "queue", Label: "Queue"}).DefaultGroup("status"),
		"default group direction":            larakit.Data[jobRow]("jobs", "Jobs", load).Groups(larakit.GroupBy{Key: "queue", Label: "Queue"}).DefaultGroup("queue", "up"),
		"sum of text":                        larakit.Data[jobRow]("jobs", "Jobs", load).Columns(larakit.Text("queue", "Queue").Summarize(larakit.Sum())),
		"two counts":                         larakit.Data[jobRow]("jobs", "Jobs", load).Columns(larakit.Text("took", "Took").Summarize(larakit.Count(), larakit.Count())),
		"summary key not on the row":         larakit.Data[jobRow]("jobs", "Jobs", load).Columns(larakit.Text("nope", "Nope").Summarize(larakit.Count())),
	} {
		if err := dataPanelCheck(t, s); err == nil || !strings.HasPrefix(err.Error(), "larakit: ") {
			t.Errorf("%s: err = %v, want a larakit error", name, err)
		}
	}
	ok := larakit.Data[map[string]any]("rows", "Rows", func(context.Context) ([]map[string]any, error) { return nil, nil }).
		Columns(larakit.Text("total", "Total").Summarize(larakit.Sum()))
	if err := dataPanelCheck(t, ok); err != nil {
		t.Errorf("a sum of a map's values: %v", err)
	}
}
