package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/notify"
	"github.com/crate-docs/crate/internal/store"
)

const magicLinkTTL = 72 * time.Hour

func (s *Server) guestRoutes(r chi.Router) {
	r.Get("/guests", s.handle(s.listGuests))
	r.Post("/guests", s.handle(s.inviteGuest))
	r.Patch("/guests/{id}", s.handle(s.patchGuest))
	r.Delete("/guests/{id}", s.handle(s.revokeGuest))
	r.Post("/guests/{id}/link", s.handle(s.guestLink))
	r.Get("/guests/{id}/receipts", s.handle(s.guestReceipts))
}

// mountPublicGuests adds the magic link sign-in used by /g/<token>.
func (s *Server) mountPublicGuests(r chi.Router) {
	r.Post("/public/guest-login", s.handle(s.guestLogin))
}

func (s *Server) listGuests(w http.ResponseWriter, r *http.Request) error {
	list, err := s.store.ListGuests(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[*store.Guest]{Items: list})
	return nil
}

type grantBody struct {
	Kind     string `json:"kind"`
	TargetID string `json:"targetId"`
	Level    string `json:"level"`
}

type inviteBody struct {
	Email     string      `json:"email"`
	Name      string      `json:"name"`
	Note      string      `json:"note"`
	ExpiresAt string      `json:"expiresAt"`
	Days      int         `json:"days"`
	Grants    []grantBody `json:"grants"`
	SendEmail bool        `json:"sendEmail"`
}

// guestLinkResult is returned when a magic link is created.
type guestLinkResult struct {
	Guest     *store.Guest `json:"guest,omitempty"`
	Path      string       `json:"path"`
	URL       string       `json:"url,omitempty"`
	ExpiresAt time.Time    `json:"linkExpiresAt"`
	Emailed   bool         `json:"emailed"`
	CanEmail  bool         `json:"canEmail"`
}

func (s *Server) parseGrants(r *http.Request, in []grantBody) ([]access.Grant, error) {
	out := make([]access.Grant, 0, len(in))
	for _, g := range in {
		switch g.Kind {
		case access.TargetDocument, access.TargetFolder, access.TargetTag:
		default:
			return nil, badRequest("grant kind must be document, folder or tag")
		}
		if g.Level != "" && g.Level != access.LevelView && g.Level != access.LevelEdit {
			return nil, badRequest("grant level must be view or edit")
		}
		var err error
		switch g.Kind {
		case access.TargetDocument:
			_, err = s.store.GetDocument(r.Context(), g.TargetID)
		case access.TargetFolder:
			_, err = s.store.GetFolder(r.Context(), g.TargetID)
		case access.TargetTag:
			_, err = s.store.GetTag(r.Context(), g.TargetID)
		}
		if errors.Is(err, store.ErrNotFound) {
			return nil, badRequest("%s %q not found", g.Kind, g.TargetID)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, access.Grant{Kind: g.Kind, TargetID: g.TargetID, Level: access.LevelView}) // guests are read-only
	}
	return out, nil
}

func (s *Server) inviteGuest(w http.ResponseWriter, r *http.Request) error {
	var b inviteBody
	if err := decodeJSON(r, &b); err != nil {
		return err
	}
	exp := time.Now().AddDate(0, 0, 14)
	switch {
	case b.ExpiresAt != "":
		t, err := time.Parse(time.RFC3339, b.ExpiresAt)
		if err != nil {
			return badRequest("expiresAt must be an RFC 3339 time")
		}
		exp = t
	case b.Days > 0:
		if b.Days > 365 {
			return badRequest("guest access can last at most 365 days")
		}
		exp = time.Now().AddDate(0, 0, b.Days)
	}
	grants, err := s.parseGrants(r, b.Grants)
	if err != nil {
		return err
	}
	// A random password nobody knows: guests only sign in with magic links.
	pw, _ := auth.NewSessionToken()
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	v := viewerFrom(r.Context())
	g, err := s.store.InviteGuest(r.Context(), store.GuestInput{Email: b.Email, Name: b.Name, Note: b.Note, ExpiresAt: exp, Grants: grants, CreatedBy: &v.UserID}, hash)
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), &v.UserID, "permission.guest_invite", "user", g.UserID, map[string]any{"email": g.Email, "expiresAt": g.AccessExpires, "grants": len(grants)})
	res, err := s.makeGuestLink(r, g, b.SendEmail)
	if err != nil {
		return err
	}
	res.Guest = g
	writeJSON(w, http.StatusCreated, res)
	return nil
}

// makeGuestLink creates a magic link and emails it when asked and possible.
func (s *Server) makeGuestLink(r *http.Request, g *store.Guest, sendEmail bool) (*guestLinkResult, error) {
	token, hash := auth.NewSessionToken()
	ttl := magicLinkTTL
	if left := time.Until(g.AccessExpires); left < ttl {
		ttl = left
	}
	exp, err := s.store.CreateGuestLink(r.Context(), g.UserID, hash, ttl)
	if err != nil {
		return nil, err
	}
	res := &guestLinkResult{Path: s.cfg.BasePath + "/g/" + token, ExpiresAt: exp}
	if s.notify != nil {
		res.CanEmail = s.notify.CanEmail(r.Context())
		if base := s.notify.AppURL(r.Context()); base != "" {
			res.URL = base + "/g/" + token
		}
	}
	if sendEmail && res.CanEmail && res.URL != "" {
		inviter := "Someone"
		if u := userFrom(r.Context()); u != nil {
			inviter = u.DisplayName
		}
		msg := notify.Message{
			Title: inviter + " shared documents with you on Crate",
			Body: "You can open them until " + g.AccessExpires.Format("2 Jan 2006") + ". This sign-in link works once and expires on " +
				exp.Format("2 Jan 2006 15:04") + ":\n\n" + res.URL,
			Link: res.URL,
		}
		if err := s.notify.EmailAddress(r.Context(), g.Email, msg); err != nil {
			s.log.Warn("guest invite email", "err", err)
		} else {
			res.Emailed = true
		}
	}
	return res, nil
}

