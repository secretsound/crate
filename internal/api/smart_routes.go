package api

import "github.com/go-chi/chi/v5"

// smartRoutes registers the smart-extras endpoints (calendar feeds, key
// facts, gaps, checklists, year in review, translations, Home Assistant,
// version diff, PII and OCR routing) inside the authenticated group.
func (s *Server) smartRoutes(r chi.Router) {
	s.calendarRoutes(r)
	s.factsRoutes(r)
	s.gapRoutes(r)
	s.checklistRoutes(r)
	s.yearRoutes(r)
	s.translationRoutes(r)
	s.haRoutes(r)
	s.versionTextRoutes(r)
	s.piiRoutes(r)
	s.packRoutes(r)
	s.starterRoutes(r)
	s.ocrRoutes(r)
	s.voiceRoutes(r)
}
