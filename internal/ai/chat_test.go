package ai

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/store"
)

func TestChatUsesOnlyRetrievedChunks(t *testing.T) {
	var chatBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		switch {
		case strings.HasSuffix(r.URL.Path, "/api/embed"):
			_, _ = w.Write([]byte(`{"embeddings":[[1,0]]}`))
		case strings.HasSuffix(r.URL.Path, "/api/chat"):
			chatBody = string(raw)
			if strings.Contains(chatBody, "OTHER_DOC_CANARY") || strings.Contains(chatBody, "SECRET_CANARY") {
				t.Errorf("provider prompt leaked non-retrieved text: %s", chatBody)
			}
			if !strings.Contains(chatBody, "ABC-123") {
				t.Errorf("provider prompt missing retrieved excerpt: %s", chatBody)
			}
			_, _ = w.Write([]byte(`{"message":{"content":"The policy number is ABC-123."}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	st := openStore(t)
	box, err := secrets.New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	user := &store.User{Username: "ada", DisplayName: "Ada", Role: store.RoleAdmin}
	if err := st.CreateUser(ctx, user); err != nil {
		t.Fatal(err)
	}
	mk := func(title, key, text string, vec []float32, exclude bool) *store.Document {
		t.Helper()
		d := &store.Document{
			Title: title, OriginalFilename: title + ".pdf", MimeType: "application/pdf",
			Checksum: key, Status: store.StatusReady, OriginalKey: key,
		}
		if err := st.CreateDocument(ctx, d); err != nil {
			t.Fatal(err)
		}
		if exclude {
			v := true
			if err := st.UpdateDocument(ctx, d.ID, store.DocumentPatch{ExcludeFromAI: store.Optional[bool]{Set: true, Value: &v}}); err != nil {
				t.Fatal(err)
			}
		}
		if err := st.ReplaceChunks(ctx, d.ID, []store.ChunkRow{{
			Content: text, Embedding: Encode(vec), Literal: Literal(vec), Dims: len(vec), Model: "m",
		}}); err != nil {
			t.Fatal(err)
		}
		return d
	}
	policy := mk("Policy", "k-policy", "policy number ABC-123", []float32{1, 0}, false)
	mk("Other", "k-other", "OTHER_DOC_CANARY", []float32{0, 1}, false)
	mk("Secret", "k-secret", "SECRET_CANARY", []float32{1, 0}, true)

	svc := New(st, box, nil)
	if err := svc.SaveConfig(ctx, Config{
		Enabled:   true,
		Embedding: Role{Provider: "ollama", BaseURL: srv.URL, Model: "m"},
		Language:  Role{Provider: "ollama", BaseURL: srv.URL, Model: "m"},
	}); err != nil {
		t.Fatal(err)
	}
	res, err := svc.Chat(ctx, user.ID, "", "what is the policy number?")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Answer, "ABC-123") {
		t.Fatalf("answer %q", res.Answer)
	}
	if strings.Contains(res.Answer, "CANARY") {
		t.Fatalf("answer leaked %q", res.Answer)
	}
	if len(res.Citations) != 1 || res.Citations[0].DocumentID != policy.ID {
		t.Fatalf("citations %#v", res.Citations)
	}
	if chatBody == "" {
		t.Fatal("chat request was not sent")
	}
}
