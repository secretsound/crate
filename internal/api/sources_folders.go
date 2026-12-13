package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/ingest/folder"
)

func (s *Server) folderRoutes(r chi.Router) {
	r.Get("/sources/folders", s.handle(s.listFolderSources))
	r.Post("/sources/folders", s.handle(s.createFolderSource))
	r.Post("/sources/folders/check", s.handle(s.checkFolderSource))
	r.Get("/sources/folders/{id}", s.handle(s.getFolderSource))
	r.Patch("/sources/folders/{id}", s.handle(s.patchFolderSource))
	r.Delete("/sources/folders/{id}", s.handle(s.deleteFolderSource))
	r.Post("/sources/folders/{id}/run", s.handle(s.runFolderSource))
}

func (s *Server) needFolders() (*folder.Manager, error) {
	if s.sources == nil || s.sources.Folders == nil {
		return nil, s.sourcesUnavailable()
	}
	return s.sources.Folders, nil
}

func (s *Server) listFolderSources(w http.ResponseWriter, r *http.Request) error {
	m, err := s.needFolders()
	if err != nil {
		return err
	}
	list, err := m.List(r.Context())
	if err != nil {
		return err
	}
	if list == nil {
		list = []folder.Listed{}
	}
	writeJSON(w, http.StatusOK, items[folder.Listed]{Items: list})
	return nil
}

func (s *Server) getFolderSource(w http.ResponseWriter, r *http.Request) error {
	m, err := s.needFolders()
	if err != nil {
		return err
	}
	src, err := m.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, src)
	return nil
}

type folderBody struct {
	Name             string   `json:"name"`
	Path             string   `json:"path"`
	Enabled          *bool    `json:"enabled"`
	PollSeconds      *int     `json:"pollSeconds"`
	SubdirsAsFolders *bool    `json:"subdirsAsFolders"`
	PostAction       string   `json:"postAction"`
	Pattern          string   `json:"pattern"`
	MinAgeSeconds    *int     `json:"minAgeSeconds"`
	FolderID         *string  `json:"folderId"`
	DocumentTypeID   *string  `json:"documentTypeId"`
	TagIDs           []string `json:"tagIds"`
	EntityIDs        []string `json:"entityIds"`
	OwnerID          *string  `json:"ownerId"`
	SpaceID          *string  `json:"spaceId"`
}

func folderFromBody(body folderBody, owner string) *folder.Source {
	src := &folder.Source{
		Name: body.Name, Path: body.Path, Enabled: true, PostAction: body.PostAction, Pattern: body.Pattern,
		FolderID: cleanPtr(body.FolderID), DocumentTypeID: cleanPtr(body.DocumentTypeID),
		TagIDs: body.TagIDs, EntityIDs: body.EntityIDs,
		OwnerID: cleanPtr(body.OwnerID), SpaceID: cleanPtr(body.SpaceID),
	}
	if body.Enabled != nil {
		src.Enabled = *body.Enabled
	}
	if body.PollSeconds != nil {
		src.PollSeconds = *body.PollSeconds
	}
	if body.SubdirsAsFolders != nil {
		src.SubdirsAsFolders = *body.SubdirsAsFolders
	}
	if src.OwnerID == nil && owner != "" {
		src.OwnerID = &owner
	}
	return src
}

func cleanPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := strings.TrimSpace(*p)
	if v == "" {
		return nil
	}
	return &v
}

func (s *Server) createFolderSource(w http.ResponseWriter, r *http.Request) error {
	m, err := s.needFolders()
	if err != nil {
		return err
	}
	var body folderBody
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	src, err := m.Create(r.Context(), folderFromBody(body, userFrom(r.Context()).ID), body.MinAgeSeconds)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, src)
	return nil
}

func (s *Server) checkFolderSource(w http.ResponseWriter, r *http.Request) error {
	m, err := s.needFolders()
	if err != nil {
		return err
	}
	var body struct {
		Path       string `json:"path"`
		PostAction string `json:"postAction"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	clean, err := m.Check(body.Path, body.PostAction)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": clean})
	return nil
}

func (s *Server) patchFolderSource(w http.ResponseWriter, r *http.Request) error {
	m, err := s.needFolders()
	if err != nil {
		return err
	}
	cur, err := m.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := decodeJSON(r, &raw); err != nil {
		return err
	}
	src, err := m.Update(r.Context(), cur, raw)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, src)
	return nil
}

func (s *Server) deleteFolderSource(w http.ResponseWriter, r *http.Request) error {
	m, err := s.needFolders()
	if err != nil {
		return err
	}
	if err := m.Delete(r.Context(), chi.URLParam(r, "id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) runFolderSource(w http.ResponseWriter, r *http.Request) error {
	m, err := s.needFolders()
	if err != nil {
		return err
	}
	run, err := m.RunSource(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, folder.ErrRunning) {
		return busy(err)
	}
	if run == nil {
		return err
	}
	writeJSON(w, http.StatusOK, run)
	return nil
}
