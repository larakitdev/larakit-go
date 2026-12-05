package larakit

import (
	"bytes"
	"compress/gzip"
	"embed"
	"fmt"
	"hash/fnv"
	"io/fs"
	"net/http"
	pathpkg "path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.laravel.com/routing"
	"go.laravel.com/view"
	"go.laravel.com/web"
)

//go:embed packed
var packedFiles embed.FS

// encodings are the kinds of compressed files, smallest first.
var encodings = []struct{ name, suffix string }{{"br", ".br"}, {"gzip", ".gz"}}

// packed serves the compressed copies of the panel's files. A file that the application
// replaced in its public directory has another hash, so it is served as it is.
type packed struct{ hashes map[string]string }

func newPacked(files fs.FS) (*packed, error) {
	names, err := fs.Glob(files, "*")
	if err != nil {
		return nil, err
	}
	own := routing.New()
	own.Assets("larakit", files)
	p := &packed{hashes: map[string]string{}}
	for _, name := range names {
		if hash, ok := own.AssetHash("larakit", name); ok {
			p.hashes[name] = hash
		}
	}
	return p, nil
}

func (p *packed) Handle(r *web.Request, next web.Next) *web.Response {
	name, ours := strings.CutPrefix(r.URL.Path, "/vendor/larakit/")
	hash, known := p.hashes[name]
	if !ours || !known || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return next(r)
	}
	kind, suffix := accepted(strings.Join(r.Header.Values("Accept-Encoding"), ","), "br", "gzip")
	body, err := packedFiles.ReadFile("packed/" + name + suffix)
	if suffix == "" || err != nil || r.Header.Get("Range") != "" ||
		!strings.HasSuffix(view.VendorAsset(r, "larakit", name), "?id="+hash) {
		return next(r).WithHeader("Vary", "Accept-Encoding")
	}
	return send(r, name, kind, hash, body)
}

// send answers with a compressed file.
func send(r *web.Request, name, kind, hash string, body []byte) *web.Response {
	cache := "no-cache"
	if r.URL.Query().Get("id") == hash {
		cache = "public, max-age=31536000, immutable"
	}
	return web.WrapHandler(http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		h := w.Header()
		h.Set("Content-Encoding", kind)
		h.Set("Content-Length", strconv.Itoa(len(body)))
		h.Set("Vary", "Accept-Encoding")
		// Weak, because the plain file has the same tag but other bytes.
		h.Set("ETag", `W/"`+hash+`"`)
		h.Set("Cache-Control", cache)
		http.ServeContent(w, hr, name, time.Time{}, bytes.NewReader(body))
	}))(r)
}

// zipped serves a plugin's files with gzip. It compresses a file when somebody first asks
// for it, so that plugins need no extra files. Like packed, it leaves replaced files alone.
type zipped struct {
	namespace string
	files     fs.FS
	mu        sync.Mutex
	cache     map[string]zippedFile
}

type zippedFile struct {
	plain, small []byte
	hash         string
}

// textFiles are the files worth compressing. Images and fonts are compressed already.
var textFiles = []string{".css", ".html", ".js", ".json", ".map", ".mjs", ".svg", ".txt", ".wasm", ".xml"}

func (z *zipped) Handle(r *web.Request, next web.Next) *web.Response {
	name, ours := strings.CutPrefix(r.URL.Path, "/vendor/"+z.namespace+"/")
	if !ours || !slices.Contains(textFiles, pathpkg.Ext(name)) || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return next(r)
	}
	kind, _ := accepted(strings.Join(r.Header.Values("Accept-Encoding"), ","), "gzip")
	if kind != "" && r.Header.Get("Range") == "" {
		file, ok := z.file(name)
		if ok && file.small != nil && strings.HasSuffix(view.VendorAsset(r, z.namespace, name), "?id="+file.hash) {
			return send(r, name, kind, file.hash, file.small)
		}
	}
	return next(r).WithHeader("Vary", "Accept-Encoding")
}

// file compresses a file again only when it changed, which files on disk may.
func (z *zipped) file(name string) (zippedFile, bool) {
	if !fs.ValidPath(name) {
		return zippedFile{}, false
	}
	plain, err := fs.ReadFile(z.files, name)
	if err != nil {
		return zippedFile{}, false
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	if file, ok := z.cache[name]; ok && bytes.Equal(file.plain, plain) {
		return file, true
	}
	file := zippedFile{plain: plain, hash: assetHash(plain)}
	var out bytes.Buffer
	w, _ := gzip.NewWriterLevel(&out, gzip.BestCompression) // the level is valid
	if _, err := w.Write(plain); err != nil || w.Close() != nil {
		return zippedFile{}, false
	}
	// A file that hardly shrinks is sent as it is.
	if out.Len() < len(plain)*9/10 {
		file.small = out.Bytes()
	}
	z.cache[name] = file
	return file, true
}

func assetHash(contents []byte) string {
	h := fnv.New64a()
	h.Write(contents)
	return fmt.Sprintf("%016x", h.Sum64())
}

// accepted is the encoding that an Accept-Encoding header prefers, and its file suffix.
// Both are empty when the plain file must be sent.
func accepted(header string, offered ...string) (name, suffix string) {
	weights := map[string]float64{}
	for part := range strings.SplitSeq(header, ",") {
		coding, params, _ := strings.Cut(part, ";")
		weight := 1.0
		if q, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(params)), "q="); ok {
			weight, _ = strconv.ParseFloat(q, 64)
		}
		weights[strings.ToLower(strings.TrimSpace(coding))] = weight
	}
	best := 0.0
	for _, e := range encodings {
		if slices.Contains(offered, e.name) && weights[e.name] > best {
			name, suffix, best = e.name, e.suffix, weights[e.name]
		}
	}
	return name, suffix
}
