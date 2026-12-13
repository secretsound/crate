package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/store"
)

// accessRoutes mounts spaces, source ownership, guests, shares, audit and
// passkey endpoints for signed-in users.
func (s *Server) accessRoutes(r chi.Router) {
	r.Get("/spaces", s.handle(s.listSpaces))
	r.Get("/directory/users", s.handle(s.userDirectory))
	r.Put("/auth/active-space", s.handle(s.setActiveSpace))
	r.Post("/auth/reauth", s.handle(s.reauth))
	r.Post("/taxonomy/{table}/{id}/space", s.handle(s.setTaxonomySpace))

	r.Group(func(r chi.Router) {
		r.Use(requireFullRole)
		r.Post("/spaces", s.handle(s.createSpace))
		r.Get("/spaces/{id}", s.handle(s.getSpace))
		r.Patch("/spaces/{id}", s.handle(s.patchSpace))
		r.Delete("/spaces/{id}", s.handle(s.deleteSpace))
		r.Put("/spaces/{id}/members/{userId}", s.handle(s.putSpaceMember))
		r.Delete("/spaces/{id}/members/{userId}", s.handle(s.deleteSpaceMember))
	})
	s.shareRoutes(r)
	s.auditRoutes(r)
	s.passkeyRoutes(r)
	r.Group(func(r chi.Router) {
		r.Use(requireAdmin)
		s.guestRoutes(r)
		r.Get("/access/sources/{kind}/{id}", s.handle(s.getSourceAccess))
		r.Put("/access/sources/{kind}/{id}", s.handle(s.putSourceAccess))
		r.Get("/access/source-defaults", s.handle(s.getSourceDefaults))
		r.Put("/access/source-defaults", s.handle(s.putSourceDefaults))
	})
}

// checkSpaceWrite fails unless the caller may add content to the space.
func (s *Server) checkSpaceWrite(r *http.Request, spaceID string) error {
	v := viewerFrom(r.Context())
	if v == nil || v.CanEditSpace(spaceID) {
		return nil
	}
	if _, err := s.store.GetSpace(r.Context(), spaceID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return &apiError{http.StatusBadRequest, "invalid_reference", "space not found"}
		}
		return err
	}
	return &apiError{http.StatusForbidden, "forbidden", "you cannot add or change documents in that space"}
}

func (s *Server) listSpaces(w http.ResponseWriter, r *http.Request) error {
	v := viewerFrom(r.Context())
	all := v.Admin() && r.URL.Query().Get("all") == "true"
	list, err := s.store.ListSpaces(r.Context(), v, all)
	if err != nil {
		return err
	}
	for i := range list {
		if list[i].Kind == access.KindCustom && (all || v.CanManageSpace(list[i].ID)) {
			if list[i].Members, err = s.store.SpaceMembers(r.Context(), list[i].ID); err != nil {
				return err
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list, "activeSpaceId": userFrom(r.Context()).ActiveSpaceID})
	return nil
}

func (s *Server) getSpace(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	v := viewerFrom(r.Context())
	if !v.Admin() && !v.CanUseSpace(id) {
		return notFound("space")
	}
	sp, err := s.store.GetSpace(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("space")
	}
	if err != nil {
		return err
	}
	if sp.Kind == access.KindPersonal && (sp.OwnerUserID == nil || *sp.OwnerUserID != v.UserID) {
		return notFound("space")
	}
	sp.Role = v.SpaceRoleOf(id)
	writeJSON(w, http.StatusOK, sp)
	return nil
}

type spaceBody struct {
	Name      *string `json:"name"`
	ASNPrefix *string `json:"asnPrefix"`
	Color     *string `json:"color"`
}

func (s *Server) createSpace(w http.ResponseWriter, r *http.Request) error {
	var b spaceBody
	if err := decodeJSON(r, &b); err != nil {
		return err
	}
	name := ""
	if b.Name != nil {
		name = *b.Name
	}
	sp, err := s.store.CreateSpace(r.Context(), name, deref(b.ASNPrefix), deref(b.Color), viewerFrom(r.Context()).UserID)
	if errors.Is(err, store.ErrConflict) {
		return &apiError{http.StatusConflict, "conflict", "a space with that name already exists"}
	}
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "space.create", "space", sp.ID, map[string]string{"name": sp.Name})
	writeJSON(w, http.StatusCreated, sp)
	return nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// needManage returns notFound for spaces the caller cannot see and
// forbidden for spaces they can only use.
func (s *Server) needManage(r *http.Request, id string) error {
	v := viewerFrom(r.Context())
	if v.CanManageSpace(id) {
		return nil
	}
	if v.CanUseSpace(id) {
		return errForbidden
	}
	return notFound("space")
}

func (s *Server) patchSpace(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	if err := s.needManage(r, id); err != nil {
		return err
	}
	var b spaceBody
	if err := decodeJSON(r, &b); err != nil {
		return err
	}
	sp, err := s.store.UpdateSpace(r.Context(), id, store.SpaceInput{Name: b.Name, ASNPrefix: b.ASNPrefix, Color: b.Color})
	if errors.Is(err, store.ErrConflict) {
		return &apiError{http.StatusConflict, "conflict", "a space with that name already exists"}
	}
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "space.update", "space", id, map[string]string{"name": sp.Name})
	writeJSON(w, http.StatusOK, sp)
	return nil
}

