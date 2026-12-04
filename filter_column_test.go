package larakit_test

import (
	"testing"

	laravel "go.laravel.com"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
)

// A filter whose name is not its column finds what the filter named after the column finds.
func TestFiltersFollowTheirColumn(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Screens = append(p.Screens, larakit.For[app.Post]("renamed", "Renamed").Filters(
			larakit.DateFilter[app.Post]("made", "Made").Column("created_at"),
			larakit.EmptyFilter[app.Post]("blank", "Blank").Column("tags"),
			larakit.YesNoFilter[app.Post]("shown", "Shown").Column("featured"),
		))
	})
	total := func(path string) float64 {
		t.Helper()
		return c.GetJSON(path).AssertOK().JSON[map[string]any]()["total"].(float64)
	}
	for renamed, own := range map[string]string{
		"filter.blank=yes":                    "filter.tags=yes",
		"filter.blank=no":                     "filter.tags=no",
		"filter.made=2020-01-01&filter.made=": "filter.created_at=2020-01-01&filter.created_at=",
		"filter.made=&filter.made=2000-01-01": "filter.created_at=&filter.created_at=2000-01-01",
	} {
		if got, want := total("/admin/api/renamed?"+renamed), total("/admin/api/posts?"+own); got != want {
			t.Errorf("%s: %v records, want %v", renamed, got, want)
		}
	}
	if total("/admin/api/renamed?filter.blank=yes")+total("/admin/api/renamed?filter.blank=no") != total("/admin/api/renamed") {
		t.Error("blank does not split the records")
	}
}
