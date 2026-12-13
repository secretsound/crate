package api

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/smart"
	"github.com/crate-docs/crate/internal/sso"
	"github.com/crate-docs/crate/internal/store"
)

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,63}$`)

type credentials struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Role        string `json:"role"`
	// FamilyRole is owner, adult or teen (guests come in through invitations).
	FamilyRole string `json:"familyRole"`
}

func (c *credentials) validate() error {
	c.Username = strings.TrimSpace(c.Username)
	c.DisplayName = strings.TrimSpace(c.DisplayName)
	c.Email = strings.TrimSpace(c.Email)
	if !usernameRe.MatchString(c.Username) {
		return badRequest("username must be 1-64 characters: letters, digits, '.', '_', '@' or '-'")
	}
	if err := auth.ValidatePassword(c.Password); err != nil {
		return badRequest("%s", err.Error())
	}
	if len(c.DisplayName) > 128 || len(c.Email) > 254 {
		return badRequest("display name or email too long")
	}
	if c.Email != "" && !strings.Contains(c.Email, "@") {
		return badRequest("email address is invalid")
	}
	return nil
}

func (c *credentials) user() (*store.User, error) {
	hash, err := auth.HashPassword(c.Password)
	if err != nil {
		return nil, err
	}
	display := c.DisplayName
	if display == "" {
		display = c.Username
	}
	return &store.User{Username: c.Username, DisplayName: display, Email: c.Email, PasswordHash: hash}, nil
}

func (s *Server) setupStatus(w http.ResponseWriter, r *http.Request) error {
	n, err := s.store.CountUsers(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"needsSetup": n == 0, "version": s.version,
		"canRestore":  n == 0 && s.rel != nil,
		"updateCheck": s.rel != nil && s.rel.Updates != nil && s.rel.Updates.Status().Available,
	})
	return nil
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		credentials
		// StarterSet adds the built-in kinds and tags. Omitted means no, so
		// older clients and existing tests keep an empty taxonomy. The setup
		// wizard sends true.
		StarterSet *bool `json:"starterSet"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	c := body.credentials
	if n, err := s.store.CountUsers(r.Context()); err != nil {
		return err
	} else if n > 0 {
		return &apiError{http.StatusConflict, "already_setup", "Crate has already been set up"}
	}
	if err := c.validate(); err != nil {
		return err
	}
	u, err := c.user()
	if err != nil {
		return err
	}
	if err := s.store.CreateFirstAdmin(r.Context(), u); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return &apiError{http.StatusConflict, "already_setup", "Crate has already been set up"}
		}
		return err
	}
	_ = s.store.Audit(r.Context(), &u.ID, "setup.complete", "user", u.ID, nil)
	if body.StarterSet != nil && *body.StarterSet {
		if _, err := smart.ApplyStarter(r.Context(), s.store); err != nil {
			// The admin account already exists; failing setup here would
			// make a retry return "already set up".
			s.log.Error("starter set", "err", err)
		}
	}
	s.log.Info("first-run setup complete", "admin", u.Username)
	if err := s.startSession(w, r, u); err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, u)
	return nil
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u *store.User) error {
	token, hash := auth.NewSessionToken()
	if err := s.store.CreateSession(r.Context(), hash, u.ID, s.cfg.SessionTTL, r.UserAgent(), clientIP(r)); err != nil {
		return err
	}
	s.setSessionCookie(w, r, token)
	return nil
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	var c credentials
	if err := decodeJSON(r, &c); err != nil {
		return err
	}
	if s.passwordLoginDisabled(r.Context()) {
		return &apiError{http.StatusForbidden, "password_disabled", "password sign-in is turned off; use single sign-on or a passkey"}
	}
	key := clientIP(r) + "|" + strings.ToLower(strings.TrimSpace(c.Username))
	if s.limiter.blocked(key) {
		return &apiError{http.StatusTooManyRequests, "rate_limited", "too many failed attempts; try again later"}
	}
	invalid := &apiError{http.StatusUnauthorized, "invalid_credentials", "incorrect username or password"}
	u, err := s.store.GetUserByUsername(r.Context(), strings.TrimSpace(c.Username))
	if errors.Is(err, store.ErrNotFound) {
		auth.VerifyDummy(c.Password)
		s.limiter.fail(key)
		return invalid
	}
	if err != nil {
		return err
	}
	ok, err := auth.VerifyPassword(c.Password, u.PasswordHash)
	if err != nil || !ok || u.Disabled {
		s.limiter.fail(key)
		s.log.Warn("failed login", "username", u.Username, "ip", clientIP(r))
		return invalid
	}
	s.limiter.succeed(key)
	if err := s.startSession(w, r, u); err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), &u.ID, "auth.login", "user", u.ID, map[string]string{"ip": clientIP(r)})
	writeJSON(w, http.StatusOK, u)
	return nil
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) error {
	endURL := ""
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		hash := auth.HashToken(c.Value)
		if _, sess, err := s.store.SessionUser(r.Context(), hash); err == nil && sess.Method == "sso" {
			endURL = s.ssoEndSessionURL(r)
		}
		if err := s.store.DeleteSession(r.Context(), hash); err != nil {
			return err
		}
	}
	s.clearSessionCookie(w, r)
	if endURL != "" {
		// Optional RP-initiated logout: the browser continues at the provider.
		writeJSON(w, http.StatusOK, map[string]string{"endSessionUrl": endURL})
		return nil
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, http.StatusOK, userFrom(r.Context()))
	return nil
}

