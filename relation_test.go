package larakit_test

import (
	"context"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
	"go.laravel.com/web"
)

type Worker struct {
	ID     int64
	Name   string
	BossID *int64
	Boss   *Worker `model:"belongs_to"`
}

// testTables are the tables of the tests. PostgreSQL and MySQL are migrated once for all the tests of the package,
// with the migrations of the first client, so every client has every table.
func testTables(o *laravel.Options) {
	workers(o)
	orderMigrations(o)
	o.Migrations = append(o.Migrations, db.Migration{Name: "9999_create_members", Run: createMembers})
}

// workers is a table of people and their bosses.
func workers(o *laravel.Options) {
	o.Migrations = append(o.Migrations, db.Migration{Name: "2026_12_03_000009_workers", Run: func(ctx context.Context) error {
		if err := schema.Create(ctx, "workers", func(t *schema.Blueprint) {
			t.ID()
			t.String("name")
			t.ForeignID("boss_id").Nullable()
		}); err != nil {
			return err
		}
		var boss *int64
		for _, name := range []string{"Ali", "Bea", "Cem"} {
			w := Worker{Name: name, BossID: boss}
			if err := model.Create(ctx, &w); err != nil {
				return err
			}
			boss = &w.ID
		}
		return nil
	}})
}

// A table that refers to itself, two steps deep: Cem's boss is Bea, hers is Ali.
func TestSortAndSearchThroughTheSameTable(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Access = func(*web.Request) bool { return true }
		p.Screens = append(p.Screens, larakit.For[Worker]("workers", "Workers").Columns(
			larakit.Text("name", "Name"),
			larakit.Text("boss.name", "Boss").Sortable(),
			larakit.Text("boss.boss.name", "Boss of boss").Searchable(),
		))
	})
	got := c.GetJSON("/admin/api/workers?search=ali").AssertOK().JSON[any]()
	if dig(got, "total") != 1.0 || dig(got, "data.0.cells.name") != "Cem" {
		t.Errorf("search: %v", got)
	}
	got = c.GetJSON("/admin/api/workers?sort=-boss.name").AssertOK().JSON[any]()
	if dig(got, "total") != 3.0 {
		t.Errorf("sort dropped the worker without a boss: %v", got)
	}
}
