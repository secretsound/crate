package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/crate-docs/crate/internal/automation"
	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/notify"
	"github.com/crate-docs/crate/internal/pipeline"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
)

func newAutomationEnv(t *testing.T) *testEnv {
	t.Helper()
	dataDir := t.TempDir()
	st := openStore(t, "sqlite")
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
	proc := pipeline.New(st, files, broker, tools, log, pipeline.Options{TmpDir: filepath.Join(dataDir, "tmp")})
	queue.Register(pipeline.JobType, proc.Handle)
	box, err := secrets.New(bytes.Repeat([]byte{4}, 32))
	if err != nil {
		t.Fatal(err)
	}
	n := notify.New(st, box, broker, log)
	eng := automation.New(st, queue, broker, n, log)
	eng.Register(queue)
	ing := ingest.New(st, files, queue, broker, log, filepath.Join(dataDir, "tmp"))
	web := fstest.MapFS{"index.html": {Data: []byte("<html><body>app</body></html>")}}
	s := New(Deps{
		Config: cfg, Store: st, Storage: files, Broker: broker, Queue: queue, Ingest: ing,
		Tools: tools, Log: log, Version: "test", Web: web, Automation: eng, Notify: n,
	})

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

func TestAutomationAPI(t *testing.T) {
	e := newAutomationEnv(t)
	e.do("GET", "/automations", nil, 401, nil)

	e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret", "displayName": "Ada"}, 201, nil)

	var meta struct {
		Triggers []string `json:"triggers"`
		Actions  []struct {
			Type string `json:"type"`
		} `json:"actions"`
	}
	e.do("GET", "/automations/meta", nil, 200, &meta)
	if len(meta.Triggers) < 5 || len(meta.Actions) < 5 {
		t.Fatalf("meta = %+v", meta)
	}
	var templates struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	e.do("GET", "/automations/templates", nil, 200, &templates)
	found := false
	for _, tpl := range templates.Items {
		if tpl.ID == "expiry-reminder" {
			found = true
		}
	}
	if !found {
		t.Fatalf("templates = %+v", templates.Items)
	}

	e.do("POST", "/automations", map[string]any{"name": "Nope", "trigger": map[string]any{"type": "document.added"}, "actions": []any{}}, 400, nil)

	var created struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
		Trigger struct {
			Type    string   `json:"type"`
			Sources []string `json:"sources"`
		} `json:"trigger"`
	}
	e.do("POST", "/automations", map[string]any{
		"name": "Tag invoices", "description": "from email", "enabled": true,
		"trigger":    map[string]any{"type": "document.added", "sources": []string{"email"}},
		"conditions": map[string]any{"op": "and", "items": []any{map[string]any{"field": "filename", "operator": "contains", "value": "invoice"}}},
		"actions":    []any{map[string]any{"type": "addNote", "params": map[string]any{"template": "Filed {{document.title}}"}}},
	}, 201, &created)
	if created.ID == "" || created.Name != "Tag invoices" || !created.Enabled || created.Trigger.Sources[0] != "email" {
		t.Fatalf("created = %+v", created)
	}

	var list struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	e.do("GET", "/automations", nil, 200, &list)
	if len(list.Items) != 1 || list.Items[0].ID != created.ID {
		t.Fatalf("list = %+v", list.Items)
	}

	e.do("PUT", "/automations/"+created.ID, map[string]any{
		"name": "Tag invoices renamed", "enabled": true,
		"trigger":    map[string]any{"type": "document.added", "sources": []string{"email"}},
		"conditions": map[string]any{"op": "and", "items": []any{map[string]any{"field": "filename", "operator": "contains", "value": "invoice"}}},
		"actions":    []any{map[string]any{"type": "addNote", "params": map[string]any{"template": "Filed {{document.title}}"}}},
	}, 200, nil)
	e.do("PATCH", "/automations/"+created.ID, map[string]any{"enabled": false}, 200, &created)
	if created.Enabled {
		t.Fatal("expected disabled")
	}
	e.do("PATCH", "/automations/"+created.ID, map[string]any{"enabled": true}, 200, nil)

	var got store.Document
	doc := &store.Document{Title: "Invoice", OriginalFilename: "invoice-june.pdf", MimeType: "application/pdf", Size: 100, Checksum: "abc", Status: store.StatusReady, OriginalKey: "k", Source: "email"}
	if err := e.store.CreateDocument(context.Background(), doc); err != nil {
		t.Fatal(err)
	}
	var dry struct {
		Matched bool   `json:"matched"`
		Status  string `json:"status"`
		Actions []struct {
			Type    string `json:"type"`
			Summary string `json:"summary"`
		} `json:"actions"`
	}
	e.do("POST", "/automations/"+created.ID+"/test", map[string]string{"documentId": doc.ID}, 200, &dry)
	if !dry.Matched || dry.Status != "success" || len(dry.Actions) != 1 {
		t.Fatalf("dry run = %+v", dry)
	}
	e.do("GET", "/documents/"+doc.ID, nil, 200, &got)
	if got.Notes != "" {
		t.Fatalf("dry run wrote notes %q", got.Notes)
	}

	e.do("POST", "/automations/"+created.ID+"/run", nil, 202, nil)
	deadline := time.Now().Add(5 * time.Second)
	var runs struct {
		Items []struct {
			Status string `json:"status"`
		} `json:"items"`
	}
	for {
		e.do("GET", "/automations/"+created.ID+"/runs", nil, 200, &runs)
		if len(runs.Items) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("manual run did not record history")
		}
		time.Sleep(30 * time.Millisecond)
	}
	if runs.Items[0].Status != "success" {
		t.Fatalf("run status %s", runs.Items[0].Status)
	}
	e.do("GET", "/documents/"+doc.ID, nil, 200, &got)
	if !strings.Contains(got.Notes, "Filed Invoice") {
		t.Fatalf("notes = %q", got.Notes)
	}

	// Destination secrets stay encrypted and a test send is signed.
	var body []byte
	var sig string
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		sig = r.Header.Get(notify.SignatureHeader)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer hook.Close()
	secret := "topsecret"
	var dest struct {
		ID           string   `json:"id"`
		SecretFields []string `json:"secretFields"`
		Config       struct {
			URL string `json:"url"`
		} `json:"config"`
	}
	resp := e.do("POST", "/notification-destinations", map[string]any{
		"name": "Hook", "provider": "webhook",
		"config":  map[string]any{"url": hook.URL + "/hook"},
		"secrets": map[string]any{"hmacSecret": secret},
	}, 201, &dest)
	raw, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(raw), secret) {
		t.Fatalf("response leaked secret: %s", raw)
	}
	if len(dest.SecretFields) != 1 || dest.SecretFields[0] != "hmacSecret" {
		t.Fatalf("secretFields = %v", dest.SecretFields)
	}
	var testRes struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	e.do("POST", "/notification-destinations/"+dest.ID+"/test", nil, 200, &testRes)
	if !testRes.OK {
		t.Fatalf("test send: %+v", testRes)
	}
	if !bytes.Contains(body, []byte("Test notification from Crate")) {
		t.Fatalf("payload %s", body)
	}
	if sig != notify.Sign([]byte(secret), body) {
		t.Fatalf("signature %q", sig)
	}

	var prefs struct {
		Push       bool `json:"push"`
		Email      bool `json:"email"`
		QuietHours struct {
			Enabled bool   `json:"enabled"`
			Start   string `json:"start"`
		} `json:"quietHours"`
		PushDevices int `json:"pushDevices"`
	}
	e.do("GET", "/me/notification-preferences", nil, 200, &prefs)
	if !prefs.Push {
		t.Fatal("push should default on")
	}
	e.do("PUT", "/me/notification-preferences", map[string]any{
		"push": false, "email": true,
		"quietHours": map[string]any{"enabled": true, "start": "22:00", "end": "07:00", "timezone": "UTC"},
	}, 200, &prefs)
	if prefs.Push || !prefs.QuietHours.Enabled || prefs.QuietHours.Start != "22:00" {
		t.Fatalf("prefs = %+v", prefs)
	}
	e.do("PUT", "/me/notification-preferences", map[string]any{
		"push": true, "quietHours": map[string]any{"enabled": true, "start": "nope", "end": "07:00"},
	}, 400, nil)

	e.do("POST", "/notifications/test", nil, 200, &testRes)
	if !testRes.OK {
		t.Fatalf("in-app test: %+v", testRes)
	}
	var notes struct {
		Items []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"items"`
		UnreadCount int `json:"unreadCount"`
	}
	e.do("GET", "/notifications", nil, 200, &notes)
	if notes.UnreadCount < 1 || len(notes.Items) < 1 {
		t.Fatalf("notifications = %+v", notes)
	}
	e.do("PATCH", "/notifications", map[string]any{"all": true}, 204, nil)
	e.do("GET", "/notifications?unread=true", nil, 200, &notes)
	if notes.UnreadCount != 0 {
		t.Fatalf("unread = %d", notes.UnreadCount)
	}

	var vapid struct {
		PublicKey string `json:"publicKey"`
	}
	e.do("GET", "/push/vapid-public-key", nil, 200, &vapid)
	if vapid.PublicKey == "" {
		t.Fatal("missing vapid key")
	}
	p256 := base64.RawURLEncoding.EncodeToString(append([]byte{4}, bytes.Repeat([]byte{1}, 64)...))
	auth := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{2}, 16))
	e.do("POST", "/push/subscriptions", map[string]any{
		"endpoint": "https://push.example/sub/1",
		"keys":     map[string]string{"p256dh": p256, "auth": auth},
	}, 201, nil)
	e.do("GET", "/me/notification-preferences", nil, 200, &prefs)
	if prefs.PushDevices != 1 {
		t.Fatalf("push devices = %d", prefs.PushDevices)
	}
	e.do("DELETE", "/push/subscriptions?endpoint="+url.QueryEscape("https://push.example/sub/1"), nil, 204, nil)

	e.do("DELETE", "/automations/"+created.ID, nil, 204, nil)
	e.do("GET", "/automations/"+created.ID, nil, 404, nil)
	e.do("DELETE", "/notification-destinations/"+dest.ID, nil, 204, nil)

	e.do("POST", "/users", map[string]string{"username": "bob", "password": "bobspassword", "role": "member"}, 201, nil)
	e.do("POST", "/auth/login", map[string]string{"username": "bob", "password": "bobspassword"}, 200, nil)
	e.do("GET", "/automations", nil, 403, nil)
	e.do("GET", "/notifications", nil, 200, &notes)
}
