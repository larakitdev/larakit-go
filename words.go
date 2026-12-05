package larakit

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/larakitdev/larakit-go/action"

	"go.laravel.com/web"
)

// wordsKey keeps the visitor's language in a request that went through the panel.
type wordsKey struct{}

type words struct {
	once sync.Once
	p    *Panel
	r    *web.Request
	m    map[string]string
}

// say is the text with this key in the visitor's language, with each {name} of vars (name,
// value pairs) filled in. Outside the panel it is English.
func say(ctx context.Context, key string, vars ...any) string {
	var m map[string]string
	if w, ok := ctx.Value(wordsKey{}).(*words); ok {
		w.once.Do(func() { _, _, _, w.m = w.p.resolveLocale(w.r) })
		m = w.m
	} else {
		initBuiltInLocales()
		m = builtInMessages["en"]
	}
	text, ok := m[key]
	if !ok {
		initBuiltInLocales()
		text = builtInMessages["en"][key]
	}
	for i := 0; i+1 < len(vars); i += 2 {
		text = strings.ReplaceAll(text, "{"+fmt.Sprint(vars[i])+"}", fmt.Sprint(vars[i+1]))
	}
	return text
}

// ownWords are the panel's own English labels, which are said in the visitor's language. A
// screen's own text is shown as it was given.
var ownWords = map[string]string{
	"Delete":        "table.delete",
	"Deleted.":      "server.deleted",
	"View":          "table.view",
	"Create":        "form.create",
	"Update":        "server.update",
	"Save":          "form.save",
	"Yes":           "table.yes",
	"No":            "table.no",
	"Notifications": "notifications.title",
	"Topbar":        "server.topbar",
	"Hooks":         "server.hooks",
	"Manage roles":  "server.manageRoles",
	"Roles":         "roles.title",
	"Delete this record? This can't be undone.":        "server.deleteSure",
	"Delete the chosen records? This can't be undone.": "server.deleteManySure",
}

// word is one of the panel's own labels in the visitor's language, and any other text as it is.
func word(ctx context.Context, text string) string {
	if key, ok := ownWords[text]; ok {
		return say(ctx, key)
	}
	return text
}

// said is an action with the panel's own label and question in the visitor's language.
func said(ctx context.Context, a action.Info) action.Info {
	a.Text, a.Question = word(ctx, a.Text), word(ctx, a.Question)
	return a
}
