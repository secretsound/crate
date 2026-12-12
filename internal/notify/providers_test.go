package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type captured struct {
	mu   sync.Mutex
	reqs []capReq
}

type capReq struct {
	Method string
	Path   string
	Header http.Header
	Body   []byte
}

func (c *captured) add(r *http.Request, body []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reqs = append(c.reqs, capReq{Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone(), Body: body})
}

func (c *captured) last() capReq {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reqs[len(c.reqs)-1]
}

func (c *captured) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.reqs)
}

func TestProviderPayloadsAndHMAC(t *testing.T) {
	cap := &captured{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		cap.add(r, b)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	s := NewSender()
	s.Attempts = 1
	s.HTTP = srv.Client()
	s.TelegramAPI = srv.URL
	s.PushoverAPI = srv.URL
	msg := Message{
		Title: "Hello <world>", Body: "A bill arrived", Link: "https://crate.example/documents/1",
		Priority: "high", Event: "document.added",
		Data: &TemplateData{HasDocument: true, Document: DocView{ID: "1", Title: `Say "hi"`, Link: "https://crate.example/documents/1"}, Rule: RuleView{ID: "r", Name: "Bills"}},
	}
	ctx := context.Background()

	hook := &Destination{Provider: ProviderWebhook, Enabled: true, Config: map[string]any{
		"url": srv.URL + "/hook", "bodyTemplate": `{"title":"{{document.title}}"}`,
	}, Secrets: map[string]string{"hmacSecret": "topsecret"}}
	if err := s.Send(ctx, hook, msg); err != nil {
		t.Fatal(err)
	}
	got := cap.last()
	if string(got.Body) != `{"title":"Say \"hi\""}` {
		t.Fatalf("webhook body %s", got.Body)
	}
	if sig := got.Header.Get(SignatureHeader); sig != Sign([]byte("topsecret"), got.Body) {
		t.Fatalf("hmac %q", sig)
	}
	if got.Header.Get("X-Crate-Event") != "document.added" {
		t.Fatalf("event header %q", got.Header.Get("X-Crate-Event"))
	}

	cases := []struct {
		name string
		dest *Destination
		want func(capReq)
	}{
		{"ntfy", &Destination{Provider: ProviderNtfy, Config: map[string]any{"server": srv.URL, "topic": "crate", "tags": []any{"inbox"}}, Secrets: map[string]string{"token": "tok"}},
			func(r capReq) {
				var p map[string]any
				_ = json.Unmarshal(r.Body, &p)
				if p["topic"] != "crate" || p["title"] != msg.Title || p["priority"] != float64(4) {
					t.Fatalf("ntfy %#v", p)
				}
				if r.Header.Get("Authorization") != "Bearer tok" {
					t.Fatalf("ntfy auth %q", r.Header.Get("Authorization"))
				}
			}},
		{"gotify", &Destination{Provider: ProviderGotify, Config: map[string]any{"server": srv.URL}, Secrets: map[string]string{"token": "g"}},
			func(r capReq) {
				if r.Path != "/message" || r.Header.Get("X-Gotify-Key") != "g" {
					t.Fatalf("gotify %s %v", r.Path, r.Header)
				}
				var p map[string]any
				_ = json.Unmarshal(r.Body, &p)
				if p["priority"] != float64(8) || p["message"] == "" {
					t.Fatalf("gotify %#v", p)
				}
			}},
		{"pushover", &Destination{Provider: ProviderPushover, Secrets: map[string]string{"apiToken": "app", "userKey": "user"}},
			func(r capReq) {
				if r.Path != "/1/messages.json" {
					t.Fatalf("path %s", r.Path)
				}
				vals, _ := url.ParseQuery(string(r.Body))
				if vals.Get("token") != "app" || vals.Get("user") != "user" || vals.Get("priority") != "1" {
					t.Fatalf("pushover %v", vals)
				}
			}},
		{"discord", &Destination{Provider: ProviderDiscord, Secrets: map[string]string{"webhookUrl": srv.URL + "/discord"}},
			func(r capReq) {
				var p map[string]any
				_ = json.Unmarshal(r.Body, &p)
				embeds, _ := p["embeds"].([]any)
				if len(embeds) != 1 {
					t.Fatalf("discord %#v", p)
				}
			}},
		{"slack", &Destination{Provider: ProviderSlack, Secrets: map[string]string{"webhookUrl": srv.URL + "/slack"}},
			func(r capReq) {
				var p map[string]string
				_ = json.Unmarshal(r.Body, &p)
				if !strings.Contains(p["text"], "Hello &lt;world&gt;") {
					t.Fatalf("slack %q", p["text"])
				}
			}},
		{"telegram", &Destination{Provider: ProviderTelegram, Config: map[string]any{"chatId": "42"}, Secrets: map[string]string{"botToken": "BOT"}},
			func(r capReq) {
				if !strings.Contains(r.Path, "/botBOT/sendMessage") {
					t.Fatalf("path %s", r.Path)
				}
				var p map[string]any
				_ = json.Unmarshal(r.Body, &p)
				if p["chat_id"] != "42" || !strings.Contains(p["text"].(string), "Hello") {
					t.Fatalf("telegram %#v", p)
				}
			}},
		{"matrix", &Destination{Provider: ProviderMatrix, Config: map[string]any{"homeserver": srv.URL, "roomId": "!room:example"}, Secrets: map[string]string{"accessToken": "mx"}},
			func(r capReq) {
				if r.Method != http.MethodPut || !strings.Contains(r.Path, "/_matrix/client/v3/rooms/") {
					t.Fatalf("matrix %s %s", r.Method, r.Path)
				}
				if r.Header.Get("Authorization") != "Bearer mx" {
					t.Fatalf("matrix auth %q", r.Header.Get("Authorization"))
				}
			}},
		{"teams", &Destination{Provider: ProviderTeams, Secrets: map[string]string{"webhookUrl": srv.URL + "/teams"}},
			func(r capReq) {
				var p map[string]any
				_ = json.Unmarshal(r.Body, &p)
				if p["type"] != "message" {
					t.Fatalf("teams %#v", p)
				}
			}},
		{"homeassistant", &Destination{Provider: ProviderHomeAssistant, Config: map[string]any{"url": srv.URL, "service": "mobile_app"}, Secrets: map[string]string{"token": "ha"}},
			func(r capReq) {
				if r.Path != "/api/services/notify/mobile_app" || r.Header.Get("Authorization") != "Bearer ha" {
					t.Fatalf("ha %s %q", r.Path, r.Header.Get("Authorization"))
				}
			}},
		{"apprise", &Destination{Provider: ProviderApprise, Config: map[string]any{"url": srv.URL + "/notify"}, Secrets: map[string]string{"urls": "ntfy://crate"}},
			func(r capReq) {
				var p map[string]any
				_ = json.Unmarshal(r.Body, &p)
				if p["type"] != "warning" || p["urls"] != "ntfy://crate" {
					t.Fatalf("apprise %#v", p)
				}
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := s.Send(ctx, tc.dest, msg); err != nil {
				t.Fatal(err)
			}
			tc.want(cap.last())
		})
	}
}

func TestWebhookRetries(t *testing.T) {
	var n int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if n == 1 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	s := NewSender()
	s.HTTP = srv.Client()
	s.Attempts = 3
	s.Backoff = func(int) time.Duration { return 0 }
	d := &Destination{Provider: ProviderWebhook, Config: map[string]any{"url": srv.URL + "/hook"}}
	if err := s.Send(context.Background(), d, Message{Title: "Hi", Event: "test"}); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("attempts = %d, want 2", n)
	}
}

func TestSMTPPayload(t *testing.T) {
	s := NewSender()
	var raw []byte
	s.SendMail = func(_ context.Context, _ *Destination, from string, to []string, msg []byte) error {
		if from != "crate@example.com" || len(to) != 1 || to[0] != "ada@example.com" {
			t.Fatalf("envelope %s %v", from, to)
		}
		raw = msg
		return nil
	}
	d := &Destination{Provider: ProviderSMTP, Config: map[string]any{
		"host": "smtp.example.com", "from": "crate@example.com", "to": "ada@example.com",
	}}
	if err := s.Send(context.Background(), d, Message{Title: "Hello", Body: "There"}); err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "Subject:") || !strings.Contains(text, "Hello") || !strings.Contains(text, "There") {
		t.Fatalf("email:\n%s", text)
	}
}
