package larakit

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	pathpkg "path"
	"slices"
	"strings"

	"go.laravel.com/storage"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// uploadsKey is where the session keeps the paths that this visitor uploaded, so that a form
// can only point at those or at files the record already has.
const (
	uploadsKey  = "larakit.uploads"
	keptUploads = 50
)

// FileSettings is how a file field works. The UI reads it as `file`.
type FileSettings struct {
	Accept   []string `json:"accept,omitempty"`
	MaxSize  int      `json:"maxSize"` // in kilobytes
	Multiple bool     `json:"multiple,omitzero"`
	MaxFiles int      `json:"maxFiles,omitzero"`
	Image    bool     `json:"image,omitzero"`
	disk     string
	dir      string
	keep     bool
}

// FileUpload uploads a file to a storage disk. The model keeps its path, or a list of
// paths with [Field.Multiple]. Files are stored under random names in the screen's name,
// or in [Field.Directory], on the default disk or [Field.Disk].
// The label argument is deprecated from 0.6.0 and goes in 0.7.0: use [Field.Label].
func FileUpload(key string, label ...string) Field {
	f := field("file", key, label)
	f.File = &FileSettings{MaxSize: 10240}
	return f
}

func (f Field) files(change func(s *FileSettings)) Field {
	if f.Type != "file" || f.File == nil {
		f.fileErr = fmt.Errorf("larakit: field %s is not a FileUpload", f.Key)
		return f
	}
	s := *f.File
	s.Accept = slices.Clone(s.Accept)
	change(&s)
	f.File = &s
	return f
}

// Directory is where the files go, such as "avatars".
func (f Field) Directory(dir string) Field {
	return f.files(func(s *FileSettings) { s.dir = strings.Trim(dir, "/") })
}

// Disk is the storage disk of the files, such as "public". The default disk is the default.
func (f Field) Disk(name string) Field { return f.files(func(s *FileSettings) { s.disk = name }) }

// Accept limits the files to kinds, detected from their contents: "pdf", "application/pdf" or "image/*".
func (f Field) Accept(kinds ...string) Field {
	return f.files(func(s *FileSettings) { s.Accept = append(s.Accept, kinds...) })
}

// Image accepts JPEG, PNG, GIF and WebP pictures, and shows them.
func (f Field) Image() Field {
	return f.files(func(s *FileSettings) {
		s.Image, s.Accept = true, []string{"image/jpeg", "image/png", "image/gif", "image/webp"}
	})
}

// MaxSize is the largest file in kilobytes. The default is 10240, 10 MB.
func (f Field) MaxSize(kb int) Field { return f.files(func(s *FileSettings) { s.MaxSize = kb }) }

// KeepFiles keeps a file on its disk when its record lets go of it or is deleted. By default
// the panel deletes such a file once the change is saved, if it is in the field's folder.
func (f Field) KeepFiles() Field { return f.files(func(s *FileSettings) { s.keep = true }) }

// stored lists, for each file field, the files of a record that the panel may delete:
// those in the folder where the field uploads.
func (s *Resource[T]) stored(m *T) map[string][]string {
	all := map[string][]string{}
	for _, f := range s.fields {
		if f.File == nil || f.File.keep {
			continue
		}
		folder := cmp.Or(f.File.dir, s.name) + "/"
		for _, p := range paths(f.value(m)) {
			if strings.HasPrefix(p, folder) && !strings.Contains(p, "..") {
				all[f.Key] = append(all[f.Key], p)
			}
		}
	}
	return all
}

// letGo deletes the files that a record had and no longer has. Without a record, it deletes
// them all. A file that can't be deleted stays: the record is saved, so the request is not undone.
func (s *Resource[T]) letGo(ctx context.Context, had map[string][]string, m *T) {
	now := map[string][]string{}
	if m != nil {
		now = s.stored(m)
	}
	for _, f := range s.fields {
		for _, p := range had[f.Key] {
			if !slices.Contains(now[f.Key], p) {
				_ = f.File.on(ctx).Delete(ctx, p)
			}
		}
	}
}

func (s *FileSettings) on(ctx context.Context) *storage.Disk {
	if s.disk == "" {
		return storage.From(ctx)
	}
	return storage.Use(s.disk)
}

// paths reads the value of a file field as a list.
func paths(v any) []string {
	switch v := v.(type) {
	case string:
		if v != "" {
			return []string{v}
		}
	case []string:
		return v
	case []any:
		list := make([]string, 0, len(v))
		for _, x := range v {
			if s, ok := x.(string); ok {
				list = append(list, s)
			}
		}
		return list
	}
	return nil
}

func uploaded(r *web.Request) []string {
	if !r.HasSession() {
		return nil
	}
	return paths(r.Session().Get(uploadsKey))
}

// checkFiles refuses a form that points at a file that this visitor did not upload and the
// record does not have, so nobody can attach somebody else's file by its path.
func (s *Resource[T]) checkFiles(r *web.Request, m *T) *web.Response {
	var sent map[string]json.RawMessage
	for _, f := range s.fields {
		if f.File == nil {
			continue
		}
		if sent == nil {
			if !r.IsJSON() {
				return web.Fail(web.Errorf(415, "%s", say(r, "server.notJson")))
			}
			body, err := r.JSON[map[string]json.RawMessage]()
			if err != nil {
				return web.Fail(err)
			}
			sent = body
		}
		var v any
		if raw, ok := sent[f.Key]; ok && json.Unmarshal(raw, &v) != nil {
			return web.Invalid(f.Key, say(r, "server.notFile"))
		}
		var had []string
		if m != nil {
			had = paths(f.value(m))
		}
		mine := uploaded(r)
		list := paths(v)
		if !f.File.Multiple && len(list) > 1 || f.File.MaxFiles > 0 && len(list) > f.File.MaxFiles {
			return web.Invalid(f.Key, say(r, "server.tooManyFiles"))
		}
		for _, p := range list {
			if !slices.Contains(had, p) && !slices.Contains(mine, p) {
				return web.Invalid(f.Key, say(r, "server.uploadAgain"))
			}
		}
	}
	return nil
}

