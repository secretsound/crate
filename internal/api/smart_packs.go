package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/configio"
	"github.com/crate-docs/crate/internal/smart"
)

func (s *Server) packRoutes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(requireAdmin)
		r.Get("/starter-packs", s.handle(s.listStarterPacks))
		r.Get("/starter-packs/{id}/preview", s.handle(s.previewStarterPack))
		r.Post("/starter-packs/{id}/apply", s.handle(s.applyStarterPack))
	})
}

type starterPackInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Country     string `json:"country"`
}

func (s *Server) listStarterPacks(w http.ResponseWriter, r *http.Request) error {
	packs, err := smart.Packs()
	if err != nil {
		return err
	}
	out := make([]starterPackInfo, 0, len(packs))
	for _, p := range packs {
		out = append(out, starterPackInfo{ID: p.ID, Name: p.Name, Description: p.Description, Country: p.Country})
	}
	writeJSON(w, http.StatusOK, struct {
		Items []starterPackInfo `json:"items"`
		// Applied lists the packs that were applied before.
		Applied []string `json:"applied"`
	}{out, smart.AppliedPacks(r.Context(), s.store)})
	return nil
}

func (s *Server) previewStarterPack(w http.ResponseWriter, r *http.Request) error {
	p, err := smart.GetPack(chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	pv, err := smart.PreviewPack(r.Context(), s.store, p)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, pv)
	return nil
}

// applyStarterPack adds what the pack has and the archive lacks. It never
// renames, recolors or removes anything that exists.
func (s *Server) applyStarterPack(w http.ResponseWriter, r *http.Request) error {
	p, err := smart.GetPack(chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	uid := ""
	if id := userIDPtr(r.Context()); id != nil {
		uid = *id
	}
	res, err := smart.ApplyPack(r.Context(), s.store, p, uid)
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "settings.starter_pack", "settings", p.ID, nil)
	writeJSON(w, http.StatusOK, struct {
		Results map[string]configio.Result `json:"results"`
	}{res})
	return nil
}
