package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/sso"
	"github.com/crate-docs/crate/internal/store"
)

const ssoCookie = "crate_oidc"

// ssoState is the short-lived sealed cookie that ties a callback to the
// browser that started the login. Everything in it stays server-readable
// only: the cookie is encrypted and authenticated with the secrets key.
type ssoState struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	Next     string `json:"x"`
	// LinkUser is set when a signed-in user is linking an identity.
	LinkUser string `json:"l,omitempty"`
	Expires  int64  `json:"e"`
}

func (s *Server) mountPublicSSO(r chi.Router) {
	r.Get("/auth/providers", s.handle(s.authProviders))
	r.Get("/auth/oidc/login", s.ssoLogin)
	r.Get("/auth/oidc/callback", s.ssoCallback)
}

func (s *Server) ssoRoutes(r chi.Router) {
	r.Get("/auth/oidc/link", s.ssoLink)
	r.Get("/auth/oidc/identities", s.handle(s.listIdentities))
	r.Delete("/auth/oidc/identities/{id}", s.handle(s.deleteIdentity))
}

func (s *Server) ssoAdminRoutes(r chi.Router) {
	r.Get("/admin/sso", s.handle(s.getSSO))
	r.Put("/admin/sso", s.handle(s.putSSO))
	r.Post("/admin/sso/test", s.handle(s.testSSO))
}

// ssoResolved returns the effective configuration (a disabled zero value
// when SSO is not wired in).
func (s *Server) ssoResolved(ctx context.Context) (*sso.Resolved, error) {
	if s.sso == nil {
		return &sso.Resolved{Config: sso.Default(), ForcePassword: s.cfg.ForcePasswordLogin}, nil
	}
	return s.sso.Resolve(ctx)
}

// passwordLoginDisabled reports whether password sign-in is refused right now.
func (s *Server) passwordLoginDisabled(ctx context.Context) bool {
	res, err := s.ssoResolved(ctx)
	return err == nil && res.PasswordDisabled()
}

// redirectURL is the callback URL to register at the identity provider.
func (s *Server) ssoRedirectURL(r *http.Request, res *sso.Resolved) string {
	return sso.RedirectURL(requestScheme(r)+"://"+publicHost(r), res.PublicURL, s.cfg.BasePath)
}

// appURL builds an absolute URL for an app path ("/login").
func (s *Server) ssoAppURL(r *http.Request, res *sso.Resolved, path string) string {
	base := strings.TrimSuffix(s.ssoRedirectURL(r, res), sso.CallbackPath)
	return base + path
}

func (s *Server) authProviders(w http.ResponseWriter, r *http.Request) error {
	res, err := s.ssoResolved(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"password": !res.PasswordDisabled(),
		"sso": map[string]any{
			"enabled": res.Active(), "name": res.Name,
			"skipLoginPage": res.Active() && res.SkipLoginPage,
		},
		"passkeys": true,
	})
	return nil
}

// ---- login / callback -------------------------------------------------

func (s *Server) ssoFail(w http.ResponseWriter, r *http.Request, code string, err error) {
	if err != nil {
		msg := err.Error()
		if len(msg) > 200 {
			msg = msg[:200]
		}
		s.log.Warn("sso login failed", "reason", code, "err", msg, "ip", clientIP(r))
	}
	s.clearSSOCookie(w, r)
	to := s.cfg.BasePath + "/login?sso_error=" + url.QueryEscape(code)
	http.Redirect(w, r, to, http.StatusFound)
}

func (s *Server) setSSOCookie(w http.ResponseWriter, r *http.Request, st ssoState, box *secrets.Box) error {
	sealed, err := box.SealJSON(st)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: ssoCookie, Value: sealed, Path: s.cookiePath(), MaxAge: 600,
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func (s *Server) clearSSOCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: ssoCookie, Value: "", Path: s.cookiePath(), MaxAge: -1,
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) ssoLogin(w http.ResponseWriter, r *http.Request) {
	s.ssoBegin(w, r, "")
}

// ssoLink starts the flow for a signed-in user who links an identity.
func (s *Server) ssoLink(w http.ResponseWriter, r *http.Request) {
	// This route sits behind authenticate; a bearer token cannot link.
	if k, _ := r.Context().Value(authKindKey).(authKind); k != authCookie {
		s.ssoFail(w, r, "failed", nil)
		return
	}
	u := userFrom(r.Context())
	s.ssoBegin(w, r, u.ID)
}

