package larakit

import (
	"cmp"
	"encoding/json"
	pathpkg "path"
	"slices"
	"strings"

	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/web"
)

// actionUploadsKey is where the session keeps the files that this visitor uploaded for the forms of actions. Each
// one is kept with the action's address and the field, so a form only takes back a file uploaded for that very field
// of that very action: through its address, with that field's kinds and size checked.
const actionUploadsKey = "larakit.actionUploads"

// An action's address is where it runs, such as /admin/api/orders/7/actions/ship. The files of its form go to that
// address followed by /uploads/{field}, and are read back from /files/{field}?path=.
func actionAddress(r *web.Request) string {
	at := r.URL.Path
	if field := r.PathValue("field"); field != "" {
		for _, end := range []string{"/uploads/", "/files/"} {
			if rest, ok := strings.CutSuffix(at, end+field); ok {
				return rest
			}
		}
	}
	return at
}

// actionUpload is how a file is remembered: the action's address, the field and the stored path.
func actionUpload(address, field, path string) string {
	raw, _ := json.Marshal([]string{address, field, path})
	return string(raw)
}

func actionUploaded(r *web.Request) []string {
	if !r.HasSession() {
		return nil
	}
	return paths(r.Session().Get(actionUploadsKey))
}

func formFields(form any) []Field {
	fields, _ := form.([]Field)
	return fields
}

// actionFiles answers the upload and the file addresses of an action's form, once the action is known to be one the
// visitor may run: POST stores a file for a field of its form, GET sends one back that this visitor uploaded for it.
func actionFiles(r *web.Request, action string, fields []Field) *web.Response {
	i := slices.IndexFunc(fields, func(f Field) bool { return f.Key == r.PathValue("field") && f.File != nil })
	if i < 0 {
		return web.Abort(404)
	}
	f, address := fields[i], actionAddress(r)
	if r.Method == "GET" {
		p := r.URL.Query().Get("path")
		if p == "" || pathpkg.Clean(p) != p || strings.Contains(p, "..") || !slices.Contains(actionUploaded(r), actionUpload(address, f.Key, p)) {
			return web.Abort(404)
		}
		return sendFile(r, f.File, p)
	}
	got, fail := storeFile(r, f.File, cmp.Or(f.File.dir, "actions/"+action))
	if fail != nil {
		return fail
	}
	if r.HasSession() {
		list := append(actionUploaded(r), actionUpload(address, f.Key, got.Value))
		r.Session().Put(actionUploadsKey, list[max(0, len(list)-keptUploads):])
	}
	return web.Created(got)
}

// checkActionFiles refuses an action's form whose file fields point at anything but files that this visitor
// uploaded for those fields of this action. A file forgotten since, such as one of an older session, must be
// uploaded again.
func checkActionFiles(r *web.Request, fields []Field) error {
	var sent map[string]json.RawMessage
	address := actionAddress(r)
	for _, f := range fields {
		if f.File == nil {
			continue
		}
		if sent == nil {
			if !r.IsJSON() {
				return web.Errorf(415, "%s", say(r, "server.notJson"))
			}
			body, err := r.JSON[map[string]json.RawMessage]()
			if err != nil {
				return err
			}
			sent = body
		}
		invalid := func(key string) error {
			return &web.InputError{Fields: validation.Errors{{Field: f.Key, Messages: []string{say(r, key)}}}}
		}
		var v any
		if raw, ok := sent[f.Key]; ok && json.Unmarshal(raw, &v) != nil {
			return invalid("server.notFile")
		}
		switch v.(type) {
		case nil, string, []any:
		default:
			return invalid("server.notFile")
		}
		list := paths(v)
		if !f.File.Multiple && len(list) > 1 || f.File.MaxFiles > 0 && len(list) > f.File.MaxFiles {
			return invalid("server.tooManyFiles")
		}
		mine := actionUploaded(r)
		for _, p := range list {
			if !slices.Contains(mine, actionUpload(address, f.Key, p)) {
				return invalid("server.uploadAgain")
			}
		}
	}
	return nil
}

// actionRoutes registers where an action runs, and where the files of its form go and are read back. All three go
// through the same handler, which finds the action and checks that the visitor may run it.
func actionRoutes(route *routing.Router, at string, h func(r *web.Request) *web.Response) {
	route.Post(at, h)
	route.Post(at+"/uploads/{field}", h)
	route.Get(at+"/files/{field}", h)
}
