package api

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/ai"
	"github.com/crate-docs/crate/internal/store"
)

func (s *Server) translationRoutes(r chi.Router) {
	r.Get("/documents/{id}/translations", s.handle(s.listTranslations))
	r.Post("/documents/{id}/translations", s.handle(s.startTranslation))
	r.Get("/documents/{id}/translations/{lang}", s.handle(s.getTranslation))
	r.Delete("/documents/{id}/translations/{lang}", s.handle(s.deleteTranslation))
}

// Translation availability states for the viewer.
const (
	translateAvailable   = "available"
	translateDisabled    = "disabled"
	translateUnavailable = "unconfigured"
	translateExcluded    = "excluded"
)

type translationsResponse struct {
	// State says whether a new translation can be started right now.
	State        string               `json:"state"`
	Translations []*store.Translation `json:"translations"`
}

func (s *Server) translationsState(r *http.Request, doc *store.Document) (string, error) {
	if doc.ExcludeFromAI {
		return translateExcluded, nil
	}
	if s.ai == nil {
		return translateDisabled, nil
	}
	cfg, err := s.ai.LoadConfig(r.Context())
	if err != nil {
		return "", err
	}
	switch {
	case !cfg.Enabled:
		return translateDisabled, nil
	case !s.ai.TranslationAvailable(r.Context()):
		return translateUnavailable, nil
	}
	return translateAvailable, nil
}

func (s *Server) listTranslations(w http.ResponseWriter, r *http.Request) error {
	doc, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	list, err := s.store.ListTranslations(r.Context(), doc.ID)
	if err != nil {
		return err
	}
	state, err := s.translationsState(r, doc)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, translationsResponse{State: state, Translations: list})
	return nil
}

func (s *Server) startTranslation(w http.ResponseWriter, r *http.Request) error {
	doc, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	if err := s.requireContentAccess(r, doc); err != nil {
		return err
	}
	if s.ai == nil {
		return errAIUnavailable
	}
	var body struct {
		Language string `json:"language"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	t, err := s.ai.StartTranslation(r.Context(), doc.ID, body.Language)
	if err != nil {
		switch {
		case errors.Is(err, ai.ErrBadLanguage):
			return badRequest("%s", err.Error())
		case errors.Is(err, ai.ErrExcluded):
			return badRequest("document is excluded from AI")
		case errors.Is(err, ai.ErrDisabled):
			return &apiError{http.StatusConflict, "ai_unavailable", "AI is off"}
		case errors.Is(err, ai.ErrNoLanguage):
			return &apiError{http.StatusConflict, "ai_unavailable", "no language model is configured"}
		case errors.Is(err, ai.ErrCloudRefused):
			return &apiError{http.StatusConflict, "cloud_refused", err.Error()}
		case errors.Is(err, ai.ErrNoText):
			return &apiError{http.StatusConflict, "no_text", "the document has no text to translate yet"}
		case errors.Is(err, store.ErrNotFound):
			return notFound("document")
		}
		return err
	}
	writeJSON(w, http.StatusAccepted, t)
	return nil
}

func (s *Server) getTranslation(w http.ResponseWriter, r *http.Request) error {
	doc, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	if err := s.requireContentAccess(r, doc); err != nil {
		return err
	}
	lang, err := ai.NormalizeLanguage(chi.URLParam(r, "lang"))
	if err != nil {
		return notFound("translation")
	}
	t, err := s.store.GetTranslation(r.Context(), doc.ID, lang)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("translation")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, t)
	return nil
}

func (s *Server) deleteTranslation(w http.ResponseWriter, r *http.Request) error {
	doc, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	lang, err := ai.NormalizeLanguage(chi.URLParam(r, "lang"))
	if err != nil {
		return notFound("translation")
	}
	if err := s.store.DeleteTranslation(r.Context(), doc.ID, lang); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("translation")
		}
		return err
	}
	if s.broker != nil {
		s.broker.Document("updated", doc.ID)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
