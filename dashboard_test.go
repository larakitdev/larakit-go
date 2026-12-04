package larakit_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	larakit "github.com/larakitdev/larakit/go"
	"github.com/larakitdev/larakit/go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func points(context.Context) ([]larakit.Point, error) { return nil, nil }

func all(_ context.Context, q *model.Builder[app.Post]) *model.Builder[app.Post] { return q }

func TestWidgetsAreChecked(t *testing.T) {
	for name, widgets := range map[string][]*larakit.Widget{
		"nil":      {nil},
		"empty":    {{}},
		"name":     {larakit.BarChart("Bad name", "", points)},
		"twice":    {larakit.BarChart("a", "", points), larakit.LineChart("a", "", points)},
		"no load":  {larakit.Stats("a", "", nil)},
		"no query": {larakit.List[app.Post]("a", "", 5, nil)},
		"poll":     {larakit.BarChart("a", "", points).Poll(time.Second)},
		"limit":    {larakit.List("a", "", 0, all)},
		"column":   {larakit.List("a", "", 5, all, larakit.Text("nope", ""))},
	} {
		p := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, Dashboard: widgets}
		if err := p.Register(nil); err == nil || !strings.HasPrefix(err.Error(), "larakit: ") {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestOneBrokenWidgetLeavesTheOthers(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Dashboard = append(p.Dashboard,
			larakit.BarChart("broken", "", func(context.Context) ([]larakit.Point, error) { return nil, errors.New("secret detail") }),
			larakit.BarChart("nan", "", func(context.Context) ([]larakit.Point, error) {
				return []larakit.Point{{Label: "x", Value: math.NaN()}}, nil
			}),
			larakit.BarChart("empty", "", points),
		)
	})
	c.GetJSON("/admin/api/panel").AssertOK()
	for _, name := range []string{"broken", "nan"} {
		c.GetJSON("/admin/api/dashboard/" + name).AssertStatus(500)
	}
	c.GetJSON("/admin/api/dashboard/overview").AssertOK()
	if got := c.GetJSON("/admin/api/dashboard/empty").Body; strings.TrimSpace(got) != `{"points":[]}` {
		t.Errorf("empty chart: %s", got)
	}
}

func TestSeriesAreChecked(t *testing.T) {
	nan := func(labels []string, series ...larakit.Series) func(context.Context) ([]string, []larakit.Series, error) {
		return func(context.Context) ([]string, []larakit.Series, error) { return labels, series, nil }
	}
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Dashboard = append(p.Dashboard,
			larakit.LineSeries("s-nan", "", nan([]string{"x"}, larakit.Series{Label: "a", Values: []float64{math.Inf(1)}})),
			larakit.LineSeries("s-short", "", nan([]string{"x", "y"}, larakit.Series{Label: "a", Values: []float64{1}})),
			larakit.BarSeries("s-many", "", nan(nil, make([]larakit.Series, 5)...)),
			larakit.BarSeries("s-empty", "", nan(nil)),
		)
	})
	for _, name := range []string{"s-nan", "s-short", "s-many"} {
		c.GetJSON("/admin/api/dashboard/" + name).AssertStatus(500)
	}
	if got := strings.TrimSpace(c.GetJSON("/admin/api/dashboard/s-empty").Body); !strings.Contains(got, `"labels":[]`) || !strings.Contains(got, `"series":[]`) {
		t.Errorf("empty: %s", got)
	}
}

func TestDates(t *testing.T) {
	var got larakit.DateRange
	start := func(days int) func(string) int {
		c := client(t, func(o *laravel.Options) {
			p := o.Packages[0].(*larakit.Panel)
			p.Dates = days
			p.Dashboard = append(p.Dashboard, larakit.Stats("range", "", func(ctx context.Context) ([]larakit.Stat, error) {
				got = larakit.Dates(ctx)
				return nil, nil
			}))
		})
		return func(query string) int { return c.GetJSON("/admin/api/dashboard/range" + query).Status }
	}
	ask := start(30)
	if ask(""); len(got.Days()) != 30 || !got.Until.After(time.Now()) {
		t.Errorf("default: %v", got)
	}
	if ask("?from=2024-01-01&to=2024-01-31"); len(got.Days()) != 31 || got.Previous().From.Format(time.DateOnly) != "2023-12-01" || !got.Previous().Until.Equal(got.From) {
		t.Errorf("chosen: %v", got)
	}
	ask = start(0)
	if status := ask("?from=x"); status != 200 || len(got.Days()) != 7 {
		t.Errorf("no filter: %d %v", status, got)
	}
	for _, days := range []int{-1, 367} {
		p := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, Dates: days}
		if p.Check() == nil {
			t.Errorf("%d days passed", days)
		}
	}
}

func TestListQueriesDoNotGrowWithRows(t *testing.T) {
	n := 0
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Dashboard = append(p.Dashboard, larakit.List("many", "", 30, all, larakit.Text("user.name", "")), larakit.List("one", "", 1, all, larakit.Text("user.name", "")))
		o.QueryListener = func(context.Context, db.ExecutedQuery) { n++ }
	})
	count := func(name string) int { n = 0; c.GetJSON("/admin/api/dashboard/" + name).AssertOK(); return n }
	if one, many := count("one"), count("many"); one != many || one == 0 {
		t.Errorf("1 row ran %d queries, 30 rows ran %d", one, many)
	}
}
