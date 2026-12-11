package larakit_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/model"
	"go.laravel.com/web"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
)

// WorkerInput has the worker's own types.
type WorkerInput struct {
	Name   string `json:"name"`
	BossID *int64 `json:"boss_id"`
}

// WorkerPointers has a pointer where the worker has none, and none where it has one.
type WorkerPointers struct {
	Name   *string `json:"name"`
	BossID int64   `json:"boss_id"`
}

func workersWith(t *testing.T, form func(*larakit.Resource[Worker]) *larakit.Resource[Worker]) *Worker {
	t.Helper()
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Screens = append(p.Screens, form(larakit.For[Worker]("workers", "Workers").Columns(larakit.Text("name", "Name"))))
	})
	made := c.PostJSON("/admin/api/workers", map[string]any{"name": "Dan", "boss_id": 1}).AssertStatus(http.StatusCreated).JSON[map[string]any]()
	id := fmt.Sprint(made["id"])
	w, err := model.Query[Worker]().Find(c.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if w.Name != "Dan" || w.BossID == nil || *w.BossID != 1 {
		t.Fatalf("create copied %+v", w)
	}
	version := c.GetJSON("/admin/api/workers/" + id).AssertOK().JSON[map[string]any]()["version"].(string)
	c.WithHeader("X-Larakit-Version", version).PutJSON("/admin/api/workers/"+id, map[string]any{"name": "Eve", "boss_id": 2}).AssertOK()
	if w, err = model.Query[Worker]().Find(c.Context(), id); err != nil {
		t.Fatal(err)
	}
	return &w
}

func TestAFormWithoutFillCopiesTheInput(t *testing.T) {
	w := workersWith(t, func(r *larakit.Resource[Worker]) *larakit.Resource[Worker] {
		return r.Form[WorkerInput](nil, larakit.TextInput("name", "Name"), larakit.TextInput("boss_id", "Boss").Numeric())
	})
	if w.Name != "Eve" || w.BossID == nil || *w.BossID != 2 {
		t.Fatalf("edit copied %+v", w)
	}
}

func TestAFormWithoutFillCopiesThroughAPointer(t *testing.T) {
	w := workersWith(t, func(r *larakit.Resource[Worker]) *larakit.Resource[Worker] {
		return r.Form[WorkerPointers](nil, larakit.TextInput("name", "Name"), larakit.TextInput("boss_id", "Boss").Numeric())
	})
	if w.Name != "Eve" || w.BossID == nil || *w.BossID != 2 {
		t.Fatalf("edit copied %+v", w)
	}
}

func TestAFormWithoutFillNeedsAFieldOfTheSameNameAndType(t *testing.T) {
	type input struct {
		Title    string `json:"title"`
		Priority string `json:"priority"` // an int64 in Post
		Password string `json:"password"` // none in Post
	}
	err := checkScreen(larakit.For[app.Post]("posts", "Posts").Form[input](nil,
		larakit.TextInput("title", "Title"),
		larakit.TextInput("priority", "Priority"),
	))
	for _, want := range []string{
		"larakit: posts: input.Priority has no field of the same name and type in Post; write fill to copy it",
		"larakit: posts: input.Password has no field of the same name and type in Post; write fill to copy it",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	if err != nil && strings.Contains(err.Error(), "Title") {
		t.Errorf("title is copied, got %v", err)
	}
}

func TestAFormWithoutFillDoesNotCopyARelationshipOrAPassword(t *testing.T) {
	type input struct {
		Title  string  `json:"title"`
		Topics []int64 `json:"topics"`
		Note   string  `json:"note"`
	}
	err := checkScreen(larakit.For[app.Post]("posts", "Posts").Form[input](nil,
		larakit.TextInput("title", "Title"),
		larakit.SelectMany[app.Topic]("topics", "Topics", "name", nil),
		larakit.TextInput("note", "Note").Password(),
	))
	for _, want := range []string{
		"larakit: posts: input.Topics is for a relationship, which is not copied by itself; write fill to set it (with larakit.Related)",
		"larakit: posts: input.Note is a password, which is not copied by itself; write fill to hash it",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}

func doctorWith(t *testing.T, s larakit.Screen) string {
	t.Helper()
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.Access = func(*web.Request) bool { return true }
		p.Screens = append(p.Screens, s)
	})
	return c.Command("larakit:doctor").Stderr
}

func TestDoctorWarnsAboutACopyThatFillLeavesOut(t *testing.T) {
	forgets := larakit.For[Worker]("workers", "Workers").Form(func(in WorkerInput, w *Worker) { w.Name = in.Name },
		larakit.TextInput("name", "Name"), larakit.TextInput("boss_id", "Boss").Numeric())
	out := doctorWith(t, forgets)
	if !strings.Contains(out, "larakit: workers: fill never copies WorkerInput.BossID to Worker.BossID") {
		t.Errorf("want a warning about BossID, got %s", out)
	}
	if strings.Contains(out, "WorkerInput.Name") || strings.Contains(out, "larakit: posts:") {
		t.Errorf("want no other warning about a copy, got %s", out)
	}

	copies := larakit.For[Worker]("workers", "Workers").Form(func(in WorkerInput, w *Worker) { w.Name, w.BossID = in.Name, in.BossID },
		larakit.TextInput("name", "Name"), larakit.TextInput("boss_id", "Boss").Numeric())
	if out := doctorWith(t, copies); strings.Contains(out, "fill never copies") {
		t.Errorf("want no warning, got %s", out)
	}

	panics := larakit.For[Worker]("workers", "Workers").Form(func(in WorkerInput, w *Worker) { panic("no") },
		larakit.TextInput("name", "Name"), larakit.TextInput("boss_id", "Boss").Numeric())
	if out := doctorWith(t, panics); !strings.Contains(out, "larakit: workers: fill couldn't be checked: it panicked when every field of WorkerInput was set: no") {
		t.Errorf("want a warning about the panic, got %s", out)
	}
}
