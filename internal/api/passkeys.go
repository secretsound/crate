package api

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/store"
)

func (s *Server) passkeyRoutes(r chi.Router) {
	r.Get("/auth/passkeys", s.handle(s.listPasskeys))
	r.Post("/auth/passkeys/register/begin", s.handle(s.passkeyRegisterBegin))
	r.Post("/auth/passkeys/register/finish", s.handle(s.passkeyRegisterFinish))
	r.Delete("/auth/passkeys/{id}", s.handle(s.deletePasskey))
	r.Post("/auth/passkeys/reauth/begin", s.handle(s.passkeyReauthBegin))
	r.Post("/auth/passkeys/reauth/finish", s.handle(s.passkeyReauthFinish))
}

// mountPublicPasskeys adds the passwordless sign-in endpoints.
func (s *Server) mountPublicPasskeys(r chi.Router) {
	r.Post("/public/passkey/login/begin", s.handle(s.passkeyLoginBegin))
	r.Post("/public/passkey/login/finish", s.handle(s.passkeyLoginFinish))
}

// ceremonies holds in-flight WebAuthn challenges for five minutes.
type ceremonyStore struct {
	mu sync.Mutex
	m  map[string]ceremony
}

type ceremony struct {
	data    webauthn.SessionData
	userID  string
	expires time.Time
}

var ceremonies = &ceremonyStore{m: map[string]ceremony{}}

func (c *ceremonyStore) put(userID string, d *webauthn.SessionData) string {
	b := make([]byte, 18)
	_, _ = rand.Read(b)
	id := base64.RawURLEncoding.EncodeToString(b)
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for k, v := range c.m {
		if now.After(v.expires) {
			delete(c.m, k)
		}
	}
	c.m[id] = ceremony{*d, userID, now.Add(5 * time.Minute)}
	return id
}

// take removes and returns a ceremony (each challenge works once).
func (c *ceremonyStore) take(id, userID string) (webauthn.SessionData, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[id]
	delete(c.m, id)
	if !ok || time.Now().After(v.expires) || v.userID != userID {
		return webauthn.SessionData{}, false
	}
	return v.data, true
}

// waUser adapts a Crate user to the WebAuthn library.
type waUser struct {
	u     *store.User
	creds []webauthn.Credential
}

func (w *waUser) WebAuthnID() []byte                         { return []byte(w.u.ID) }
func (w *waUser) WebAuthnName() string                       { return w.u.Username }
func (w *waUser) WebAuthnDisplayName() string                { return w.u.DisplayName }
func (w *waUser) WebAuthnCredentials() []webauthn.Credential { return w.creds }

func (s *Server) loadWAUser(r *http.Request, u *store.User) (*waUser, []store.Passkey, error) {
	keys, err := s.store.ListPasskeys(r.Context(), u.ID)
	if err != nil {
		return nil, nil, err
	}
	w := &waUser{u: u}
	for _, k := range keys {
		var c webauthn.Credential
		if json.Unmarshal([]byte(k.Credential), &c) == nil {
			w.creds = append(w.creds, c)
		}
	}
	return w, keys, nil
}

// relyingParty builds the WebAuthn configuration from the public URL setting
// or, without one, from the request's own host.
func (s *Server) relyingParty(r *http.Request) (*webauthn.WebAuthn, error) {
	origin := ""
	if s.notify != nil {
		origin = s.notify.AppURL(r.Context())
	}
	if raw, ok := s.settingString(r, "publicUrl"); ok {
		origin = raw
	}
	if origin == "" {
		scheme := "http"
		if isHTTPS(r) {
			scheme = "https"
		}
		origin = scheme + "://" + r.Host
	}
	// The browser decides the origin: trust the request's Origin header only
	// when its host matches (so a reverse proxy rewriting Host still works
	// when a public URL is set).
	if o := r.Header.Get("Origin"); o != "" {
		if ou, err := url.Parse(o); err == nil && ou.Host != "" {
			origin = o
		}
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" {
		return nil, badRequest("cannot work out this server's address for passkeys; set the public URL in settings")
	}
	return webauthn.New(&webauthn.Config{RPID: u.Hostname(), RPDisplayName: "Crate", RPOrigins: []string{u.Scheme + "://" + u.Host}})
}

