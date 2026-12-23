package api

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/crate-docs/crate/internal/ai"
	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/pipeline"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/storage"
)

func newAIEnv(t *testing.T, kind string) *testEnv {
	t.Helper()
	dataDir := t.TempDir()
	st := openStore(t, kind)
	files, err := storage.NewLocal(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	cfg := config.Default()
	cfg.DataDir = dataDir
	broker := events.NewBroker()
	tools := pipeline.DetectTools()
	tools.OCRmyPDF = ""
	queue := jobs.New(st, log, 1)
	box, err := secrets.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	svc := ai.New(st, box, log)
	svc.Register(queue)
	ing := ingest.New(st, files, queue, broker, log, filepath.Join(dataDir, "tmp"))
	web := fstest.MapFS{"index.html": {Data: []byte("<html><body>app</body></html>")}}
	s := New(Deps{Config: cfg, Store: st, Storage: files, Broker: broker, Queue: queue, Ingest: ing, Tools: tools, Log: log, Version: "test", Web: web, AI: svc})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Run(ctx); close(done) }()
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(func() {
		broker.Close()
		srv.Close()
		cancel()
		<-done
	})
	jar, _ := cookiejar.New(nil)
	return &testEnv{t: t, srv: srv, client: &http.Client{Jar: jar, Timeout: 30 * time.Second}, store: st, base: srv.URL + "/api/v1"}
}

type aiRole struct {
	Provider   string `json:"provider"`
	BaseURL    string `json:"baseUrl"`
	Model      string `json:"model"`
	HasKey     bool   `json:"hasKey"`
	APIKey     string `json:"apiKey"`
	OneAtATime bool   `json:"oneAtATime"`
}

type aiSettings struct {
	Enabled   bool   `json:"enabled"`
	Embedding aiRole `json:"embedding"`
	Language  aiRole `json:"language"`
	Matching  struct {
		AutoApplyThreshold float64 `json:"autoApplyThreshold"`
		SuggestThreshold   float64 `json:"suggestThreshold"`
		Targets            struct {
			Tags, Entities, Senders, Kinds, Folders bool
		} `json:"targets"`
		AllowCreateNew   bool `json:"allowCreateNew"`
		UseLanguageModel bool `json:"useLanguageModel"`
		MaxCandidates    int  `json:"maxCandidates"`
	} `json:"matching"`
}

func TestAISettingsAPI(t *testing.T) {
	kinds := []string{"sqlite"}
	if os.Getenv("CRATE_TEST_POSTGRES_URL") != "" {
		kinds = append(kinds, "postgres")
	}
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) { aiSettingsAPI(t, newAIEnv(t, kind)) })
	}
}

