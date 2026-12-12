package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/store"
)

// --- folders ---

func (s *Server) listFolders(w http.ResponseWriter, r *http.Request) error {
	fs, err := s.store.ListFolders(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[*store.Folder]{Items: fs})
	return nil
}

func (s *Server) createFolder(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name     string  `json:"name"`
		ParentID *string `json:"parentId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if body.ParentID != nil && *body.ParentID == "" {
		body.ParentID = nil
	}
	f, err := s.store.CreateFolder(r.Context(), body.Name, body.ParentID)
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "folder.create", "folder", f.ID, map[string]string{"path": f.Path})
	writeJSON(w, http.StatusCreated, f)
	return nil
}

func (s *Server) patchFolder(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	var p patchFields
	if err := decodeJSON(r, &p); err != nil {
		return err
	}
	var name *string
	if p.has("name") {
		if err := json.Unmarshal(p["name"], &name); err != nil || name == nil {
			return badRequest("name must be a string")
		}
	}
	parent, err := p.optID("parentId")
	if err != nil {
		return err
	}
	f, err := s.store.UpdateFolder(r.Context(), id, name, parent)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("folder")
	}
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "folder.update", "folder", f.ID, map[string]string{"path": f.Path})
	writeJSON(w, http.StatusOK, f)
	return nil
}

func (s *Server) deleteFolder(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	docIDs, err := s.store.DeleteFolder(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("folder")
	}
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "folder.delete", "folder", id, map[string]int{"unfiledDocuments": len(docIDs)})
	for _, d := range docIDs {
		s.broker.Document("updated", d)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- tags ---

func (s *Server) listTags(w http.ResponseWriter, r *http.Request) error {
	tags, err := s.store.ListTags(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[*store.Tag]{Items: tags})
	return nil
}

func (s *Server) createTag(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name     string  `json:"name"`
		Color    string  `json:"color"`
		ParentID *string `json:"parentId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if body.ParentID != nil && *body.ParentID == "" {
		body.ParentID = nil
	}
	t, err := s.store.CreateTag(r.Context(), body.Name, body.Color, body.ParentID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, t)
	return nil
}

func (s *Server) patchTag(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	var p patchFields
	if err := decodeJSON(r, &p); err != nil {
		return err
	}
	var name, color *string
	if p.has("name") {
		if err := json.Unmarshal(p["name"], &name); err != nil || name == nil {
			return badRequest("name must be a string")
		}
	}
	if p.has("color") {
		if err := json.Unmarshal(p["color"], &color); err != nil || color == nil {
			return badRequest("color must be a string")
		}
	}
	parent, err := p.optID("parentId")
	if err != nil {
		return err
	}
	t, err := s.store.UpdateTag(r.Context(), id, name, color, parent)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("tag")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, t)
	return nil
}

func (s *Server) deleteTag(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeleteTag(r.Context(), chi.URLParam(r, "id")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("tag")
		}
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- correspondents & document types ---

func (s *Server) entityRoutes(r chi.Router, prefix, table string) {
	label := "correspondent"
	if table == store.DocumentTypes {
		label = "document type"
	}
	r.Get(prefix, s.handle(func(w http.ResponseWriter, r *http.Request) error {
		list, err := s.store.ListEntities(r.Context(), table)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, items[*store.NamedEntity]{Items: list})
		return nil
	}))
	r.Post(prefix, s.handle(func(w http.ResponseWriter, r *http.Request) error {
		var body struct {
			Name               string `json:"name"`
			DefaultSensitivity string `json:"defaultSensitivity"`
		}
		if err := decodeJSON(r, &body); err != nil {
			return err
		}
		lvl, err := kindSensitivity(table, body.DefaultSensitivity)
		if err != nil {
			return err
		}
		e, err := s.store.CreateEntity(r.Context(), table, body.Name)
		if err != nil {
			return err
		}
		if lvl != "" && lvl != access.Normal {
			if e, err = s.store.SetKindSensitivity(r.Context(), e.ID, lvl); err != nil {
				return err
			}
		}
		writeJSON(w, http.StatusCreated, e)
		return nil
	}))
	r.Patch(prefix+"/{id}", s.handle(func(w http.ResponseWriter, r *http.Request) error {
		var body struct {
			Name               *string `json:"name"`
			DefaultSensitivity *string `json:"defaultSensitivity"`
		}
		if err := decodeJSON(r, &body); err != nil {
			return err
		}
		id := chi.URLParam(r, "id")
		var (
			e   *store.NamedEntity
			err error
		)
		if body.Name == nil {
			e, err = s.store.GetEntity(r.Context(), table, id)
		} else {
			e, err = s.store.RenameEntity(r.Context(), table, id, *body.Name)
		}
		if err == nil && body.DefaultSensitivity != nil {
			lvl, lerr := kindSensitivity(table, *body.DefaultSensitivity)
			if lerr != nil {
				return lerr
			}
			e, err = s.store.SetKindSensitivity(r.Context(), id, lvl)
			if err == nil {
				_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "permission.kind_default", "document_type", id, map[string]string{"sensitivity": string(lvl)})
			}
		}
		if errors.Is(err, store.ErrNotFound) {
			return notFound(label)
		}
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, e)
		return nil
	}))
	r.Delete(prefix+"/{id}", s.handle(func(w http.ResponseWriter, r *http.Request) error {
		if err := s.store.DeleteEntity(r.Context(), table, chi.URLParam(r, "id")); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return notFound(label)
			}
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}

// kindSensitivity validates a Kind's default sensitivity. Only document types
// (Kinds) carry one; "" means normal.
func kindSensitivity(table, v string) (access.Sensitivity, error) {
	if v == "" {
		return access.Normal, nil
	}
	if table != store.DocumentTypes {
		return "", badRequest("defaultSensitivity only applies to document types")
	}
	lvl, ok := access.ParseSensitivity(v)
	if !ok {
		return "", badRequest("defaultSensitivity must be normal, sensitive or secret")
	}
	return lvl, nil
}
