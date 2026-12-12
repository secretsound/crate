package api

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/store"
)

func (s *Server) similarDocuments(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	if _, err := s.store.GetDocument(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("document")
		}
		return err
	}
	limit, err := parseLimit(r.URL.Query().Get("limit"), 8, 50)
	if err != nil {
		return err
	}
	items, err := s.store.SimilarDocuments(r.Context(), id, limit)
	if err != nil {
		return err
	}
	if items == nil {
		items = []store.SimilarDocument{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (s *Server) graph(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	limit, err := parseLimit(q.Get("limit"), 80, 200)
	if err != nil {
		return err
	}
	g, err := s.store.Graph(r.Context(), store.GraphQuery{
		DocumentID: q.Get("documentId"),
		FolderID:   q.Get("folderId"),
		Query:      q.Get("q"),
		Limit:      limit,
	})
	if errors.Is(err, store.ErrNotFound) {
		return notFound("document")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, g)
	return nil
}
