package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/store"
)

func (s *Server) shareRoutes(r chi.Router) {
	r.Get("/shares", s.handle(s.listShares))
	r.Post("/shares", s.handle(s.createShare))
	r.Delete("/shares/{id}", s.handle(s.revokeShare))
}

// mountPublicShares adds the endpoints behind /s/<token>. They need no login.
func (s *Server) mountPublicShares(r chi.Router) {
	r.Get("/public/shares/{token}", s.handle(s.publicShareInfo))
	r.Post("/public/shares/{token}/open", s.handle(s.publicShareOpen))
	r.Get("/public/shares/{token}/documents/{docId}/{kind}", s.handle(s.publicShareFile))
}

// shareSessions remembers which browsers passed a share link's password (or
// simply opened it), so a page that loads a PDF in pieces counts as one view.
type shareSessions struct {
	mu sync.Mutex
	m  map[string]shareSession
}

type shareSession struct {
	linkID  string
	expires time.Time
}

var shares = &shareSessions{m: map[string]shareSession{}}

const shareSessionTTL = time.Hour

func (ss *shareSessions) start(linkID string) string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	tok := base64.RawURLEncoding.EncodeToString(b)
	h := sha256.Sum256([]byte(tok))
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if len(ss.m) > 5000 {
		for k, v := range ss.m {
			if time.Now().After(v.expires) {
				delete(ss.m, k)
			}
		}
	}
	ss.m[hex.EncodeToString(h[:])] = shareSession{linkID, time.Now().Add(shareSessionTTL)}
	return tok
}

func (ss *shareSessions) valid(tok, linkID string) bool {
	if tok == "" {
		return false
	}
	h := sha256.Sum256([]byte(tok))
	ss.mu.Lock()
	defer ss.mu.Unlock()
	v, ok := ss.m[hex.EncodeToString(h[:])]
	return ok && v.linkID == linkID && time.Now().Before(v.expires)
}

func shareCookieName(l *store.ShareLink) string { return "crate_share_" + l.ID[len(l.ID)-8:] }

// --- owner side ---

type shareView struct {
	*store.ShareLink
	Path          string `json:"path"`
	DocumentTitle string `json:"documentTitle,omitempty"`
}

func (s *Server) shareView(l *store.ShareLink) shareView {
	return shareView{ShareLink: l, Path: s.cfg.BasePath + "/s/" + l.Token}
}

func (s *Server) listShares(w http.ResponseWriter, r *http.Request) error {
	v := viewerFrom(r.Context())
	var by *string
	if !(v.Admin() && r.URL.Query().Get("all") == "true") {
		by = &v.UserID
	}
	list, err := s.store.ListShareLinks(r.Context(), by)
	if err != nil {
		return err
	}
	docID := r.URL.Query().Get("documentId")
	out := make([]shareView, 0, len(list))
	for _, l := range list {
		if docID != "" && (l.DocumentID == nil || *l.DocumentID != docID) {
			continue
		}
		sv := s.shareView(l)
		if l.DocumentID != nil && l.Title == "" {
			if d, err := s.store.GetDocument(r.Context(), *l.DocumentID); err == nil {
				sv.DocumentTitle = d.Title
			}
		}
		out = append(out, sv)
	}
	writeJSON(w, http.StatusOK, items[shareView]{Items: out})
	return nil
}

type shareBody struct {
	Kind           string   `json:"kind"`
	DocumentID     string   `json:"documentId"`
	FolderID       string   `json:"folderId"`
	DocumentIDs    []string `json:"documentIds"`
	Title          string   `json:"title"`
	ExpiresIn      string   `json:"expiresIn"` // 1h, 1d, 7d, 30d, never or custom
	ExpiresAt      *string  `json:"expiresAt"`
	Password       string   `json:"password"`
	AllowDownload  *bool    `json:"allowDownload"`
	MaxViews       int      `json:"maxViews"`
	ConfirmProtect bool     `json:"confirmSensitive"`
}