func (s *Server) deleteSpace(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	if err := s.needManage(r, id); err != nil {
		return err
	}
	moveTo := r.URL.Query().Get("moveTo")
	if moveTo != "" {
		if err := s.checkSpaceWrite(r, moveTo); err != nil {
			return err
		}
	}
	if err := s.store.DeleteSpace(r.Context(), id, moveTo); err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "space.delete", "space", id, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) putSpaceMember(w http.ResponseWriter, r *http.Request) error {
	id, uid := chi.URLParam(r, "id"), chi.URLParam(r, "userId")
	if err := s.needManage(r, id); err != nil {
		return err
	}
	var b struct {
		Role string `json:"role"`
	}
	if err := decodeJSON(r, &b); err != nil {
		return err
	}
	role, ok := access.ParseSpaceRole(b.Role)
	if !ok {
		return badRequest("role must be viewer, editor or manager")
	}
	u, err := s.store.GetUser(r.Context(), uid)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("user")
	}
	if err != nil {
		return err
	}
	if u.FamilyRole == access.RoleGuest {
		return badRequest("guests are invited to folders, tags or documents, not spaces")
	}
	if err := s.store.SetSpaceMember(r.Context(), id, uid, role); err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "permission.space_member", "space", id, map[string]string{"user": u.Username, "role": string(role)})
	members, err := s.store.SpaceMembers(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[store.SpaceMember]{Items: members})
	return nil
}

func (s *Server) deleteSpaceMember(w http.ResponseWriter, r *http.Request) error {
	id, uid := chi.URLParam(r, "id"), chi.URLParam(r, "userId")
	if err := s.needManage(r, id); err != nil {
		return err
	}
	if err := s.store.RemoveSpaceMember(r.Context(), id, uid); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("member")
		}
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "permission.space_member_removed", "space", id, map[string]string{"userId": uid})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// userDirectory lists the people a space can be shared with.
func (s *Server) userDirectory(w http.ResponseWriter, r *http.Request) error {
	if v := viewerFrom(r.Context()); !v.Full() {
		return errForbidden
	}
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		return err
	}
	type entry struct {
		ID          string      `json:"id"`
		Username    string      `json:"username"`
		DisplayName string      `json:"displayName"`
		FamilyRole  access.Role `json:"familyRole"`
	}
	out := []entry{}
	for _, u := range users {
		if u.Disabled || u.FamilyRole == access.RoleGuest {
			continue
		}
		out = append(out, entry{u.ID, u.Username, u.DisplayName, u.FamilyRole})
	}
	writeJSON(w, http.StatusOK, items[entry]{Items: out})
	return nil
}