// patchMe lets the signed-in user change their own name, email and username.
// Changing the username requires the current password, unless the account
// was created by single sign-on and has no password.
func (s *Server) patchMe(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		DisplayName     *string `json:"displayName"`
		Email           *string `json:"email"`
		Username        *string `json:"username"`
		CurrentPassword string  `json:"currentPassword"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	p, err := profilePatch(body.DisplayName, body.Email, body.Username)
	if err != nil {
		return err
	}
	self := userFrom(r.Context())
	if p.Username != nil && !strings.EqualFold(*p.Username, self.Username) && self.PasswordHash != sso.NoPassword {
		ok, _ := auth.VerifyPassword(body.CurrentPassword, self.PasswordHash)
		if !ok {
			return &apiError{http.StatusUnauthorized, "invalid_credentials", "current password is incorrect"}
		}
	}
	u, err := s.store.UpdateUser(r.Context(), self.ID, p)
	if errors.Is(err, store.ErrConflict) {
		return profileConflict(err)
	}
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), &u.ID, "user.update", "user", u.ID, map[string]string{"username": u.Username})
	writeJSON(w, http.StatusOK, u)
	return nil
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	u := userFrom(r.Context())
	if ok, _ := auth.VerifyPassword(body.CurrentPassword, u.PasswordHash); !ok {
		return &apiError{http.StatusUnauthorized, "invalid_credentials", "current password is incorrect"}
	}
	if err := auth.ValidatePassword(body.NewPassword); err != nil {
		return badRequest("%s", err.Error())
	}
	hash, err := auth.HashPassword(body.NewPassword)
	if err != nil {
		return err
	}
	if err := s.store.UpdateUserPassword(r.Context(), u.ID, hash); err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), &u.ID, "auth.password_change", "user", u.ID, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) listTokens(w http.ResponseWriter, r *http.Request) error {
	toks, err := s.store.ListAPITokens(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[store.APIToken]{Items: toks})
	return nil
}

func (s *Server) createToken(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name          string `json:"name"`
		ExpiresInDays int    `json:"expiresInDays"`
		Scope         string `json:"scope"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" || len(body.Name) > 100 {
		return badRequest("name is required (max 100 characters)")
	}
	switch body.Scope {
	case "", "read":
		body.Scope = "read"
	case "write":
	default:
		return badRequest("scope must be read or write")
	}
	token, prefix, hash := auth.NewAPIToken()
	t := &store.APIToken{UserID: userFrom(r.Context()).ID, Name: body.Name, Prefix: prefix, Scope: body.Scope}
	if body.ExpiresInDays > 0 {
		exp := time.Now().Add(time.Duration(body.ExpiresInDays) * 24 * time.Hour).UTC()
		t.ExpiresAt = &exp
	}
	if err := s.store.CreateAPIToken(r.Context(), t, hash); err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), &t.UserID, "token.create", "api_token", t.ID, map[string]string{"name": t.Name})
	writeJSON(w, http.StatusCreated, struct {
		store.APIToken
		Token string `json:"token"`
	}{*t, token})
	return nil
}

func (s *Server) deleteToken(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeleteAPIToken(r.Context(), userFrom(r.Context()).ID, chi.URLParam(r, "id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) error {
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		return err
	}
	out := make([]adminUser, 0, len(users))
	for _, u := range users {
		out = append(out, toAdminUser(u))
	}
	writeJSON(w, http.StatusOK, items[adminUser]{Items: out})
	return nil
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) error {
	var c credentials
	if err := decodeJSON(r, &c); err != nil {
		return err
	}
	if err := c.validate(); err != nil {
		return err
	}
	u, err := c.user()
	if err != nil {
		return err
	}
	switch store.Role(c.Role) {
	case "", store.RoleMember:
		u.Role = store.RoleMember
	case store.RoleAdmin:
		u.Role = store.RoleAdmin
	default:
		return badRequest("role must be admin or member")
	}
	if c.FamilyRole != "" {
		role, ok := access.ParseRole(c.FamilyRole)
		if !ok || role == access.RoleGuest {
			return badRequest("role must be owner, adult or teen")
		}
		u.FamilyRole = role
	}
	if err := s.store.CreateUser(r.Context(), u); err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "user.create", "user", u.ID, map[string]string{"username": u.Username})
	writeJSON(w, http.StatusCreated, u)
	return nil
}
