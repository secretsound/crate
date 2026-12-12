package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/ai"
	"github.com/crate-docs/crate/internal/docops"
	"github.com/crate-docs/crate/internal/search"
	"github.com/crate-docs/crate/internal/store"
	"github.com/crate-docs/crate/internal/sysconf"
)

func (s *Server) search(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	limit, err := parseLimit(q.Get("limit"), 50, 200)
	if err != nil {
		return err
	}
	raw := q.Get("q")
	if len(raw) > 1000 {
		return badRequest("query too long")
	}
	mode := q.Get("mode")
	if mode == "" || mode == "keyword" {
		hits, total, err := s.store.Search.Search(r.Context(), store.SearchParams{
			Query:    search.Parse(raw),
			FolderID: q.Get("folderId"),
			TagID:    q.Get("tagId"),
			SpaceID:  q.Get("spaceId"),
			Limit:    limit,
		})
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": hits, "total": total})
		return nil
	}
	if s.ai == nil {
		return errAIUnavailable
	}
	hits, total, err := s.ai.Search(r.Context(), raw, mode, q.Get("folderId"), q.Get("tagId"), limit)
	if err != nil {
		if errors.Is(err, ai.ErrNoEmbeddings) || errors.Is(err, ai.ErrDisabled) {
			return &apiError{http.StatusConflict, "ai_unavailable", err.Error()}
		}
		return s.aiErr(err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": hits, "total": total, "mode": mode})
	return nil
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) error {
	st, err := s.store.GetStats(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, st)
	return nil
}

func (s *Server) systemStatus(w http.ResponseWriter, r *http.Request) error {
	qc, err := s.store.QueueCounts(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":              s.version,
		"database":             string(s.store.Dialect),
		"ocrAvailable":         s.tools.OCRAvailable(),
		"thumbnailerAvailable": s.tools.ThumbnailerAvailable(),
		"queue":                qc,
		"lowResource":          s.cfg.LowResource,
	})
	return nil
}

// defaultSettings are returned for keys that have never been saved.
func (s *Server) defaultSettings() map[string]json.RawMessage {
	langs, _ := json.Marshal(strings.Split(s.cfg.OCRLanguages, "+"))
	return map[string]json.RawMessage{
		"ocrLanguages":       langs,
		"ocrMode":            json.RawMessage(`"skip"`),
		"trashRetentionDays": json.RawMessage(`30`),
	}
}

func (s *Server) currentSettings(r *http.Request) (map[string]json.RawMessage, error) {
	stored, err := s.store.GetSettings(r.Context())
	if err != nil {
		return nil, err
	}
	out := s.defaultSettings()
	maps.Copy(out, stored)
	delete(out, docops.PasswordsSetting)
	for k := range out {
		if strings.HasPrefix(k, sysconf.Prefix) {
			delete(out, k) // reliability configuration has its own endpoints
		}
	}
	for k := range out {
		if k == "ai.config" || strings.HasPrefix(k, "ai.secret.") || isSmartSecret(k) {
			delete(out, k)
		}
	}
	if s.fileOpsSvc != nil {
		n, _ := json.Marshal(s.fileOpsSvc.PasswordCount(r.Context()))
		out["pdfPasswordCount"] = n
	}
	return out, nil
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) error {
	out, err := s.currentSettings(r)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) patchSettings(w http.ResponseWriter, r *http.Request) error {
	var patch map[string]json.RawMessage
	if err := decodeJSON(r, &patch); err != nil {
		return err
	}
	if patch == nil {
		return badRequest("body must be a JSON object")
	}
	for k := range patch {
		if k == "" || len(k) > 128 {
			return badRequest("invalid setting key %q", k)
		}
		if strings.HasPrefix(k, sysconf.Prefix) {
			return badRequest("use the System and Data pages to change reliability settings")
		}
		if k == docops.PasswordsSetting {
			return badRequest("use /settings/pdf-passwords to change PDF passwords")
		}
		if k == "ai.config" || strings.HasPrefix(k, "ai.secret.") {
			return badRequest("use /ai/settings to change AI configuration")
		}
		if isSmartSecret(k) {
			return badRequest("use /ocr/engines or /voice/settings to change these secrets")
		}
	}
	if err := s.store.PatchSettings(r.Context(), patch); err != nil {
		return err
	}
	keys := make([]string, 0, len(patch))
	for k := range patch {
		keys = append(keys, k)
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "settings.update", "settings", "", map[string]any{"keys": keys})
	return s.getSettings(w, r)
}

// events streams job and document events as Server-Sent Events.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	// Streams outlive any server write timeout.
	_ = rc.SetWriteDeadline(time.Time{})

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no") // disable nginx buffering
	w.WriteHeader(http.StatusOK)

	ch, cancel := s.broker.Subscribe()
	defer cancel()

	fmt.Fprint(w, "retry: 3000\n: connected\n\n")
	if err := rc.Flush(); err != nil {
		return
	}
	hb := time.NewTicker(s.heartbeat)
	defer hb.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Name, ev.Data); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		case <-hb.C:
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
	}
}
