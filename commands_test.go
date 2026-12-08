package larakit_test

import (
	"strconv"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	larakit "github.com/larakitdev/larakit-go"
	"github.com/larakitdev/larakit-go/internal/testapp/app"
)

func TestMakeUserAsks(t *testing.T) {
	c, _ := authClient(t, nil)
	c.Command("larakit:user",
		laraveltest.Answer("Name", "Cy"),
		laraveltest.Answer("Email", "cy@example.com"),
		laraveltest.Answer("Password", "secret-password"),
	).AssertSuccessful().AssertErrorOutputContains("cy@example.com can sign in at /admin/login. Their id is ")
	c.PostJSON("/admin/api/auth/login", map[string]any{"email": "cy@example.com", "password": "secret-password"}).AssertOK()
	c.GetJSON("/admin/api/panel").AssertOK().AssertJSONPath("user.name", "Cy")
}

func TestMakeUserTakesFlags(t *testing.T) {
	c, _ := authClient(t, nil)
	c.Command("larakit:user --name Di --email di@example.com --password long-enough").AssertSuccessful()
	c.PostJSON("/admin/api/auth/login", map[string]any{"email": "di@example.com", "password": "long-enough"}).AssertOK()
}

func TestMakeUserTakesThePasswordFromTheEnvironment(t *testing.T) {
	// larakit install hands the password over this way: a flag shows in the process list.
	t.Setenv("LARAKIT_USER_PASSWORD", "from-the-env")
	c, _ := authClient(t, nil)
	c.Command("larakit:user --name Di --email di@example.com").AssertSuccessful()
	c.PostJSON("/admin/api/auth/login", map[string]any{"email": "di@example.com", "password": "from-the-env"}).AssertOK()
}

func TestMakeUserChecksTheAnswers(t *testing.T) {
	c, _ := authClient(t, nil)
	c.Command("larakit:user --name Ada --email ada@example.com --password long-enough").
		AssertFailed().AssertErrorOutputContains("another account uses ada@example.com. Their id is ")
	c.Command("larakit:user --name Di --email di --password long-enough").
		AssertFailed().AssertErrorOutputContains("enter an email address")
	c.Command("larakit:user --name Di --email di@example.com --password short").
		AssertFailed().AssertErrorOutputContains("at least 8 characters")
}

func TestMakeUserNeedsAuth(t *testing.T) {
	client(t, nil).Command("larakit:user --name Di --email di@example.com --password long-enough").
		AssertFailed().AssertErrorOutputContains("the panel has no sign-in page of its own")
}

func TestDoctor(t *testing.T) {
	c, _ := authClient(t, nil)
	c.Command("larakit:doctor").
		AssertErrorOutputContains("APP_KEY is set.").
		AssertErrorOutputContains("The database answers.").
		AssertErrorOutputContains("2 people can sign in at /admin/login.")
	if _, err := db.Table("members").Delete(c.Context()); err != nil {
		t.Fatal(err)
	}
	c.Command("larakit:doctor").AssertErrorOutputContains("Nobody can sign in yet. Add someone with larakit:user.")
}

// Stranger is a user whose table no migration makes.
type Stranger struct {
	ID       int64
	Name     string
	Email    string
	Password string `json:"-"`
}

func (Stranger) TableName() string { return "larakit_strangers" }

func (s Stranger) AuthIdentifier() string  { return strconv.FormatInt(s.ID, 10) }
func (s Stranger) AuthPassword() string    { return s.Password }
func (Stranger) AuthRememberToken() string { return "" }

func TestDoctorFindsAMissingTable(t *testing.T) {
	c := client(t, func(o *laravel.Options) {
		o.Packages[0].(*larakit.Panel).Auth = larakit.Auth[Stranger]()
	})
	c.Command("larakit:doctor").AssertExitCode(1).AssertErrorOutputContains("The table larakit_strangers is missing")
}

// In production, larakit:doctor warns about a panel without a Content-Security-Policy of its own. It can't see a
// policy that the application's middleware or a proxy adds, so the warning says so.
func TestDoctorWarnsAboutAPanelWithoutAPolicy(t *testing.T) {
	const warning = "The panel sends no Content-Security-Policy of its own"
	doctor := func(env, csp string) *laraveltest.CommandResult {
		o := app.Options()
		testTables(&o)
		o.Migrations = append(o.Migrations, larakit.RolesMigrations...)
		o.Packages[0].(*larakit.Panel).CSP = csp
		c := laraveltest.New(t, o, laraveltest.Env(map[string]string{"DATABASE_URL": database(), "APP_ENV": env, "APP_DEBUG": "false"}), laraveltest.RefreshDatabase)
		return c.Command("larakit:doctor")
	}
	doctor("production", "").AssertErrorOutputContains(warning).AssertErrorOutputContains("If your application or a proxy sends one")
	doctor("production", "default-src 'self'").AssertErrorOutputMissing(warning)
	doctor("local", "").AssertErrorOutputMissing(warning)
}