var shareTTL = map[string]time.Duration{"1h": time.Hour, "1d": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}

func (s *Server) createShare(w http.ResponseWriter, r *http.Request) error {
	var b shareBody
	if err := decodeJSON(r, &b); err != nil {
		return err
	}
	v := viewerFrom(r.Context())
	l := &store.ShareLink{Kind: b.Kind, Title: strings.TrimSpace(b.Title), AllowDownload: b.AllowDownload == nil || *b.AllowDownload,
		MaxViews: b.MaxViews, CreatedBy: &v.UserID}
	if b.MaxViews < 0 || b.MaxViews > 100000 {
		return badRequest("maxViews must be between 0 and 100000")
	}
	switch {
	case b.ExpiresIn == "never":
	case b.ExpiresIn == "custom" || (b.ExpiresIn == "" && b.ExpiresAt != nil):
		if b.ExpiresAt == nil {
			return badRequest("expiresAt is required for a custom expiry")
		}
		t, err := time.Parse(time.RFC3339, *b.ExpiresAt)
		if err != nil || !t.After(time.Now()) {
			return badRequest("expiresAt must be a future RFC 3339 time")
		}
		l.ExpiresAt = &t
	default:
		d, ok := shareTTL[b.ExpiresIn]
		if !ok {
			if b.ExpiresIn != "" {
				return badRequest("expiresIn must be 1h, 1d, 7d, 30d, custom or never")
			}
			d = shareTTL["7d"]
		}
		t := time.Now().Add(d)
		l.ExpiresAt = &t
	}
	if b.Password != "" {
		if len(b.Password) < 4 || len(b.Password) > 256 {
			return badRequest("the link password must be 4-256 characters")
		}
		h, err := auth.HashPassword(b.Password)
		if err != nil {
			return err
		}
		l.PasswordHash = h
	}
	var docs []*store.Document
	var ids []string
	switch b.Kind {
	case store.ShareDocument:
		d, err := s.shareableDoc(r, b.DocumentID)
		if err != nil {
			return err
		}
		l.DocumentID, docs = &d.ID, append(docs, d)
	case store.ShareFolder:
		f, err := s.store.GetFolder(r.Context(), b.FolderID)
		if errors.Is(err, store.ErrNotFound) {
			return badRequest("folder not found")
		}
		if err != nil {
			return err
		}
		if !v.Full() {
			return errForbidden
		}
		l.FolderID = &f.ID
		if l.Title == "" {
			l.Title = f.Name
		}
	case store.ShareSelection:
		if len(b.DocumentIDs) == 0 || len(b.DocumentIDs) > 200 {
			return badRequest("choose between 1 and 200 documents")
		}
		for _, id := range b.DocumentIDs {
			d, err := s.shareableDoc(r, id)
			if err != nil {
				return err
			}
			docs, ids = append(docs, d), append(ids, d.ID)
		}
	default:
		return badRequest("kind must be document, folder or selection")
	}
	for _, d := range docs {
		if d.Sensitivity.Protected() {
			if !b.ConfirmProtect {
				return &apiError{http.StatusConflict, "confirm_sensitive", "this document is " + string(d.Sensitivity) + "; confirm to share it"}
			}
			if !v.Fresh {
				return errReauth
			}
		}
	}
	tok := make([]byte, 18)
	_, _ = rand.Read(tok)
	l.Token = base64.RawURLEncoding.EncodeToString(tok)
	if err := s.store.CreateShareLink(r.Context(), l, ids); err != nil {
		return err
	}
	created, err := s.store.GetShareLink(r.Context(), l.ID)
	if err != nil {
		return err
	}
	for _, d := range docs {
		s.auditDoc(r, "document.share", d, map[string]any{"linkId": l.ID, "expiresAt": l.ExpiresAt, "password": l.PasswordHash != "", "download": l.AllowDownload})
	}
	if len(docs) == 0 {
		_ = s.store.Audit(r.Context(), &v.UserID, "share.create", "share", l.ID, map[string]any{"kind": l.Kind, "folderId": l.FolderID})
	}
	writeJSON(w, http.StatusCreated, s.shareView(created))
	return nil
}

