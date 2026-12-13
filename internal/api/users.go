package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/store"
)

// adminUser exposes the disabled flag, which is hidden from the plain User JSON.
type adminUser struct {
	store.User
	Disabled bool `json:"disabled"`
}

func toAdminUser(u store.User) adminUser { return adminUser{User: u, Disabled: u.Disabled} }

var errLastAdmin = &apiError{http.StatusConflict, "last_admin", "at least one enabled admin is required"}

// profilePatch validates the name, email and username fields a person or an
// admin can change. Nil pointers are left unset.
func profilePatch(displayName, email, username *string) (store.UserPatch, error) {
	var p store.UserPatch
	if displayName != nil {
		v := strings.TrimSpace(*displayName)
		if v == "" || len(v) > 128 {
			return p, badRequest("display name must be 1-128 characters")
		}
		p.DisplayName = &v
	}
	if email != nil {
		v := strings.TrimSpace(*email)
		if len(v) > 254 || (v != "" && !strings.Contains(v, "@")) {
			return p, badRequest("email address is invalid")
		}
		p.Email = &v
	}
	if username != nil {
		v := strings.TrimSpace(*username)
		if !usernameRe.MatchString(v) {
			return p, badRequest("username must be 1-64 characters: letters, digits, '.', '_', '@' or '-'")
		}
		p.Username = &v
	}
	return p, nil
}

func profileConflict(err error) error {
	switch {
	case strings.Contains(err.Error(), "username"):
		return &apiError{http.StatusConflict, "username_taken", "that username is already in use"}
	case strings.Contains(err.Error(), "email"):
		return &apiError{http.StatusConflict, "email_taken", "that email address is already in use"}
	default:
		return errLastAdmin
	}
}

// patchUser updates a user's display name, email, role or disabled flag.
func (s *Server) patchUser(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	var body struct {
		DisplayName *string `json:"displayName"`
		Email       *string `json:"email"`
		Username    *string `json:"username"`
		Role        *string `json:"role"`
		FamilyRole  *string `json:"familyRole"`
		Disabled    *bool   `json:"disabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	p, err := profilePatch(body.DisplayName, body.Email, body.Username)
	if err != nil {
		return err
	}
	if body.Role != nil {
		role := store.Role(*body.Role)
		if role != store.RoleAdmin && role != store.RoleMember {
			return badRequest("role must be admin or member")
		}
		p.Role = &role
	}
	if body.FamilyRole != nil {
		role, ok := access.ParseRole(*body.FamilyRole)
		if !ok {
			return badRequest("role must be owner, adult, teen or guest")
		}
		p.FamilyRole = &role
	}
	if body.Disabled != nil {
		if *body.Disabled && id == userFrom(r.Context()).ID {
			return badRequest("you cannot disable your own account")
		}
		p.Disabled = body.Disabled
	}
	u, err := s.store.UpdateUser(r.Context(), id, p)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("user")
	}
	if errors.Is(err, store.ErrConflict) {
		return profileConflict(err)
	}
	if err != nil {
		return err
	}
	if u.Disabled {
		if err := s.store.DeleteUserSessions(r.Context(), u.ID); err != nil {
			return err
		}
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "user.update", "user", u.ID, map[string]string{"username": u.Username, "familyRole": string(u.FamilyRole)})
	if body.FamilyRole != nil {
		_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "permission.role", "user", u.ID, map[string]string{"username": u.Username, "role": string(u.FamilyRole)})
	}
	writeJSON(w, http.StatusOK, toAdminUser(*u))
	return nil
}

// resetUserPassword sets a new password for another user and signs them out.
func (s *Server) resetUserPassword(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if err := auth.ValidatePassword(body.Password); err != nil {
		return badRequest("%s", err.Error())
	}
	u, err := s.store.GetUser(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		return notFound("user")
	}
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		return err
	}
	if err := s.store.UpdateUserPassword(r.Context(), u.ID, hash); err != nil {
		return err
	}
	if u.ID != userFrom(r.Context()).ID {
		if err := s.store.DeleteUserSessions(r.Context(), u.ID); err != nil {
			return err
		}
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "user.password_reset", "user", u.ID, map[string]string{"username": u.Username})
	w.WriteHeader(http.StatusNoContent)
	return nil
}
