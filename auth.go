package larakit

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html"
	"net/mail"
	"reflect"
	"strings"
	"unicode"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	lmail "go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// AuthPages are the panel's own pages for signing in, resetting a forgotten password and changing one's
// profile. Make them with [Auth].
type AuthPages struct {
	login           string
	noReset         bool
	noProfile       bool
	name, email     string
	validate        func(r *web.Request, email, password string) (any, error)
	signIn          func(r *web.Request, user any, remember bool) error
	sendReset       func(r *web.Request, email string, send func(ctx context.Context, link string) error) error
	resetPassword   func(r *web.Request, email, token, password string) error
	current         func(r *web.Request) any
	update          func(r *web.Request, values db.Values) error
	emailTaken      func(r *web.Request, email string) (bool, error)
	taken           func(ctx context.Context, email string) (bool, error)
	create          func(ctx context.Context, name, email, password string) (any, error)
	count           func(ctx context.Context) (int, error)
	userType        reflect.Type
	panel           *Panel
	resetRouteNamed bool
}

// Auth gives the panel its own sign-in page, for the users of type U, the type of the application's
// session guard:
//
//	Auth: larakit.Auth[models.User](),
//
// Guests who open the panel go to the sign-in page, at the panel's path + "/login", and "Log out" brings
// them back to it. People who forgot their password ask for a link by email there, and the user menu
// gets "Profile", where people change their name, email and password. The users sign in with their email
// and password, as the application's session guard checks them.
func Auth[U any]() *AuthPages {
	a := &AuthPages{name: "name", email: "email", userType: reflect.TypeFor[U]()}
	a.validate = func(r *web.Request, email, password string) (any, error) {
		u, err := auth.Validate[U](r, email, password)
		if u == nil {
			return nil, err
		}
		return u, err
	}
	a.signIn = func(r *web.Request, user any, remember bool) error {
		return auth.Login(r, user.(*U), remember)
	}
	a.sendReset = func(r *web.Request, email string, send func(ctx context.Context, link string) error) error {
		return auth.SendResetLinkWith(r, email, func(ctx context.Context, _ *U, link string) error { return send(ctx, link) })
	}
	a.resetPassword = func(r *web.Request, email, token, password string) error {
		_, err := auth.ResetPassword[U](r, email, token, password)
		return err
	}
	a.current = func(r *web.Request) any {
		if u := auth.User[U](r); u != nil {
			return u
		}
		return nil
	}
	a.update = func(r *web.Request, values db.Values) error {
		u := auth.User[U](r)
		if u == nil {
			return auth.ErrUnauthenticated
		}
		return model.Update(r.Context(), u, values)
	}
	a.emailTaken = func(r *web.Request, email string) (bool, error) {
		others, err := model.Query[U]().WhereEq(a.email, email).Get(r.Context())
		if err != nil {
			return false, err
		}
		me := auth.ID(r)
		for i := range others {
			if fmt.Sprint(keyOf(&others[i])) != me {
				return true, nil
			}
		}
		return false, nil
	}
	a.taken = func(ctx context.Context, email string) (bool, error) {
		return model.Query[U]().WhereEq(a.email, email).Exists(ctx)
	}
	a.create = func(ctx context.Context, name, email, password string) (any, error) {
		hashed, err := hash.Make(ctx, password)
		if err != nil {
			return nil, err
		}
		u := new(U)
		for col, value := range map[string]string{a.name: name, a.email: email, "password": hashed} {
			if !setColumn(u, col, value) {
				return nil, fmt.Errorf("larakit: %s has no string field for the column %s", a.userType, col)
			}
		}
		if err := model.Create(ctx, u); err != nil {
			return nil, err
		}
		return keyOf(u), nil
	}
	a.count = func(ctx context.Context) (int, error) { return model.Query[U]().Count(ctx) }
	return a
}

// table is the table of the users.
func (a *AuthPages) table() string { return tableOf(a.userType) }

// Path moves the sign-in page, such as to "/login". The default is the panel's path + "/login".
func (a *AuthPages) Path(path string) *AuthPages { a.login = path; return a }

// NoPasswordReset leaves out "Forgot your password?", such as when the application has its own page for it.
func (a *AuthPages) NoPasswordReset() *AuthPages { a.noReset = true; return a }

