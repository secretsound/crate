package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/pipeline"
)

// isSmartSecret reports whether a settings key holds a sealed secret that
// only its own endpoint may touch.
func isSmartSecret(k string) bool {
	return strings.HasPrefix(k, "ocr.secret.") || strings.HasPrefix(k, "voice.secret.")
}

func (s *Server) voiceRoutes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(requireAdmin)
		r.Get("/voice/settings", s.handle(s.getVoiceSettings))
		r.Put("/voice/settings", s.handle(s.putVoiceSettings))
	})
}

type voiceView struct {
	pipeline.VoiceConfig
	HasKey     bool `json:"hasKey"`
	Configured bool `json:"configured"`
	// Blocked explains why memos would not be sent even though an endpoint
	// is set (local-only mode with a remote address).
	Blocked string `json:"blocked,omitempty"`
}

func (s *Server) voiceView(r *http.Request) (*voiceView, error) {
	ctx := r.Context()
	cfg := pipeline.LoadVoiceConfig(ctx, s.store)
	all, err := s.store.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	_, hasKey := all[pipeline.VoiceSecretKey]
	v := &voiceView{VoiceConfig: cfg, HasKey: hasKey, Configured: cfg.Configured()}
	if v.Configured && s.ai != nil {
		if err := s.ai.AllowRemote(ctx, cfg.BaseURL); err != nil {
			v.Blocked = err.Error()
		}
	}
	return v, nil
}

func (s *Server) getVoiceSettings(w http.ResponseWriter, r *http.Request) error {
	v, err := s.voiceView(r)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) putVoiceSettings(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		BaseURL  string `json:"baseUrl"`
		Model    string `json:"model"`
		Language string `json:"language"`
		// APIKey: omitted keeps the stored key, "" removes it.
		APIKey *string `json:"apiKey"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	cfg := pipeline.VoiceConfig{BaseURL: body.BaseURL, Model: body.Model, Language: body.Language}
	if err := cfg.Validate(); err != nil {
		return badRequest("%s", err.Error())
	}
	patch := map[string]json.RawMessage{}
	if cfg == (pipeline.VoiceConfig{}) {
		patch[pipeline.SettingVoice] = json.RawMessage("null")
		patch[pipeline.VoiceSecretKey] = json.RawMessage("null")
	} else {
		raw, _ := json.Marshal(cfg)
		patch[pipeline.SettingVoice] = raw
		if body.APIKey != nil {
			if *body.APIKey == "" {
				patch[pipeline.VoiceSecretKey] = json.RawMessage("null")
			} else {
				if s.ai == nil {
					return errAIUnavailable
				}
				sealed, err := s.ai.SealSecret(*body.APIKey)
				if err != nil {
					return err
				}
				patch[pipeline.VoiceSecretKey] = sealed
			}
		}
	}
	ctx := r.Context()
	if err := s.store.PatchSettings(ctx, patch); err != nil {
		return err
	}
	_ = s.store.Audit(ctx, userIDPtr(ctx), "settings.voice_transcription", "settings", "", map[string]any{
		"configured": cfg.Configured(), "keyChanged": body.APIKey != nil,
	})
	return s.getVoiceSettings(w, r)
}
