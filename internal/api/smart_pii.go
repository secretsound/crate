package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/docops"
	"github.com/crate-docs/crate/internal/pdfops"
	"github.com/crate-docs/crate/internal/smart"
)

func (s *Server) piiRoutes(r chi.Router) {
	r.Get("/documents/{id}/pii", s.handle(s.documentPII))
	r.Post("/documents/{id}/redact", s.handle(s.redactDocument))
}

// documentPII lists personal data found in a document. It never alters the
// file: the viewer blurs the boxes on screen when masking is switched on.
func (s *Server) documentPII(w http.ResponseWriter, r *http.Request) error {
	d, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	if err := s.requireContentAccess(r, d); err != nil {
		return err
	}
	if s.fileOpsSvc != nil {
		rep, err := s.fileOpsSvc.PII(r.Context(), d.ID)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, rep)
		return nil
	}
	// Without the document tools only the extracted text can be scanned.
	text, err := s.store.GetDocumentContent(r.Context(), d.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, docops.PIIReport{Mode: "text", Findings: smart.FindPIIInText(text)})
	return nil
}

// redactDocument permanently blacks out areas and stores the result as a new
// version. The body must carry confirm=true; the previous version stays in
// the history like for any other edit.
func (s *Server) redactDocument(w http.ResponseWriter, r *http.Request) error {
	d, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	if err := s.requireContentAccess(r, d); err != nil {
		return err
	}
	ops, err := s.fileOps()
	if err != nil {
		return err
	}
	var body struct {
		Confirm bool                  `json:"confirm"`
		Regions []pdfops.RedactRegion `json:"regions"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if !body.Confirm {
		return badRequest("redaction is permanent for the new version; confirm it first")
	}
	doc, err := ops.Redact(r.Context(), d.ID, body.Regions, userIDPtr(r.Context()))
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "document.redact", "document", d.ID, map[string]any{"regions": len(body.Regions)})
	writeJSON(w, http.StatusOK, doc)
	return nil
}
