package larakit

import (
	"net/http"
	"strings"

	"go.laravel.com/web"
)

// securityHeaders are what every answer of the panel carries, whatever answers it: a page, the JSON API, the sign-in
// pages, a redirect, an error page drawn by Larakit, by the application or by the framework (such as the 403 of the
// CSRF middleware). It is global middleware, so it runs before routing and sees the final answer. The panel's
// answers are those under its path and its own sign-in page, which may live elsewhere. A header the answer already
// has stays as it is, so an upload's own policy, or one the application sets, wins.
//
// Content-Security-Policy is sent only when the panel has one (CSP): the pages are drawn by the application's root
// view and Vite bundle, so only the application knows what they load. conformance/headers.json is the same for Go and
// Rust.
func (p *Panel) securityHeaders(r *web.Request, next web.Next) *web.Response {
	res := next(r)
	path := r.URL.Path
	if res == nil || path != p.Path && !strings.HasPrefix(path, p.Path+"/") && (p.pages() == nil || path != p.loginPath()) {
		return res
	}
	if res.Header == nil {
		res.Header = http.Header{}
	}
	set := func(key, value string) {
		if res.Header.Get(key) == "" {
			res.Header.Set(key, value)
		}
	}
	set("X-Content-Type-Options", "nosniff")
	set("X-Frame-Options", "DENY")
	set("Referrer-Policy", "same-origin")
	// An admin panel is nobody's search result.
	set("X-Robots-Tag", "noindex")
	if p.CSP != "" {
		set("Content-Security-Policy", p.CSP)
	}
	if strings.HasPrefix(path, p.Path+"/api/") {
		// What an admin saw is not kept on a shared computer.
		set("Cache-Control", "no-store")
	}
	return res
}