// NoProfile leaves "Profile" out of the user menu.
func (a *AuthPages) NoProfile() *AuthPages { a.noProfile = true; return a }

// Columns names the columns of the user's name and email, which are "name" and "email" by default.
func (a *AuthPages) Columns(name, email string) *AuthPages { a.name, a.email = name, email; return a }

// keyOf is the primary key of a model.
func keyOf(m any) any {
	v := reflect.ValueOf(m).Elem()
	f, err := model.KeyField(v.Type())
	if err != nil {
		return nil
	}
	return v.FieldByIndex(f.Index).Interface()
}

// column reads the field of a model that keeps column, such as Email for "email".
func column(m any, column string) string {
	if m == nil {
		return ""
	}
	v := reflect.ValueOf(m)
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return ""
		}
		v = v.Elem()
	}
	t := v.Type()
	for i := range t.NumField() {
		f := t.Field(i)
		name := snake(f.Name)
		if tag := strings.Split(f.Tag.Get("db"), ",")[0]; tag != "" {
			name = tag
		}
		if name == column {
			if s, ok := v.Field(i).Interface().(string); ok {
				return s
			}
			return fmt.Sprint(v.Field(i).Interface())
		}
	}
	return ""
}

// setColumn sets the string field of a model that keeps column.
func setColumn(m any, column, value string) bool {
	v := reflect.ValueOf(m).Elem()
	t := v.Type()
	for i := range t.NumField() {
		f := t.Field(i)
		name := snake(f.Name)
		if tag := strings.Split(f.Tag.Get("db"), ",")[0]; tag != "" {
			name = tag
		}
		if name != column || !f.IsExported() {
			continue
		}
		switch field := v.Field(i); {
		case field.Kind() == reflect.String:
			field.SetString(value)
		case field.Kind() == reflect.Pointer && field.Type().Elem().Kind() == reflect.String:
			field.Set(reflect.ValueOf(&value))
		default:
			return false
		}
		return true
	}
	return false
}

