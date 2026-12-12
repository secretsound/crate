package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/store"
)

func TestVoiceConfigValidate(t *testing.T) {
	ok := VoiceConfig{BaseURL: " http://localhost:8000/v1/ ", Model: " whisper-1 ", Language: " DE "}
	if err := ok.Validate(); err != nil || ok.Language != "de" || ok.Model != "whisper-1" || !ok.Configured() {
		t.Fatalf("ok = %+v, %v", ok, err)
	}
	if got := ok.Endpoint(); got != "http://localhost:8000/v1/audio/transcriptions" {
		t.Fatalf("endpoint = %q", got)
	}
	empty := VoiceConfig{}
	if err := empty.Validate(); err != nil || empty.Configured() {
		t.Fatalf("an empty config switches transcription off: %v", err)
	}
	for _, bad := range []VoiceConfig{
		{BaseURL: "ftp://x", Model: "m"},
		{BaseURL: "http://x/v1"},
		{BaseURL: "http://x/v1", Model: "m", Language: "english"},
		{Model: "m"},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("%+v should be rejected", bad)
		}
	}
}

func TestIsAudioAndKind(t *testing.T) {
	for _, m := range []string{"audio/mpeg", "audio/mp4", "audio/wav", "audio/ogg"} {
		if !IsAudioMIME(m) || kindOf(m) != kindAudio {
			t.Errorf("%s should be a voice memo", m)
		}
	}
	if IsAudioMIME("video/mp4") || kindOf("application/pdf") == kindAudio {
		t.Error("only audio/* is a voice memo")
	}
}

func audioFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "memo.m4a")
	if err := os.WriteFile(p, []byte("not really audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTranscribeContract(t *testing.T) {
	var gotPath, gotAuth, gotModel, gotLang, gotFmt, gotName string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		gotModel, gotLang, gotFmt = r.FormValue("model"), r.FormValue("language"), r.FormValue("response_format")
		if _, h, err := r.FormFile("file"); err == nil {
			gotName = h.Filename
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"text": " hello there "})
	}))
	defer srv.Close()

	cfg := VoiceConfig{BaseURL: srv.URL + "/v1", Model: "whisper-1", Language: "de-AT"}
	text, err := Transcribe(context.Background(), nil, cfg, "key", audioFile(t))
	if err != nil || text != "hello there" {
		t.Fatalf("text=%q err=%v", text, err)
	}
	if gotPath != "/v1/audio/transcriptions" || gotAuth != "Bearer key" || gotModel != "whisper-1" || gotLang != "de" || gotFmt != "json" || gotName != "memo.m4a" {
		t.Fatalf("request: %s %q %q %q %q %q", gotPath, gotAuth, gotModel, gotLang, gotFmt, gotName)
	}
}

func TestTranscribeErrors(t *testing.T) {
	status, body := 200, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	cfg := VoiceConfig{BaseURL: srv.URL, Model: "m"}
	path := audioFile(t)

	status, body = 401, `{"error":{"message":"bad key"}}`
	if _, err := Transcribe(context.Background(), nil, cfg, "", path); err == nil || !strings.Contains(err.Error(), "bad key") {
		t.Fatalf("err = %v", err)
	}
	status, body = 200, `{"nope":1}`
	if text, err := Transcribe(context.Background(), nil, cfg, "", path); err != nil || text != "" {
		t.Fatalf("a reply without text means no speech: %q %v", text, err)
	}
	status, body = 200, "plain transcript"
	if text, err := Transcribe(context.Background(), nil, cfg, "", path); err != nil || text != "plain transcript" {
		t.Fatalf("plain text reply: %q %v", text, err)
	}
	status, body = 200, "{broken"
	if _, err := Transcribe(context.Background(), nil, cfg, "", path); err == nil {
		t.Fatal("broken JSON must be an error")
	}
}

func TestTranscribeMemoSkipsAndNeverFails(t *testing.T) {
	ctx := context.Background()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(map[string]string{"text": "Pick up the parcel at four."})
	}))
	defer srv.Close()

	p := routingProcessor(t, nil)
	var logs []string
	plog := func(level, stage, msg string) { logs = append(logs, level+": "+msg) }
	doc := &store.Document{}
	src := audioFile(t)

	run := func() conversion {
		logs = nil
		c := conversion{kind: kindAudio}
		p.transcribeMemo(ctx, p.log, doc, src, t.TempDir(), plog, &c)
		return c
	}

	// Not configured: nothing sent, the log says what to do.
	if c := run(); c.text != "" || c.pdf != "" || len(logs) != 1 || !strings.Contains(logs[0], "not set up") {
		t.Fatalf("unconfigured: %+v %v", c, logs)
	}

	raw, _ := json.Marshal(VoiceConfig{BaseURL: srv.URL, Model: "whisper-1"})
	if err := p.store.PatchSettings(ctx, map[string]json.RawMessage{SettingVoice: raw}); err != nil {
		t.Fatal(err)
	}
	c := run()
	if c.text != "Pick up the parcel at four." || c.pdf == "" {
		t.Fatalf("configured: %+v %v", c, logs)
	}
	if fi, err := os.Stat(c.pdf); err != nil || fi.Size() == 0 {
		t.Fatalf("transcript PDF missing: %v", err)
	}

	doc.ExcludeFromAI = true
	before := calls
	if c := run(); c.text != "" || calls != before || !strings.Contains(logs[0], "excluded from AI") {
		t.Fatalf("excluded: %+v calls=%d %v", c, calls, logs)
	}
	doc.ExcludeFromAI = false

	// Local-only refusal is reported and nothing is sent.
	p.SetOCRBackends(OCRBackends{AllowRemote: func(context.Context, string) error { return errors.New("local-only mode is on") }})
	before = calls
	if c := run(); c.text != "" || calls != before || !strings.Contains(logs[0], "local-only") {
		t.Fatalf("local-only: %+v calls=%d %v", c, calls, logs)
	}

	// An endpoint failure keeps the memo and does not return an error.
	p.SetOCRBackends(OCRBackends{})
	srv.Close()
	if c := run(); c.text != "" || len(logs) != 1 || !strings.Contains(logs[0], "transcription failed") {
		t.Fatalf("failure: %+v %v", c, logs)
	}
}
