package larakit

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"go.laravel.com/web"
)

//go:embed locales/*.json
var embeddedLocales embed.FS

// Locales lists all 64 Filament languages bundled with Larakit. See protocol/locales.json.
var Locales = []string{
	"am", "ar", "az", "bg", "bn", "bs", "ca", "ckb", "cs", "da", "de", "el", "en", "es", "et", "eu",
	"fa", "fi", "fil", "fr", "he", "hi", "hr", "hu", "hy", "id", "it", "ja", "ka", "km", "ko", "ku",
	"lt", "lus", "lv", "mk", "mn", "ms", "my", "nb", "ne", "nl", "pl", "pt", "pt_BR", "ro", "ru", "sk",
	"sl", "sq", "sr_Cyrl", "sr_Latn", "sv", "sw", "tg", "th", "tr", "uk", "ur", "uz", "vi", "zh_CN",
	"zh_HK", "zh_TW",
}

var (
	rtlLocales = map[string]bool{"ar": true, "ckb": true, "fa": true, "he": true, "ur": true}
	safeLocale = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

	builtInOnce     sync.Once
	builtInMessages map[string]map[string]string
	builtInByLower  map[string]string

	langCacheMu sync.RWMutex
	langCache   = map[string]cachedLang{}
)

type cachedLang struct {
	modTime time.Time
	size    int64
	entries map[string]string
}

func initBuiltInLocales() {
	builtInOnce.Do(func() {
		builtInMessages = make(map[string]map[string]string, len(Locales))
		builtInByLower = make(map[string]string, len(Locales))
		for _, code := range Locales {
			builtInByLower[strings.ToLower(code)] = code
			raw, err := embeddedLocales.ReadFile("locales/" + code + ".json")
			if err != nil {
				panic(fmt.Sprintf("larakit: missing embedded locale %s: %v", code, err))
			}
			var m map[string]string
			if err := json.Unmarshal(raw, &m); err != nil {
				panic(fmt.Sprintf("larakit: invalid embedded locale %s: %v", code, err))
			}
			builtInMessages[code] = m
		}
	})
}

func normalizeLocale(code string) string {
	initBuiltInLocales()
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return "en"
	}
	norm := strings.ReplaceAll(trimmed, "-", "_")
	if canonical, ok := builtInByLower[strings.ToLower(norm)]; ok {
		return canonical
	}
	if !safeLocale.MatchString(norm) {
		return ""
	}
	return norm
}

func bcp47Locale(code string) string {
	return strings.ReplaceAll(code, "_", "-")
}

func (p *Panel) activeLangDir() string {
	if p.LangDir == "-" {
		return ""
	}
	if p.LangDir != "" {
		return p.LangDir
	}
	for _, candidate := range []string{filepath.Join("lang", "vendor", "larakit"), filepath.Join("lang", "larakit")} {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	return ""
}

func readLangBytes(name string, raw []byte) (map[string]string, error) {
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("larakit: invalid locale file %s: %w", name, err)
	}
	return m, nil
}

func readCachedLangFile(path string) (map[string]string, bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if info.IsDir() {
		return nil, false, nil
	}
	langCacheMu.RLock()
	if hit, ok := langCache[path]; ok && hit.modTime.Equal(info.ModTime()) && hit.size == info.Size() {
		langCacheMu.RUnlock()
		return hit.entries, true, nil
	}
	langCacheMu.RUnlock()

	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}
	m, err := readLangBytes(path, raw)
	if err != nil {
		return nil, false, err
	}
	langCacheMu.Lock()
	langCache[path] = cachedLang{modTime: info.ModTime(), size: info.Size(), entries: m}
	langCacheMu.Unlock()
	return m, true, nil
}

func readLangFromFS(fsys fs.FS, code string) (map[string]string, bool, error) {
	if fsys == nil {
		return nil, false, nil
	}
	for _, rel := range []string{code + ".json", "vendor/larakit/" + code + ".json"} {
		raw, err := fs.ReadFile(fsys, rel)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, false, err
		}
		m, err := readLangBytes(rel, raw)
		return m, true, err
	}
	return nil, false, nil
}

