package api

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/store"
)

func (s *Server) versionTextRoutes(r chi.Router) {
	r.Get("/documents/{id}/versions/{version}/text", s.handle(s.versionText))
}

type versionTextResponse struct {
	Version int `json:"version"`
	// Available is false when the text of this version was not kept: it was
	// replaced before the app started saving the text of old versions.
	Available bool   `json:"available"`
	Text      string `json:"text"`
}

// versionText returns the extracted text of one version, for the word-level
// "Compare with previous" view (the diff itself runs in the browser).
func (s *Server) versionText(w http.ResponseWriter, r *http.Request) error {
	d, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	if err := s.requireContentAccess(r, d); err != nil {
		return err
	}
	n, err := pathInt(r, "version")
	if err != nil {
		return err
	}
	text, ok, err := s.store.VersionText(r.Context(), d.ID, n)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("version")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, versionTextResponse{Version: n, Available: ok, Text: text})
	return nil
}
