package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/ai"
	"github.com/crate-docs/crate/internal/store"
)

func (s *Server) factsRoutes(r chi.Router) {
	r.Get("/documents/{id}/facts", s.handle(s.getFacts))
	r.Post("/documents/{id}/facts/regenerate", s.handle(s.regenerateFacts))
	r.Get("/document-types/{id}/extraction", s.handle(s.getKindExtraction))
	r.Put("/document-types/{id}/extraction", s.handle(s.putKindExtraction))
}

// Key facts card states.
const (
	factsReady        = "ready"        // a summary exists
	factsEmpty        = "empty"        // AI is available but nothing is generated yet
	factsDisabled     = "disabled"     // AI is switched off
	factsUnconfigured = "unconfigured" // AI is on but no usable language model
	factsExcluded     = "excluded"     // the document is excluded from AI
)

type factsResponse struct {
	State       string       `json:"state"`
	Summary     string       `json:"summary"`
	Facts       []store.Fact `json:"facts"`
	Model       string       `json:"model"`
	GeneratedAt *time.Time   `json:"generatedAt"`
	// CanGenerate is true when a regenerate request can succeed now.
	CanGenerate bool `json:"canGenerate"`
}

func (s *Server) buildFacts(r *http.Request, doc *store.Document) (*factsResponse, error) {
	ctx := r.Context()
	out := &factsResponse{State: factsEmpty, Facts: []store.Fact{}}

	// Facts that mirror custom fields come first and are authoritative.
	fieldFacts, err := s.fieldFacts(r, doc)
	if err != nil {
		return nil, err
	}
	out.Facts = append(out.Facts, fieldFacts...)

	if doc.ExcludeFromAI {
		out.State = factsExcluded
		return out, nil
	}
	if sum, err := s.store.GetDocumentSummary(ctx, doc.ID); err == nil {
		out.State = factsReady
		out.Summary = sum.Summary
		out.Model = sum.Model
		t := sum.UpdatedAt
		out.GeneratedAt = &t
		covered := map[string]bool{}
		for _, f := range fieldFacts {
			covered[strings.ToLower(f.Key)] = true
			covered[strings.ToLower(f.Label)] = true
		}
		for _, f := range sum.Facts {
			if (f.Key != "" && covered[strings.ToLower(f.Key)]) || covered[strings.ToLower(f.Label)] {
				continue
			}
			out.Facts = append(out.Facts, f)
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if s.ai != nil {
		cfg, err := s.ai.LoadConfig(ctx)
		if err != nil {
			return nil, err
		}
		switch {
		case !cfg.Enabled:
			out.CanGenerate = false
			if out.State == factsEmpty {
				out.State = factsDisabled
			}
		case !s.ai.SummaryAvailable(ctx):
			if out.State == factsEmpty {
				out.State = factsUnconfigured
			}
		default:
			out.CanGenerate = true
		}
	} else if out.State == factsEmpty {
		out.State = factsDisabled
	}
	return out, nil
}

// fieldFacts renders the document's custom field values for the card: the
// Kind's extraction schema picks and orders them, otherwise the first few
// filled fields are shown.
func (s *Server) fieldFacts(r *http.Request, doc *store.Document) ([]store.Fact, error) {
	ctx := r.Context()
	values, err := s.store.GetDocumentFieldValues(ctx, doc.ID)
	if err != nil {
		return nil, err
	}
	if len(values) == 0 {
		return []store.Fact{}, nil
	}
	defs, err := s.store.ListFieldDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]*store.FieldDefinition, len(defs))
	for _, d := range defs {
		byKey[d.Key] = d
	}
	out := []store.Fact{}
	add := func(label string, d *store.FieldDefinition) {
		v, ok := values[d.Key]
		if !ok {
			return
		}
		if text := formatFieldValue(d.Type, v); text != "" {
			out = append(out, store.Fact{Label: label, Value: text, Key: d.Key})
		}
	}
	var schema *store.KindExtraction
	if doc.DocumentTypeID != nil {
		if k, err := s.store.GetKindExtraction(ctx, *doc.DocumentTypeID); err == nil && len(k.Fields) > 0 {
			schema = k
		}
	}
	if schema != nil {
		for _, f := range schema.Fields {
			if d := byKey[f.Key]; d != nil {
				add(f.Label, d)
			}
		}
		return out, nil
	}
	for _, d := range defs {
		if len(out) >= 6 {
			break
		}
		add(d.Name, d)
	}
	return out, nil
}

func formatFieldValue(t store.FieldType, v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "Yes"
		}
		return "No"
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case []string:
		return strings.Join(x, ", ")
	case store.Money:
		return fmt.Sprintf("%.2f %s", x.Amount, x.Currency)
	case *store.Money:
		if x != nil {
			return fmt.Sprintf("%.2f %s", x.Amount, x.Currency)
		}
	}
	return fmt.Sprint(v)
}

func (s *Server) getFacts(w http.ResponseWriter, r *http.Request) error {
	doc, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	if err := s.requireContentAccess(r, doc); err != nil {
		return err
	}
	res, err := s.buildFacts(r, doc)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

func (s *Server) regenerateFacts(w http.ResponseWriter, r *http.Request) error {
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
	if doc.ExcludeFromAI {
		return badRequest("document is excluded from AI")
	}
	if _, err := s.ai.Summarize(r.Context(), doc.ID); err != nil {
		switch {
		case errors.Is(err, ai.ErrDisabled):
			return &apiError{http.StatusConflict, "ai_unavailable", "AI is off"}
		case errors.Is(err, ai.ErrNoLanguage):
			return &apiError{http.StatusConflict, "ai_unavailable", "no language model is configured"}
		case errors.Is(err, ai.ErrCloudRefused):
			return &apiError{http.StatusConflict, "cloud_refused", err.Error()}
		case errors.Is(err, ai.ErrExcluded):
			return badRequest("document is excluded from AI")
		case errors.Is(err, ai.ErrNoText):
			return &apiError{http.StatusConflict, "no_text", "the document has no text to summarize yet"}
		case errors.Is(err, store.ErrNotFound):
			return notFound("document")
		}
		return &apiError{http.StatusBadGateway, "ai_error", "the language model could not summarize this document"}
	}
	if s.broker != nil {
		s.broker.Document("updated", doc.ID)
	}
	return s.getFacts(w, r)
}

func (s *Server) kindFromURL(r *http.Request) (*store.NamedEntity, error) {
	e, err := s.store.GetEntity(r.Context(), store.DocumentTypes, chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("kind")
	}
	return e, err
}

func (s *Server) getKindExtraction(w http.ResponseWriter, r *http.Request) error {
	kind, err := s.kindFromURL(r)
	if err != nil {
		return err
	}
	k, err := s.store.GetKindExtraction(r.Context(), kind.ID)
	if errors.Is(err, store.ErrNotFound) {
		k = &store.KindExtraction{KindID: kind.ID, Fields: []store.ExtractionField{}}
	} else if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, k)
	return nil
}

func (s *Server) putKindExtraction(w http.ResponseWriter, r *http.Request) error {
	kind, err := s.kindFromURL(r)
	if err != nil {
		return err
	}
	var body struct {
		Fields []store.ExtractionField `json:"fields"`
		Prompt string                  `json:"prompt"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	k := &store.KindExtraction{KindID: kind.ID, Fields: body.Fields, Prompt: body.Prompt}
	if err := k.Normalize(); err != nil {
		return badRequest("%s", err.Error())
	}
	if err := s.store.PutKindExtraction(r.Context(), k); err != nil {
		return err
	}
	return s.getKindExtraction(w, r)
}
