package larakit_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	larakit "github.com/larakitdev/larakit-go"
	laravel "go.laravel.com"
	"go.laravel.com/web"
)

func TestLocalesMatchProtocol(t *testing.T) {
	raw, err := protocolFile(t, "../protocol/locales.json")
	if err != nil {
		t.Fatal(err)
	}
	var proto struct {
		Locales []string `json:"locales"`
	}
	if err := json.Unmarshal(raw, &proto); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(larakit.Locales, proto.Locales) {
		t.Fatalf("Locales mismatch:\ngot  %v\nwant %v", larakit.Locales, proto.Locales)
	}
}

func TestLocalizationAndOverrides(t *testing.T) {
	// Rejects unknown locale cleanly in Check().
	bad := &larakit.Panel{Path: "/admin", Access: func(*web.Request) bool { return true }, Locale: "xx_NOPE", LangDir: "-"}
	if err := bad.Check(); err == nil {
		t.Fatal("expected Check() to reject unknown locale")
	}

	// Supports all built-in locales with normalization, RTL, and localized logout.
	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.LangDir = "-"
		p.Auth = larakit.AppAuth("/login").Logout("/logout")
		p.LocaleOf = func(r *web.Request) string {
			if q := r.URL.Query().Get("lang"); q != "" {
				return q
			}
			return "pt-br"
		}
	})

	// Default localeOf ("pt-br" -> "pt_BR", ltr)
	br := c.GetJSON("/admin/api/panel").AssertOK().JSON[map[string]any]()
	if br["locale"] != "pt_BR" || br["dir"] != "ltr" {
		t.Fatalf("pt-br resolved to %v / %v", br["locale"], br["dir"])
	}

	// Arabic ("ar" -> rtl)
	ar := c.GetJSON("/admin/api/panel?lang=ar").AssertOK().JSON[map[string]any]()
	if ar["locale"] != "ar" || ar["dir"] != "rtl" {
		t.Fatalf("ar resolved to %v / %v", ar["locale"], ar["dir"])
	}
	if got := c.Get("/admin/embedded?lang=ar").AssertOK().Body; !strings.Contains(got, `<html lang="ar" dir="rtl"`) {
		t.Fatalf("shell HTML missing RTL attrs: %s", got)
	}

	// Turkish ("tr-TR" -> "tr", localized nav.logout)
	tr := c.GetJSON("/admin/api/panel?lang=tr-TR").AssertOK().JSON[map[string]any]()
	if tr["locale"] != "tr" || tr["dir"] != "ltr" {
		t.Fatalf("tr-TR resolved to %v / %v", tr["locale"], tr["dir"])
	}
	if got := dig(tr, "messages.nav.logout"); got != "Oturumu kapat" {
		t.Fatalf("tr nav.logout = %v, want Oturumu kapat", got)
	}
	menu, _ := tr["userMenu"].([]any)
	if len(menu) == 0 || dig(menu[len(menu)-1], "label") != "Oturumu kapat" {
		t.Fatalf("tr userMenu last label = %v, want Oturumu kapat", menu)
	}

	// The server's own messages are in the visitor's language too.
	long := c.GetJSON("/admin/api/search?lang=tr&q=" + strings.Repeat("a", 101)).AssertStatus(422).JSON[map[string]any]()
	if got := dig(long, "errors.q.0"); got != "En fazla 100 harfle arayın." {
		t.Fatalf("tr search error = %v", got)
	}
}

func TestEveryLocaleHasEveryText(t *testing.T) {
	read := func(code string) map[string]string {
		raw, err := os.ReadFile(filepath.Join("locales", code+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]string
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("%s: %v", code, err)
		}
		return m
	}
	en := read("en")
	for _, code := range larakit.Locales {
		m := read(code)
		for key := range en {
			if _, ok := m[key]; !ok {
				t.Errorf("%s has no %q", code, key)
			}
		}
	}
}

