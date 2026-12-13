package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/smart"
)

func (s *Server) starterRoutes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(requireAdmin)
		r.Get("/starter-set", s.handle(s.previewStarterSet))
		r.Post("/starter-set", s.handle(s.applyStarterSet))
	})
}

func (s *Server) previewStarterSet(w http.ResponseWriter, r *http.Request) error {
	rep, err := smart.PreviewStarter(r.Context(), s.store)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, rep)
	return nil
}

func (s *Server) applyStarterSet(w http.ResponseWriter, r *http.Request) error {
	rep, err := smart.ApplyStarter(r.Context(), s.store)
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "settings.starter_set", "settings", "home", map[string]int{
		"added": rep.Added, "present": rep.Present,
	})
	writeJSON(w, http.StatusOK, rep)
	return nil
}