func (s *Server) patchGuest(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	var b struct {
		ExpiresAt string `json:"expiresAt"`
	}
	if err := decodeJSON(r, &b); err != nil {
		return err
	}
	t, err := time.Parse(time.RFC3339, b.ExpiresAt)
	if err != nil || !t.After(time.Now()) {
		return badRequest("expiresAt must be a future RFC 3339 time")
	}
	if err := s.store.UpdateGuestExpiry(r.Context(), id, t); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("guest")
		}
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "permission.guest_expiry", "user", id, map[string]any{"expiresAt": t})
	g, err := s.store.GetGuest(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, g)
	return nil
}

func (s *Server) revokeGuest(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	if err := s.store.RevokeGuest(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("guest")
		}
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "permission.guest_revoke", "user", id, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) guestLink(w http.ResponseWriter, r *http.Request) error {
	g, err := s.store.GetGuest(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		return notFound("guest")
	}
	if err != nil {
		return err
	}
	if g.Status != "active" {
		return badRequest("this guest's access has ended; extend it first")
	}
	var b struct {
		SendEmail bool `json:"sendEmail"`
	}
	if r.ContentLength != 0 {
		_ = decodeJSON(r, &b)
	}
	res, err := s.makeGuestLink(r, g, b.SendEmail)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

func (s *Server) guestReceipts(w http.ResponseWriter, r *http.Request) error {
	list, err := s.store.ListAccessReceipts(r.Context(), chi.URLParam(r, "id"), 500)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[store.AccessReceipt]{Items: list})
	return nil
}

// guestLogin exchanges a magic link for a session limited to the guest's
// access window.
func (s *Server) guestLogin(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Token string `json:"token"`
	}
	if err := decodeJSON(r, &b); err != nil {
		return err
	}
	key := clientIP(r) + "|guest-link"
	if s.limiter.blocked(key) {
		return &apiError{http.StatusTooManyRequests, "rate_limited", "too many attempts; try again later"}
	}
	invalid := &apiError{http.StatusUnauthorized, "invalid_link", "this sign-in link is invalid, used or expired"}
	if strings.TrimSpace(b.Token) == "" {
		return invalid
	}
	u, err := s.store.ConsumeGuestLink(r.Context(), auth.HashToken(strings.TrimSpace(b.Token)))
	if errors.Is(err, store.ErrNotFound) {
		s.limiter.fail(key)
		return invalid
	}
	if err != nil {
		return err
	}
	g, err := s.store.GetGuest(r.Context(), u.ID)
	if err != nil {
		return err
	}
	ttl := s.cfg.SessionTTL
	if left := time.Until(g.AccessExpires); left < ttl {
		ttl = left
	}
	token, hash := auth.NewSessionToken()
	if err := s.store.CreateSessionMethod(r.Context(), hash, u.ID, ttl, r.UserAgent(), clientIP(r), "guest"); err != nil {
		return err
	}
	s.setSessionCookie(w, r, token)
	_ = s.store.Audit(access.WithClient(r.Context(), access.Client{IP: clientIP(r), UserAgent: r.UserAgent()}), &u.ID, "guest.login", "user", u.ID, nil)
	writeJSON(w, http.StatusOK, u)
	return nil
}

// notifyReceipt tells the person who invited a guest (and falls back to the
// admins) that the guest opened or downloaded a document. It runs in the
// background with the system's permissions: the notification service
// redacts secret documents itself.
func (s *Server) notifyReceipt(ctx context.Context, rc *store.AccessReceipt) {
	if s.notify == nil {
		return
	}
	guestID := rc.GuestUserID
	name, doc := rc.GuestName, rc.DocumentTitle
	action := rc.Action
	docID := deref(rc.DocumentID)
	go func() {
		bg, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		to := []string{}
		if inviter := s.store.GuestInviter(bg, guestID); inviter != "" {
			to = append(to, inviter)
		} else if users, err := s.store.ListUsers(bg); err == nil {
			for _, u := range users {
				if u.FamilyRole == access.RoleOwner && !u.Disabled {
					to = append(to, u.ID)
				}
			}
		}
		if len(to) == 0 {
			return
		}
		if name == "" {
			if g, err := s.store.GetGuest(bg, guestID); err == nil {
				name = g.Name
			}
		}
		verb := map[string]string{"open": "opened", "preview": "opened", "download": "downloaded"}[action]
		if verb == "" {
			verb = "opened"
		}
		msg := notify.Message{
			Title: name + " " + verb + " " + doc, Body: "Guest access receipt: " + name + " " + verb + " \"" + doc + "\".",
			Link: s.notify.DocumentLink(bg, docID), Event: "guest.access", Priority: "normal",
		}
		if err := s.notify.NotifyUsers(bg, to, msg, notify.Ref{DocumentID: docID, Level: "info"}); err != nil {
			s.log.Warn("guest receipt notification", "err", err)
		}
	}()
}
