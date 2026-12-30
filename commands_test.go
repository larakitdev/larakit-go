package larakit_test

import (
	"strconv"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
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

func TestMakeUserOffersANewPasswordWhenTheEmailIsTaken(t *testing.T) {
	c, _ := authClient(t, nil)
	c.Command("larakit:user",
		laraveltest.Answer("Name", "Ada"),
		laraveltest.Answer("Email", "ada@example.com"),
		laraveltest.Answer("ada@example.com has an account already. Give it a new password?", "yes"),
		laraveltest.Answer("New password", "new-password"),
	).AssertSuccessful().AssertErrorOutputContains("ada@example.com has a new password and can sign in at /admin/login. Their id is ")
	c.PostJSON("/admin/api/auth/login", map[string]any{"email": "ada@example.com", "password": "new-password"}).AssertOK()

	c.Command("larakit:user",
		laraveltest.Answer("Name", "Bob"),
		laraveltest.Answer("Email", "bob@example.com"),
		laraveltest.Answer("bob@example.com has an account already. Give it a new password?", "no"),
	).AssertFailed().AssertErrorOutputContains("another account uses bob@example.com. Their id is ")
}

func TestResetUser(t *testing.T) {
	c, _ := authClient(t, nil)
	c.PostJSON("/admin/api/auth/login", map[string]any{"email": "ada@example.com", "password": "password"}).AssertOK()
	c.GetJSON("/admin/api/panel").AssertOK()
	c.Command("larakit:user --reset --email ada@example.com --password new-password").
		AssertSuccessful().AssertErrorOutputContains("ada@example.com has a new password and can sign in at /admin/login. Their id is ")
	// Whoever was signed in with the old password no longer is.
	c.GetJSON("/admin/api/panel").AssertStatus(401)
	c.PostJSON("/admin/api/auth/login", map[string]any{"email": "ada@example.com", "password": "password"}).AssertStatus(422)
	c.PostJSON("/admin/api/auth/login", map[string]any{"email": "ada@example.com", "password": "new-password"}).AssertOK()
	c.GetJSON("/admin/api/panel").AssertOK().AssertJSONPath("user.name", "Ada")
}

func TestResetUserChecksTheAnswers(t *testing.T) {
	c, _ := authClient(t, nil)
	c.Command("larakit:user --reset --email cy@example.com --password long-enough").
		AssertFailed().AssertErrorOutputContains("no account uses cy@example.com")
	c.Command("larakit:user --reset --email ada@example.com --password short").
		AssertFailed().AssertErrorOutputContains("at least 8 characters")
	c.Command("larakit:user --reset --name Eve --email ada@example.com --password long-enough").
		AssertFailed().AssertErrorOutputContains("leave --name out")
}

func TestDoctorFindsPasswordsThatAreNotHashed(t *testing.T) {
	const warning = "can't sign in, as their password isn't hashed"
	c, _ := authClient(t, nil)
	c.Command("larakit:doctor").AssertErrorOutputMissing(warning)
	if _, err := db.Table("members").Where("email", "=", "ada@example.com").Update(c.Context(), db.Values{"password": "password"}); err != nil {
		t.Fatal(err)
	}
	// An empty password is that of someone who signs in another way.
	if _, err := db.Table("members").Where("email", "=", "bob@example.com").Update(c.Context(), db.Values{"password": ""}); err != nil {
		t.Fatal(err)
	}
	c.Command("larakit:doctor").AssertErrorOutputContains("1 person " + warning + " (id ").AssertErrorOutputContains("1 person can sign in at /admin/login.")
	c.Command("larakit:user --reset --email ada@example.com --password new-password").AssertSuccessful()
	c.Command("larakit:doctor").AssertErrorOutputMissing(warning).AssertErrorOutputContains("2 people can sign in at /admin/login.")
}

// With passwords off, nobody's password matters and no reset email is sent, so larakit:doctor says nothing of them.
func TestDoctorWithPasswordsOff(t *testing.T) {
	// Each half has a test of its own, so the first one's database transaction ends before the second one starts.
	start := func(t *testing.T, noPassword bool) *laraveltest.Client {
		c := client(t, func(o *laravel.Options) {
			withInertia(o)
			withAuth(o, func(p *larakit.Panel) {
				sso := ssoPlugin("")
				sso.NoPassword = noPassword
				p.Plugins = append(p.Plugins, sso)
			})
			o.Config.App.Env, o.Config.Mail.Mailer = "production", "log"
			o.Config.Queue.Default = "database"
			o.Config.Queue.Connections = map[string]config.QueueConnection{"database": {Driver: "database", Table: "no_jobs"}}
		})
		seedMembers(t, c.Context())
		if _, err := db.Table("members").Where("email", "=", "ada@example.com").Update(c.Context(), db.Values{"password": "password"}); err != nil {
			t.Fatal(err)
		}
		return c
	}
	t.Run("on", func(t *testing.T) {
		start(t, false).Command("larakit:doctor").AssertErrorOutputContains("password isn't hashed").
			AssertErrorOutputContains("The table no_jobs is missing").
			AssertErrorOutputContains("MAIL_MAILER is log in production").AssertErrorOutputContains("1 person can sign in at /admin/login.")
	})
	t.Run("off", func(t *testing.T) {
		c := start(t, true)
		c.Command("larakit:doctor").AssertErrorOutputMissing("password isn't hashed").AssertErrorOutputMissing("no_jobs").
			AssertErrorOutputMissing("MAIL_MAILER").AssertErrorOutputMissing("can sign in at").
			AssertErrorOutputContains("Passwords are off: a plugin signs people in at /admin/login. The users' table has 2 people.")
		// The table says who has an account, not who can sign in, so an empty one is no reason to add someone.
		for _, gone := range []struct{ email, left string }{{"bob@example.com", "1 person"}, {"ada@example.com", "0 people"}} {
			if _, err := db.Table("members").Where("email", "=", gone.email).Delete(c.Context()); err != nil {
				t.Fatal(err)
			}
			c.Command("larakit:doctor").AssertErrorOutputMissing("Nobody can sign in yet").
				AssertErrorOutputContains("The users' table has " + gone.left + ".")
		}
	})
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
