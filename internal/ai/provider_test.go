package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProviderRequests(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		switch {
		case strings.HasSuffix(r.URL.Path, "/embeddings"):
			_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[1,0]}]}`))
		case strings.HasSuffix(r.URL.Path, "/api/embed"):
			_, _ = w.Write([]byte(`{"embeddings":[[1,0]]}`))
		case strings.Contains(r.URL.Path, "/api/chat"):
			_, _ = w.Write([]byte(`{"message":{"content":"ok"}}`))
		default:
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	ol := Ollama{BaseURL: srv.URL, Model: "llama", Client: srv.Client()}
	if _, err := ol.Complete(ctx, Completion{System: "sys", Messages: []Message{{Role: "user", Content: "hi"}}, JSON: true}); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/chat" {
		t.Fatalf("ollama path %s", gotPath)
	}
	if gotBody["stream"] != false || gotBody["format"] != "json" || gotBody["model"] != "llama" {
		t.Fatalf("ollama body %#v", gotBody)
	}
	if _, err := ol.Embed(ctx, "nomic", []string{"hi"}); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/embed" || gotBody["model"] != "nomic" {
		t.Fatalf("ollama embed %s %#v", gotPath, gotBody)
	}

	oa := OpenAI{BaseURL: srv.URL + "/v1", APIKey: "sk-test", Model: "gpt", Client: srv.Client()}
	if _, err := oa.Complete(ctx, Completion{System: "sys", Messages: []Message{{Role: "user", Content: "hi"}}, JSON: true, MaxTokens: 32}); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1/chat/completions" {
		t.Fatalf("openai path %s", gotPath)
	}
	if gotAuth != "Bearer sk-test" {
		t.Fatalf("openai auth %q", gotAuth)
	}
	if fmt, _ := gotBody["response_format"].(map[string]any); fmt["type"] != "json_object" {
		t.Fatalf("openai body %#v", gotBody)
	}
	msgs, _ := gotBody["messages"].([]any)
	if len(msgs) != 2 {
		t.Fatalf("openai messages %#v", gotBody["messages"])
	}
	if _, err := oa.Embed(ctx, "text-embedding-3-small", []string{"hi"}); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1/embeddings" || gotBody["model"] != "text-embedding-3-small" {
		t.Fatalf("openai embed %s %#v", gotPath, gotBody)
	}

	anth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("x-api-key") + "|" + r.Header.Get("anthropic-version")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}]}`))
	}))
	defer anth.Close()
	prev := anthropicEndpoint
	anthropicEndpoint = anth.URL
	t.Cleanup(func() { anthropicEndpoint = prev })
	an := Anthropic{APIKey: "sk-ant", Model: "claude", Client: anth.Client()}
	if _, err := an.Complete(ctx, Completion{System: "only excerpts", Messages: []Message{{Role: "user", Content: "q"}}, MaxTokens: 16}); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "sk-ant|2023-06-01" {
		t.Fatalf("anthropic headers %q", gotAuth)
	}
	if gotBody["system"] != "only excerpts" || gotBody["model"] != "claude" {
		t.Fatalf("anthropic body %#v", gotBody)
	}
	if _, err := an.Embed(ctx, "x", []string{"hi"}); err != ErrNoEmbeddings {
		t.Fatalf("embed err %v", err)
	}
}

func TestOpenAIReadsReasoningWhenContentIsEmpty(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "reasoning field",
			body: `{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":"","reasoning":"The user says ping."}}]}`,
			want: "The user says ping.",
		},
		{
			name: "reasoning_content",
			body: `{"choices":[{"message":{"content":null,"reasoning_content":"ok"}}]}`,
			want: "ok",
		},
		{
			name: "content parts win over reasoning",
			body: `{"choices":[{"message":{"content":[{"type":"text","text":"ok"}],"reasoning":"thinking"}}]}`,
			want: "ok",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			oa := OpenAI{BaseURL: srv.URL + "/v1", Model: "qwen", Client: srv.Client()}
			got, err := oa.Complete(context.Background(), Completion{Messages: []Message{{Role: "user", Content: "ping"}}, MaxTokens: 16})
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("got %q", got)
			}
		})
	}
}

func TestOpenAIRetriesWhenStructuredOutputFails(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		_, hasFormat := body["response_format"]
		if calls == 1 {
			if !hasFormat {
				t.Errorf("first call should request json_object")
			}
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":{"type":"structured_output_failed","message":"model did not return valid JSON: Expecting ',' delimiter"}}`))
			return
		}
		if hasFormat {
			t.Errorf("retry should not request json_object")
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"not json","reasoning_content":"{\"summary\":\"Annual exam.\",\"facts\":[]}"}}]}`))
	}))
	defer srv.Close()
	oa := OpenAI{BaseURL: srv.URL + "/v1", Model: "qwen4", Client: srv.Client()}
	got, err := oa.Complete(context.Background(), Completion{JSON: true, Messages: []Message{{Role: "user", Content: "summarize"}}, MaxTokens: 32})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || !strings.Contains(got, "Annual exam") {
		t.Fatalf("calls=%d got %q", calls, got)
	}
}

func TestBuildChatPromptOmitsUnretrievedText(t *testing.T) {
	prompt := BuildChatPrompt("what is the policy?", nil, []Excerpt{{
		DocumentID: "a", Title: "Policy", Text: "policy number ABC-123",
	}})
	if !strings.Contains(prompt.System, "ABC-123") {
		t.Fatal("missing excerpt")
	}
	if strings.Contains(prompt.System, "OTHER_DOC_CANARY") || strings.Contains(prompt.System, "SECRET_CANARY") {
		t.Fatal("prompt contains text that was not retrieved")
	}
	for _, m := range prompt.Messages {
		if strings.Contains(m.Content, "CANARY") {
			t.Fatal(m.Content)
		}
	}
}
