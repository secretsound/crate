package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
)

func TestMCPToolAuth(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "crate.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	user := &store.User{Username: "ada", DisplayName: "Ada", Role: store.RoleAdmin}
	if err := st.CreateUser(ctx, user); err != nil {
		t.Fatal(err)
	}
	doc := &store.Document{
		Title: "Old", OriginalFilename: "old.pdf", MimeType: "application/pdf",
		Checksum: "m1", Status: store.StatusReady, OriginalKey: "m1",
	}
	if err := st.CreateDocument(ctx, doc); err != nil {
		t.Fatal(err)
	}
	readTok, _, readHash := auth.NewAPIToken()
	writeTok, _, writeHash := auth.NewAPIToken()
	if err := st.CreateAPIToken(ctx, &store.APIToken{UserID: user.ID, Name: "read", Prefix: readTok[:12], Scope: "read"}, readHash); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateAPIToken(ctx, &store.APIToken{UserID: user.ID, Name: "write", Prefix: writeTok[:12], Scope: "write"}, writeHash); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(Handler(Deps{Store: st}))
	defer srv.Close()
	call := func(token, name string, args any) (int, string) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": name, "arguments": args},
		})
		req, _ := http.NewRequest(http.MethodPost, srv.URL, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}

	if status, body := call("", "list_tags", map[string]any{}); status != http.StatusUnauthorized {
		t.Fatalf("no token: %d %s", status, body)
	}
	status, body := call(readTok, "update_metadata", map[string]any{"documentId": doc.ID, "title": "Nope"})
	if status != http.StatusOK || !strings.Contains(body, "write scope required") {
		t.Fatalf("read token update: %d %s", status, body)
	}
	if !strings.Contains(body, `"isError":true`) && !strings.Contains(body, `"isError": true`) {
		t.Fatalf("expected tool error: %s", body)
	}
	got, err := st.GetDocument(ctx, doc.ID)
	if err != nil || got.Title != "Old" {
		t.Fatalf("title changed: %+v %v", got, err)
	}

	status, body = call(writeTok, "update_metadata", map[string]any{"documentId": doc.ID, "title": "New title"})
	if status != http.StatusOK || strings.Contains(body, "write scope required") || strings.Contains(body, `"isError":true`) {
		t.Fatalf("write token update: %d %s", status, body)
	}
	got, err = st.GetDocument(ctx, doc.ID)
	if err != nil || got.Title != "New title" {
		t.Fatalf("title = %+v %v body %s", got, err, body)
	}

	status, body = call(readTok, "list_tags", map[string]any{})
	if status != http.StatusOK || strings.Contains(body, `"isError":true`) {
		t.Fatalf("list_tags: %d %s", status, body)
	}
}

func TestMCPUploadMetadata(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, "sqlite://"+filepath.Join(dir, "crate.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	user := &store.User{Username: "ada", DisplayName: "Ada", Role: store.RoleAdmin}
	if err := st.CreateUser(ctx, user); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreatePerson(ctx, &store.Person{Name: "Nova"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTag(ctx, "Tax", "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateFolder(ctx, "Taxes", nil); err != nil {
		t.Fatal(err)
	}
	writeTok, _, writeHash := auth.NewAPIToken()
	if err := st.CreateAPIToken(ctx, &store.APIToken{UserID: user.ID, Name: "write", Prefix: writeTok[:12], Scope: "write"}, writeHash); err != nil {
		t.Fatal(err)
	}
	files, err := storage.NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ing := ingest.New(st, files, jobs.New(st, log, 1), events.NewBroker(), log, filepath.Join(dir, "tmp"))
	srv := httptest.NewServer(Handler(Deps{Store: st, Ingest: ing, Log: log}))
	defer srv.Close()
	call := func(args any) string {
		t.Helper()
		body, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": "upload_document", "arguments": args},
		})
		req, _ := http.NewRequest(http.MethodPost, srv.URL, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", "Bearer "+writeTok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d %s", resp.StatusCode, raw)
		}
		return string(raw)
	}
	bad := call(map[string]any{
		"filename": "note.txt", "contentBase64": base64.StdEncoding.EncodeToString([]byte("hello")),
		"entities": []string{"Nobody"},
	})
	if !strings.Contains(bad, "unknown entity") {
		t.Fatalf("unknown entity: %s", bad)
	}
	ok := call(map[string]any{
		"filename": "note.txt", "contentBase64": base64.StdEncoding.EncodeToString([]byte("hello nova")),
		"title": "Nova note", "folder": "taxes", "tags": []string{"tax"}, "entities": []string{"Nova"},
		"documentDate": "2026-02-02", "notes": "filed",
	})
	if strings.Contains(ok, `"isError":true`) || !strings.Contains(ok, "Nova note") {
		t.Fatalf("upload: %s", ok)
	}
	docs, _, total, err := st.ListDocuments(ctx, store.DocumentFilter{})
	if err != nil || total != 1 || docs[0].Title != "Nova note" || docs[0].FolderID == nil || len(docs[0].TagIDs) != 1 || len(docs[0].EntityIDs) != 1 {
		t.Fatalf("stored %+v total %d err %v", docs, total, err)
	}
	if docs[0].DocumentDate == nil || *docs[0].DocumentDate != "2026-02-02" || docs[0].Notes != "filed" {
		t.Fatalf("metadata %+v", docs[0])
	}
}