func (s *Server) ssoBegin(w http.ResponseWriter, r *http.Request, linkUser string) {
	res, err := s.ssoResolved(r.Context())
	if err != nil || !res.Active() || s.sso == nil {
		s.ssoFail(w, r, "not_configured", err)
		return
	}
	if s.limiter.blocked(clientIP(r) + "|sso") {
		s.ssoFail(w, r, "rate_limited", nil)
		return
	}
	next := sso.SafeNext(r.URL.Query().Get("next"))
	if linkUser != "" {
		next = "/settings"
	}
	client, err := s.sso.Client(res, s.ssoRedirectURL(r, res))
	if err != nil {
		s.ssoFail(w, r, "failed", err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	ar, err := client.Start(ctx)
	if err != nil {
		s.ssoFail(w, r, "unreachable", err)
		return
	}
	st := ssoState{State: ar.State, Nonce: ar.Nonce, Verifier: ar.Verifier, Next: next, LinkUser: linkUser, Expires: time.Now().Add(10 * time.Minute).Unix()}
	if err := s.setSSOCookie(w, r, st, s.sso.Box()); err != nil {
		s.ssoFail(w, r, "failed", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, ar.URL, http.StatusFound)
}

// ssoUsername derives a free, valid username from the provider's claims.
func (s *Server) ssoUsername(ctx context.Context, id *auth.Identity) (string, error) {
	base := id.Username
	if base == "" {
		base, _, _ = strings.Cut(id.Email, "@")
	}
	if base == "" {
		base = "user-" + id.Subject
	}
	base = invalidUsernameChars.ReplaceAllString(base, "-")
	base = strings.TrimLeft(base, "-._@")
	if len(base) > 56 {
		base = base[:56]
	}
	if base == "" {
		base = "user"
	}
	for i := 0; i < 50; i++ {
		name := base
		if i > 0 {
			name = base + "-" + strings.ToLower(auth.RandomToken(3)[:3])
		}
		if !usernameRe.MatchString(name) {
			continue
		}
		if _, err := s.store.GetUserByUsername(ctx, name); errors.Is(err, store.ErrNotFound) {
			return name, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", errors.New("no free username")
}

var invalidUsernameChars = regexp.MustCompile(`[^A-Za-z0-9._@-]+`)

func (s *Server) ssoCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	key := clientIP(r) + "|sso"
	if s.limiter.blocked(key) {
		s.ssoFail(w, r, "rate_limited", nil)
		return
	}
	res, err := s.ssoResolved(ctx)
	if err != nil || !res.Active() || s.sso == nil {
		s.ssoFail(w, r, "not_configured", err)
		return
	}
	q := r.URL.Query()
	var st ssoState
	c, cerr := r.Cookie(ssoCookie)
	if cerr != nil || c.Value == "" || s.sso.Box().OpenJSON(c.Value, &st) != nil || st.State == "" || time.Now().Unix() > st.Expires {
		s.limiter.fail(key)
		s.ssoFail(w, r, "expired", nil)
		return
	}
	s.clearSSOCookie(w, r) // single use
	if !constantEq(q.Get("state"), st.State) {
		s.limiter.fail(key)
		s.ssoFail(w, r, "state", nil)
		return
	}
	if e := q.Get("error"); e != "" {
		code := "failed"
		if e == "access_denied" {
			code = "denied"
		}
		s.ssoFail(w, r, code, nil)
		return
	}
	code := q.Get("code")
	if code == "" {
		s.limiter.fail(key)
		s.ssoFail(w, r, "failed", nil)
		return
	}
	client, err := s.sso.Client(res, s.ssoRedirectURL(r, res))
	if err != nil {
		s.ssoFail(w, r, "failed", err)
		return
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	id, err := client.Complete(cctx, code, st.Verifier, st.Nonce)
	if err != nil {
		s.limiter.fail(key)
		switch {
		case errors.Is(err, auth.ErrOIDCNonce):
			s.ssoFail(w, r, "nonce", err)
		case errors.Is(err, auth.ErrOIDCToken):
			s.ssoFail(w, r, "token", err)
		case errors.Is(err, auth.ErrOIDCExchange):
			s.ssoFail(w, r, "exchange", err)
		default:
			s.ssoFail(w, r, "failed", err)
		}
		return
	}
	if !res.Config.Allowed(id.Email, id.EmailVerified, id.Groups) {
		s.ssoFail(w, r, "not_allowed", nil)
		return
	}
	actx := access.WithClient(ctx, access.Client{IP: clientIP(r), UserAgent: r.UserAgent()})

	if st.LinkUser != "" {
		s.ssoFinishLink(w, r, res, id, st, actx)
		return
	}

	user, errCode, err := s.ssoResolveUser(actx, res, id)
	if err != nil || errCode != "" {
		if errCode == "" {
			errCode = "failed"
		}
		s.ssoFail(w, r, errCode, err)
		return
	}
	if user.Disabled {
		s.ssoFail(w, r, "disabled", nil)
		return
	}
	token, hash := auth.NewSessionToken()
	if err := s.store.CreateSessionMethod(ctx, hash, user.ID, s.cfg.SessionTTL, r.UserAgent(), clientIP(r), "sso"); err != nil {
		s.ssoFail(w, r, "failed", err)
		return
	}
	s.limiter.succeed(key)
	s.setSessionCookie(w, r, token)
	_ = s.store.Audit(actx, &user.ID, "auth.login", "user", user.ID, map[string]string{"method": "sso", "ip": clientIP(r)})
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.cfg.BasePath+sso.SafeNext(st.Next), http.StatusFound)
}

func constantEq(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var d byte
	for i := 0; i < len(a); i++ {
		d |= a[i] ^ b[i]
	}
	return d == 0
}

// ssoResolveUser finds, links or creates the local user for an identity.
// errCode is a friendly failure code; err carries the log detail.
func (s *Server) ssoResolveUser(ctx context.Context, res *sso.Resolved, id *auth.Identity) (*store.User, string, error) {
	ident, err := s.store.FindIdentity(ctx, id.Issuer, id.Subject)
	switch {
	case err == nil:
		u, err := s.store.GetUser(ctx, ident.UserID)
		if err != nil {
			return nil, "", err
		}
		_ = s.store.TouchIdentity(ctx, ident.ID, id.Email)
		if res.SyncRoles && !u.Disabled {
			u = s.ssoSyncRole(ctx, res, u, id)
		}
		return u, "", nil
	case !errors.Is(err, store.ErrNotFound):
		return nil, "", err
	}

	// Unknown identity. Option 1: link to the local user with the same verified email.
	if res.LinkByEmail && id.Email != "" {
		users, err := s.store.UsersByEmail(ctx, id.Email)
		if err != nil {
			return nil, "", err
		}
		if len(users) > 0 {
			if !id.EmailVerified {
				return nil, "email_unverified", nil
			}
			if len(users) > 1 {
				return nil, "ambiguous", nil
			}
			u := users[0]
			ni := &store.Identity{UserID: u.ID, Issuer: id.Issuer, Subject: id.Subject, Email: id.Email}
			if err := s.store.CreateIdentity(ctx, ni); err != nil {
				if errors.Is(err, store.ErrConflict) {
					return s.ssoResolveUser(ctx, res, id)
				}
				return nil, "", err
			}
			_ = s.store.Audit(ctx, &u.ID, "auth.sso_link", "user", u.ID, map[string]string{"by": "email"})
			if res.SyncRoles && !u.Disabled {
				return s.ssoSyncRole(ctx, res, &u, id), "", nil
			}
			return &u, "", nil
		}
	}

	// Option 2: provision a new account.
	if !res.AutoProvision {
		return nil, "no_account", nil
	}
	role, _ := res.Config.RoleFor(id.Groups)
	name, err := s.ssoUsername(ctx, id)
	if err != nil {
		return nil, "", err
	}
	display := id.DisplayName
	if display == "" {
		display = name
	}
	if len(display) > 128 {
		display = display[:128]
	}
	email := ""
	if id.EmailVerified && strings.Contains(id.Email, "@") && len(id.Email) <= 254 {
		email = id.Email
		// An address that already belongs to another account is not copied, so
		// "link by email" can never become ambiguous.
		if others, err := s.store.UsersByEmail(ctx, email); err != nil || len(others) > 0 {
			email = ""
		}
	}
	nu := &store.User{Username: name, DisplayName: display, Email: email, PasswordHash: sso.NoPassword, FamilyRole: role}
	spaceRole := access.SpaceEditor
	if role == access.RoleTeen {
		spaceRole = access.SpaceViewer
	}
	spaceID := res.DefaultSpaceID
	if role == access.RoleGuest {
		spaceID = ""
	}
	ni := &store.Identity{Issuer: id.Issuer, Subject: id.Subject, Email: id.Email}
	if err := s.store.ProvisionIdentityUser(ctx, nu, ni, spaceID, spaceRole); err != nil {
		if errors.Is(err, store.ErrConflict) {
			// A concurrent first login created the identity (or the name was taken).
			if _, ferr := s.store.FindIdentity(ctx, id.Issuer, id.Subject); ferr == nil {
				return s.ssoResolveUser(ctx, res, id)
			}
		}
		return nil, "", err
	}
	_ = s.store.Audit(ctx, &nu.ID, "user.create", "user", nu.ID, map[string]string{"username": nu.Username, "method": "sso", "role": string(nu.FamilyRole)})
	return nu, "", nil
}

// ssoSyncRole re-evaluates the group-to-role mapping on login. The last
// remaining owner is never demoted.
func (s *Server) ssoSyncRole(ctx context.Context, res *sso.Resolved, u *store.User, id *auth.Identity) *store.User {
	want, _ := res.Config.RoleFor(id.Groups)
	if want == u.FamilyRole {
		return u
	}
	nu, err := s.store.UpdateUser(ctx, u.ID, store.UserPatch{FamilyRole: &want})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			s.log.Warn("sso role sync skipped: would remove the last owner", "user", u.Username)
		} else {
			s.log.Warn("sso role sync failed", "user", u.Username, "err", err)
		}
		return u
	}
	_ = s.store.Audit(ctx, &u.ID, "permission.role", "user", u.ID, map[string]string{"username": u.Username, "role": string(want), "by": "sso"})
	return nu
}

func (s *Server) ssoFinishLink(w http.ResponseWriter, r *http.Request, res *sso.Resolved, id *auth.Identity, st ssoState, ctx context.Context) {
	// The link must complete in the session of the user who started it.
	cur := ""
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		if u, _, err := s.store.SessionUser(ctx, auth.HashToken(c.Value)); err == nil {
			cur = u.ID
		}
	}
	back := s.cfg.BasePath + "/settings"
	if cur == "" || cur != st.LinkUser {
		s.ssoFail(w, r, "link_session", nil)
		return
	}
	if existing, err := s.store.FindIdentity(ctx, id.Issuer, id.Subject); err == nil {
		code := "already_linked"
		if existing.UserID == cur {
			code = "linked"
		}
		http.Redirect(w, r, back+"?sso="+code, http.StatusFound)
		return
	}
	ni := &store.Identity{UserID: cur, Issuer: id.Issuer, Subject: id.Subject, Email: id.Email}
	if err := s.store.CreateIdentity(ctx, ni); err != nil {
		if errors.Is(err, store.ErrConflict) {
			http.Redirect(w, r, back+"?sso=already_linked", http.StatusFound)
			return
		}
		s.ssoFail(w, r, "failed", err)
		return
	}
	_ = s.store.Audit(ctx, &cur, "auth.sso_link", "user", cur, map[string]string{"by": "settings"})
	http.Redirect(w, r, back+"?sso=linked", http.StatusFound)
}

// ssoEndSessionURL returns the provider logout URL for an SSO session when
// RP-initiated logout is enabled and the provider supports it.
func (s *Server) ssoEndSessionURL(r *http.Request) string {
	if s.sso == nil {
		return ""
	}
	res, err := s.ssoResolved(r.Context())
	if err != nil || !res.Active() || !res.RPLogout {
		return ""
	}
	client, err := s.sso.Client(res, s.ssoRedirectURL(r, res))
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	ep := client.EndSessionEndpoint(ctx)
	u, err := url.Parse(ep)
	if ep == "" || err != nil {
		return ""
	}
	q := u.Query()
	q.Set("client_id", res.ClientID)
	q.Set("post_logout_redirect_uri", s.ssoAppURL(r, res, "/login"))
	u.RawQuery = q.Encode()
	return u.String()
}

// ---- account: linked identities -----------------------------------------

func (s *Server) listIdentities(w http.ResponseWriter, r *http.Request) error {
	u := userFrom(r.Context())
	res, err := s.ssoResolved(r.Context())
	if err != nil {
		return err
	}
	ids, err := s.store.ListIdentities(r.Context(), u.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": ids, "enabled": res.Active(), "name": res.Name,
		"hasPassword": !strings.HasPrefix(u.PasswordHash, "!"),
	})
	return nil
}

