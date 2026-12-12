package api

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/pipeline"
)

func (s *Server) ocrRoutes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(requireAdmin)
		r.Get("/ocr/engines", s.handle(s.getOCREngines))
		r.Put("/ocr/engines", s.handle(s.putOCREngines))
	})
}

type ocrEngineStatus struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason,omitempty"`
}

type ocrEnginesView struct {
	pipeline.OCRConfig
	// RemoteTokenSet tells whether a bearer token is stored; the token itself
	// is never returned.
	RemoteTokenSet bool                       `json:"remoteTokenSet"`
	Available      map[string]ocrEngineStatus `json:"available"`
}

func (s *Server) ocrView(r *http.Request) (*ocrEnginesView, error) {
	ctx := r.Context()
	cfg := pipeline.LoadOCRConfig(ctx, s.store)
	all, err := s.store.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	_, tokenSet := all[pipeline.RemoteSecretKey]
	v := &ocrEnginesView{OCRConfig: cfg, RemoteTokenSet: tokenSet, Available: map[string]ocrEngineStatus{}}

	if s.tools.OCRAvailable() || s.tools.Tesseract != "" {
		v.Available[pipeline.EngineOCRmyPDF] = ocrEngineStatus{OK: true}
	} else {
		v.Available[pipeline.EngineOCRmyPDF] = ocrEngineStatus{Reason: "ocrmypdf is not installed"}
	}

	vision := ocrEngineStatus{OK: true}
	if s.ai == nil {
		vision = ocrEngineStatus{Reason: "AI is not available"}
	} else if err := s.ai.VisionReady(ctx); err != nil {
		vision = ocrEngineStatus{Reason: err.Error()}
	} else if s.tools.PDFToPPM == "" {
		// Plain images still work without pdftoppm.
		vision = ocrEngineStatus{OK: true, Reason: "pdftoppm is not installed, so only image files can use this engine"}
	}
	v.Available[pipeline.EngineVision] = vision

	remote := ocrEngineStatus{OK: true}
	if cfg.RemoteURL == "" {
		remote = ocrEngineStatus{Reason: "no endpoint address is set"}
	} else if s.ai != nil {
		if err := s.ai.AllowRemote(ctx, cfg.RemoteURL); err != nil {
			remote = ocrEngineStatus{Reason: err.Error()}
		}
	}
	v.Available[pipeline.EngineRemote] = remote
	return v, nil
}

func (s *Server) getOCREngines(w http.ResponseWriter, r *http.Request) error {
	v, err := s.ocrView(r)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) putOCREngines(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Engines        []string `json:"engines"`
		MinConfidence  *float64 `json:"minConfidence"`
		RemoteURL      *string  `json:"remoteUrl"`
		VisionMaxPages *int     `json:"visionMaxPages"`
		// RemoteToken: omitted keeps the stored token, "" removes it.
		RemoteToken *string `json:"remoteToken"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	ctx := r.Context()
	cfg := pipeline.LoadOCRConfig(ctx, s.store)
	if body.Engines != nil {
		cfg.Engines = body.Engines
	}
	if body.MinConfidence != nil {
		cfg.MinConfidence = *body.MinConfidence
	}
	if body.RemoteURL != nil {
		cfg.RemoteURL = *body.RemoteURL
	}
	if body.VisionMaxPages != nil {
		cfg.VisionMaxPages = *body.VisionMaxPages
	}
	if err := cfg.Validate(); err != nil {
		return badRequest("%s", err.Error())
	}

	patch := map[string]json.RawMessage{}
	chain, _ := json.Marshal(cfg.Engines)
	patch[pipeline.SettingEngines] = chain
	extra, _ := json.Marshal(map[string]any{
		"minConfidence": cfg.MinConfidence, "remoteUrl": cfg.RemoteURL, "visionMaxPages": cfg.VisionMaxPages,
	})
	patch[pipeline.SettingEngineConfig] = extra
	if body.RemoteToken != nil {
		if *body.RemoteToken == "" {
			patch[pipeline.RemoteSecretKey] = json.RawMessage("null")
		} else {
			if s.ai == nil {
				return errAIUnavailable
			}
			sealed, err := s.ai.SealSecret(*body.RemoteToken)
			if err != nil {
				return err
			}
			patch[pipeline.RemoteSecretKey] = sealed
		}
	}
	if err := s.store.PatchSettings(ctx, patch); err != nil {
		return err
	}
	_ = s.store.Audit(ctx, userIDPtr(ctx), "settings.ocr_engines", "settings", "", map[string]any{
		"engines": cfg.Engines, "remote": cfg.RemoteURL != "", "tokenChanged": body.RemoteToken != nil,
	})
	return s.getOCREngines(w, r)
}
