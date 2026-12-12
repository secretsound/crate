package api

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/store"
)

const sessionCookie = "crate_session"

type ctxKey int

const (
	userKey ctxKey = iota
	authKindKey
	sessionKey
	sessionMethodKey
)

type authKind int

const (
	authCookie authKind = iota + 1
	authBearer
)

func userFrom(ctx context.Context) *store.User {
	u, _ := ctx.Value(userKey).(*store.User)
	return u
}

func userIDPtr(ctx context.Context) *string {
	if u := userFrom(ctx); u != nil {
		id := u.ID
		return &id
	}
	return nil
}

// statusRecorder captures the response status for logging while passing
// through Flush (needed for SSE) and Unwrap (for http.ResponseController).
type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (r *statusRecorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += int64(n)
	return n, err
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		defer func() {
			if p := recover(); p != nil {
				if p == http.ErrAbortHandler {
					panic(p)
				}
				s.log.Error("panic", "err", p, "stack", string(debug.Stack()))
				if rec.status == 0 {
					writeError(rec, http.StatusInternalServerError, "internal", "internal server error")
				}
			}
			level := slog.LevelInfo
			if r.URL.Path == "/healthz" || !strings.Contains(r.URL.Path, "/api/") {
				level = slog.LevelDebug
			}
			s.log.Log(r.Context(), level, "http",
				"method", r.Method, "path", r.URL.Path, "status", rec.status,
				"bytes", rec.bytes, "took", time.Since(start).Round(time.Microsecond))
		}()
		next.ServeHTTP(rec, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		next.ServeHTTP(w, r)
	})
}

// authenticate resolves the caller from a Bearer token or session cookie and
// enforces the CSRF header on cookie-authenticated mutating requests.
func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		var (
			user *store.User
			kind authKind
			sess *store.Session
		)
		if h := r.Header.Get("Authorization"); h != "" {
			token, ok := strings.CutPrefix(h, "Bearer ")
			if !ok {
				token, ok = strings.CutPrefix(h, "Token ")
			}
			if !ok || token == "" {
				s.writeErr(w, r, errUnauthorized)
				return
			}
			u, scope, err := s.store.AuthenticateToken(ctx, auth.HashToken(strings.TrimSpace(token)))
			if err != nil {
				if !errors.Is(err, store.ErrNotFound) {
					s.writeErr(w, r, err)
					return
				}
				writeError(w, http.StatusUnauthorized, "invalid_token", "invalid or expired API token")
				return
			}
			if scope != "write" && !isSafeMethod(r.Method) && !readScopeAllowed(r) {
				writeError(w, http.StatusForbidden, "insufficient_scope", "this API token is read-only; create a write token to make changes")
				return
			}
			user, kind = u, authBearer
		} else if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
			hash := auth.HashToken(c.Value)
			u, ses, err := s.store.SessionUser(ctx, hash)
			sess = ses
			if err != nil {
				if !errors.Is(err, store.ErrNotFound) {
					s.writeErr(w, r, err)
					return
				}
				s.clearSessionCookie(w, r)
				s.writeErr(w, r, errUnauthorized)
				return
			}
			// Sliding expiration, refreshed at most hourly.
			if time.Since(sess.LastSeenAt) > time.Hour {
				if err := s.store.TouchSession(ctx, hash, s.cfg.SessionTTL); err == nil {
					s.setSessionCookie(w, r, c.Value)
				}
			}
			user, kind = u, authCookie
		} else if u, err := s.forwardAuthUser(r); err != nil {
			s.writeErr(w, r, errUnauthorized)
			return
		} else if u != nil {
			// Identity asserted by a trusted forward-auth proxy; treated like a
			// browser session (CSRF header required for changes).
			user, kind = u, authCookie
		}
		if user == nil || user.Disabled {
			s.writeErr(w, r, errUnauthorized)
			return
		}
		if kind == authCookie && !isSafeMethod(r.Method) && r.Header.Get("X-Requested-With") != "crate" {
			writeError(w, http.StatusForbidden, "csrf", "missing X-Requested-With: crate header")
			return
		}
		ctx = context.WithValue(ctx, userKey, user)
		ctx = context.WithValue(ctx, authKindKey, kind)
		ctx, err := s.withViewer(ctx, r, user, kind, sess)
		if err != nil {
			s.writeErr(w, r, err)
			return
		}
		if user.FamilyRole == access.RoleGuest && !guestAllowed(r) {
			writeError(w, http.StatusForbidden, errForbidden.code, "guests can only view what was shared with them")
			return
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// readScopeAllowed lists mutating endpoints a read-only token may call.
func readScopeAllowed(r *http.Request) bool {
	return r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/api/v1/auth/logout")
}

func isSafeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

func requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u := userFrom(r.Context()); u == nil || u.Role != store.RoleAdmin {
			writeError(w, http.StatusForbidden, errForbidden.code, errForbidden.msg)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) cookiePath() string {
	if s.cfg.BasePath == "" {
		return "/"
	}
	return s.cfg.BasePath + "/"
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     s.cookiePath(),
		MaxAge:   int(s.cfg.SessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: s.cookiePath(), MaxAge: -1,
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode,
	})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// loginLimiter throttles repeated failed logins per client+username.
type loginLimiter struct {
	mu       sync.Mutex
	failures map[string]*failure
	max      int
	window   time.Duration
}

type failure struct {
	count int
	reset time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{failures: map[string]*failure{}, max: 10, window: 15 * time.Minute}
}

func (l *loginLimiter) blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	f, ok := l.failures[key]
	if !ok {
		return false
	}
	if time.Now().After(f.reset) {
		delete(l.failures, key)
		return false
	}
	return f.count >= l.max
}

func (l *loginLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.failures) > 10000 {
		for k, f := range l.failures {
			if now.After(f.reset) {
				delete(l.failures, k)
			}
		}
	}
	f, ok := l.failures[key]
	if !ok || now.After(f.reset) {
		f = &failure{reset: now.Add(l.window)}
		l.failures[key] = f
	}
	f.count++
}

func (l *loginLimiter) succeed(key string) {
	l.mu.Lock()
	delete(l.failures, key)
	l.mu.Unlock()
}