func TestVendorLangDirAndProgrammaticOverrides(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tr.json"), []byte(`{"nav.dashboard": "Kontrol Paneli"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "eo.json"), []byte(`{"_dir": "rtl", "nav.dashboard": "Panelo"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	fsys := fstest.MapFS{
		"tr.json": {Data: []byte(`{"table.new": "Yeni Ekle", "nav.dashboard": "FromFS"}`)},
	}

	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.LangFS = fsys
		p.LangDir = dir
		p.Locale = "eo"
		p.LocaleOf = func(r *web.Request) string { return r.URL.Query().Get("lang") }
		p.Translations = map[string]map[string]string{
			"tr": {"form.save": "Kaydet Özel"},
		}
		p.TranslationsOf = func(r *web.Request, locale string) map[string]string {
			if r.URL.Query().Get("req") == "1" {
				return map[string]string{"form.save": "İstek Özel"}
			}
			return nil
		}
	})

	// Custom brand-new locale from LangDir ("eo" with "_dir": "rtl")
	eo := c.GetJSON("/admin/api/panel").AssertOK().JSON[map[string]any]()
	if eo["locale"] != "eo" || eo["dir"] != "rtl" {
		t.Fatalf("custom eo resolved to %v / %v", eo["locale"], eo["dir"])
	}
	if got := dig(eo, "messages.nav.dashboard"); got != "Panelo" {
		t.Fatalf("eo nav.dashboard = %v", got)
	}
	if got := dig(eo, "messages._dir"); got != nil {
		t.Fatalf("_dir metadata leaked into messages: %v", got)
	}
	if got := dig(eo, "messages.table.cancel"); got != nil {
		t.Fatalf("unexpected key")
	}
	if got := dig(eo, "messages.form.cancel"); got != "Cancel" {
		t.Fatalf("expected English fallback for form.cancel, got %v", got)
	}

	// Precedence: built-in < LangFS < LangDir < Translations < TranslationsOf
	tr := c.GetJSON("/admin/api/panel?lang=tr").AssertOK().JSON[map[string]any]()
	if got := dig(tr, "messages.table.new"); got != "Yeni Ekle" {
		t.Fatalf("LangFS tr table.new = %v", got)
	}
	if got := dig(tr, "messages.nav.dashboard"); got != "Kontrol Paneli" {
		t.Fatalf("LangDir should override LangFS nav.dashboard, got %v", got)
	}
	if got := dig(tr, "messages.form.save"); got != "Kaydet Özel" {
		t.Fatalf("Translations tr form.save = %v", got)
	}

	trReq := c.GetJSON("/admin/api/panel?lang=tr&req=1").AssertOK().JSON[map[string]any]()
	if got := dig(trReq, "messages.form.save"); got != "İstek Özel" {
		t.Fatalf("TranslationsOf tr form.save = %v", got)
	}
}

func TestLoadingDelayAndRichEditorAndPageFormLayout(t *testing.T) {
	badDelay := &larakit.Panel{
		Path: "/admin", Access: func(*web.Request) bool { return true }, LangDir: "-",
		Layout: larakit.Layout{LoadingDelay: 20000},
	}
	if err := badDelay.Check(); err == nil {
		t.Fatal("expected Check() to reject LoadingDelay > 10000")
	}

	type pageIn struct {
		Body  string `json:"body"`
		Color string `json:"color"`
	}
	page := larakit.NewPage("compose", "Compose").Form(
		larakit.NewPageForm(
			func(context.Context) (pageIn, error) { return pageIn{Body: "<p>Hi</p>", Color: "#0e7a4d"}, nil },
			func(_ context.Context, _ pageIn) (string, error) { return "Saved.", nil },
			larakit.Section("Content",
				larakit.RichEditor("body", "Body").Toolbar("bold", "italic", "link"),
				larakit.TextInput("color", "Accent").Color(),
			).Columns(2),
		).Columns(2),
	)

	c := client(t, func(o *laravel.Options) {
		p := o.Packages[0].(*larakit.Panel)
		p.LangDir = "-"
		p.Layout.LoadingDelay = -1
		p.Pages = append(p.Pages, page)
	})

	html := c.Get("/admin/embedded").AssertOK().Body
	if !strings.Contains(html, `data-loading-delay="0"`) {
		t.Fatalf("expected data-loading-delay=\"0\" in shell HTML: %s", html)
	}
	body := c.GetJSON("/admin/api/panel").AssertOK().JSON[map[string]any]()
	if got := dig(body, "layout.loadingDelay"); got != float64(0) {
		t.Fatalf("layout.loadingDelay = %v, want 0", got)
	}
	if got := dig(body, "pages.2.form.columns"); got != float64(2) {
		t.Fatalf("page form columns = %v, want 2", got)
	}
	if got := dig(body, "pages.2.form.items.0.type"); got != "section" {
		t.Fatalf("page form items.0.type = %v, want section", got)
	}
	if got := dig(body, "pages.2.form.fields.0.type"); got != "rich" {
		t.Fatalf("page form fields.0.type = %v, want rich", got)
	}
	if got := dig(body, "pages.2.form.fields.1.look.input"); got != "color" {
		t.Fatalf("page form fields.1.look.input = %v, want color", got)
	}
	// Invalid toolbar on non-rich field rejected
	badPanel := &larakit.Panel{
		Path: "/admin", Access: func(*web.Request) bool { return true }, LangDir: "-",
		Pages: []*larakit.Page{
			larakit.NewPage("bad", "Bad").Form(larakit.NewPageForm(
				func(context.Context) (pageIn, error) { return pageIn{}, nil },
				func(_ context.Context, _ pageIn) (string, error) { return "", nil },
				larakit.TextInput("body", "Body").Toolbar("bold"),
			)),
		},
	}
	if err := badPanel.Check(); err == nil {
		t.Fatal("expected Check() to reject Toolbar on non-rich field")
	}
	_ = http.StatusOK
}