func (s *Server) deleteIdentity(w http.ResponseWriter, r *http.Request) error {
	u := userFrom(r.Context())
	ids, err := s.store.ListIdentities(r.Context(), u.ID)
	if err != nil {
		return err
	}
	id := chi.URLParam(r, "id")
	found := false
	for _, i := range ids {
		found = found || i.ID == id
	}
	if !found {
		return notFound("linked identity")
	}
	// An account without a password must keep a way in.
	if strings.HasPrefix(u.PasswordHash, "!") && len(ids) == 1 {
		return &apiError{http.StatusConflict, "last_login_method", "this account has no password, so its single sign-on link cannot be removed"}
	}
	if err := s.store.DeleteIdentity(r.Context(), u.ID, id); err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), &u.ID, "auth.sso_unlink", "user", u.ID, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- admin settings ------------------------------------------------------

type ssoView struct {
	sso.Config
	ClientSecretSet bool     `json:"clientSecretSet"`
	Locked          []string `json:"locked"`
	RedirectURL     string   `json:"redirectUrl"`
	Active          bool     `json:"active"`
	// PasswordDisabled is the effective state (it is off while SSO is off or
	// while CRATE_FORCE_PASSWORD_LOGIN is set).
	PasswordDisabled bool `json:"passwordDisabled"`
	ForcePassword    bool `json:"forcePassword"`
	// CanDisablePassword is true when this very session is an SSO session
	// of an owner, the proof the safety guard asks for.
	CanDisablePassword bool   `json:"canDisablePassword"`
	SessionMethod      string `json:"sessionMethod"`
}