func (s *Server) settingString(r *http.Request, key string) (string, bool) {
	settings, err := s.store.GetSettings(r.Context())
	if err != nil {
		return "", false
	}
	var v string
	if raw, ok := settings[key]; ok && json.Unmarshal(raw, &v) == nil && v != "" {
		return strings.TrimRight(v, "/"), true
	}
	return "", false
}

func credID(c *webauthn.Credential) string { return base64.RawURLEncoding.EncodeToString(c.ID) }

func (s *Server) listPasskeys(w http.ResponseWriter, r *http.Request) error {
	keys, err := s.store.ListPasskeys(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[store.Passkey]{Items: keys})
	return nil
}

func (s *Server) needPasskeyUser(r *http.Request) (*store.User, error) {
	u := userFrom(r.Context())
	if u.FamilyRole == access.RoleGuest {
		return nil, errForbidden
	}
	return u, nil
}

func (s *Server) passkeyRegisterBegin(w http.ResponseWriter, r *http.Request) error {
	u, err := s.needPasskeyUser(r)
	if err != nil {
		return err
	}
	if v := viewerFrom(r.Context()); !v.Fresh {
		return errReauth
	}
	wa, err := s.relyingParty(r)
	if err != nil {
		return err
	}
	wu, keys, err := s.loadWAUser(r, u)
	if err != nil {
		return err
	}
	if len(keys) >= 20 {
		return badRequest("you can register at most 20 passkeys")
	}
	var excl []protocol.CredentialDescriptor
	for _, c := range wu.creds {
		excl = append(excl, c.Descriptor())
	}
	opts, sess, err := wa.BeginRegistration(wu, webauthn.WithExclusions(excl),
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"options": opts, "session": ceremonies.put(u.ID, sess)})
	return nil
}

func (s *Server) passkeyRegisterFinish(w http.ResponseWriter, r *http.Request) error {
	u, err := s.needPasskeyUser(r)
	if err != nil {
		return err
	}
	sess, ok := ceremonies.take(r.URL.Query().Get("session"), u.ID)
	if !ok {
		return badRequest("the passkey request expired; start again")
	}
	wa, err := s.relyingParty(r)
	if err != nil {
		return err
	}
	wu, _, err := s.loadWAUser(r, u)
	if err != nil {
		return err
	}
	cred, err := wa.FinishRegistration(wu, sess, r)
	if err != nil {
		return badRequest("passkey registration failed: %v", err)
	}
	raw, _ := json.Marshal(cred)
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		name = "Passkey"
	}
	if len(name) > 64 {
		name = name[:64]
	}
	k := &store.Passkey{ID: credID(cred), UserID: u.ID, Name: name, Credential: string(raw)}
	if err := s.store.SavePasskey(r.Context(), k); err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), &u.ID, "auth.passkey_add", "user", u.ID, map[string]string{"name": name})
	writeJSON(w, http.StatusCreated, k)
	return nil
}

func (s *Server) deletePasskey(w http.ResponseWriter, r *http.Request) error {
	u, err := s.needPasskeyUser(r)
	if err != nil {
		return err
	}
	if v := viewerFrom(r.Context()); !v.Fresh {
		return errReauth
	}
	if err := s.store.DeletePasskey(r.Context(), u.ID, chi.URLParam(r, "id")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("passkey")
		}
		return err
	}
	_ = s.store.Audit(r.Context(), &u.ID, "auth.passkey_remove", "user", u.ID, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// passkeyReauthBegin starts a passkey confirmation for an open session.
func (s *Server) passkeyReauthBegin(w http.ResponseWriter, r *http.Request) error {
	u, err := s.needPasskeyUser(r)
	if err != nil {
		return err
	}
	wa, err := s.relyingParty(r)
	if err != nil {
		return err
	}
	wu, _, err := s.loadWAUser(r, u)
	if err != nil {
		return err
	}
	if len(wu.creds) == 0 {
		return badRequest("you have no passkeys; confirm with your password instead")
	}
	opts, sess, err := wa.BeginLogin(wu, webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"options": opts, "session": ceremonies.put(u.ID, sess)})
	return nil
}

