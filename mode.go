package larakit

import (
	"time"

	"go.laravel.com/cookie"
	"go.laravel.com/web"
)

// modeCookie keeps the visitor's choice of light or dark, so the server can draw a page in it before the scripts
// run. One for the whole application, as light or dark is the visitor's preference rather than a panel's. The web
// middleware encrypts it, which is why the server sets it and the browser's scripts don't.
const modeCookie = "larakit_mode"

// visitorMode is the visitor's choice of light or dark, or "" when they follow their system.
func visitorMode(r *web.Request) string {
	switch mode := r.CookieValue(modeCookie); mode {
	case "light", "dark":
		return mode
	}
	return ""
}

// chooseMode keeps the visitor's choice of light, dark or their system's (POST {panel}/mode). It asks for no
// permission: it is the visitor's own preference, not a change to the panel.
func (p *Panel) chooseMode(r *web.Request) *web.Response {
	var body struct {
		Mode string `json:"mode"`
	}
	if err := r.BindInto(&body); err != nil {
		return web.Abort(422)
	}
	switch body.Mode {
	case "light", "dark":
		return web.NoContent().WithCookie(cookie.New(modeCookie, body.Mode, 365*24*time.Hour))
	case "system":
		return web.NoContent().WithoutCookie(modeCookie)
	}
	return web.Abort(422)
}
