// Package webdav serves an inbox scanners can PUT files into. The inbox
// looks like an empty folder; each successful PUT is handed to ingest.
package webdav

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	xwebdav "golang.org/x/net/webdav"

	"github.com/crate-docs/crate/internal/ingest"
)

type ctxKey struct{}

// WithOwner returns a context whose ingested documents belong to owner.
func WithOwner(ctx context.Context, owner *string) context.Context {
	return context.WithValue(ctx, ctxKey{}, owner)
}

func ownerFrom(ctx context.Context) *string {
	id, _ := ctx.Value(ctxKey{}).(*string)
	return id
}

// Handler is a WebDAV endpoint rooted at Prefix (for example /dav/inbox).
type Handler struct {
	Prefix   string
	ing      *ingest.Service
	maxBytes int64
	dav      *xwebdav.Handler
}

func New(ing *ingest.Service, prefix string, maxBytes int64) *Handler {
	if maxBytes <= 0 {
		maxBytes = 100 << 20
	}
	h := &Handler{Prefix: strings.TrimRight(prefix, "/"), ing: ing, maxBytes: maxBytes}
	h.dav = &xwebdav.Handler{
		Prefix:     h.Prefix,
		FileSystem: inboxFS{},
		LockSystem: xwebdav.NewMemLS(),
	}
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut {
		h.put(w, r)
		return
	}
	h.dav.ServeHTTP(w, r)
}

func (h *Handler) put(w http.ResponseWriter, r *http.Request) {
	rel, ok := h.rel(r.URL.Path)
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if rel == "/" {
		http.Error(w, "a file name is required", http.StatusConflict)
		return
	}
	name := path.Base(rel)
	if name == "" || name == "." || name == "/" {
		http.Error(w, "a file name is required", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, h.maxBytes)
	doc, err := h.ing.IngestReader(r.Context(), r.Body, name, ingest.Options{
		Source: "webdav", SourceDetail: "WebDAV", OwnerID: ownerFrom(r.Context()),
	})
	if err != nil {
		var mbe *http.MaxBytesError
		switch {
		case errors.As(err, &mbe):
			http.Error(w, "file is too large", http.StatusRequestEntityTooLarge)
		case errors.Is(err, ingest.ErrEmptyFile):
			http.Error(w, "file is empty", http.StatusBadRequest)
		default:
			http.Error(w, "could not store file", http.StatusInternalServerError)
		}
		return
	}
	_ = doc
	w.Header().Set("ETag", `"crate"`)
	w.WriteHeader(http.StatusCreated)
}

func (h *Handler) rel(urlPath string) (string, bool) {
	p := urlPath
	if h.Prefix != "" {
		if p != h.Prefix && !strings.HasPrefix(p, h.Prefix+"/") {
			return "", false
		}
		p = strings.TrimPrefix(p, h.Prefix)
	}
	if p == "" || p == "/" {
		return "/", true
	}
	if !strings.HasPrefix(p, "/") {
		return "", false
	}
	c := path.Clean(p)
	if c == "." || strings.Contains(c, "..") {
		return "", false
	}
	return c, true
}

// inboxFS is an empty folder. Writes go through Handler.put; the filesystem
// only has to answer PROPFIND, OPTIONS and locks for scanners that look
// before they upload.
type inboxFS struct{}

func (inboxFS) Mkdir(ctx context.Context, name string, perm os.FileMode) error {
	if clean(name) == "/" {
		return os.ErrExist
	}
	return os.ErrPermission
}

func (inboxFS) OpenFile(ctx context.Context, name string, flag int, perm os.FileMode) (xwebdav.File, error) {
	if clean(name) == "/" {
		return &dirFile{}, nil
	}
	return nil, os.ErrNotExist
}

func (inboxFS) RemoveAll(ctx context.Context, name string) error {
	if clean(name) == "/" {
		return os.ErrPermission
	}
	return nil
}

func (inboxFS) Rename(ctx context.Context, oldName, newName string) error {
	return os.ErrPermission
}

func (inboxFS) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	if clean(name) == "/" {
		return dirInfo{}, nil
	}
	return nil, os.ErrNotExist
}

func clean(name string) string {
	if name == "" || name == "." {
		return "/"
	}
	return path.Clean("/" + name)
}

type dirFile struct{}

func (dirFile) Close() error                       { return nil }
func (dirFile) Read([]byte) (int, error)           { return 0, io.EOF }
func (dirFile) Seek(int64, int) (int64, error)     { return 0, nil }
func (dirFile) Readdir(int) ([]os.FileInfo, error) { return nil, nil }
func (dirFile) Stat() (os.FileInfo, error)         { return dirInfo{}, nil }
func (dirFile) Write([]byte) (int, error)          { return 0, os.ErrPermission }

type dirInfo struct{}

func (dirInfo) Name() string       { return "/" }
func (dirInfo) Size() int64        { return 0 }
func (dirInfo) Mode() os.FileMode  { return os.ModeDir | 0o755 }
func (dirInfo) ModTime() time.Time { return time.Unix(0, 0).UTC() }
func (dirInfo) IsDir() bool        { return true }
func (dirInfo) Sys() any           { return nil }
