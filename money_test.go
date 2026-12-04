package larakit_test

import (
	"strings"
	"testing"

	"go.laravel.com/web"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
)

func TestCentsAreForMoney(t *testing.T) {
	panel := func(c larakit.Column) *larakit.Panel {
		return &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true },
			Screens: []larakit.Screen{larakit.For[app.Post]("posts", "Posts").Columns(c)}}
	}
	if err := panel(larakit.Text("title", "Title").Money("EUR").Cents()).Check(); err != nil {
		t.Errorf("money in cents: %v", err)
	}
	if err := panel(larakit.Text("title", "Title").Number(2).Cents()).Check(); err == nil || !strings.Contains(err.Error(), "only Money") {
		t.Errorf("a number in cents: %v", err)
	}
}