func (s *Server) ssoView(r *http.Request, res *sso.Resolved) ssoView {
	cfg := res.Config
	cfg.ClientSecretSealed = ""
	if cfg.Scopes == nil {
		cfg.Scopes = []string{}
	}
	if cfg.AllowedDomains == nil {
		cfg.AllowedDomains = []string{}
	}
	locked := res.Locked
	if locked == nil {
		locked = []string{}
	}
	method, _ := r.Context().Value(sessionMethodKey).(string)
	u := userFrom(r.Context())
	return ssoView{
		Config: cfg, ClientSecretSet: res.SecretSet, Locked: locked,
		RedirectURL: s.ssoRedirectURL(r, res), Active: res.Active(),
		PasswordDisabled: res.PasswordDisabled(), ForcePassword: res.ForcePassword,
		CanDisablePassword: method == "sso" && u != nil && u.FamilyRole == access.RoleOwner,
		SessionMethod:      method,
	}
}

func (s *Server) needSSO() error {
	if s.sso == nil {
		return &apiError{http.StatusServiceUnavailable, "unavailable", "single sign-on is not available"}
	}
	return nil
}

func (s *Server) getSSO(w http.ResponseWriter, r *http.Request) error {
	if err := s.needSSO(); err != nil {
		return err
	}
	res, err := s.sso.Resolve(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, s.ssoView(r, res))
	return nil
}

