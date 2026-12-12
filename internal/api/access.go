package api

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	_ "golang.org/x/image/webp" // decode WebP thumbnails for server-side blurring

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/store"
)

// reauthWindow is how long a password or passkey confirmation unlocks the
// content of sensitive documents in one session.
const reauthWindow = 5 * time.Minute

var errReauth = &apiError{http.StatusForbidden, "reauth_required", "confirm your password or passkey to open this sensitive document"}

// viewerFrom returns the caller's access.Viewer (nil for system contexts).
func viewerFrom(ctx context.Context) *access.Viewer { return access.FromContext(ctx) }

// withViewer builds the per-request access.Viewer and client info and puts
// them into the context. Everything below the authenticate middleware (the
// store included) reads them from there.
func (s *Server) withViewer(ctx context.Context, r *http.Request, u *store.User, kind authKind, sess *store.Session) (context.Context, error) {
	v, err := s.store.LoadViewer(ctx, u)
	if err != nil {
		return ctx, err
	}
	v.Source = "session"
	if kind == authBearer {
		v.Source = "token"
	}
	if sess != nil {
		ctx = context.WithValue(ctx, sessionKey, sess.ID)
		ctx = context.WithValue(ctx, sessionMethodKey, sess.Method)
		if sess.ReauthAt != nil && time.Since(*sess.ReauthAt) < reauthWindow {
			v.Fresh = true
		}
	}
	ctx = access.WithViewer(ctx, v)
	ctx = access.WithClient(ctx, access.Client{IP: clientIP(r), UserAgent: r.UserAgent()})
	return ctx, nil
}

// guestPrefixes are the read-only endpoints guests may call.
var guestPrefixes = []string{
	"auth/me", "documents", "folders", "tags", "correspondents", "document-types", "entities", "people", "fields", "search", "spaces", "stats",
}

// guestAllowed limits guests to reading what was shared with them.
func guestAllowed(r *http.Request) bool {
	_, rest, ok := strings.Cut(r.URL.Path, "/api/v1/")
	if !ok {
		return false
	}
	if r.Method == http.MethodPost && rest == "auth/logout" {
		return true
	}
	if !isSafeMethod(r.Method) {
		return false
	}
	for _, p := range guestPrefixes {
		if rest == p || strings.HasPrefix(rest, p+"/") {
			return true
		}
	}
	return false
}

// requireFullRole rejects teens and guests (used for features without
// per-document scoping, like sources and automations).
func requireFullRole(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v := viewerFrom(r.Context()); v != nil && !v.Full() {
			writeError(w, http.StatusForbidden, errForbidden.code, errForbidden.msg)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// canEditDoc reports whether the caller may change the document. Handlers
// that mutate a document outside the store's own checks call it first.
func (s *Server) canEditDoc(r *http.Request, id string) error {
	ok, err := s.store.CanEditDocument(r.Context(), id)
	if err != nil {
		return err
	}
	if !ok {
		if _, err := s.store.GetDocument(r.Context(), id); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return notFound("document")
			}
			return err
		}
		return errForbidden
	}
	return nil
}

// requireContentAccess enforces the re-authentication rule for the content
// of sensitive and secret documents (original, archive, text, previews,
// downloads). Normal documents and system callers pass.
func (s *Server) requireContentAccess(r *http.Request, d *store.Document) error {
	if !d.Sensitivity.Protected() {
		return nil
	}
	if v := viewerFrom(r.Context()); v != nil && !v.Fresh {
		return errReauth
	}
	return nil
}

// receiptFor writes an access receipt when the caller is a guest. Opens are
// collapsed to one per minute per document.
func (s *Server) receiptFor(r *http.Request, d *store.Document, action string) {
	v := viewerFrom(r.Context())
	if v == nil || v.Role != access.RoleGuest {
		return
	}
	if dup, err := s.store.RecentReceiptExists(r.Context(), v.UserID, d.ID, action, time.Minute); err == nil && dup {
		return
	}
	id := d.ID
	rc := &store.AccessReceipt{GuestUserID: v.UserID, DocumentID: &id, DocumentTitle: d.Title, Action: action,
		IP: clientIP(r), UserAgent: r.UserAgent()}
	if err := s.store.RecordAccessReceipt(r.Context(), rc); err != nil {
		s.log.Warn("access receipt", "err", err)
		return
	}
	_ = s.store.Audit(r.Context(), &v.UserID, "guest."+action, "document", d.ID, map[string]string{"title": d.Title})
	s.notifyReceipt(r.Context(), rc)
}

