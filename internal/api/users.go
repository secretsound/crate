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

// patchUser updates a user's display name, email, role or disabled flag.
func (s *Server) patchUser(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	var body struct {
		DisplayName *string `json:"displayName"`
		Email       *string `json:"email"`
		Role        *string `json:"role"`
		FamilyRole  *string `json:"familyRole"`
		Disabled    *bool   `json:"disabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	var p store.UserPatch
	if body.DisplayName != nil {
		v := strings.TrimSpace(*body.DisplayName)
		if v == "" || len(v) > 128 {
			return badRequest("display name must be 1-128 characters")
		}
		p.DisplayName = &v
	}
	if body.Email != nil {
		v := strings.TrimSpace(*body.Email)
		if len(v) > 254 || (v != "" && !strings.Contains(v, "@")) {
			return badRequest("email address is invalid")
		}
		p.Email = &v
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
		return errLastAdmin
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
