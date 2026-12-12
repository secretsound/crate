package webdav

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/ingest/credential"
	"github.com/crate-docs/crate/internal/ingest/ingesttest"
	"github.com/crate-docs/crate/internal/store"
)

func TestPutIngestsAndPropfindShowsInbox(t *testing.T) {
	env := ingesttest.New(t)
	ctx := context.Background()
	hash, err := auth.HashPassword("password123")
	if err != nil {
		t.Fatal(err)
	}
	admin := &store.User{Username: "ada", DisplayName: "Ada", PasswordHash: hash}
	if err := env.Store.CreateFirstAdmin(ctx, admin); err != nil {
		t.Fatal(err)
	}
	if _, err := credential.SetScanner(ctx, env.Store, "scanner", ptr("scanner-pass")); err != nil {
		t.Fatal(err)
	}
	h := New(env.Ingest, "/dav/inbox", 1<<20)
	authd := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		bearer := ""
		if !ok {
			bearer = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if bearer == r.Header.Get("Authorization") {
				bearer = ""
			}
		}
		u, err := credential.Authenticate(r.Context(), env.Store, user, pass, bearer)
		if err != nil || u == nil {
			w.Header().Set("WWW-Authenticate", `Basic realm="Crate"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		id := u.ID
		h.ServeHTTP(w, r.WithContext(WithOwner(r.Context(), &id)))
	})

	req := httptest.NewRequest(http.MethodPut, "/dav/inbox/scan.txt", strings.NewReader("hello from the scanner"))
	req.SetBasicAuth("scanner", "scanner-pass")
	rec := httptest.NewRecorder()
	authd.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("put status %d body %s", rec.Code, rec.Body.String())
	}
	docs := env.Docs(t)
	if len(docs) != 1 || docs[0].Source != "webdav" || docs[0].OriginalFilename != "scan.txt" || docs[0].OwnerID == nil || *docs[0].OwnerID != admin.ID {
		t.Fatalf("doc %+v", docs[0])
	}

	token, _, tokenHash := auth.NewAPIToken()
	if err := env.Store.CreateAPIToken(ctx, &store.APIToken{UserID: admin.ID, Name: "scanner", Prefix: token[:12]}, tokenHash); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodPut, "/dav/inbox/via-token.txt", bytes.NewReader([]byte("token upload")))
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	authd.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("token put %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPut, "/dav/inbox/nope.txt", strings.NewReader("no"))
	rec = httptest.NewRecorder()
	authd.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anon status %d", rec.Code)
	}

	body := `<?xml version="1.0"?><d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/></d:prop></d:propfind>`
	req = httptest.NewRequest("PROPFIND", "/dav/inbox/", strings.NewReader(body))
	req.Header.Set("Depth", "1")
	req.SetBasicAuth("scanner", "scanner-pass")
	rec = httptest.NewRecorder()
	authd.ServeHTTP(rec, req)
	if rec.Code != http.StatusMultiStatus || !strings.Contains(rec.Body.String(), "collection") {
		t.Fatalf("propfind %d %s", rec.Code, rec.Body.String())
	}
}

func ptr[T any](v T) *T { return &v }