// setActiveSpace persists the space switcher: a space ID or null for all spaces.
func (s *Server) setActiveSpace(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		SpaceID *string `json:"spaceId"`
	}
	if err := decodeJSON(r, &b); err != nil {
		return err
	}
	if b.SpaceID != nil && *b.SpaceID == "" {
		b.SpaceID = nil
	}
	if b.SpaceID != nil && !viewerFrom(r.Context()).CanUseSpace(*b.SpaceID) {
		return badRequest("you cannot use that space")
	}
	u := userFrom(r.Context())
	if err := s.store.SetActiveSpace(r.Context(), u.ID, b.SpaceID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// setTaxonomySpace moves a folder, tag, From, kind, entity or field into a
// space (or makes it global with a null spaceId).
func (s *Server) setTaxonomySpace(w http.ResponseWriter, r *http.Request) error {
	tables := map[string]string{"folders": "folders", "tags": "tags", "correspondents": store.Correspondents,
		"document-types": store.DocumentTypes, "entities": "people", "fields": "field_definitions"}
	table, ok := tables[chi.URLParam(r, "table")]
	if !ok {
		return notFound("collection")
	}
	id := chi.URLParam(r, "id")
	var b struct {
		SpaceID *string `json:"spaceId"`
	}
	if err := decodeJSON(r, &b); err != nil {
		return err
	}
	v := viewerFrom(r.Context())
	if b.SpaceID != nil && *b.SpaceID == "" {
		b.SpaceID = nil
	}
	if b.SpaceID == nil && !v.Full() {
		return errForbidden
	}
	if b.SpaceID != nil {
		if err := s.checkSpaceWrite(r, *b.SpaceID); err != nil {
			return err
		}
	}
	if err := s.store.TaxonomyEditable(r.Context(), table, id); err != nil {
		if errors.Is(err, store.ErrForbidden) {
			return errForbidden
		}
		return err
	}
	if err := s.store.SetTaxonomySpace(r.Context(), table, id, b.SpaceID); err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "taxonomy.space", table, id, map[string]any{"spaceId": b.SpaceID})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- who owns what an ingest source imports ---

var sourceKinds = map[string]string{"email": "email_accounts", "cloud": "cloud_sources", "request": "file_requests", "folder": "folder_sources"}

type sourceAccessBody struct {
	OwnerID *string `json:"ownerId"`
	SpaceID *string `json:"spaceId"`
}

func (s *Server) getSourceAccess(w http.ResponseWriter, r *http.Request) error {
	table, ok := sourceKinds[chi.URLParam(r, "kind")]
	if !ok {
		return notFound("source")
	}
	owner, space := s.store.SourceAccess(r.Context(), table, chi.URLParam(r, "id"))
	writeJSON(w, http.StatusOK, sourceAccessBody{OwnerID: owner, SpaceID: space})
	return nil
}

func (s *Server) putSourceAccess(w http.ResponseWriter, r *http.Request) error {
	table, ok := sourceKinds[chi.URLParam(r, "kind")]
	if !ok {
		return notFound("source")
	}
	var raw map[string]json.RawMessage
	if err := decodeJSON(r, &raw); err != nil {
		return err
	}
	var b sourceAccessBody
	_, setOwner := raw["ownerId"]
	_, setSpace := raw["spaceId"]
	if setOwner {
		_ = json.Unmarshal(raw["ownerId"], &b.OwnerID)
	}
	if setSpace {
		_ = json.Unmarshal(raw["spaceId"], &b.SpaceID)
	}
	if err := s.checkSourceTargets(r, b, setOwner, setSpace); err != nil {
		return err
	}
	id := chi.URLParam(r, "id")
	if err := s.store.SetSourceAccess(r.Context(), table, id, b.OwnerID, setOwner, b.SpaceID, setSpace); err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "permission.source", table, id, b)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) checkSourceTargets(r *http.Request, b sourceAccessBody, setOwner, setSpace bool) error {
	if setOwner && b.OwnerID != nil && *b.OwnerID != "" {
		if _, err := s.store.GetUser(r.Context(), *b.OwnerID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return badRequest("owner not found")
			}
			return err
		}
	}
	if setSpace && b.SpaceID != nil && *b.SpaceID != "" {
		if _, err := s.store.GetSpace(r.Context(), *b.SpaceID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return badRequest("space not found")
			}
			return err
		}
	}
	return nil
}

// sourceDefaultNames are the sources without their own record: they take
// their owner and space from settings.
var sourceDefaultNames = map[string]bool{"consume": true, "webdav": true, "ftp": true, "scanner": true, "telegram": true, "takeout": true}

func (s *Server) getSourceDefaults(w http.ResponseWriter, r *http.Request) error {
	settings, err := s.store.GetSettings(r.Context())
	if err != nil {
		return err
	}
	out := map[string]ingest.SourceDefault{}
	if raw, ok := settings[ingest.SettingSourceDefaults]; ok {
		_ = json.Unmarshal(raw, &out)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
	return nil
}

func (s *Server) putSourceDefaults(w http.ResponseWriter, r *http.Request) error {
	var in map[string]ingest.SourceDefault
	if err := decodeJSON(r, &in); err != nil {
		return err
	}
	for name, d := range in {
		if !sourceDefaultNames[strings.ToLower(name)] {
			return badRequest("unknown source %q", name)
		}
		if err := s.checkSourceTargets(r, sourceAccessBody{OwnerID: &d.OwnerID, SpaceID: &d.SpaceID}, d.OwnerID != "", d.SpaceID != ""); err != nil {
			return err
		}
	}
	b, _ := json.Marshal(in)
	if err := s.store.PatchSettings(r.Context(), map[string]json.RawMessage{ingest.SettingSourceDefaults: b}); err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "permission.source_defaults", "settings", "", in)
	writeJSON(w, http.StatusOK, map[string]any{"items": in})
	return nil
}