// auditDoc records a document-level event for the caller.
func (s *Server) auditDoc(r *http.Request, action string, d *store.Document, data any) {
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), action, "document", d.ID, data)
}

// --- re-authentication ---

// reauth confirms the caller's password and unlocks sensitive documents for
// reauthWindow in this session.
func (s *Server) reauth(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	u := userFrom(r.Context())
	hash, _ := r.Context().Value(sessionKey).(string)
	if hash == "" {
		return badRequest("re-authentication needs a browser session; API tokens cannot open sensitive documents")
	}
	key := clientIP(r) + "|reauth|" + u.ID
	if s.limiter.blocked(key) {
		return &apiError{http.StatusTooManyRequests, "rate_limited", "too many failed attempts; try again later"}
	}
	if ok, _ := auth.VerifyPassword(body.Password, u.PasswordHash); !ok {
		s.limiter.fail(key)
		return &apiError{http.StatusUnauthorized, "invalid_credentials", "incorrect password"}
	}
	s.limiter.succeed(key)
	if err := s.store.SetSessionReauth(r.Context(), hash); err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), &u.ID, "auth.reauth", "user", u.ID, map[string]string{"method": "password"})
	writeJSON(w, http.StatusOK, map[string]any{"validUntil": time.Now().Add(reauthWindow).UTC()})
	return nil
}

// --- blurred thumbnails ---

// pixelate returns a heavily blocky copy of an image: it is cheap, needs no
// dependencies and cannot be undone, unlike a CSS blur over the real pixels.
func pixelate(src image.Image) image.Image {
	b := src.Bounds()
	const cells = 12
	cw, ch := max(1, b.Dx()/cells), max(1, b.Dy()/cells)
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y += ch {
		for x := 0; x < b.Dx(); x += cw {
			var r, g, bl, n uint64
			for yy := y; yy < min(y+ch, b.Dy()); yy++ {
				for xx := x; xx < min(x+cw, b.Dx()); xx++ {
					cr, cg, cb, _ := src.At(b.Min.X+xx, b.Min.Y+yy).RGBA()
					r, g, bl, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), n+1
				}
			}
			if n == 0 {
				continue
			}
			c := color.RGBA{uint8(r / n >> 8), uint8(g / n >> 8), uint8(bl / n >> 8), 255}
			draw.Draw(dst, image.Rect(x, y, min(x+cw, b.Dx()), min(y+ch, b.Dy())), image.NewUniform(c), image.Point{}, draw.Src)
		}
	}
	return dst
}

// serveBlurred answers a thumbnail request for a sensitive document that
// has not been unlocked: the stored image is read, pixelated and returned
// without caching.
func (s *Server) serveBlurred(w http.ResponseWriter, r *http.Request, key string) error {
	f, _, err := s.storage.Open(r.Context(), key)
	if err != nil {
		return notFound("thumbnail")
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return notFound("thumbnail")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, pixelate(img)); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Crate-Blurred", "1")
	_, err = w.Write(buf.Bytes())
	return err
}

// thumbnailLocked reports whether a thumbnail must be blurred for the caller.
func thumbnailLocked(r *http.Request, d *store.Document) bool {
	if !d.Sensitivity.Protected() {
		return false
	}
	v := viewerFrom(r.Context())
	return v != nil && !v.Fresh
}

func docIDParam(r *http.Request) string { return chi.URLParam(r, "id") }

// publicClient records where public (unauthenticated) requests came from so
// that audit entries for them carry the address.
func publicClient(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := access.WithClient(r.Context(), access.Client{IP: clientIP(r), UserAgent: r.UserAgent()})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