func (p *Panel) hasLocaleOverride(code string) bool {
	if code == "" || !safeLocale.MatchString(code) {
		return false
	}
	if _, ok, _ := readLangFromFS(p.LangFS, code); ok {
		return true
	}
	if dir := p.activeLangDir(); dir != "" {
		if _, ok, _ := readCachedLangFile(filepath.Join(dir, code+".json")); ok {
			return true
		}
	}
	_, ok := p.Translations[code]
	return ok
}

func (p *Panel) resolveCode(raw string) (string, bool) {
	norm := normalizeLocale(raw)
	if norm == "" {
		return "", false
	}
	if _, ok := builtInMessages[norm]; ok {
		return norm, true
	}
	if p.hasLocaleOverride(norm) {
		return norm, true
	}
	// Strip region subtag (e.g. "tr-TR" -> "tr") if there is no exact custom file.
	if base, _, hasSub := strings.Cut(norm, "_"); hasSub {
		if canonical, ok := builtInByLower[strings.ToLower(base)]; ok {
			return canonical, true
		}
		if p.hasLocaleOverride(base) {
			return base, true
		}
	}
	return norm, false
}

func (p *Panel) checkLocale() error {
	initBuiltInLocales()
	if p.LangFS != nil {
		for _, prefix := range []string{".", "vendor/larakit"} {
			entries, err := fs.ReadDir(p.LangFS, prefix)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
					continue
				}
				rel := e.Name()
				if prefix != "." {
					rel = prefix + "/" + e.Name()
				}
				raw, err := fs.ReadFile(p.LangFS, rel)
				if err != nil {
					return err
				}
				if _, err := readLangBytes(rel, raw); err != nil {
					return err
				}
			}
		}
	}
	if dir := p.activeLangDir(); dir != "" {
		if entries, err := os.ReadDir(dir); err == nil {
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
					continue
				}
				if _, _, err := readCachedLangFile(filepath.Join(dir, e.Name())); err != nil {
					return err
				}
			}
		} else if p.LangDir != "" {
			return fmt.Errorf("larakit: LangDir %q: %w", p.LangDir, err)
		}
	}
	if p.Locale != "" {
		if _, ok := p.resolveCode(p.Locale); !ok {
			return fmt.Errorf("larakit: unknown locale %q", p.Locale)
		}
	}
	for _, code := range slices.Sorted(maps.Keys(p.Translations)) {
		if !safeLocale.MatchString(strings.ReplaceAll(code, "-", "_")) {
			return fmt.Errorf("larakit: invalid locale key %q in Translations", code)
		}
	}
	return nil
}

func (p *Panel) resolveLocale(r *web.Request) (code, bcp47, dir string, messages map[string]string) {
	initBuiltInLocales()
	raw := p.Locale
	if p.LocaleOf != nil && r != nil {
		if chosen := strings.TrimSpace(p.LocaleOf(r)); chosen != "" {
			raw = chosen
		}
	}
	if raw == "" {
		raw = "en"
	}
	resolved, known := p.resolveCode(raw)
	if !known {
		resolved = "en"
	}

	out := make(map[string]string, len(builtInMessages["en"]))
	maps.Copy(out, builtInMessages["en"])
	if m, ok := builtInMessages[resolved]; ok {
		maps.Copy(out, m)
	}
	if m, ok, err := readLangFromFS(p.LangFS, resolved); err == nil && ok {
		maps.Copy(out, m)
	}
	if langDir := p.activeLangDir(); langDir != "" {
		if m, ok, err := readCachedLangFile(filepath.Join(langDir, resolved+".json")); err == nil && ok {
			maps.Copy(out, m)
		}
	}
	if m, ok := p.Translations[resolved]; ok {
		maps.Copy(out, m)
	} else if raw != resolved {
		if m, ok := p.Translations[raw]; ok {
			maps.Copy(out, m)
		}
	}
	if p.TranslationsOf != nil && r != nil {
		if m := p.TranslationsOf(r, resolved); len(m) > 0 {
			maps.Copy(out, m)
		}
	}

	dir = "ltr"
	if rtlLocales[resolved] {
		dir = "rtl"
	}
	if customDir := out["_dir"]; customDir == "rtl" || customDir == "ltr" {
		dir = customDir
	}
	delete(out, "_dir")

	return resolved, bcp47Locale(resolved), dir, out
}
