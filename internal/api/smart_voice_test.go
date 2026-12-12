package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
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

// newPipelineAIEnv is a test server with the real pipeline and an AI service
// (for sealing secrets), wired the way cmd/crate wires them.
func newPipelineAIEnv(t *testing.T, kind string) *testEnv {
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
	queue := jobs.New(st, log, 2)
	box, err := secrets.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	svc := ai.New(st, box, log)
	proc := pipeline.New(st, files, broker, tools, log, pipeline.Options{TmpDir: t.TempDir()})
	proc.SetOCRBackends(pipeline.OCRBackends{
		Vision: svc, AllowRemote: svc.AllowRemote,
		VoiceToken: func(ctx context.Context) string { return svc.OpenSecret(ctx, pipeline.VoiceSecretKey) },
	})
	queue.Register(pipeline.JobType, proc.Handle)
	queue.OnFailure(proc.HandleFailure)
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

func TestVoiceMemosAPI(t *testing.T) {
	for _, kind := range smartKinds() {
		t.Run(kind, func(t *testing.T) {
			e := newPipelineAIEnv(t, kind)
			e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret"}, 201, nil)
			voiceMemosAPI(t, e)
		})
	}
}

// fakeWhisper records what an OpenAI-compatible endpoint receives.
type fakeWhisper struct {
	mu       sync.Mutex
	auth     string
	model    string
	language string
	file     string
	size     int
	reply    string
	calls    int
}

func (f *fakeWhisper) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if r.URL.Path != "/v1/audio/transcriptions" {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	f.auth, f.model, f.language = r.Header.Get("Authorization"), r.FormValue("model"), r.FormValue("language")
	file, h, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "no file", 400)
		return
	}
	b, _ := io.ReadAll(file)
	f.file, f.size = h.Filename, len(b)
	_ = json.NewEncoder(w).Encode(map[string]string{"text": f.reply})
}

func voiceMemosAPI(t *testing.T, e *testEnv) {
	type view struct {
		BaseURL    string `json:"baseUrl"`
		Model      string `json:"model"`
		Language   string `json:"language"`
		HasKey     bool   `json:"hasKey"`
		Configured bool   `json:"configured"`
		Blocked    string `json:"blocked"`
	}
	var v view
	e.do("GET", "/voice/settings", nil, 200, &v)
	if v.Configured || v.HasKey {
		t.Fatalf("default = %+v", v)
	}

	// A memo before anything is set up: stored, no text, still ready.
	audio := append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), make([]byte, 512)...)
	var up struct {
		Items []struct {
			ID       string `json:"id"`
			MimeType string `json:"mimeType"`
		} `json:"items"`
	}
	e.do("POST", "/documents", newUpload(map[string][]byte{"standup.mp3": audio}, nil), 201, &up)
	if len(up.Items) != 1 || up.Items[0].MimeType != "audio/mpeg" {
		t.Fatalf("upload = %+v", up.Items)
	}
	d := e.waitReady(up.Items[0].ID)
	var content struct {
		Text string `json:"text"`
	}
	e.do("GET", "/documents/"+d.ID+"/content", nil, 200, &content)
	if content.Text != "" {
		t.Fatalf("no endpoint, text = %q", content.Text)
	}

	// Validation.
	e.do("PUT", "/voice/settings", map[string]any{"baseUrl": "ftp://x", "model": "w"}, 400, nil)
	e.do("PUT", "/voice/settings", map[string]any{"baseUrl": "http://127.0.0.1:1/v1"}, 400, nil)
	e.do("PUT", "/voice/settings", map[string]any{"baseUrl": "http://127.0.0.1:1/v1", "model": "w", "language": "english!"}, 400, nil)

	// Configure against a fake endpoint.
	fw := &fakeWhisper{reply: "  Remember to renew the car insurance on Friday.  "}
	srv := httptest.NewServer(fw)
	defer srv.Close()
	e.do("PUT", "/voice/settings", map[string]any{"baseUrl": srv.URL + "/v1/", "model": "whisper-1", "language": "EN", "apiKey": "sk-test"}, 200, &v)
	if !v.Configured || !v.HasKey || v.Language != "en" {
		t.Fatalf("saved = %+v", v)
	}
	var settings map[string]any
	e.do("GET", "/settings", nil, 200, &settings)
	for k := range settings {
		if strings.HasPrefix(k, "voice.secret.") {
			t.Fatalf("secret %q leaked through /settings", k)
		}
	}
	e.do("PATCH", "/settings", map[string]any{"voice.secret.transcription": "x"}, 400, nil)

	var up2 struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	e.do("POST", "/documents", newUpload(map[string][]byte{"memo.m4a": append([]byte("\x00\x00\x00\x18ftypM4A \x00\x00\x00\x00"), make([]byte, 256)...)}, nil), 201, &up2)
	d2 := e.waitReady(up2.Items[0].ID)
	if d2.MimeType != "audio/mp4" {
		t.Fatalf("m4a mime = %q", d2.MimeType)
	}
	e.do("GET", "/documents/"+d2.ID+"/content", nil, 200, &content)
	if content.Text != "Remember to renew the car insurance on Friday." {
		t.Fatalf("transcript = %q", content.Text)
	}
	fw.mu.Lock()
	if fw.auth != "Bearer sk-test" || fw.model != "whisper-1" || fw.language != "en" || fw.file == "" || fw.size == 0 {
		t.Fatalf("endpoint saw auth=%q model=%q lang=%q file=%q size=%d", fw.auth, fw.model, fw.language, fw.file, fw.size)
	}
	fw.mu.Unlock()

	// Voice memos are searchable by their transcript.
	var hits docList
	e.do("GET", "/documents?q=insurance", nil, 200, &hits)
	found := false
	for _, h := range hits.Items {
		found = found || h.ID == d2.ID
	}
	if !found {
		t.Fatalf("transcript not searchable: %+v", hits.Items)
	}

	// Excluded documents are never sent: mark one and process it again.
	calls := func() int { fw.mu.Lock(); defer fw.mu.Unlock(); return fw.calls }
	e.do("PATCH", "/documents/"+d2.ID, map[string]any{"excludeFromAi": true}, 200, nil)
	before := calls()
	e.do("POST", "/documents/"+d2.ID+"/reprocess", nil, 202, nil)
	e.waitReady(d2.ID)
	time.Sleep(200 * time.Millisecond)
	if calls() != before {
		t.Fatal("an AI-excluded memo was sent to the endpoint")
	}

	// Clearing the endpoint switches transcription off and drops the key.
	e.do("PUT", "/voice/settings", map[string]any{"baseUrl": "", "model": ""}, 200, &v)
	if v.Configured || v.HasKey {
		t.Fatalf("cleared = %+v", v)
	}
}
