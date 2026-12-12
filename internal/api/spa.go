package api

import (
	"bytes"
	"encoding/json"
	"html"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// spaHandler serves the embedded single-page app. Unknown paths fall back to
// index.html so client-side routes work on reload.
type spaHandler struct {
	fsys     fs.FS
	index    []byte
	basePath string
	started  time.Time
}

const placeholderHTML = `<!doctype html><html><head><meta charset="utf-8"><title>Crate</title></head>
<body style="font-family:system-ui;max-width:40rem;margin:4rem auto;line-height:1.5">
<h1>Crate is running</h1>
<p>The web interface has not been built into this binary. Build it with
<code>cd web &amp;&amp; deno install &amp;&amp; deno task build</code> and rebuild the server,
or use the API at <code>/api/v1</code>.</p></body></html>`

func newSPAHandler(fsys fs.FS, basePath string) *spaHandler {
	h := &spaHandler{fsys: fsys, basePath: basePath, started: time.Now()}
	if fsys != nil {
		if b, err := fs.ReadFile(fsys, "index.html"); err == nil {
			h.index = injectBasePath(b, basePath)
		}
	}
	return h
}

// injectBasePath exposes the configured base path to the frontend. The SPA is
// built with relative asset URLs, so <base href> must come before any other
// element in <head> for deep links like /base/documents/x to load assets.
func injectBasePath(index []byte, basePath string) []byte {
	bp, _ := json.Marshal(basePath)
	tag := []byte(`<base href="` + html.EscapeString(basePath+"/") + `">` +
		"<script>window.__CRATE_BASE_PATH__=" + string(bp) + "</script>")
	i := bytes.Index(index, []byte("<head>"))
	if i >= 0 {
		i += len("<head>")
	} else if i = bytes.Index(index, []byte("</head>")); i < 0 {
		return index
	}
	out := make([]byte, 0, len(index)+len(tag))
	out = append(out, index[:i]...)
	out = append(out, tag...)
	return append(out, index[i:]...)
}

func (h *spaHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	// chi's Mount leaves the base path on r.URL.Path.
	name := strings.TrimPrefix(path.Clean("/"+strings.TrimPrefix(r.URL.Path, h.basePath)), "/")
	if name != "" && name != "index.html" && h.fsys != nil {
		if h.serveFile(w, r, name) {
			return
		}
		// Missing static asset: 404 instead of serving HTML for it.
		if strings.HasPrefix(name, "assets/") || path.Ext(name) != "" && !strings.HasSuffix(name, ".html") {
			http.NotFound(w, r)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if h.index == nil {
		_, _ = io.WriteString(w, placeholderHTML)
		return
	}
	http.ServeContent(w, r, "index.html", h.started, bytes.NewReader(h.index))
}

func (h *spaHandler) serveFile(w http.ResponseWriter, r *http.Request, name string) bool {
	f, err := h.fsys.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		return false
	}
	rs, ok := f.(io.ReadSeeker)
	if !ok {
		return false
	}
	switch {
	case strings.HasPrefix(name, "assets/"):
		// Vite emits content-hashed filenames here.
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	case name == "sw.js" || name == "registerSW.js" || strings.HasSuffix(name, ".webmanifest") || strings.HasPrefix(name, "workbox-"):
		w.Header().Set("Cache-Control", "no-cache")
	default:
		w.Header().Set("Cache-Control", "public, max-age=86400")
	}
	if strings.HasSuffix(name, ".webmanifest") {
		w.Header().Set("Content-Type", "application/manifest+json")
	}
	modTime := fi.ModTime()
	if modTime.IsZero() {
		modTime = h.started
	}
	http.ServeContent(w, r, name, modTime, rs)
	return true
}
