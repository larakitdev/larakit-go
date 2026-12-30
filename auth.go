package larakit

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"reflect"
	"strings"
	"unicode"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	lmail "go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// SignIn is who signs people in to the panel, for [Panel.Auth]: Larakit's own pages ([Auth]), or the
// application's own sign-in ([AppAuth]).
type SignIn interface {
	// login is where guests sign in.
	login() string
}

// AppSignIn is the application's own sign-in, for a panel that has none of its own. Make it with [AppAuth].
type AppSignIn struct {
	at, logout string
}

// AppAuth sends the panel's guests to the application's own sign-in page, such as "/login", in place of
// Larakit's:
//
//	Auth: larakit.AppAuth("/login").Logout("/logout"),
//
// A guest who opens a page of the panel goes there, and the session keeps the page as the intended URL, so
// that a sign-in which ends with auth.RedirectIntended("/admin") lands back on it. The panel's JSON requests
// answer 401 with where to sign in. Larakit adds no sign-in, password reset or profile pages of its own, so the
// user menu shows who is signed in only with [Panel.User].
func AppAuth(path string) *AppSignIn { return &AppSignIn{at: path} }

// Logout puts "Log out" at the end of the user menu: a POST, with the CSRF token, to the application's own
// sign-out route, such as "/logout", whose answer the browser follows. Without it the menu has no "Log out".
func (a *AppSignIn) Logout(path string) *AppSignIn { a.logout = path; return a }

func (a *AppSignIn) login() string { return a.at }

func (a *AppSignIn) check(p *Panel) error {
	page := strings.HasPrefix(a.at, "/") && !strings.HasPrefix(a.at, "//") || strings.HasPrefix(a.at, "https://") || strings.HasPrefix(a.at, "http://")
	if !page || a.at == p.Path || strings.ContainsAny(a.at, " \"'<>") {
		return fmt.Errorf("larakit: the sign-in page %q must be a path such as /login, other than the panel's, or a URL", a.at)
	}
	if a.logout != "" && (!validPath.MatchString(a.logout) || a.logout == p.Path) {
		return fmt.Errorf("larakit: the sign-out route %q must be a path such as /logout, other than the panel's", a.logout)
	}
	return nil
}

// intendedKey is where the session keeps the page a guest tried to open, as the frameworks' own sign-in does.
const intendedKey = "url.intended"

// rememberIntended keeps the page a guest tried to open, for the sign-in to go back to.
func rememberIntended(r *web.Request) {
	if r.Method == http.MethodGet && r.HasSession() {
		r.Session().Put(intendedKey, r.FullURL())
	}
}

// intended is the page a guest tried to open, which the session then forgets, or else fallback.
func intended(r *web.Request, fallback string) string {
	if !r.HasSession() {
		return fallback
	}
	if url, ok := r.Session().Pull[string](intendedKey); ok && url != "" {
		return url
	}
	return fallback
}

// AuthPages are the panel's own pages for signing in, resetting a forgotten password and changing one's
// profile. Make them with [Auth].
type AuthPages struct {
	at            string
	noReset       bool
	noProfile     bool
	name, email   string
	validate      func(r *web.Request, email, password string) (any, error)
	signIn        func(r *web.Request, user any, remember bool) error
	onSignIn      func(r *web.Request, user any) error
	sendReset     func(r *web.Request, email string, send func(ctx context.Context, link string) error) error
	resetPassword func(r *web.Request, email, token, password string) error
	current       func(r *web.Request) any
	update        func(r *web.Request, values db.Values) error
	emailTaken    func(r *web.Request, email string) (bool, error)
	owner         func(ctx context.Context, email string) (string, error) // the id of who has the email, or ""
	create        func(ctx context.Context, name, email, password string) (any, error)
	count         func(ctx context.Context) (int, error)
	// setPassword gives the user with this email a new password, hashed, which ends the sessions they have.
	setPassword func(ctx context.Context, email, password string) error
	// unhashed is how many users have a password that isn't a hash, so that nobody can sign in with it, and the
	// ids of the first of them.
	unhashed        func(ctx context.Context) (int, []string, error)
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
// and password, as the application's session guard checks them. U implements auth.Authenticatable, as the user
// type of a new Laravel Go application does.
func Auth[U auth.Authenticatable]() *AuthPages {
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
	a.owner = func(ctx context.Context, email string) (string, error) {
		found, err := model.Query[U]().WhereEq(a.email, email).Limit(1).Get(ctx)
		if err != nil || len(found) == 0 {
			return "", err
		}
		return fmt.Sprint(keyOf(&found[0])), nil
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
	a.setPassword = func(ctx context.Context, email, password string) error {
		hashed, err := hash.Make(ctx, password)
		if err != nil {
			return err
		}
		u, err := model.Query[U]().WhereEq(a.email, email).First(ctx)
		if err != nil {
			return err
		}
		return model.Update(ctx, &u, db.Values{"password": hashed})
	}
	a.unhashed = func(ctx context.Context) (int, []string, error) {
		// Every hash the framework reads is bcrypt's. An empty password is that of someone who signs in another way.
		plain := func() *model.Builder[U] {
			return model.Query[U]().Where("password", "<>", "").WhereNotLike("password", "$2%", true)
		}
		n, err := plain().Count(ctx)
		if err != nil || n == 0 {
			return 0, nil, err
		}
		found, err := plain().OrderBy("id").Limit(3).Get(ctx)
		ids := make([]string, len(found))
		for i := range found {
			ids[i] = fmt.Sprint(keyOf(&found[i]))
		}
		return n, ids, err
	}
	return a
}

func (a *AuthPages) login() string { return a.at }

// table is the table of the users.
func (a *AuthPages) table() string { return tableOf(a.userType) }

// Path moves the sign-in page, such as to "/login". The default is the panel's path + "/login".
func (a *AuthPages) Path(path string) *AuthPages { a.at = path; return a }

// NoPasswordReset leaves out "Forgot your password?", such as when the application has its own page for it.
func (a *AuthPages) NoPasswordReset() *AuthPages { a.noReset = true; return a }

// NoProfile leaves "Profile" out of the user menu.
func (a *AuthPages) NoProfile() *AuthPages { a.noProfile = true; return a }

// OnSignIn runs fn when someone signs in on the sign-in page, once the session holds them. The user is a *U,
// of the type given to [Auth]. An error from fn signs them back out and fails the sign-in's response. A failed
// sign-in doesn't run fn.
//
//	larakit.Auth[models.User]().OnSignIn(func(r *web.Request, user any) error {
//		return models.TouchLastLogin(r.Context(), user.(*models.User))
//	})
func (a *AuthPages) OnSignIn(fn func(r *web.Request, user any) error) *AuthPages {
	a.onSignIn = fn
	return a
}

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
	if a.at == "" {
		a.at = p.Path + "/login"
	}
	if !validPath.MatchString(a.at) || a.at == p.Path {
		return fmt.Errorf("larakit: the sign-in page %q must be a path such as /admin/login, other than the panel's", a.at)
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
		route.Get(a.at, a.page("login"))
		route.Post(a.at, earlyForm) // the form, sent before the scripts run
		if p.passwordsOff() {
			if !a.noReset {
				// An old link, such as one in an email, still leads somewhere.
				route.Get(p.Path+"/forgot-password", a.toSignIn)
				route.Get(p.Path+"/reset-password/{token}", a.toSignIn)
			}
			return
		}
		route.Post(p.Path+"/api/auth/login", a.signInHandler)
		if !a.noReset {
			route.Get(p.Path+"/forgot-password", a.page("forgot"))
			route.Post(p.Path+"/forgot-password", earlyForm)
			route.Get(p.Path+"/reset-password/{token}", a.page("reset")).Name("password.reset")
			route.Post(p.Path+"/reset-password/{token}", earlyForm)
			route.Post(p.Path+"/api/auth/forgot", a.forgot)
			route.Post(p.Path+"/api/auth/reset", a.reset)
		}
	})
}