func (s *Server) putSSO(w http.ResponseWriter, r *http.Request) error {
	if err := s.needSSO(); err != nil {
		return err
	}
	var body sso.Write
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	before, err := s.sso.Resolve(r.Context())
	if err != nil {
		return err
	}
	// Safety guard: password login may only be switched off by an owner who
	// is demonstrably able to sign in through SSO in this very session.
	if body.DisablePassword && !before.DisablePassword && !before.IsLocked(sso.FDisablePassword) {
		method, _ := r.Context().Value(sessionMethodKey).(string)
		if method != "sso" || userFrom(r.Context()).FamilyRole != access.RoleOwner {
			return &apiError{http.StatusConflict, "sso_session_required",
				"Sign in with single sign-on as an owner first; password login can only be turned off from a session that signed in through SSO"}
		}
	}
	res, err := s.sso.Save(r.Context(), body)
	if err != nil {
		return badRequest("%s", err.Error())
	}
	if res.DisablePassword && !res.Active() {
		// Stored, but inert until SSO works; make that visible rather than surprising.
		s.log.Info("sso: password login stays on because single sign-on is not active")
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "sso.update", "settings", "", map[string]any{
		"enabled": res.Enabled, "issuer": res.Issuer, "disablePassword": res.DisablePassword,
	})
	writeJSON(w, http.StatusOK, s.ssoView(r, res))
	return nil
}

func (s *Server) testSSO(w http.ResponseWriter, r *http.Request) error {
	if err := s.needSSO(); err != nil {
		return err
	}
	var body struct {
		Issuer string `json:"issuer"`
		CAFile string `json:"caFile"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	res, err := s.sso.Resolve(r.Context())
	if err != nil {
		return err
	}
	issuer, ca := strings.TrimSpace(body.Issuer), strings.TrimSpace(body.CAFile)
	if res.IsLocked(sso.FIssuer) || issuer == "" {
		issuer = res.Issuer
	}
	if res.IsLocked(sso.FCAFile) || ca == "" {
		ca = res.CAFile
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	d, err := auth.FetchDiscovery(ctx, issuer, ca)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return nil
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "discovery": d})
	return nil
}