// shareableDoc loads a document the caller may share: one they can see and
// change (or, for full roles, any they can see).
func (s *Server) shareableDoc(r *http.Request, id string) (*store.Document, error) {
	d, err := s.store.GetDocument(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, badRequest("document not found")
	}
	if err != nil {
		return nil, err
	}
	if v := viewerFrom(r.Context()); !v.Full() {
		if err := s.canEditDoc(r, id); err != nil {
			return nil, err
		}
	}
	return d, nil
}

func (s *Server) revokeShare(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	l, err := s.store.GetShareLink(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("share link")
	}
	if err != nil {
		return err
	}
	v := viewerFrom(r.Context())
	if !v.Admin() && (l.CreatedBy == nil || *l.CreatedBy != v.UserID) {
		return notFound("share link")
	}
	if r.URL.Query().Get("permanent") == "true" {
		err = s.store.DeleteShareLink(r.Context(), id)
	} else {
		err = s.store.RevokeShareLink(r.Context(), id)
	}
	if err != nil {
		return err
	}
	if l.DocumentID != nil {
		_ = s.store.Audit(r.Context(), &v.UserID, "document.share_revoked", "document", *l.DocumentID, map[string]string{"linkId": id})
	} else {
		_ = s.store.Audit(r.Context(), &v.UserID, "share.revoke", "share", id, nil)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- public side ---

var errShareGone = &apiError{http.StatusNotFound, "not_found", "this link does not exist or is no longer available"}

// loadPublicShare finds a usable link, throttling clients that guess tokens.
func (s *Server) loadPublicShare(r *http.Request) (*store.ShareLink, error) {
	key := clientIP(r) + "|share"
	if s.limiter.blocked(key) {
		return nil, &apiError{http.StatusTooManyRequests, "rate_limited", "too many attempts; try again later"}
	}
	l, err := s.store.ShareLinkByToken(r.Context(), chi.URLParam(r, "token"))
	if errors.Is(err, store.ErrNotFound) {
		s.limiter.fail(key)
		return nil, errShareGone
	}
	if err != nil {
		return nil, err
	}
	return l, nil
}

type publicDoc struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	MimeType  string    `json:"mimeType"`
	PageCount *int      `json:"pageCount"`
	CreatedAt time.Time `json:"createdAt"`
	Protected bool      `json:"protected"`
}

type publicShare struct {
	Title            string      `json:"title"`
	Kind             string      `json:"kind"`
	RequiresPassword bool        `json:"requiresPassword"`
	AllowDownload    bool        `json:"allowDownload"`
	ExpiresAt        *time.Time  `json:"expiresAt"`
	Documents        []publicDoc `json:"documents,omitempty"`
}

func (s *Server) publicShareInfo(w http.ResponseWriter, r *http.Request) error {
	l, err := s.loadPublicShare(r)
	if err != nil {
		return err
	}
	if !l.Usable() {
		return errShareGone
	}
	writeJSON(w, http.StatusOK, publicShare{Title: l.Title, Kind: l.Kind, RequiresPassword: l.HasPassword, AllowDownload: l.AllowDownload, ExpiresAt: l.ExpiresAt})
	return nil
}

// publicShareOpen checks the password, counts the view and returns the
// contents. Reloading within the same browser session does not count again.
func (s *Server) publicShareOpen(w http.ResponseWriter, r *http.Request) error {
	l, err := s.loadPublicShare(r)
	if err != nil {
		return err
	}
	var body struct {
		Password string `json:"password"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			return err
		}
	}
	key := clientIP(r) + "|share-pw|" + l.ID
	c, _ := r.Cookie(shareCookieName(l))
	resumed := c != nil && shares.valid(c.Value, l.ID) && l.Status != "revoked" && l.Status != "expired"
	if !resumed {
		if !l.Usable() {
			return errShareGone
		}
		if s.limiter.blocked(key) {
			return &apiError{http.StatusTooManyRequests, "rate_limited", "too many wrong passwords; try again later"}
		}
		if l.HasPassword {
			if ok, _ := auth.VerifyPassword(body.Password, l.PasswordHash); !ok {
				s.limiter.fail(key)
				return &apiError{http.StatusUnauthorized, "invalid_password", "incorrect password"}
			}
			s.limiter.succeed(key)
		}
		counted, err := s.store.RecordShareView(r.Context(), l.ID)
		if err != nil {
			return err
		}
		if !counted {
			return errShareGone
		}
		http.SetCookie(w, &http.Cookie{Name: shareCookieName(l), Value: shares.start(l.ID), Path: "/", MaxAge: int(shareSessionTTL.Seconds()),
			HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode})
	}
	docs, err := s.store.ShareDocuments(r.Context(), l)
	if err != nil {
		return err
	}
	out := publicShare{Title: l.Title, Kind: l.Kind, AllowDownload: l.AllowDownload, ExpiresAt: l.ExpiresAt, Documents: []publicDoc{}}
	for _, d := range docs {
		out.Documents = append(out.Documents, publicDoc{ID: d.ID, Title: d.Title, MimeType: d.MimeType, PageCount: d.PageCount, CreatedAt: d.CreatedAt, Protected: d.Sensitivity.Protected()})
		if out.Title == "" && l.Kind == store.ShareDocument {
			out.Title = d.Title
		}
		if !resumed {
			s.auditSystem(r, "share.view", d.ID, map[string]string{"linkId": l.ID})
		}
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// publicShareFile serves a shared document's preview, download or thumbnail.
func (s *Server) publicShareFile(w http.ResponseWriter, r *http.Request) error {
	l, err := s.loadPublicShare(r)
	if err != nil {
		return err
	}
	c, _ := r.Cookie(shareCookieName(l))
	if c == nil || !shares.valid(c.Value, l.ID) || l.Status == "revoked" || l.Status == "expired" {
		return errShareGone
	}
	d, err := s.store.ShareHasDocument(r.Context(), l, chi.URLParam(r, "docId"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errShareGone
		}
		return err
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	switch kind := chi.URLParam(r, "kind"); kind {
	case "thumbnail":
		if d.ThumbnailKey == nil {
			return notFound("thumbnail")
		}
		ctype := "image/png"
		if strings.HasSuffix(*d.ThumbnailKey, ".webp") {
			ctype = "image/webp"
		}
		return s.serveObject(w, r, *d.ThumbnailKey, ctype, "", d.UpdatedAt)
	case "preview", "download":
		if kind == "download" && !l.AllowDownload {
			return &apiError{http.StatusForbidden, "download_disabled", "downloads are turned off for this link"}
		}
		key, ctype, name := d.OriginalKey, d.MimeType, d.OriginalFilename
		if d.HasArchive && (kind == "preview" || r.URL.Query().Get("original") != "true") {
			key, ctype, name = *d.ArchiveKey, "application/pdf", archiveName(d.OriginalFilename)
		}
		if !safeInline(ctype) {
			w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'")
		}
		disp := "inline"
		if kind == "download" {
			disp = "attachment"
			s.auditSystem(r, "share.download", d.ID, map[string]string{"linkId": l.ID})
		}
		return s.serveObject(w, r, key, ctype, disposition(disp, name), d.UpdatedAt)
	}
	return notFound("file")
}

// auditSystem records an event with no signed-in user (public share views).
func (s *Server) auditSystem(r *http.Request, action, docID string, data any) {
	_ = s.store.Audit(r.Context(), nil, action, "document", docID, data)
}