func aiSettingsAPI(t *testing.T, e *testEnv) {
	e.do("GET", "/ai/settings", nil, 401, nil)
	e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret", "displayName": "Ada"}, 201, nil)

	var got aiSettings
	e.do("GET", "/ai/settings", nil, 200, &got)
	if got.Enabled || got.Embedding.Provider != "" || got.Language.Provider != "" || got.Embedding.OneAtATime || got.Language.OneAtATime {
		t.Fatalf("defaults = %+v", got)
	}
	m := got.Matching
	if m.AutoApplyThreshold != 0.82 || m.SuggestThreshold != 0.6 || m.MaxCandidates != 8 || !m.AllowCreateNew || !m.UseLanguageModel ||
		!m.Targets.Tags || !m.Targets.Entities || !m.Targets.Senders || !m.Targets.Kinds || m.Targets.Folders {
		t.Fatalf("matching defaults = %+v", m)
	}

	// Two-role payload round trip; keys are write-only.
	e.do("PUT", "/ai/settings", map[string]any{
		"enabled":   true,
		"embedding": map[string]any{"provider": "openai", "baseUrl": "https://emb.example/v1", "model": "emb-small", "apiKey": "sk-emb", "oneAtATime": true},
		"language":  map[string]any{"provider": "anthropic", "model": "claude-x", "apiKey": "sk-ant"},
		"matching":  map[string]any{"autoApplyThreshold": 0.9, "suggestThreshold": 0.5, "maxCandidates": 5, "targets": map[string]any{"folders": true}},
	}, 200, &got)
	if !got.Enabled || got.Embedding.Provider != "openai" || got.Embedding.Model != "emb-small" || !got.Embedding.HasKey ||
		got.Language.Provider != "anthropic" || !got.Language.HasKey || !got.Embedding.OneAtATime || got.Language.OneAtATime {
		t.Fatalf("saved = %+v", got)
	}
	if got.Embedding.APIKey != "" || got.Language.APIKey != "" {
		t.Fatal("api keys must never be returned")
	}
	if got.Matching.AutoApplyThreshold != 0.9 || got.Matching.MaxCandidates != 5 || !got.Matching.Targets.Folders || !got.Matching.Targets.Tags {
		t.Fatalf("matching = %+v", got.Matching)
	}
	resp := e.do("GET", "/ai/settings", nil, 200, nil)
	raw, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(raw), "sk-emb") || strings.Contains(string(raw), "sk-ant") {
		t.Fatalf("key leaked: %s", raw)
	}

	// The old single-provider payload is still understood, and leaves matching alone.
	e.do("PUT", "/ai/settings", map[string]any{
		"enabled": true, "localOnly": false, "provider": "ollama",
		"ollama": map[string]any{"baseUrl": "http://127.0.0.1:11434", "model": "llama3.1", "embedModel": "nomic-embed-text"},
	}, 200, &got)
	if got.Language.Provider != "ollama" || got.Language.Model != "llama3.1" || got.Embedding.Provider != "ollama" || got.Embedding.Model != "nomic-embed-text" {
		t.Fatalf("legacy mapping = %+v", got)
	}
	if got.Language.OneAtATime || got.Embedding.OneAtATime {
		t.Fatalf("legacy payload turned a queue switch on: %+v", got)
	}
	if got.Matching.AutoApplyThreshold != 0.9 {
		t.Fatalf("legacy payload reset matching: %+v", got.Matching)
	}

	// Rejections.
	e.do("PUT", "/ai/settings", map[string]any{"embedding": map[string]any{"provider": "anthropic", "model": "x", "apiKey": "k"}}, 400, nil)
	e.do("PUT", "/ai/settings", map[string]any{"matching": map[string]any{"autoApplyThreshold": 0.4, "suggestThreshold": 0.7}}, 400, nil)
	e.do("PUT", "/ai/settings", map[string]any{"matching": map[string]any{"autoApplyThreshold": 1.4}}, 400, nil)
	saved := e.do("PUT", "/ai/settings", map[string]any{
		"localOnly": true,
		"language":  map[string]any{"provider": "anthropic", "model": "claude-x", "apiKey": "k", "oneAtATime": true},
	}, 200, &got)
	body, _ := io.ReadAll(saved.Body)
	if strings.Contains(string(body), "localOnly") {
		t.Fatalf("localOnly was returned: %s", body)
	}
	if got.Language.Provider != "anthropic" || !got.Language.OneAtATime || got.Embedding.OneAtATime {
		t.Fatalf("cloud language model = %+v embedding = %+v", got.Language, got.Embedding)
	}

	// Connection test of one role with unsaved values, against a fake local Ollama.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/api/embed"):
			_, _ = w.Write([]byte(`{"embeddings":[[1,0,0]]}`))
		case strings.HasSuffix(r.URL.Path, "/api/chat"):
			_, _ = w.Write([]byte(`{"message":{"content":"ok"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	var tested struct {
		Results []struct {
			Role string `json:"role"`
			Dims int    `json:"dims"`
		} `json:"results"`
	}
	e.do("POST", "/ai/test", map[string]any{"role": "embedding", "config": map[string]any{"provider": "ollama", "baseUrl": srv.URL, "model": "m"}}, 200, &tested)
	if len(tested.Results) != 1 || tested.Results[0].Role != "embedding" || tested.Results[0].Dims != 3 {
		t.Fatalf("embedding test = %+v", tested)
	}
	e.do("POST", "/ai/test", map[string]any{"role": "language", "config": map[string]any{"provider": "ollama", "baseUrl": srv.URL, "model": "m"}}, 200, &tested)
	if len(tested.Results) != 1 || tested.Results[0].Role != "language" {
		t.Fatalf("language test = %+v", tested)
	}
	e.do("POST", "/ai/test", map[string]any{"role": "embedding", "config": map[string]any{"provider": "anthropic", "model": "m"}}, 400, nil)
	e.do("POST", "/ai/test", map[string]any{"role": "language", "config": map[string]any{"provider": "ollama", "baseUrl": "http://127.0.0.1:1", "model": "m"}}, 502, nil)

	// Activity, preview, rerun.
	var act struct {
		Days, AutoApplied, Suggested, New, Accepted, Dismissed int
	}
	e.do("GET", "/ai/activity", nil, 200, &act)
	if act.Days != 7 || act.AutoApplied != 0 {
		t.Fatalf("activity = %+v", act)
	}
	e.do("POST", "/ai/match/preview", map[string]any{"documentId": "nope"}, 404, nil)
	e.do("POST", "/ai/match/preview", map[string]any{}, 400, nil)
	e.do("POST", "/ai/match/rerun", map[string]any{"scope": "bogus"}, 400, nil)
	var rr struct {
		Queued int    `json:"queued"`
		Scope  string `json:"scope"`
	}
	e.do("POST", "/ai/match/rerun", map[string]any{"scope": "all"}, 202, &rr)
	if rr.Scope != "all" || rr.Queued != 0 {
		t.Fatalf("rerun = %+v", rr)
	}
}
