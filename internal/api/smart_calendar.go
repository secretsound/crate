package api

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/smart"
	"github.com/crate-docs/crate/internal/store"
)

// calendarFeedBody is the create/update request.
type calendarFeedBody struct {
	Name    string                `json:"name"`
	Filters store.CalendarFilters `json:"filters"`
}

// calendarFeedResponse adds the secret URL path, which is only ever shown
// when a feed is created or rotated because the server keeps a hash.
type calendarFeedResponse struct {
	*store.CalendarFeed
	Token string `json:"token,omitempty"`
	Path  string `json:"path,omitempty"`
}

func (s *Server) calendarRoutes(r chi.Router) {
	r.Get("/calendar/feeds", s.handle(s.listCalendarFeeds))
	r.Post("/calendar/feeds", s.handle(s.createCalendarFeed))
	r.Patch("/calendar/feeds/{id}", s.handle(s.updateCalendarFeed))
	r.Post("/calendar/feeds/{id}/rotate", s.handle(s.rotateCalendarFeed))
	r.Delete("/calendar/feeds/{id}", s.handle(s.deleteCalendarFeed))
}

// mountCalendarFeed serves /cal/<token>.ics. It is outside the API's
// cookie and bearer auth on purpose: the secret URL is the credential, so
// that calendar apps can subscribe.
func (s *Server) mountCalendarFeed(r chi.Router) {
	r.Get("/cal/{file}", s.serveCalendarFeed)
}

func (s *Server) listCalendarFeeds(w http.ResponseWriter, r *http.Request) error {
	feeds, err := s.store.ListCalendarFeeds(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[*store.CalendarFeed]{Items: feeds})
	return nil
}

func cleanFeedBody(b *calendarFeedBody) error {
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" {
		b.Name = "Crate"
	}
	if len(b.Name) > 100 {
		return badRequest("name is too long (max 100 characters)")
	}
	b.Filters.EntityIDs = cleanIDs(b.Filters.EntityIDs)
	b.Filters.KindIDs = cleanIDs(b.Filters.KindIDs)
	b.Filters.TagIDs = cleanIDs(b.Filters.TagIDs)
	return nil
}

func cleanIDs(ids []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || len(id) > 64 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// newFeedToken returns a URL-safe secret, its short prefix and its hash.
func newFeedToken() (token, prefix, hash string) {
	token, _ = auth.NewSessionToken()
	return token, token[:6], auth.HashToken(token)
}

func (s *Server) feedPath(token string) string {
	return s.cfg.BasePath + "/cal/" + token + ".ics"
}

func (s *Server) createCalendarFeed(w http.ResponseWriter, r *http.Request) error {
	var body calendarFeedBody
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if err := cleanFeedBody(&body); err != nil {
		return err
	}
	token, prefix, hash := newFeedToken()
	f, err := s.store.CreateCalendarFeed(r.Context(), userFrom(r.Context()).ID, body.Name, body.Filters, hash, prefix)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, calendarFeedResponse{CalendarFeed: f, Token: token, Path: s.feedPath(token)})
	return nil
}

func (s *Server) updateCalendarFeed(w http.ResponseWriter, r *http.Request) error {
	var body calendarFeedBody
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if err := cleanFeedBody(&body); err != nil {
		return err
	}
	f, err := s.store.UpdateCalendarFeed(r.Context(), userFrom(r.Context()).ID, chi.URLParam(r, "id"), body.Name, body.Filters)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, calendarFeedResponse{CalendarFeed: f})
	return nil
}

func (s *Server) rotateCalendarFeed(w http.ResponseWriter, r *http.Request) error {
	token, prefix, hash := newFeedToken()
	f, err := s.store.RotateCalendarFeed(r.Context(), userFrom(r.Context()).ID, chi.URLParam(r, "id"), hash, prefix)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, calendarFeedResponse{CalendarFeed: f, Token: token, Path: s.feedPath(token)})
	return nil
}

func (s *Server) deleteCalendarFeed(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeleteCalendarFeed(r.Context(), userFrom(r.Context()).ID, chi.URLParam(r, "id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// feedBaseURL is the absolute URL the web app is reachable at.
func (s *Server) feedBaseURL(r *http.Request) string {
	if s.notify != nil {
		if u := s.notify.AppURL(r.Context()); u != "" {
			return u
		}
	}
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	host := r.Header.Get("X-Forwarded-Host")
	if host == "" {
		host = r.Host
	}
	return scheme + "://" + host + s.cfg.BasePath
}

func (s *Server) serveCalendarFeed(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutSuffix(chi.URLParam(r, "file"), ".ics")
	if !ok || token == "" || len(token) > 128 {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	key := clientIP(r) + "|feed"
	if s.limiter.blocked(key) {
		http.Error(w, "too many attempts; try again later", http.StatusTooManyRequests)
		return
	}
	feed, err := s.store.CalendarFeedByToken(ctx, auth.HashToken(token))
	if err != nil {
		s.limiter.fail(key)
		http.NotFound(w, r)
		return
	}
	// The feed URL is its own credential and travels through calendar apps and
	// servers, so it shows only what its creator may see and never sensitive
	// or secret documents. A disabled or removed creator ends the feed.
	ctx, err = s.protectedFeedCtx(ctx, feed.UserID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	since := time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	dates, err := s.store.CalendarDates(ctx, feed.Filters, since, 0)
	if err != nil {
		s.log.Error("calendar feed", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	base := s.feedBaseURL(r)
	events := smart.EventsFromDates(dates, func(id string) string { return base + "/documents/" + url.PathEscape(id) })
	name := "Crate"
	if feed.Name != "" && feed.Name != "Crate" {
		name = "Crate: " + feed.Name
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `inline; filename="crate.ics"`)
	w.Header().Set("Cache-Control", "private, max-age=900")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex")
	_, _ = w.Write([]byte(smart.BuildICS(name, events, time.Now())))
}

// protectedFeedCtx scopes ctx to userID's access with sensitive and secret
// documents hidden. It serves secret-URL endpoints that have no session.
func (s *Server) protectedFeedCtx(ctx context.Context, userID string) (context.Context, error) {
	u, err := s.store.GetUser(ctx, userID)
	if err != nil {
		return ctx, err
	}
	if u.Disabled {
		return ctx, store.ErrNotFound
	}
	v, err := s.store.LoadViewer(ctx, u)
	if err != nil {
		return ctx, err
	}
	v.HideSensitive = true
	v.Source = "feed"
	return access.WithViewer(ctx, v), nil
}
