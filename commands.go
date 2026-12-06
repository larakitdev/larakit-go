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
}

func (*userCommand) Name() string { return "larakit:user" }
func (*userCommand) Description() string {
	return "Add someone who signs in to the panel with an email and a password"
}

func (u *userCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&u.name, "name", "", "The user's `name`; asked when left out")
	flags.StringVar(&u.email, "email", "", "The user's `email`; asked when left out")
	flags.StringVar(&u.password, "password", "", "The user's `password`; asked, hidden, when left out")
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
	name, err := ask(strings.TrimSpace(u.name), "Name", false, func(v string) error {
		if strings.TrimSpace(v) == "" {
			return errors.New("enter a name")
		}
		return nil
	})
	if err != nil {
		return err
	}
	email, err := ask(strings.TrimSpace(u.email), "Email", false, func(v string) error {
		v = strings.TrimSpace(v)
		if at, err := mail.ParseAddress(v); err != nil || at.Address != v {
			return errors.New("enter an email address, such as name@example.com")
		}
		if taken, err := a.taken(ctx, v); err != nil {
			return err
		} else if taken {
			return fmt.Errorf("another account uses %s", v)
		}
		return nil
	})
	if err != nil {
		return err
	}
	password, err := ask(u.password, "Password", true, func(v string) error {
		if len([]rune(v)) < 8 {
			return errors.New("use at least 8 characters")
		}
		return nil
	})
	if err != nil {
		return err
	}
	id, err := a.create(ctx, strings.TrimSpace(name), strings.TrimSpace(email), password)
	if err != nil {
		return err
	}
	c.Successf("%s can sign in at %s. Their id is %v.", strings.TrimSpace(email), p.loginPath(), id)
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
			"a proxy sends one on the panel's pages, this is fine; else set Panel.CSP: see docs/security.md.")
	}

	out = append(out, componentFiles(p, componentsDir)...)
	out = append(out, pluginPackages(p, ".")...)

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
	switch n, err := a.count(ctx); {
	case err != nil:
		fail("The users can't be read: %v", err)
	case n == 0:
		warn("Nobody can sign in yet. Add someone with larakit:user.")
	default:
		ok("%s can sign in at %s.", plural(n, "person", "people"), p.loginPath())
	}
	if a.noReset {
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
	var names []string
	for _, s := range p.screens {
		if s, ok := s.(interface{ components() []string }); ok {
			names = append(names, s.components()...)
		}
	}
	for _, part := range slices.Sorted(maps.Keys(p.Parts)) {
		names = append(names, p.Parts[part])
	}
	if len(names) == 0 {
		return nil
	}
	var out []finding
	for _, name := range names {
		found := false
		for _, ext := range []string{".tsx", ".jsx", ".ts", ".js"} {
			if info, err := os.Stat(filepath.Join(dir, name+ext)); err == nil && !info.IsDir() {
				found = true
				break
			}
		}
		if !found {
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

// plural is "1 person" or "2 people".
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// pluginPackages is whether the application has the npm package of every plugin that draws with one: in
// package.json, imported by a file under resources/js (where app.tsx passes it to larakit({ plugins })), and
// installed in the version of the plugin's Go module. Whether the import really reaches larakit({ plugins }) is
// seen only in the browser: a plugin's page then says what is missing.
func pluginPackages(p *Panel, root string) []finding {
	var plugins []manifest
	var out []finding
	for _, plugin := range p.Plugins {
		switch m := plugin.manifest; {
		case plugin == nil:
		case m.Npm != "":
			plugins = append(plugins, m)
		case m.Script != "":
			out = append(out, finding{1, fmt.Sprintf("The plugin %s draws with a plain script, which only the embedded UI loads: nothing of it shows on the panel's pages. Give it an npm package (npm in its larakit.json).", m.Name)})
		}
	}
	if len(plugins) == 0 {
		return out
	}
	raw, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return append(out, finding{1, "There is no package.json, so the npm packages of the plugins can't be checked."})
	}
	var app struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(raw, &app); err != nil {
		return append(out, finding{2, fmt.Sprintf("package.json can't be read: %v", err)})
	}
	sources := frontendSources(filepath.Join(root, "resources", "js"))
	warned := len(out)
	for _, m := range plugins {
		if _, ok := app.Dependencies[m.Npm]; !ok {
			if _, ok := app.DevDependencies[m.Npm]; !ok {
				out = append(out, finding{2, fmt.Sprintf("The plugin %s draws with the npm package %s, which package.json doesn't have. Run npm install %s.", m.Name, m.Npm, m.Npm)})
				continue
			}
		}
		if !slices.ContainsFunc(sources, func(s string) bool { return strings.Contains(s, `'`+m.Npm+`'`) || strings.Contains(s, `"`+m.Npm+`"`) }) {
			out = append(out, finding{2, fmt.Sprintf("No file in resources/js imports %s: pass the plugin %s to larakit({ plugins: [...] }) in app.tsx.", m.Npm, m.Name)})
			continue
		}
		installed, err := os.ReadFile(filepath.Join(root, "node_modules", filepath.FromSlash(m.Npm), "package.json"))
		if err != nil {
			out = append(out, finding{1, fmt.Sprintf("%s is not installed in node_modules. Run npm install.", m.Npm)})
			continue
		}
		var pkg struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(installed, &pkg) == nil && pkg.Version != m.Version {
			out = append(out, finding{1, fmt.Sprintf("%s is version %s in node_modules, the plugin %s is %s. Install the same version of both.", m.Npm, pkg.Version, m.Name, m.Version)})
		}
	}
	if len(out) == warned {
		said := fmt.Sprintf("The npm packages of the %d plugins are installed and imported.", len(plugins))
		if len(plugins) == 1 {
			said = "The npm package of the plugin is installed and imported."
		}
		out = append(out, finding{0, said})
	}
	return out
}

// frontendSources are the TypeScript and JavaScript files under dir, at most 2 MB in all.
func frontendSources(dir string) []string {
	var out []string
	size := 0
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || size > 2<<20 {
			return filepath.SkipDir
		}
		if d.IsDir() {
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
