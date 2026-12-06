package larakit_test

import (
	"context"
	"strings"
	"testing"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

type proofInput struct {
	Proof string `json:"proof"`
}

func (in *proofInput) Rules() validation.Rules {
	return validation.For(in, rule.Field(&in.Proof, rule.Required))
}

type docsInput struct {
	Docs []string `json:"docs"`
}

func (in *docsInput) Rules() validation.Rules {
	return validation.For(in, rule.Field(&in.Docs, rule.Required))
}

type logoInput struct {
	Logo string `json:"logo"`
}

func (in *logoInput) Rules() validation.Rules {
	return validation.For(in, rule.Field(&in.Logo, rule.Required))
}

// The files of an action's form go to the action's own address and come back to the action as stored paths
// (conformance/action-uploads.json). The panel's posts have a row action with a picture, which may not run on post 1,
// and a header action with up to two files of 1 KB; the topbar has an action with a picture; users have their posts
// as a relation manager. Tenants: Acme has the drafts, Beta the published posts.
func TestActionUploadConformance(t *testing.T) {
	runCases(t, "../protocol/conformance/action-uploads.json", client(t, func(o *laravel.Options) {
		withInertia(o)
		p := o.Packages[0].(*larakit.Panel)
		p.Tenancy(func(context.Context) ([]larakit.Tenant, error) {
			return []larakit.Tenant{{ID: "acme", Name: "Acme Corp"}, {ID: "beta", Name: "Beta Labs"}}, nil
		})
		posts := func() *larakit.Resource[app.Post] {
			return app.Posts().Query(func(ctx context.Context, q *model.Builder[app.Post]) *model.Builder[app.Post] {
				return q.Where("status", "=", map[string]string{"acme": "draft", "beta": "published"}[larakit.TenantID(ctx)])
			}).Actions(
				larakit.Ask("attach", "Attach", func(_ context.Context, post *app.Post, in proofInput) (string, error) {
					return "Attached " + in.Proof + " to " + post.Title, nil
				}, larakit.FileUpload("proof", "Proof").Image().MaxSize(2048)).
					Authorize(func(_ context.Context, post *app.Post) bool { return post.ID != 1 }),
			).HeaderActions(
				larakit.HeaderAsk("docs", "Documents", func(_ context.Context, in docsInput) (string, error) {
					return "Got " + strings.Join(in.Docs, " "), nil
				}, larakit.FileUpload("docs", "Documents").Multiple().MaxItems(2).MaxSize(1)),
			)
		}
		for i, s := range p.Screens {
			if _, ok := s.(*larakit.Resource[app.Post]); ok {
				p.Screens[i] = posts()
			}
		}
		p.Screens = append(p.Screens, larakit.For[app.User]("users", "Users").Columns(larakit.Text("name", "Name")).Relations(larakit.HasMany[app.User, app.Post]("posts", "Posts", "user_id", posts())))
		p.TopbarAction(larakit.HeaderAsk("logo", "Logo", func(_ context.Context, in logoInput) (string, error) {
			return "Logo " + in.Logo, nil
		}, larakit.FileUpload("logo", "Logo").Image()))
	}, laraveltest.FakeDisk()))
}

// A file field of an action's form can't be inside a repeater, as in a screen's form.
func TestActionFormFileInRepeaterIsRefused(t *testing.T) {
	a := larakit.HeaderAsk("x", "X", func(context.Context, logoInput) (string, error) { return "", nil },
		larakit.Repeater("rows", "Rows", larakit.FileUpload("logo", "Logo")))
	p := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }}
	p.TopbarAction(a)
	if err := p.Check(); err == nil || !strings.Contains(err.Error(), "file") {
		t.Fatalf("want a refusal of a file in a repeater, got %v", err)
	}
}
