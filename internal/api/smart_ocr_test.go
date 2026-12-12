package api

import (
	"strings"
	"testing"
)

func TestOCREnginesAPI(t *testing.T) {
	for _, kind := range smartKinds() {
		t.Run(kind, func(t *testing.T) {
			e := newAIEnv(t, kind)
			e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret"}, 201, nil)
			ocrEnginesAPI(t, e)
		})
	}
}

func ocrEnginesAPI(t *testing.T, e *testEnv) {
	type view struct {
		Engines        []string `json:"engines"`
		MinConfidence  float64  `json:"minConfidence"`
		RemoteURL      string   `json:"remoteUrl"`
		RemoteTokenSet bool     `json:"remoteTokenSet"`
		VisionMaxPages int      `json:"visionMaxPages"`
		Available      map[string]struct {
			OK     bool   `json:"ok"`
			Reason string `json:"reason"`
		} `json:"available"`
	}
	var v view
	e.do("GET", "/ocr/engines", nil, 200, &v)
	if len(v.Engines) != 1 || v.Engines[0] != "ocrmypdf" || v.MinConfidence != 0.5 || v.RemoteTokenSet {
		t.Fatalf("default = %+v", v)
	}
	if v.Available["vision"].OK || v.Available["vision"].Reason == "" {
		t.Fatalf("vision must be unavailable while AI is off: %+v", v.Available)
	}
	if v.Available["remote"].OK {
		t.Fatalf("remote without an address is unavailable: %+v", v.Available)
	}

	// Validation.
	e.do("PUT", "/ocr/engines", map[string]any{"engines": []string{"abbyy"}}, 400, nil)
	e.do("PUT", "/ocr/engines", map[string]any{"engines": []string{"ocrmypdf", "remote"}}, 400, nil)
	e.do("PUT", "/ocr/engines", map[string]any{"engines": []string{"ocrmypdf"}, "minConfidence": 3}, 400, nil)
	e.do("PUT", "/ocr/engines", map[string]any{"engines": []string{}}, 400, nil)

	// Save a full chain with a token.
	e.do("PUT", "/ocr/engines", map[string]any{
		"engines": []string{"tesseract", "vision", "remote"}, "minConfidence": 0.65,
		"remoteUrl": "http://127.0.0.1:9000/ocr", "visionMaxPages": 3, "remoteToken": "tok-123",
	}, 200, &v)
	if strings.Join(v.Engines, ",") != "ocrmypdf,vision,remote" || v.MinConfidence != 0.65 || !v.RemoteTokenSet || v.VisionMaxPages != 3 {
		t.Fatalf("saved = %+v", v)
	}
	if !v.Available["remote"].OK {
		t.Fatalf("remote should be available: %+v", v.Available)
	}

	// Omitting the token keeps it; the token is never returned anywhere.
	e.do("PUT", "/ocr/engines", map[string]any{"minConfidence": 0.4}, 200, &v)
	if !v.RemoteTokenSet || v.MinConfidence != 0.4 || len(v.Engines) != 3 {
		t.Fatalf("partial update = %+v", v)
	}
	var settings map[string]any
	e.do("GET", "/settings", nil, 200, &settings)
	for k := range settings {
		if strings.HasPrefix(k, "ocr.secret.") {
			t.Fatalf("secret setting %q leaked through /settings", k)
		}
	}
	if _, ok := settings["ocrEngine"]; !ok {
		t.Fatalf("the chain is a normal setting, got %v", settings)
	}
	e.do("PATCH", "/settings", map[string]any{"ocr.secret.remote": "x"}, 400, nil)

	// Clearing the token.
	e.do("PUT", "/ocr/engines", map[string]any{"remoteToken": ""}, 200, &v)
	if v.RemoteTokenSet {
		t.Fatalf("token should be cleared: %+v", v)
	}

	// Read tokens cannot change routing and non-admins cannot see it.
	var tok struct {
		Token string `json:"token"`
	}
	e.do("POST", "/auth/tokens", map[string]string{"name": "ro"}, 201, &tok)
	e.do("PUT", "/ocr/engines", map[string]any{"minConfidence": 0.9}, 403, nil, bearer(tok.Token), noCSRF)
}