func (s *Server) passkeyReauthFinish(w http.ResponseWriter, r *http.Request) error {
	u, err := s.needPasskeyUser(r)
	if err != nil {
		return err
	}
	hash, _ := r.Context().Value(sessionKey).(string)
	if hash == "" {
		return badRequest("re-authentication needs a browser session")
	}
	sess, ok := ceremonies.take(r.URL.Query().Get("session"), u.ID)
	if !ok {
		return badRequest("the passkey request expired; start again")
	}
	wa, err := s.relyingParty(r)
	if err != nil {
		return err
	}
	wu, _, err := s.loadWAUser(r, u)
	if err != nil {
		return err
	}
	cred, err := wa.FinishLogin(wu, sess, r)
	if err != nil {
		return &apiError{http.StatusUnauthorized, "invalid_credentials", "passkey could not be verified"}
	}
	raw, _ := json.Marshal(cred)
	_ = s.store.UpdatePasskey(r.Context(), credID(cred), string(raw))
	if err := s.store.SetSessionReauth(r.Context(), hash); err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), &u.ID, "auth.reauth", "user", u.ID, map[string]string{"method": "passkey"})
	writeJSON(w, http.StatusOK, map[string]any{"validUntil": time.Now().Add(reauthWindow).UTC()})
	return nil
}

// passkeyLoginBegin starts a passwordless sign-in (discoverable credential).
func (s *Server) passkeyLoginBegin(w http.ResponseWriter, r *http.Request) error {
	key := clientIP(r) + "|passkey"
	if s.limiter.blocked(key) {
		return &apiError{http.StatusTooManyRequests, "rate_limited", "too many failed attempts; try again later"}
	}
	wa, err := s.relyingParty(r)
	if err != nil {
		return err
	}
	opts, sess, err := wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"options": opts, "session": ceremonies.put("", sess)})
	return nil
}

func (s *Server) passkeyLoginFinish(w http.ResponseWriter, r *http.Request) error {
	key := clientIP(r) + "|passkey"
	if s.limiter.blocked(key) {
		return &apiError{http.StatusTooManyRequests, "rate_limited", "too many failed attempts; try again later"}
	}
	invalid := &apiError{http.StatusUnauthorized, "invalid_credentials", "passkey could not be verified"}
	sess, ok := ceremonies.take(r.URL.Query().Get("session"), "")
	if !ok {
		return badRequest("the sign-in request expired; start again")
	}
	wa, err := s.relyingParty(r)
	if err != nil {
		return err
	}
	var found *store.User
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		u, err := s.store.GetUser(r.Context(), string(userHandle))
		if err != nil || u.Disabled || u.FamilyRole == access.RoleGuest {
			return nil, errors.New("unknown user")
		}
		wu, _, err := s.loadWAUser(r, u)
		found = u
		return wu, err
	}
	_, cred, err := wa.FinishPasskeyLogin(handler, sess, r)
	if err != nil || found == nil {
		s.limiter.fail(key)
		return invalid
	}
	s.limiter.succeed(key)
	raw, _ := json.Marshal(cred)
	_ = s.store.UpdatePasskey(r.Context(), credID(cred), string(raw))
	token, hash := auth.NewSessionToken()
	if err := s.store.CreateSessionMethod(r.Context(), hash, found.ID, s.cfg.SessionTTL, r.UserAgent(), clientIP(r), "passkey"); err != nil {
		return err
	}
	_ = s.store.SetSessionReauth(r.Context(), hash) // a passkey is a fresh strong confirmation
	s.setSessionCookie(w, r, token)
	_ = s.store.Audit(access.WithClient(r.Context(), access.Client{IP: clientIP(r), UserAgent: r.UserAgent()}), &found.ID, "auth.login", "user", found.ID, map[string]string{"method": "passkey"})
	writeJSON(w, http.StatusOK, found)
	return nil
}
