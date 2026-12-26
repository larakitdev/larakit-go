package larakit

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/web"
)

// seen reports whether this visitor sees the field in a form.
func (f Field) seen(ctx context.Context, form string) bool {
	return !slices.Contains(f.HiddenIn, form) && (f.see == nil || f.see(ctx))
}

// open reports whether this visitor may change the field in a form.
func (f Field) open(ctx context.Context, form string) bool {
	return f.seen(ctx, form) && !slices.Contains(f.DisabledIn, form) && (f.change == nil || f.change(ctx))
}

// formFields are the fields as this user may see them.
func (s *Resource[T]) formFields(ctx context.Context) []Field {
	list := []Field{}
	for _, f := range s.fields {
		see, change := []string{}, []string{}
		for _, form := range []string{Create, Edit} {
			if !f.seen(ctx, form) {
				see = append(see, form)
			} else if !f.open(ctx, form) {
				change = append(change, form)
			}
		}
		if len(see) == 2 {
			continue
		}
		f.HiddenIn, f.DisabledIn = see, change
		if f.forRoles {
			f.Options, f.Settings = roleChoices(ctx), roleGrants(ctx)
		}
		if !f.Choosing.New.allowed(ctx) {
			f.Choosing.New = nil
		}
		if f.Type == "repeater" {
			f.Look.Fields = slices.Clone(f.Look.Fields)
			for i := range f.Look.Fields {
				if !f.Look.Fields[i].Choosing.New.allowed(ctx) {
					f.Look.Fields[i].Choosing.New = nil
				}
			}
		}
		list = append(list, f.inLanguage(ctx))
	}
	return list
}

// value reads a field as the form sends it.
func (f Field) value(m any) any {
	v := f.path.read(m)
	if f.linked != nil {
		return f.linked(v)
	}
	switch at := v.(type) {
	case nil:
		if f.Type == "text" && f.Look.Input != "number" || f.Type == "textarea" || f.Type == "rich" || f.Type == "code" || f.Type == "markdown" || f.Type == "otp" {
			return ""
		}
	case time.Time:
		if at.IsZero() {
			return nil
		}
		switch f.Type {
		case "date":
			return at.UTC().Format(time.DateOnly)
		case "datetime":
			return at.UTC().Format(time.RFC3339)
		case "time":
			return at.UTC().Format(time.TimeOnly)
		}
	case date.Date:
		if at.IsZero() {
			return nil
		}
	}
	return v
}

// guarded are the fields that this visitor may not change here.
func (s *Resource[T]) guarded(ctx context.Context, form string) []Field {
	var list []Field
	for _, f := range s.fields {
		if !f.open(ctx, form) {
			list = append(list, f)
		}
	}
	return list
}

// held is what the record holds in these fields, to notice that it has changed.
func held(ctx context.Context, fields []Field, m any, key string) (map[string]any, string, error) {
	values := map[string]any{}
	for _, f := range fields {
		if f.forRoles {
			roles, err := RolesOf(ctx, key)
			if err != nil {
				return nil, "", err
			}
			values[f.Key] = roles
		} else if !f.secret() {
			values[f.Key] = f.value(m)
		}
	}
	raw, err := json.Marshal(values)
	return values, string(raw), err
}

// guard puts the server's own values in place of what was sent for these fields. A field without
// a value is as if nothing had been sent. Keys that are no field of the form are dropped, so
// nothing the form doesn't show reaches the input.
func guard(r *web.Request, fields []Field, values map[string]any, all []Field) (*web.Request, error) {
	if !r.IsJSON() {
		return nil, web.Errorf(415, "%s", say(r, "server.notJson"))
	}
	raw, err := r.JSON[map[string]json.RawMessage]()
	if err != nil {
		return nil, err
	}
	parent, _ := r.Context().Value(parentInputKey{}).(map[string]any)
	stranger := false
	for key := range raw {
		if !slices.ContainsFunc(all, func(f Field) bool { return f.Key == key }) {
			delete(raw, key)
			stranger = true
		}
	}
	if len(fields) == 0 && !stranger && parent == nil {
		return r, nil
	}
	// Middleware may have changed texts, such as by trimming them. Numbers stay exactly as sent.
	sent, err := r.Bind[map[string]any]()
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for key, v := range raw {
		if len(v) > 0 && (v[0] == '"' || v[0] == 'n') {
			body[key] = sent[key]
		} else if bytes.Contains(v, []byte(`\u0000`)) {
			if body[key], err = withoutNUL(v); err != nil {
				return nil, err
			}
		} else {
			body[key] = v
		}
	}
	for _, f := range fields {
		delete(body, f.Key)
		if v, ok := values[f.Key]; ok {
			body[f.Key] = v
		}
	}
	// A relation manager's page names the parent, whatever the visitor sent.
	maps.Copy(body, parent)
	out, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	h := r.Request.Clone(r.Context())
	h.Body, h.ContentLength = io.NopCloser(bytes.NewReader(out)), int64(len(out))
	h.Header.Del("Transfer-Encoding")
	// The application, such as its database, comes with the context.
	own := web.NewRequest(h).WithContext(r)
	own.SetRoute(r.Route())
	own.SetLimits(r.Limits())
	if r.HasSession() {
		own.SetSession(r.Session())
	}
	return own, nil
}

// cleanNUL takes the NUL characters out of everything the visitor sends. No text needs one, a search for one finds
// nothing, and PostgreSQL refuses it, which would be an error of the server.
func cleanNUL(r *web.Request) {
	if strings.Contains(r.URL.RawQuery, "%00") {
		r.URL.RawQuery = strings.ReplaceAll(r.URL.RawQuery, "%00", "")
	}
	r.Transform(func(_ string, value any) any {
		if text, ok := value.(string); ok {
			return strings.ReplaceAll(text, "\x00", "")
		}
		return value
	})
}

// withoutNUL reads a JSON value and takes the NUL characters out of its texts. Numbers stay exactly as sent.
func withoutNUL(raw json.RawMessage) (any, error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var clean func(v any) any
	clean = func(v any) any {
		switch v := v.(type) {
		case string:
			return strings.ReplaceAll(v, "\x00", "")
		case []any:
			for i := range v {
				v[i] = clean(v[i])
			}
		case map[string]any:
			for key := range v {
				v[key] = clean(v[key])
			}
		}
		return v
	}
	return clean(v), nil
}

// starts are the defaults of these fields.
func starts(fields []Field) map[string]any {
	values := map[string]any{}
	for _, f := range fields {
		if f.Start != nil {
			values[f.Key] = f.Start
		}
	}
	return values
}

// refusedInPlainForm reports a row field that a form of an action or a page can't have.
func refusedInPlainForm(f Field) bool {
	return f.Choosing.Remote || f.Choosing.New != nil || f.Type == "hidden"
}
