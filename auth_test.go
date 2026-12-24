package larakit_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/web"

	larakit "github.com/larakitdev/larakit-go"
)

// Member is a person who signs in to the test panel with an email and a password.
type Member struct {
	ID            int64
	Name          string
	Email         string
	Password      string  `json:"-"`
	RememberToken *string `json:"-"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (m Member) AuthIdentifier() string { return strconv.FormatInt(m.ID, 10) }
func (m Member) AuthPassword() string   { return m.Password }
func (m Member) AuthRememberToken() string {
	if m.RememberToken == nil {
		return ""
	}
	return *m.RememberToken
}

func createMembers(ctx context.Context) error {
	return db.From(ctx).Schema().Create(ctx, "members", func(table *db.Blueprint) {
		table.ID()
		table.String("name")
		table.String("email").Unique()
		table.String("password")
		table.RememberToken()
		table.Timestamps()
	})
}

// seedMembers adds Ada and Bob, who both sign in with "password".
func seedMembers(t *testing.T, ctx context.Context) {
	t.Helper()
	password, err := hash.Make(ctx, "password")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range [][2]string{{"Ada", "ada@example.com"}, {"Bob", "bob@example.com"}} {
		if err := db.Table("members").Insert(ctx, db.Values{"name": m[0], "email": m[1], "password": password, "created_at": time.Now(), "updated_at": time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
}

// authClient is the test panel with its own sign-in page, for members.
func authClient(t *testing.T, change func(p *larakit.Panel)) (*laraveltest.Client, *mailtest.Fake) {
	c := client(t, func(o *laravel.Options) {
		withInertia(o)
		withAuth(o, change)
	})
	seedMembers(t, c.Context())
	return c, mailtest.New(c)
}

// withAuth gives the test panel its own sign-in page, for members.
func withAuth(o *laravel.Options, change func(p *larakit.Panel)) {
	p := o.Packages[0].(*larakit.Panel)
	p.Access = func(r *web.Request) bool { return auth.Check(r) }
	p.User = nil
	p.Auth = larakit.Auth[Member]()
	if change != nil {
		change(p)
	}
	middleware := o.Middleware
	o.Middleware = func(m *laravel.Middleware, cfg *config.Config) {
		if middleware != nil {
			middleware(m, cfg)
		}
		m.Web.Append(auth.Session[Member]{})
	}
	if o.Config == nil {
		o.Config = laraveltest.Config()
	}
	o.Config.Hashing.Rounds = hash.MinRounds
}

func TestAuthConformance(t *testing.T) {
	c, _ := authClient(t, nil)
	runCases(t, "../protocol/conformance/auth.json", c)
}

func TestGuestsGoToTheSignInPage(t *testing.T) {
	c, _ := authClient(t, nil)
	c.Get("/admin").AssertRedirect("/admin/login")
	c.WithHeader("X-Inertia", "true").Get("/admin/login").AssertOK().AssertInertia(larakit.LoginPage).
		AssertProp("auth.home", "/admin").AssertProp("auth.login", "/admin/login")
	c.PostJSON("/admin/api/auth/login", map[string]any{"email": "ada@example.com", "password": "password"}).AssertOK()
	c.WithHeader("X-Inertia", "true").Get("/admin").AssertOK().AssertInertia(larakit.DashboardPage)
	// Signed in, the sign-in page goes to the panel.
	c.Get("/admin/login").AssertRedirect("/admin")
	c.Post("/admin/logout", url.Values{}).AssertRedirect("/admin/login")
	c.Get("/admin").AssertRedirect("/admin/login")
}

func TestTheSignInPageCanMove(t *testing.T) {
	c, _ := authClient(t, func(p *larakit.Panel) { p.Auth.(*larakit.AuthPages).Path("/sign-in") })
	c.Get("/admin").AssertRedirect("/sign-in")
	c.WithHeader("X-Inertia", "true").Get("/sign-in").AssertOK().AssertInertia(larakit.LoginPage)
	c.GetJSON("/admin/api/panel").AssertUnauthorized().AssertJSONPath("login", "/sign-in")
}

// Someone with an IPv6 /64 network has more addresses than anyone could count: they are one for the limits.
func TestTheSignInLimitCountsAnIPv6NetworkOnce(t *testing.T) {
	c, _ := authClient(t, nil)
	guess := map[string]any{"email": "ada@example.com", "password": "guess"}
	for i := range 5 {
		c.WithIP("2001:db8:1:2::"+strconv.Itoa(i+1)).PostJSON("/admin/api/auth/login", guess).AssertStatus(http.StatusUnprocessableEntity)
	}
	right := map[string]any{"email": "ada@example.com", "password": "password"}
	c.WithIP("2001:db8:1:2:8000::9").PostJSON("/admin/api/auth/login", right).AssertStatus(http.StatusTooManyRequests)
	c.WithIP("2001:db8:1:3::1").PostJSON("/admin/api/auth/login", right).AssertOK()
}

func TestAPasswordIsResetByEmail(t *testing.T) {
	c, mails := authClient(t, nil)
	c.PostJSON("/admin/api/auth/forgot", map[string]any{"email": "ada@example.com"}).AssertOK()
	sent := resetEmails(mails)
	if len(sent) != 1 {
		t.Fatalf("%d emails, want one", len(sent))
	}
	link, err := url.Parse(sent[0].URL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(link.Path, "/admin/reset-password/") || link.Query().Get("email") != "ada@example.com" {
		t.Fatalf("the link is %s", link)
	}
	c.WithHeader("X-Inertia", "true").Get(link.RequestURI()).AssertOK().AssertInertia(larakit.ResetPasswordPage).
		AssertProp("email", "ada@example.com").AssertProp("token", strings.TrimPrefix(link.Path, "/admin/reset-password/"))
	token := strings.TrimPrefix(link.Path, "/admin/reset-password/")
	c.PostJSON("/admin/api/auth/reset", map[string]any{"email": "ada@example.com", "token": token, "password": "new-password", "password_confirmation": "new-password"}).
		AssertOK().AssertJSONPath("redirect", "/admin/login")
	// The link works once.
	c.PostJSON("/admin/api/auth/reset", map[string]any{"email": "ada@example.com", "token": token, "password": "other-password", "password_confirmation": "other-password"}).
		AssertStatus(http.StatusUnprocessableEntity)
	c.PostJSON("/admin/api/auth/login", map[string]any{"email": "ada@example.com", "password": "password"}).AssertStatus(http.StatusUnprocessableEntity)
	c.PostJSON("/admin/api/auth/login", map[string]any{"email": "ada@example.com", "password": "new-password"}).AssertOK()
	// The user menu opens the profile at its address.
	c.GetJSON("/admin/api/panel").AssertOK().AssertJSONPath("userMenu.0.href", "/admin/profile")
	// An unknown email gets the same answer, and no email.
	c.PostJSON("/admin/api/auth/forgot", map[string]any{"email": "nobody@example.com"}).AssertOK()
	if n := len(resetEmails(mails)); n != 1 {
		t.Errorf("%d emails, want still one", n)
	}
}

// resetEmails are the reset links the panel put on the queue.
func resetEmails(mails *mailtest.Fake) []auth.ResetPasswordEmail {
	var out []auth.ResetPasswordEmail
	for _, e := range mails.QueuedEmails() {
		if m, ok := e.Mailable.(auth.ResetPasswordEmail); ok {
			out = append(out, m)
		}
	}
	return out
}

func TestWithoutPasswordReset(t *testing.T) {
	c, _ := authClient(t, func(p *larakit.Panel) { p.Auth.(*larakit.AuthPages).NoPasswordReset().NoProfile() })
	c.WithHeader("X-Inertia", "true").Get("/admin/login").AssertOK().AssertInertia(larakit.LoginPage).AssertProp("auth.reset", false)
	c.PostJSON("/admin/api/auth/forgot", map[string]any{"email": "ada@example.com"}).AssertNotFound()
	c.PostJSON("/admin/api/auth/login", map[string]any{"email": "ada@example.com", "password": "password"}).AssertOK()
	c.GetJSON("/admin/api/profile").AssertNotFound()
	panel := c.GetJSON("/admin/api/panel").AssertOK()
	if p := panel.JSON[map[string]any](); p["profile"] != nil {
		t.Errorf("profile is %v", p["profile"])
	}
}

func TestOnSignInRunsAfterASignIn(t *testing.T) {
	var signedIn []string
	c, _ := authClient(t, func(p *larakit.Panel) {
		p.Auth.(*larakit.AuthPages).OnSignIn(func(r *web.Request, user any) error {
			if !auth.Check(r) {
				t.Error("the session doesn't hold the user yet")
			}
			signedIn = append(signedIn, user.(*Member).Email)
			return nil
		})
	})
	c.PostJSON("/admin/api/auth/login", map[string]any{"email": "ada@example.com", "password": "wrong"}).AssertStatus(http.StatusUnprocessableEntity)
	if len(signedIn) != 0 {
		t.Fatalf("a failed sign-in ran the hook for %v", signedIn)
	}
	c.PostJSON("/admin/api/auth/login", map[string]any{"email": "ada@example.com", "password": "password"}).AssertOK()
	if len(signedIn) != 1 || signedIn[0] != "ada@example.com" {
		t.Errorf("the hook ran for %v", signedIn)
	}
}

func TestOnSignInFailsTheSignIn(t *testing.T) {
	c, _ := authClient(t, func(p *larakit.Panel) {
		p.Auth.(*larakit.AuthPages).OnSignIn(func(*web.Request, any) error { return errors.New("no last login") })
	})
	c.PostJSON("/admin/api/auth/login", map[string]any{"email": "ada@example.com", "password": "password"}).AssertStatus(http.StatusInternalServerError)
	c.GetJSON("/admin/api/panel").AssertUnauthorized()
}

func TestTheSignInPageIsChecked(t *testing.T) {
	for _, bad := range []*larakit.AppSignIn{larakit.AppAuth(""), larakit.AppAuth("/admin"), larakit.AppAuth("login"), larakit.AppAuth("//evil.example/login"),
		larakit.AppAuth("/login").Logout("logout"), larakit.AppAuth("/login").Logout("/admin")} {
		p := &larakit.Panel{Name: "Admin", Path: "/admin", Access: func(*web.Request) bool { return true }, Auth: bad}
		if err := p.Check(); err == nil {
			t.Errorf("%+v passed", bad)
		}
	}
	for _, good := range []string{"/login", "/admin/sign-in", "https://accounts.example.com/login?app=shop"} {
		p := &larakit.Panel{Name: "Admin", Path: "/admin", Access: func(*web.Request) bool { return true }, Auth: larakit.AppAuth(good).Logout("/logout")}
		if err := p.Check(); err != nil {
			t.Errorf("%s: %v", good, err)
		}
	}
	p := &larakit.Panel{Name: "Admin", Path: "/admin", Access: func(*web.Request) bool { return true }, Auth: larakit.Auth[Member]().Path("/admin")}
	if err := p.Check(); err == nil {
		t.Error("the sign-in page can't be the panel")
	}
}

// A form sent before the scripts run posts to the address of its page, which sends the browser back there.
func TestAFormSentEarlyGoesBackToItsPage(t *testing.T) {
	c, _ := authClient(t, nil)
	early := c.WithHeader("Accept", "text/html").WithoutRedirects()
	form := url.Values{"email": {"ada@example.com"}, "password": {"password"}}
	back := func(at string) {
		t.Helper()
		res := early.Post(at, form).AssertStatus(http.StatusSeeOther)
		if got := res.Header.Get("Location"); got != at {
			t.Errorf("POST %s went to %q", at, got)
		}
	}
	for _, at := range []string{"/admin/login?from=mail", "/admin/forgot-password", "/admin/reset-password/abc?email=ada%40example.com"} {
		back(at)
	}
	c.PostJSON("/admin/api/auth/login", map[string]any{"email": "ada@example.com", "password": "password"}).AssertOK()
	for _, at := range []string{"/admin", "/admin/profile", "/admin/settings", "/admin/posts/create", "/admin/posts/1", "/admin/posts/1/edit", "/admin/posts/1/history"} {
		back(at)
	}
	// What the scripts send, what isn't a form and what isn't a page are answered as before.
	early.PostJSON("/admin/profile", map[string]any{}).AssertNotFound()
	c.WithHeader("Accept", "application/json").Post("/admin/nowhere", form).AssertNotFound()
	early.WithHeader("X-Inertia", "true").Post("/admin/profile", form).AssertNotFound()
}
