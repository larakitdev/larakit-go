package larakit

import (
	"regexp"

	"github.com/microcosm-cc/bluemonday"
	"go.laravel.com/web"
)

// richPolicy keeps what the rich editor makes, the same as the browser does (ui/packages/react/src/kit/rich.tsx).
// Everything else goes: scripts, styles, event handlers, and links that are not http, https,
// mailto, a path or an anchor.
var richPolicy = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "strong", "b", "em", "i", "u", "s", "del", "h2", "h3", "h4",
		"ul", "ol", "li", "blockquote", "pre", "code", "hr", "div", "span")
	p.AllowAttrs("href").Matching(regexp.MustCompile(`(?i)^(https?:|mailto:|/|#)`)).OnElements("a")
	p.AllowURLSchemes("http", "https", "mailto")
	p.AllowRelativeURLs(true)
	p.RequireNoReferrerOnFullyQualifiedLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	return p
}()

// cleanRich makes the HTML of a rich editor safe to show.
func cleanRich(html string) string { return richPolicy.Sanitize(html) }

// cleanRichInput cleans the values of the rich editors among fields before r is validated,
// so what is saved is safe even if it did not come from the panel.
func cleanRichInput(r *web.Request, fields []Field) {
	rich := map[string]bool{}
	for _, f := range fields {
		if f.Type == "rich" {
			rich[f.Key] = true
		}
	}
	if len(rich) == 0 {
		return
	}
	r.Transform(func(key string, value any) any {
		if s, ok := value.(string); ok && rich[key] {
			return cleanRich(s)
		}
		return value
	})
}
