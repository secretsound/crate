package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var visionCompletion = Completion{
	System:   "sys",
	Messages: []Message{{Role: "user", Content: "read this"}},
	Images:   []Image{{MIME: "image/png", Data: []byte("PNGDATA")}},
}

func captureServer(t *testing.T, reply string) (*httptest.Server, *map[string]any) {
	t.Helper()
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &got); err != nil {
			t.Errorf("body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

func TestOpenAIVisionRequest(t *testing.T) {
	srv, got := captureServer(t, `{"choices":[{"message":{"content":"hello text"}}]}`)
	out, err := OpenAI{BaseURL: srv.URL, Model: "gpt-vision"}.Complete(context.Background(), visionCompletion)
	if err != nil || out != "hello text" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	msgs := (*got)["messages"].([]any)
	if len(msgs) != 2 || msgs[0].(map[string]any)["content"] != "sys" {
		t.Fatalf("messages = %v", msgs)
	}
	parts := msgs[1].(map[string]any)["content"].([]any)
	if len(parts) != 2 || parts[0].(map[string]any)["text"] != "read this" {
		t.Fatalf("parts = %v", parts)
	}
	url := parts[1].(map[string]any)["image_url"].(map[string]any)["url"].(string)
	if want := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("PNGDATA")); url != want {
		t.Fatalf("url = %q", url)
	}
}

func TestOllamaVisionRequest(t *testing.T) {
	srv, got := captureServer(t, `{"message":{"content":"ollama text"}}`)
	out, err := Ollama{BaseURL: srv.URL, Model: "llava"}.Complete(context.Background(), visionCompletion)
	if err != nil || out != "ollama text" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	msgs := (*got)["messages"].([]any)
	user := msgs[len(msgs)-1].(map[string]any)
	imgs := user["images"].([]any)
	if len(imgs) != 1 || imgs[0] != base64.StdEncoding.EncodeToString([]byte("PNGDATA")) {
		t.Fatalf("images = %v", imgs)
	}
}

func TestAnthropicVisionRequest(t *testing.T) {
	srv, got := captureServer(t, `{"content":[{"type":"text","text":"claude text"}]}`)
	old := anthropicEndpoint
	anthropicEndpoint = srv.URL
	t.Cleanup(func() { anthropicEndpoint = old })
	out, err := Anthropic{APIKey: "k", Model: "claude"}.Complete(context.Background(), visionCompletion)
	if err != nil || out != "claude text" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	user := (*got)["messages"].([]any)[0].(map[string]any)
	blocks := user["content"].([]any)
	img := blocks[0].(map[string]any)
	src := img["source"].(map[string]any)
	if img["type"] != "image" || src["media_type"] != "image/png" || src["data"] != base64.StdEncoding.EncodeToString([]byte("PNGDATA")) {
		t.Fatalf("image block = %v", img)
	}
	if blocks[1].(map[string]any)["text"] != "read this" {
		t.Fatalf("blocks = %v", blocks)
	}
}

func TestServiceVisionOCRRespectsSwitches(t *testing.T) {
	svc := newSvc(t)
	fake := &fakeLLM{reply: "  page text \n"}
	svc.testLLM = fake
	ctx := context.Background()

	// AI disabled: refused, nothing sent.
	if err := svc.VisionReady(ctx); err == nil {
		t.Fatal("vision must be refused while AI is off")
	}
	if _, err := svc.VisionOCR(ctx, []byte("x"), "image/jpeg", "eng"); err == nil || fake.calls != 0 {
		t.Fatalf("err = %v, calls = %d", err, fake.calls)
	}

	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.Language = Role{Provider: "ollama", Model: "fake-llm"}
	if err := svc.SaveConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if err := svc.VisionReady(ctx); err != nil {
		t.Fatal(err)
	}
	text, err := svc.VisionOCR(ctx, []byte("x"), "image/jpeg", "eng+deu")
	if err != nil || text != "page text" {
		t.Fatalf("text=%q err=%v", text, err)
	}
	if len(fake.last.Images) != 1 || !strings.Contains(fake.last.Messages[0].Content, "eng, deu") {
		t.Fatalf("completion = %+v", fake.last)
	}

	cfg.LocalOnly = true
	if err := svc.SaveConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if err := svc.AllowRemote(ctx, "https://ocr.example.com/x"); err == nil {
		t.Fatal("local-only must refuse a public OCR endpoint")
	}
	if err := svc.AllowRemote(ctx, "http://127.0.0.1:9000/x"); err != nil {
		t.Fatalf("local endpoint should be allowed: %v", err)
	}
}