// toSignIn sends a guest to the sign-in page without keeping the address they came from, so that they don't go back
// to it once they are signed in.
func (a *AuthPages) toSignIn(*web.Request) *web.Response { return web.Redirect(a.at) }

// profileRoutes are behind the panel's guard.
func (a *AuthPages) profileRoutes(route *routing.Router, p *Panel) {
	if a.noProfile {
		return
	}
	route.Get(p.Path+"/api/profile", a.profile)
	route.Post(p.Path+"/api/profile", a.saveProfile)
	if !p.passwordsOff() {
		route.Post(p.Path+"/api/profile/password", a.savePassword)
	}
}

// page is the page of a guest, as an Inertia page: the sign-in form, or the forms of a forgotten password.
func (a *AuthPages) page(kind string) func(r *web.Request) *web.Response {
	return func(r *web.Request) *web.Response {
		p := a.panel
		if a.current(r) != nil && kind == "login" {
			return web.Redirect(p.Path)
		}
		props := inertia.Props{"auth": a.info(r, kind)}
		component := LoginPage
		switch kind {
		case "forgot":
			component = ForgotPasswordPage
		case "reset":
			component = ResetPasswordPage
			props["token"] = r.PathValue("token")
			props["email"] = r.URL.Query().Get("email")
		}
		return inertia.Render(component, props).WithHeader("Cache-Control", "no-store")
	}
}

// info is what the pages of a guest show: the panel's name, look and language, and on the sign-in page
// what render hooks add around its form.
func (a *AuthPages) info(r *web.Request, kind string) map[string]any {
	p := a.panel
	locale, _, dir, messages := p.resolveLocale(r)
	out := map[string]any{"protocol": 1, "name": p.Name, "logo": p.Logo, "logoDark": p.LogoDark, "theme": p.theme,
		"locale": locale, "dir": dir, "messages": messages, "login": a.at, "home": p.Path, "reset": !a.noReset && !p.passwordsOff()}
	if p.passwordsOff() {
		out["passwords"] = false
	}
	if mode := visitorMode(r); mode != "" {
		out["mode"] = mode
	}
	if kind != "login" {
		return out
	}
	hooks, icons := p.guestHooks(r)
	if len(hooks) > 0 {
		out["hooks"] = hooks
	}
	if len(icons) > 0 {
		out["icons"] = icons
	}
	if plugins := p.guestPlugins(); len(plugins) > 0 {
		out["plugins"] = plugins
	}
	return out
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
	// Five tries a minute for an email from one IPv4 address or IPv6 /64 network, so nobody can guess a password.
	key := "larakit:login:" + strings.ToLower(email) + "|" + r.IPNetwork()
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
	if a.onSignIn != nil {
		if err := a.onSignIn(r, user); err != nil {
			return web.Fail(errors.Join(err, auth.Logout(r)))
		}
	}
	return web.JSON(map[string]any{"redirect": intended(r, a.panel.Path)})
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
	if _, err := rate.Attempt(r.Context(), "larakit:forgot:"+r.IPNetwork(), rate.PerMinute(5)); err != nil {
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
	return web.JSON(map[string]any{"message": say(r, "auth.passwordReset"), "redirect": a.at})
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
	out := map[string]any{"name": column(u, a.name), "email": column(u, a.email)}
	if a.panel.passwordsOff() {
		out["passwords"] = false
	}
	return web.JSON(out)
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
