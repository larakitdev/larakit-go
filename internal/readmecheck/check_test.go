package admin

import (
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"

	models "github.com/larakitdev/larakit/go/internal/testapp/app"
)

// The panel of the README passes every check and starts. Keep it the same as the README.
func TestTheReadmePanelStarts(t *testing.T) {
	o := models.Options()
	o.Packages = []laravel.Package{Panel()}
	laraveltest.New(t, o, laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite::memory:"}), laraveltest.RefreshDatabase)
}
