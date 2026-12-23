package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/ai"
	"github.com/crate-docs/crate/internal/store"
)

func (s *Server) getAISettings(w http.ResponseWriter, r *http.Request) error {
	if s.ai == nil {
		return errAIUnavailable
	}
	cfg, err := s.ai.LoadConfig(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, cfg)
	return nil
}

func (s *Server) putAISettings(w http.ResponseWriter, r *http.Request) error {
	if s.ai == nil {
		return errAIUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return badRequest("could not read the request")
	}
	cur, err := s.ai.LoadConfig(r.Context())
	if err != nil {
		return err
	}
	// Both the two-role payload and the old single-provider one are accepted.
	next, err := ai.ParseUpdate(cur, raw)
	if err != nil {
		return badRequest("%s", err.Error())
	}
	if err := s.ai.SaveConfig(r.Context(), next); err != nil {
		return badRequest("%s", err.Error())
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "ai.settings", "settings", "ai", map[string]any{
		"enabled":   next.Enabled,
		"embedding": next.Embedding.Provider, "language": next.Language.Provider,
		"embeddingOneAtATime": next.Embedding.OneAtATime, "languageOneAtATime": next.Language.OneAtATime,
	})
	return s.getAISettings(w, r)
}

// testAI checks the connection of one role, or of every configured role when
// no role is named. A role may be tested with unsaved values in "config".
func (s *Server) testAI(w http.ResponseWriter, r *http.Request) error {
	if s.ai == nil {
		return errAIUnavailable
	}
	var body struct {
		Role   string   `json:"role"`
		Config *ai.Role `json:"config"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			return err
		}
	}
	var results []ai.TestResult
	var err error
	if body.Role != "" {
		var res ai.TestResult
		res, err = s.ai.TestRole(r.Context(), body.Role, body.Config)
		if err == nil {
			results = []ai.TestResult{res}
		}
	} else {
		results, err = s.ai.Test(r.Context())
	}
	if err != nil {
		switch {
		case errors.Is(err, ai.ErrDisabled), errors.Is(err, ai.ErrNoLanguage):
			return &apiError{http.StatusConflict, "ai_unavailable", err.Error()}
		case isTestInputError(err):
			return badRequest("%s", err.Error())
		}
		return &apiError{http.StatusBadGateway, "provider_error", err.Error()}
	}
	provider := ""
	if len(results) > 0 {
		provider = results[0].Provider
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results, "provider": provider})
	return nil
}

func isTestInputError(err error) bool {
	m := err.Error()
	for _, p := range []string{"choose a provider", "enter a model", "role must be", "does not create embeddings"} {
		if strings.Contains(m, p) {
			return true
		}
	}
	return false
}

func (s *Server) getAIActivity(w http.ResponseWriter, r *http.Request) error {
	if s.ai == nil {
		return errAIUnavailable
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	a, err := s.ai.MatchActivity(r.Context(), days)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, a)
	return nil
}

func (s *Server) rerunAIMatching(w http.ResponseWriter, r *http.Request) error {
	if s.ai == nil {
		return errAIUnavailable
	}
	var body struct {
		Scope string `json:"scope"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if body.Scope == "" {
		body.Scope = ai.RerunUnlabeled
	}
	n, err := s.ai.RerunMatching(r.Context(), body.Scope)
	if err != nil {
		switch {
		case errors.Is(err, ai.ErrDisabled), errors.Is(err, ai.ErrNoLanguage):
			return &apiError{http.StatusConflict, "ai_unavailable", err.Error()}
		}
		return badRequest("%s", err.Error())
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "ai.match.rerun", "settings", "ai", map[string]any{"scope": body.Scope, "queued": n})
	writeJSON(w, http.StatusAccepted, map[string]any{"queued": n, "scope": body.Scope})
	return nil
}

func (s *Server) previewAIMatching(w http.ResponseWriter, r *http.Request) error {
	if s.ai == nil {
		return errAIUnavailable
	}
	var body struct {
		DocumentID string `json:"documentId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if body.DocumentID == "" {
		return badRequest("documentId is required")
	}
	rep, err := s.ai.PreviewMatch(r.Context(), body.DocumentID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("document")
		}
		return s.aiErr(err)
	}
	writeJSON(w, http.StatusOK, rep)
	return nil
}

func (s *Server) listSuggestions(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	if _, err := s.store.GetDocument(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("document")
		}
		return err
	}
	status := r.URL.Query().Get("status")
	items, err := s.store.ListSuggestions(r.Context(), id, status)
	if err != nil {
		return err
	}
	if items == nil {
		items = []store.Suggestion{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (s *Server) postSuggestions(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	doc, err := s.store.GetDocument(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("document")
		}
		return err
	}
	var body struct {
		Dismiss []string `json:"dismiss"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if len(body.Dismiss) > 0 {
		if err := s.store.DismissSuggestions(r.Context(), id, body.Dismiss); err != nil {
			return err
		}
		return s.listSuggestions(w, r)
	}
	if s.ai == nil {
		return errAIUnavailable
	}
	if doc.ExcludeFromAI {
		return badRequest("document is excluded from AI")
	}
	cfg, err := s.ai.LoadConfig(r.Context())
	if err != nil {
		return err
	}
	if !cfg.Enabled {
		return &apiError{http.StatusConflict, "ai_unavailable", "ai is off"}
	}
	job, err := s.ai.EnqueueSuggest(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"jobId": job.ID})
	return nil
}

func (s *Server) applySuggestions(w http.ResponseWriter, r *http.Request) error {
	if s.ai == nil {
		return errAIUnavailable
	}
	id := chi.URLParam(r, "id")
	var body struct {
		Fields []string `json:"fields"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if len(body.Fields) == 0 {
		return badRequest("fields is required")
	}
	res, err := s.ai.Apply(r.Context(), id, body.Fields)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("document")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

func (s *Server) postChat(w http.ResponseWriter, r *http.Request) error {
	if s.ai == nil {
		return errAIUnavailable
	}
	var body struct {
		Message        string `json:"message"`
		ConversationID string `json:"conversationId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	res, err := s.ai.Chat(r.Context(), userFrom(r.Context()).ID, strings.TrimSpace(body.ConversationID), body.Message)
	if err != nil {
		return s.aiErr(err)
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

func (s *Server) getChat(w http.ResponseWriter, r *http.Request) error {
	c, err := s.store.GetConversation(r.Context(), chi.URLParam(r, "id"), userFrom(r.Context()).ID)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("conversation")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, c)
	return nil
}

func (s *Server) aiErr(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return notFound("conversation")
	case errors.Is(err, ai.ErrDisabled), errors.Is(err, ai.ErrNoEmbeddings):
		return &apiError{http.StatusConflict, "ai_unavailable", err.Error()}
	default:
		msg := err.Error()
		if strings.Contains(msg, "required") || strings.Contains(msg, "too long") || strings.Contains(msg, "mode must") {
			return badRequest("%s", msg)
		}
		return err
	}
}

var errAIUnavailable = &apiError{http.StatusServiceUnavailable, "ai_unavailable", "AI is not configured"}

// syncDocumentAI queues or drops AI work after Exclude from AI changes.
func (s *Server) syncDocumentAI(ctx context.Context, before, after *store.Document) {
	if s.ai == nil || after == nil {
		return
	}
	if after.ExcludeFromAI {
		_ = s.ai.Forget(ctx, after.ID)
	} else if before == nil || before.ExcludeFromAI {
		s.ai.EnqueueProcessed(ctx, after.ID)
	}
}

// syncProtectedAI keeps or drops AI work from the document's Exclude from AI switch.
func (s *Server) syncProtectedAI(ctx context.Context, docID string) {
	if s.ai == nil {
		return
	}
	d, err := s.store.GetDocument(ctx, docID)
	if err != nil {
		return
	}
	s.syncDocumentAI(ctx, nil, d)
}

// afterBulkExclude queues or drops AI work after a bulk Exclude from AI change.
func (s *Server) afterBulkExclude(r *http.Request, action string, ids []string) {
	if action != "setExcludeFromAi" || s.ai == nil {
		return
	}
	for i, id := range ids {
		if i >= 500 {
			break
		}
		d, err := s.store.GetDocument(r.Context(), id)
		if err != nil {
			continue
		}
		s.syncDocumentAI(r.Context(), nil, d)
	}
}