type uploadInput struct {
	File *web.Upload `json:"file"`
}

func (u *uploadInput) Rules() validation.Rules {
	return validation.For(u, rule.Field(&u.File, rule.Required, rule.File))
}

func (s *Resource[T]) fileField(ctx context.Context, name string) (Field, bool) {
	for _, f := range s.fields {
		if f.Key == name && f.File != nil {
			return f, f.seen(ctx, Create) && f.open(ctx, Create) || f.seen(ctx, Edit) && f.open(ctx, Edit)
		}
	}
	return Field{}, false
}

// upload stores a file for a form that is not saved yet.
func (s *Resource[T]) upload(r *web.Request) *web.Response {
	f, ok := s.fileField(r, r.PathValue("field"))
	if !ok {
		return web.Abort(404)
	}
	if !s.canCreate(r) && !(s.read != nil && s.gate.allows(r, s.name+".update")) {
		return web.Abort(403)
	}
	got, fail := storeFile(r, f.File, cmp.Or(f.File.dir, s.name))
	if fail != nil {
		return fail
	}
	if r.HasSession() {
		list := append(uploaded(r), got.Value)
		r.Session().Put(uploadsKey, list[max(0, len(list)-keptUploads):])
	}
	return web.Created(got)
}

// storedFile is the answer to an upload: where the file is, and its name and size.
type storedFile struct {
	Value string `json:"value"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
}

// storeFile checks the request's file against a file field's size and kinds and stores it in dir.
func storeFile(r *web.Request, set *FileSettings, dir string) (storedFile, *web.Response) {
	in, err := r.Validate[uploadInput]()
	if err != nil {
		return storedFile{}, web.Fail(err)
	}
	u := in.File
	if int64(set.MaxSize)*1024 < u.Size {
		return storedFile{}, web.Invalid("file", say(r, "server.fileTooBig", "size", set.MaxSize))
	}
	if len(set.Accept) > 0 && !accepts(set.Accept, u.ContentType(), u.Extension()) || active(u.ContentType()) && !slices.ContainsFunc(set.Accept, func(k string) bool { return strings.EqualFold(k, u.ContentType()) }) {
		return storedFile{}, web.Invalid("file", say(r, "server.fileKind"))
	}
	stored, err := u.Store(r, set.on(r), dir)
	if err != nil {
		return storedFile{}, web.Fail(err)
	}
	return storedFile{Value: stored, Name: u.Name, Size: u.Size}, nil
}

// active tells the kinds of file that a browser runs, such as a page or an SVG with a script.
// They are taken only when the field names that kind exactly, never through "image/*".
func active(kind string) bool {
	switch strings.ToLower(kind) {
	case "text/html", "image/svg+xml", "application/xhtml+xml", "text/xml", "application/xml", "text/javascript", "application/javascript":
		return true
	}
	return false
}

func accepts(kinds []string, detected, extension string) bool {
	return slices.ContainsFunc(kinds, func(want string) bool {
		if family, ok := strings.CutSuffix(want, "/*"); ok {
			return strings.HasPrefix(detected, family+"/")
		}
		if strings.Contains(want, "/") {
			return strings.EqualFold(want, detected)
		}
		want = strings.ToLower(strings.TrimPrefix(want, "."))
		return want == extension || want == "jpeg" && extension == "jpg" || want == "jpg" && extension == "jpeg"
	})
}

// file sends a stored file of a record the visitor may see, or one they uploaded themselves.
// Only pictures are shown in the browser; everything else is downloaded, so an uploaded page
// can't run on the panel's site.
func (s *Resource[T]) file(r *web.Request) *web.Response {
	i := slices.IndexFunc(s.fields, func(f Field) bool { return f.Key == r.PathValue("field") && f.File != nil })
	if i < 0 {
		return web.Abort(404)
	}
	f, p := s.fields[i], r.URL.Query().Get("path")
	dir := cmp.Or(f.File.dir, s.name)
	if p == "" || pathpkg.Clean(p) != p || !strings.HasPrefix(p, dir+"/") || strings.Contains(p, "..") {
		return web.Abort(404)
	}
	if !s.mayFetch(r, f, p) {
		return web.Abort(404)
	}
	return sendFile(r, f.File, p)
}

// sendFile sends a stored file: a picture is shown, everything else is downloaded.
func sendFile(r *web.Request, set *FileSettings, p string) *web.Response {
	disk := set.on(r)
	switch strings.ToLower(pathpkg.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return web.DiskFile(disk, p).WithHeader("Cache-Control", "private, max-age=3600")
	}
	return web.DiskDownload(disk, p, "")
}

// mayFetch says whether a file is the visitor's to see: one they uploaded and may use in a form,
// or one that a record they may see has in a field they see.
func (s *Resource[T]) mayFetch(r *web.Request, f Field, p string) bool {
	if slices.Contains(uploaded(r), p) {
		if _, ok := s.fileField(r, f.Key); ok {
			return true
		}
	}
	id := r.URL.Query().Get("record")
	if id == "" || !f.seen(r, Edit) {
		return false
	}
	r.SetPathValue("id", id)
	m, err := s.found(r)
	return err == nil && slices.Contains(paths(f.value(&m)), p)
}
