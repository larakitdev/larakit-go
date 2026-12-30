package larakit

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"net/mail"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/db"
)

func (p *Panel) registerCommands(app *laravel.Registrar) {
	app.Commands(&userCommand{panel: p}, &doctorCommand{panel: p})
}

// userCommand is larakit:user, which adds someone who signs in to a panel with [Auth].
type userCommand struct {
	panel                 *Panel
	name, email, password string
	reset                 bool
}

func (*userCommand) Name() string { return "larakit:user" }
func (*userCommand) Description() string {
	return "Add someone who signs in to the panel with an email and a password"
}

// userPasswordEnv is where larakit:user takes the password from when --password is left out.
const userPasswordEnv = "LARAKIT_USER_PASSWORD"

func (u *userCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&u.name, "name", "", "The user's `name`; asked when left out")
	flags.StringVar(&u.email, "email", "", "The user's `email`; asked when left out")
	flags.StringVar(&u.password, "password", "", "The user's `password`; read from LARAKIT_USER_PASSWORD, or asked, hidden, when left out. A flag shows in the process list, the environment doesn't")
	flags.BoolVar(&u.reset, "reset", false, "Give the user who has the email a new password, in place of adding someone")
}

func (u *userCommand) Run(ctx context.Context, c *console.Console) error {
	p, a := u.panel, u.panel.pages()
	if a == nil {
		return errors.New("the panel has no sign-in page of its own: give it Auth, such as larakit.Auth[models.User]()")
	}
	ask := func(value, question string, secret bool, check func(string) error) (string, error) {
		if value != "" {
			return value, check(value)
		}
		var err error
		if secret {
			value, err = c.Secret(ctx, question, console.Validate(check))
		} else {
			value, err = c.Ask(ctx, question, console.Validate(check))
		}
		if err != nil {
			return "", err
		}
		return value, check(value)
	}
	var name string
	var err error
	if u.reset && u.name != "" {
		return errors.New("--reset changes only the password: leave --name out")
	}
	if !u.reset {
		name, err = ask(strings.TrimSpace(u.name), "Name", false, func(v string) error {
			if strings.TrimSpace(v) == "" {
				return errors.New("enter a name")
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	email, err := ask(strings.TrimSpace(u.email), "Email", false, func(v string) error {
		v = strings.TrimSpace(v)
		if at, err := mail.ParseAddress(v); err != nil || at.Address != v {
			return errors.New("enter an email address, such as name@example.com")
		}
		return nil
	})
	if err != nil {
		return err
	}
	name, email = strings.TrimSpace(name), strings.TrimSpace(email)
	if u.password == "" {
		// Programs that make users, such as larakit install, hand the password over here: unlike a flag, the
		// environment doesn't show in the process list.
		u.password = os.Getenv(userPasswordEnv)
	}
	owner, err := a.owner(ctx, email)
	if err != nil {
		return err
	}
	reset := u.reset
	switch {
	case reset && owner == "":
		return fmt.Errorf("no account uses %s", email)
	case !reset && owner != "":
		// Someone who types the password can still choose; a program that passed it gets the error.
		if u.password == "" {
			reset, err = c.Confirm(ctx, fmt.Sprintf("%s has an account already. Give it a new password?", email), false)
			if err != nil {
				return err
			}
		}
		if !reset {
			c.Info("To give that account a new password, run larakit:user --reset.")
			// The id lets larakit install make that account the first super admin.
			return fmt.Errorf("another account uses %s. Their id is %s.", email, owner)
		}
	}
	question := "Password"
	if reset {
		question = "New password"
	}
	password, err := ask(u.password, question, true, func(v string) error {
		if len([]rune(v)) < 8 {
			return errors.New("use at least 8 characters")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if reset {
		if err := a.setPassword(ctx, email, password); err != nil {
			return err
		}
		c.Successf("%s has a new password and can sign in at %s. Their id is %s.", email, p.loginPath(), owner)
		return nil
	}
	id, err := a.create(ctx, name, email, password)
	if err != nil {
		return err
	}
	c.Successf("%s can sign in at %s. Their id is %v.", email, p.loginPath(), id)
	if p.Roles != nil {
		c.Infof("To let them do everything, add %q to Roles.SuperAdmins.", fmt.Sprint(id))
	}
	return nil
}

// doctorCommand is larakit:doctor, which looks for what stops a panel from working or leaves it open.
type doctorCommand struct{ panel *Panel }

func (*doctorCommand) Name() string { return "larakit:doctor" }
func (*doctorCommand) Description() string {
	return "Check the panel's settings, tables and users for problems"
}

// finding is one line of larakit:doctor: ok, a warning or a problem.
type finding struct {
	level   int // 0 ok, 1 warning, 2 problem
	message string
}

func (d *doctorCommand) Run(ctx context.Context, c *console.Console) error {
	findings := doctor(ctx, d.panel)
	problems, warnings := 0, 0
	for _, f := range findings {
		switch f.level {
		case 0:
			c.Success(f.message)
		case 1:
			warnings++
			c.Warn(f.message)
		default:
			problems++
			c.Error(f.message)
		}
	}
	switch {
	case problems > 0:
		c.Linef("%s, %s.", plural(problems, "problem", "problems"), plural(warnings, "warning", "warnings"))
		return console.Exit(1)
	case warnings > 0:
		c.Linef("No problems, %s.", plural(warnings, "warning", "warnings"))
	default:
		c.Line("No problems.")
	}
	return nil
}

func doctor(ctx context.Context, p *Panel) []finding {
	var out []finding
	ok := func(format string, args ...any) { out = append(out, finding{0, fmt.Sprintf(format, args...)}) }
	warn := func(format string, args ...any) { out = append(out, finding{1, fmt.Sprintf(format, args...)}) }
	fail := func(format string, args ...any) { out = append(out, finding{2, fmt.Sprintf(format, args...)}) }

	cfg := config.From(ctx)
	production := cfg.App.Env == config.Production
	if cfg.App.Key == "" {
		fail("APP_KEY is empty: sessions and signed links don't work. Run key:generate.")
	} else {
		ok("APP_KEY is set.")
	}
	if production {
		if cfg.App.Debug {
			fail("APP_DEBUG is on in production: errors show their code and settings to anyone.")
		}
		if cfg.Session.Secure == config.SecureNever {
			warn("SESSION_SECURE_COOKIE is false in production: the session cookie may travel without HTTPS.")
		}
		if strings.HasPrefix(cfg.App.URL, "http://") {
			warn("APP_URL is %s: links in emails, such as a password reset, use plain HTTP.", cfg.App.URL)
		}
	}

	if p.Can == nil && p.Roles == nil {
		warn("Everyone whom Access lets in may do everything. Give the panel Can or Roles to limit it.")
	}
	if production && p.CSP == "" {
		// Only Larakit's own option can be seen from here: a policy that the application's middleware or a proxy
		// adds is invisible to a command, so the warning says so.
		warn("The panel sends no Content-Security-Policy of its own (Panel.CSP is empty). If your application or " +
			"a proxy sends one on the panel's pages, this is fine; else set Panel.CSP: see docs/advanced/security.md.")
	}

	out = append(out, componentFiles(p, componentsDir)...)
	out = append(out, forgottenCopies(p)...)
	out = append(out, pluginCopies(p, ".")...)

	conn := db.From(ctx)
	reachable := conn != nil
	if reachable {
		if _, err := conn.Exec(ctx, "select 1"); err != nil {
			fail("The database can't be reached: %v", err)
			reachable = false
		} else {
			ok("The database answers.")
		}
	} else {
		fail("The application has no database.")
	}
	hasTable := func(table string) bool {
		has, err := conn.Schema().HasTable(ctx, table)
		return err == nil && has
	}
	migrate := func(table, why string) bool {
		if hasTable(table) {
			return true
		}
		fail("The table %s is missing, %s. Run migrate.", table, why)
		return false
	}

	if !reachable {
		return out
	}
	if p.Roles != nil && migrate(rolesTable, "which keeps the roles") && migrate(permissionsTable, "which keeps the roles' permissions") && migrate(membersTable, "which keeps who has which role") {
		ok("The tables of the roles are there.")
	}
	a := p.pages()
	if a == nil || !migrate(a.table(), "where the people who sign in are kept") {
		return out
	}
	var plain int
	var ids []string
	var err error
	if !p.passwordsOff() {
		plain, ids, err = a.unhashed(ctx)
	}
	// A password written to the table by hand, not hashed, never matches at sign-in.
	if err == nil && plain > 0 {
		if plain > len(ids) {
			ids = append(ids, "...")
		}
		warn("%s can't sign in, as their password isn't hashed (id %s). Give them a new one with larakit:user --reset.", plural(plain, "person", "people"), strings.Join(ids, ", "))
	}
	switch n, err := a.count(ctx); {
	case err != nil:
		fail("The users can't be read: %v", err)
	case p.passwordsOff():
		// The table doesn't say who the plugin signs in, or whether it adds people itself.
		ok("Passwords are off: a plugin signs people in at %s. The users' table has %s.", p.loginPath(), plural(n, "person", "people"))
	case n == 0:
		warn("Nobody can sign in yet. Add someone with larakit:user.")
	case n > plain:
		ok("%s can sign in at %s.", plural(n-plain, "person", "people"), p.loginPath())
	}
	if a.noReset || p.passwordsOff() {
		return out
	}
	if q, found := cfg.Queue.Connections[cfg.Queue.Default]; found && q.Driver == "database" {
		if table := cmp.Or(q.Table, "jobs"); !hasTable(table) {
			fail("The table %s is missing, where the password reset emails wait to be sent. Add a migration that runs queue.CreateTables and run migrate, or set QUEUE_CONNECTION to another queue.", table)
		}
	}
	switch mailer := cfg.Mail.Mailer; {
	case mailer == "":
		warn("MAIL_MAILER is empty, so password reset emails go nowhere.")
	case production && (mailer == "log" || mailer == "array"):
		warn("MAIL_MAILER is %s in production, so password reset emails don't reach anyone.", mailer)
	}
	return out
}

// componentFiles is whether every component that a screen names is a file of the application.
func componentFiles(p *Panel, dir string) []finding {
	var names, pages []string
	for _, s := range p.screens {
		if s, ok := s.(interface{ components() []string }); ok {
			names = append(names, s.components()...)
		}
	}
	for _, part := range slices.Sorted(maps.Keys(p.Parts)) {
		names = append(names, p.Parts[part])
	}
	// A page's component draws all of the page: without its file the page is empty.
	for _, pg := range p.Pages {
		if pg.component != "" {
			names, pages = append(names, pg.component), append(pages, "page "+pg.name)
		}
	}
	// A resource's page component draws that page of the resource.
	for _, s := range p.screens {
		if s, ok := s.(interface{ ownPages() map[string]string }); ok {
			own := s.ownPages()
			for _, page := range ResourcePages {
				if own[page] != "" {
					names, pages = append(names, own[page]), append(pages, page+" page of "+s.(interface{ key() string }).key())
				}
			}
		}
	}
	// A widget's component draws all of the widget.
	widgets := slices.Clone(p.widgets)
	for _, pg := range p.Pages {
		widgets = append(widgets, pg.widgets...)
	}
	for _, w := range widgets {
		if w.component != "" {
			names, pages = append(names, w.component), append(pages, "widget "+w.name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	var out []finding
	first := len(names) - len(pages)
	for i, name := range names {
		found := false
		for _, ext := range []string{".tsx", ".jsx", ".ts", ".js"} {
			if info, err := os.Stat(filepath.Join(dir, name+ext)); err == nil && !info.IsDir() {
				found = true
				break
			}
		}
		switch {
		case found:
		case i >= first:
			out = append(out, finding{2, fmt.Sprintf("%s/%s.tsx is missing, which draws the %s.", dir, name, pages[i-first])})
		default:
			out = append(out, finding{2, fmt.Sprintf("%s/%s.tsx is missing, which a screen names with Component.", dir, name)})
		}
	}
	if out == nil {
		said := fmt.Sprintf("The %d components that the screens name are in", len(names))
		if len(names) == 1 {
			said = "The component that a screen names is in"
		}
		out = append(out, finding{0, fmt.Sprintf("%s %s.", said, dir)})
	}
	return out
}

// forgottenCopies warns about each field of a form's input that its fill never copies to the model's
// field of the same name. A field can be left out on purpose, so it's a warning.
func forgottenCopies(p *Panel) []finding {
	var out []finding
	seen := map[string]bool{}
	for _, s := range p.screens {
		if s, ok := s.(interface{ forgottenCopies() []string }); ok {
			for _, message := range s.forgottenCopies() {
				if !seen[message] {
					seen[message] = true
					out = append(out, finding{1, message})
				}
			}
		}
	}
	return out
}

// plural is "1 person" or "2 people".
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// pluginCopies is whether the application has a copy of the ui of every plugin that draws with one, at
// resources/js/larakit/plugins/{id}, of the plugin's version, and imports it (where app.tsx passes it to
// larakit({ plugins })). The copy's version is that of the larakit.json copied beside it. Whether the import really
// reaches larakit({ plugins }) is seen only in the browser: a plugin's page then says what is missing. A copy that was
// changed by hand, or a ui changed without a new version, is not seen.
func pluginCopies(p *Panel, root string) []finding {
	var plugins []manifest
	var out []finding
	for _, plugin := range p.Plugins {
		switch m := plugin.manifest; {
		case plugin == nil:
		case m.UI != "":
			plugins = append(plugins, m)
		}
	}
	if len(plugins) == 0 {
		return out
	}
	js := filepath.Join(root, "resources", "js")
	copies := filepath.Join(js, "larakit", "plugins")
	sources := frontendSources(js, copies)
	warned := len(out)
	for _, m := range plugins {
		at := "resources/js/larakit/plugins/" + m.ID
		raw, err := os.ReadFile(filepath.Join(copies, m.ID, "larakit.json"))
		if err != nil {
			out = append(out, finding{1, fmt.Sprintf("The plugin %s has no copy of its ui at %s. Copy its ui folder there, with its larakit.json beside it: npx larakit plugin update %s", m.Name, at, m.ID)})
			continue
		}
		var copied struct {
			ID      string `json:"id"`
			Version string `json:"version"`
		}
		if json.Unmarshal(raw, &copied) != nil || copied.ID != m.ID {
			out = append(out, finding{1, fmt.Sprintf("%s/larakit.json is not the plugin %s's. Copy its ui folder there again, with its larakit.json beside it: npx larakit plugin update %s --force", at, m.Name, m.ID)})
			continue
		}
		if copied.Version != m.Version {
			out = append(out, finding{1, fmt.Sprintf("The copy of the plugin %s's ui at %s is version %s, the plugin is %s. Copy its ui folder there again: npx larakit plugin update %s", m.Name, at, copied.Version, m.Version, m.ID)})
		}
		imported := regexp.MustCompile(`larakit/plugins/` + regexp.QuoteMeta(m.ID) + `(/index(\.[jt]sx?)?)?['"]`)
		if !slices.ContainsFunc(sources, imported.MatchString) {
			out = append(out, finding{2, fmt.Sprintf("No file in resources/js imports ./larakit/plugins/%s: pass the plugin %s to larakit({ plugins: [...] }) in app.tsx.", m.ID, m.Name)})
		}
	}
	if len(out) == warned {
		said := fmt.Sprintf("The ui of the %d plugins is copied and imported.", len(plugins))
		if len(plugins) == 1 {
			said = "The ui of the plugin is copied and imported."
		}
		out = append(out, finding{0, said})
	}
	return out
}

// frontendSources are the TypeScript and JavaScript files under dir but not under skip, at most 2 MB in all.
func frontendSources(dir, skip string) []string {
	var out []string
	size := 0
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || size > 2<<20 {
			return filepath.SkipDir
		}
		if d.IsDir() {
			if path == skip {
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(path) {
		case ".ts", ".tsx", ".js", ".jsx", ".mts", ".mjs":
			if raw, err := os.ReadFile(path); err == nil {
				size += len(raw)
				out = append(out, string(raw))
			}
		}
		return nil
	})
	return out
}