func snake(s string) string {
	var b strings.Builder
	runes := []rune(s)
	for i, r := range runes {
		if unicode.IsUpper(r) {
			if i > 0 && (unicode.IsLower(runes[i-1]) || i+1 < len(runes) && unicode.IsLower(runes[i+1])) {
				b.WriteByte('_')
			}
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (a *AuthPages) check(p *Panel) error {
	a.panel = p
	if a.login == "" {
		a.login = p.Path + "/login"
	}
	if !validPath.MatchString(a.login) || a.login == p.Path {
		return fmt.Errorf("larakit: the sign-in page %q must be a path such as /admin/login, other than the panel's", a.login)
	}
	if a.userType.Kind() != reflect.Struct {
		return fmt.Errorf("larakit: Auth needs a model struct, not %s", a.userType)
	}
	return nil
}

// visitor is who is signed in, for the user menu, when the panel has no User of its own.
func (a *AuthPages) visitor(r *web.Request) *Visitor {
	u := a.current(r)
	if u == nil {
		return nil
	}
	return &Visitor{Name: column(u, a.name), Detail: column(u, a.email)}
}

// routes are the pages for guests, and the profile behind the panel's guard.
func (a *AuthPages) routes(route *routing.Router, p *Panel, words web.MiddlewareFunc) {
	route.Middleware(words).Group(func(route *routing.Router) {
		route.Get(a.login, a.page("login"))
		route.Get(p.Path+"/api/auth", a.define)
		route.Post(p.Path+"/api/auth/login", a.signInHandler)
		if !a.noReset {
			route.Get(p.Path+"/forgot-password", a.page("forgot"))
			route.Get(p.Path+"/reset-password/{token}", a.page("reset")).Name("password.reset")
			route.Post(p.Path+"/api/auth/forgot", a.forgot)
			route.Post(p.Path+"/api/auth/reset", a.reset)
		}
	})
}

// profileRoutes are behind the panel's guard.
func (a *AuthPages) profileRoutes(route *routing.Router, p *Panel) {
	if a.noProfile {
		return
	}
	route.Get(p.Path+"/api/profile", a.profile)
	route.Post(p.Path+"/api/profile", a.saveProfile)
	route.Post(p.Path+"/api/profile/password", a.savePassword)
}

// page is the page of a guest: the sign-in form, or the forms of a forgotten password.
func (a *AuthPages) page(kind string) func(r *web.Request) *web.Response {
	return func(r *web.Request) *web.Response {
		p := a.panel
		if a.current(r) != nil && kind == "login" {
			return web.Redirect(p.Path)
		}
		_, lang, dir, messages := p.resolveLocale(r)
		icon := ""
		if p.Favicon != "" {
			icon = `<link rel="icon" href="` + html.EscapeString(p.Favicon) + `">`
		}
		title := messages[map[string]string{"login": "auth.signIn", "forgot": "auth.forgotTitle", "reset": "auth.resetTitle"}[kind]]
		return web.HTML(fmt.Sprintf(`<!doctype html><html lang="%s" dir="%s"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s · %s</title>%s<link rel="stylesheet" href="%s"></head><body><div id="larakit" data-path="%s" data-auth="%s" data-loading-delay="%d"></div><script type="module" src="%s"></script></body></html>`,
			html.EscapeString(lang), dir, html.EscapeString(title), html.EscapeString(p.Name), icon, html.EscapeString(asset(r, "larakit", "style.css")),
			p.Path, kind, p.layout.LoadingDelay, html.EscapeString(asset(r, "larakit", "app.js")))).
			WithHeader("Cache-Control", "no-store").
			WithHeader("Content-Security-Policy", cmp.Or(p.CSP, DefaultCSP)).
			WithHeader("X-Frame-Options", "DENY").
			WithHeader("Referrer-Policy", "same-origin").
			WithHeader("X-Content-Type-Options", "nosniff")
	}
}

// define is what the pages of a guest show: the panel's name, look and language.
func (a *AuthPages) define(r *web.Request) *web.Response {
	p := a.panel
	locale, _, dir, messages := p.resolveLocale(r)
	return web.JSON(map[string]any{"protocol": 1, "name": p.Name, "logo": p.Logo, "logoDark": p.LogoDark, "theme": p.theme,
		"locale": locale, "dir": dir, "messages": messages, "login": a.login, "home": p.Path, "reset": !a.noReset}).
		WithHeader("Cache-Control", "no-store")
}

type signInBody struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

// tooMany answers a guest who tried too often, with how long to wait.
func tooMany(r *web.Request, field string, err error) *web.Response {
	var many *rate.TooManyAttemptsError
	if errors.As(err, &many) {
		seconds := max(1, int(many.RetryAfter.Seconds()+0.999))
		return web.JSON(map[string]any{"message": say(r, "auth.tooMany", "seconds", seconds),
			"errors": map[string][]string{field: {say(r, "auth.tooMany", "seconds", seconds)}}}).WithStatus(429)
	}
	return web.Fail(err)
}

func (a *AuthPages) signInHandler(r *web.Request) *web.Response {
	var in signInBody
	if err := r.BindInto(&in); err != nil {
		return web.Invalid("email", say(r, "server.notJson"))
	}
	email := strings.TrimSpace(in.Email)
	if email == "" {
		return web.Invalid("email", say(r, "auth.emailRequired"))
	}
	if in.Password == "" {
		return web.Invalid("password", say(r, "auth.passwordRequired"))
	}
	// Five tries a minute for an email from one address, so nobody can guess a password.
	key := "larakit:login:" + strings.ToLower(email) + "|" + r.IP()
	if _, err := rate.Check(r.Context(), key, rate.PerMinute(5)); err != nil {
		return tooMany(r, "email", err)
	}
	user, err := a.validate(r, email, in.Password)
	if err != nil {
		return web.Fail(err)
	}
	if user == nil {
		if err := rate.Hit(r.Context(), key, rate.PerMinute(5)); err != nil {
			return web.Fail(err)
		}
		return web.Invalid("email", say(r, "auth.failed"))
	}
	if err := a.signIn(r, user, in.Remember); err != nil {
		return web.Fail(err)
	}
	if err := rate.Clear(r.Context(), key); err != nil {
		r.Report(err)
	}
	return web.JSON(map[string]any{"redirect": a.panel.Path})
}

func (a *AuthPages) forgot(r *web.Request) *web.Response {
	var in struct {
		Email string `json:"email"`
	}
	if err := r.BindInto(&in); err != nil {
		return web.Invalid("email", say(r, "server.notJson"))
	}
	email := strings.TrimSpace(in.Email)
	if _, err := mail.ParseAddress(email); err != nil || !strings.Contains(email, "@") {
		return web.Invalid("email", say(r, "auth.emailInvalid"))
	}
	if _, err := rate.Attempt(r.Context(), "larakit:forgot:"+r.IP(), rate.PerMinute(5)); err != nil {
		return tooMany(r, "email", err)
	}
	err := a.sendReset(r, email, func(ctx context.Context, link string) error {
		return lmail.To(lmail.Address{Email: email}).Queue(ctx, auth.ResetPasswordEmail{URL: link})
	})
	if err != nil {
		return web.Fail(err)
	}
	// The answer is the same whether or not the email has an account.
	return web.JSON(map[string]any{"message": say(r, "auth.linkSent")})
}

func (a *AuthPages) reset(r *web.Request) *web.Response {
	var in struct {
		Email        string `json:"email"`
		Token        string `json:"token"`
		Password     string `json:"password"`
		Confirmation string `json:"password_confirmation"`
	}
	if err := r.BindInto(&in); err != nil {
		return web.Invalid("password", say(r, "server.notJson"))
	}
	if bad := checkPassword(r, in.Password, in.Confirmation); bad != nil {
		return bad
	}
	if err := a.resetPassword(r, strings.TrimSpace(in.Email), in.Token, in.Password); err != nil {
		var invalid *web.InputError
		if errors.As(err, &invalid) {
			return web.Invalid("password", say(r, "auth.resetInvalid"))
		}
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"message": say(r, "auth.passwordReset"), "redirect": a.login})
}

// checkPassword says what is wrong with a new password, or nil.
func checkPassword(r *web.Request, password, confirmation string) *web.Response {
	switch {
	case len([]rune(password)) < 8:
		return web.Invalid("password", say(r, "auth.passwordShort"))
	case len(password) > 200:
		return web.Invalid("password", say(r, "auth.passwordLong"))
	case password != confirmation:
		return web.Invalid("password_confirmation", say(r, "auth.passwordMismatch"))
	}
	return nil
}

func (a *AuthPages) profile(r *web.Request) *web.Response {
	u := a.current(r)
	if u == nil {
		return web.Abort(401)
	}
	return web.JSON(map[string]any{"name": column(u, a.name), "email": column(u, a.email)})
}

func (a *AuthPages) saveProfile(r *web.Request) *web.Response {
	var in struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if err := r.BindInto(&in); err != nil {
		return web.Invalid("name", say(r, "server.notJson"))
	}
	name, email := strings.TrimSpace(in.Name), strings.TrimSpace(in.Email)
	switch {
	case name == "":
		return web.Invalid("name", say(r, "auth.nameRequired"))
	case len([]rune(name)) > 255:
		return web.Invalid("name", say(r, "auth.nameLong"))
	}
	if _, err := mail.ParseAddress(email); err != nil || !strings.Contains(email, "@") || len(email) > 255 {
		return web.Invalid("email", say(r, "auth.emailInvalid"))
	}
	taken, err := a.emailTaken(r, email)
	if err != nil {
		return web.Fail(err)
	}
	if taken {
		return web.Invalid("email", say(r, "auth.emailTaken"))
	}
	if err := a.update(r, db.Values{a.name: name, a.email: email}); err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"message": say(r, "auth.profileSaved"), "name": name, "email": email})
}

func (a *AuthPages) savePassword(r *web.Request) *web.Response {
	var in struct {
		Current      string `json:"current_password"`
		Password     string `json:"password"`
		Confirmation string `json:"password_confirmation"`
	}
	if err := r.BindInto(&in); err != nil {
		return web.Invalid("current_password", say(r, "server.notJson"))
	}
	key := "larakit:password:" + auth.ID(r)
	if _, err := rate.Check(r.Context(), key, rate.PerMinute(5)); err != nil {
		return tooMany(r, "current_password", err)
	}
	if !auth.CheckPassword(r, in.Current) {
		if err := rate.Hit(r.Context(), key, rate.PerMinute(5)); err != nil {
			return web.Fail(err)
		}
		return web.Invalid("current_password", say(r, "auth.currentWrong"))
	}
	if bad := checkPassword(r, in.Password, in.Confirmation); bad != nil {
		return bad
	}
	if err := auth.UpdatePassword(r, in.Password); err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"message": say(r, "auth.passwordSaved")})
}
