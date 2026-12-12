package api

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/pipeline"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/sso"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
)

// testPDF builds a minimal single-page PDF containing text.
func testPDF(text string) []byte {
	content := fmt.Sprintf("BT /F1 24 Tf 72 720 Td (%s) Tj ET", text)
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

func testPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 200, 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

type testEnv struct {
	t      *testing.T
	srv    *httptest.Server
	client *http.Client
	store  *store.Store
	base   string
}

func openStore(t *testing.T, kind string) *store.Store {
	ctx := context.Background()
	var url string
	switch kind {
	case "sqlite":
		url = "sqlite://" + filepath.Join(t.TempDir(), "crate.db")
	case "postgres":
		url = pgSchemaURL(t, os.Getenv("CRATE_TEST_POSTGRES_URL"))
	}
	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func pgSchemaURL(t *testing.T, base string) string {
	schema := fmt.Sprintf("api_%d", time.Now().UnixNano())
	db, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if db, err := sql.Open("pgx", base); err == nil {
			_, _ = db.Exec("DROP SCHEMA " + schema + " CASCADE")
			db.Close()
		}
	})
	u, _ := url.Parse(base)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

func newTestEnv(t *testing.T, kind string) *testEnv {
	t.Helper()
	return newTestEnvCfg(t, kind, nil)
}

// newTestEnvCfg is newTestEnv with a hook that adjusts the configuration
// (BasePath, OIDC settings-as-code, ...) before the server is built.
func newTestEnvCfg(t *testing.T, kind string, mod func(*config.Config)) *testEnv {
	t.Helper()
	dataDir := t.TempDir()
	st := openStore(t, kind)
	files, err := storage.NewLocal(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if testing.Verbose() {
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	cfg := config.Default()
	cfg.DataDir = dataDir
	if mod != nil {
		mod(&cfg)
	}
	box, err := secrets.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	broker := events.NewBroker()
	tools := pipeline.DetectTools()
	tools.OCRmyPDF = "" // keep tests fast and deterministic
	queue := jobs.New(st, log, 2)
	proc := pipeline.New(st, files, broker, tools, log, pipeline.Options{TmpDir: t.TempDir()})
	queue.Register(pipeline.JobType, proc.Handle)
	queue.OnFailure(proc.HandleFailure)
	ing := ingest.New(st, files, queue, broker, log, filepath.Join(dataDir, "tmp"))

	web := fstest.MapFS{
		"index.html":           {Data: []byte("<html><head></head><body>app</body></html>")},
		"assets/app-1.js":      {Data: []byte("console.log(1)")},
		"manifest.webmanifest": {Data: []byte("{}")},
	}
	s := New(Deps{Config: cfg, Store: st, Storage: files, Broker: broker, Queue: queue, Ingest: ing, Tools: tools, Log: log, Version: "test", Web: web, SSO: sso.New(st, box, cfg)})
	s.heartbeat = 50 * time.Millisecond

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

type reqOpt func(*http.Request)

func noCSRF(r *http.Request) { r.Header.Del("X-Requested-With") }

func bearer(tok string) reqOpt {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }
}

func withHeader(k, v string) reqOpt { return func(r *http.Request) { r.Header.Set(k, v) } }

// do performs a request and decodes a JSON response into out (if non-nil),
// failing the test when the status differs from want.
func (e *testEnv) do(method, path string, body any, want int, out any, opts ...reqOpt) *http.Response {
	e.t.Helper()
	var rd io.Reader
	ctype := ""
	switch b := body.(type) {
	case nil:
	case *multipartBody:
		rd, ctype = &b.buf, b.ctype
	default:
		raw, _ := json.Marshal(b)
		rd, ctype = bytes.NewReader(raw), "application/json"
	}
	req, _ := http.NewRequest(method, e.base+path, rd)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	req.Header.Set("X-Requested-With", "crate")
	for _, o := range opts {
		o(req)
	}
	client := e.client
	if req.Header.Get("Authorization") != "" {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != want {
		e.t.Fatalf("%s %s: status %d, want %d: %s", method, path, resp.StatusCode, want, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			e.t.Fatalf("%s %s: decode %q: %v", method, path, data, err)
		}
	}
	resp.Body = io.NopCloser(bytes.NewReader(data))
	return resp
}

type multipartBody struct {
	buf   bytes.Buffer
	ctype string
}

// upload builds a multipart body; fields are written after files on
// purpose, to check the server does not depend on field order.
func newUpload(files map[string][]byte, fields map[string]string) *multipartBody {
	m := &multipartBody{}
	w := multipart.NewWriter(&m.buf)
	for name, data := range files {
		fw, _ := w.CreateFormFile("file", name)
		fw.Write(data)
	}
	for k, v := range fields {
		w.WriteField(k, v)
	}
	w.Close()
	m.ctype = w.FormDataContentType()
	return m
}

type errResp struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type docList struct {
	Items      []store.Document `json:"items"`
	NextCursor *string          `json:"nextCursor"`
	Total      int              `json:"total"`
}

func (e *testEnv) waitReady(id string) store.Document {
	e.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		var d store.Document
		e.do("GET", "/documents/"+id, nil, 200, &d)
		switch d.Status {
		case store.StatusReady:
			return d
		case store.StatusFailed:
			e.t.Fatalf("document %s failed: %v", id, *d.Error)
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.t.Fatalf("document %s not ready in time", id)
	return store.Document{}
}

func TestAPISmoke(t *testing.T) {
	kinds := []string{"sqlite"}
	if os.Getenv("CRATE_TEST_POSTGRES_URL") != "" {
		kinds = append(kinds, "postgres")
	}
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) { apiSmoke(t, newTestEnv(t, kind)) })
	}
}

func apiSmoke(t *testing.T, e *testEnv) {
	// --- setup & auth ---
	var status struct {
		NeedsSetup bool   `json:"needsSetup"`
		Version    string `json:"version"`
	}
	e.do("GET", "/setup/status", nil, 200, &status)
	if !status.NeedsSetup || status.Version != "test" {
		t.Fatalf("setup status = %+v", status)
	}
	var er errResp
	e.do("GET", "/documents", nil, 401, &er)
	if er.Error.Code != "unauthorized" {
		t.Fatalf("error body = %+v", er)
	}
	e.do("POST", "/setup", map[string]string{"username": "admin", "password": "short"}, 400, nil)

	var admin store.User
	resp := e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret", "displayName": "Ada"}, 201, &admin)
	if admin.Role != store.RoleAdmin || admin.DisplayName != "Ada" || admin.ID == "" {
		t.Fatalf("admin = %+v", admin)
	}
	cookie := resp.Header.Get("Set-Cookie")
	if !strings.Contains(cookie, "crate_session=") || !strings.Contains(cookie, "HttpOnly") || !strings.Contains(cookie, "SameSite=Lax") {
		t.Fatalf("cookie = %q", cookie)
	}
	e.do("POST", "/setup", map[string]string{"username": "eve", "password": "supersecret"}, 409, &er)
	if er.Error.Code != "already_setup" {
		t.Fatalf("code = %s", er.Error.Code)
	}
	e.do("GET", "/setup/status", nil, 200, &status)
	if status.NeedsSetup {
		t.Fatal("still needs setup")
	}

	var me store.User
	e.do("GET", "/auth/me", nil, 200, &me)
	if me.ID != admin.ID {
		t.Fatal("me mismatch")
	}
	e.do("POST", "/auth/logout", nil, 204, nil)
	e.do("GET", "/auth/me", nil, 401, nil)
	e.do("POST", "/auth/login", map[string]string{"username": "admin", "password": "wrong-password"}, 401, &er)
	if er.Error.Code != "invalid_credentials" {
		t.Fatalf("code = %s", er.Error.Code)
	}
	e.do("POST", "/auth/login", map[string]string{"username": "ADMIN", "password": "supersecret"}, 200, &me)

	// CSRF header is required for cookie-authenticated writes.
	e.do("POST", "/folders", map[string]string{"name": "X"}, 403, &er, noCSRF)
	if er.Error.Code != "csrf" {
		t.Fatalf("code = %s", er.Error.Code)
	}

	// API tokens work without cookies or CSRF header.
	var tok struct {
		Token string `json:"token"`
		ID    string `json:"id"`
	}
	e.do("POST", "/auth/tokens", map[string]string{"name": "cli", "scope": "write"}, 201, &tok)
	if !strings.HasPrefix(tok.Token, "crate_") {
		t.Fatalf("token = %q", tok.Token)
	}
	var finance store.Folder
	e.do("POST", "/folders", map[string]string{"name": "Finance"}, 201, &finance, bearer(tok.Token), noCSRF)
	e.do("GET", "/auth/me", nil, 401, nil, bearer("crate_bogus"))

	// Read-scope tokens can read but not change anything.
	var readTok struct {
		Token string `json:"token"`
	}
	e.do("POST", "/auth/tokens", map[string]string{"name": "reader"}, 201, &readTok)
	e.do("GET", "/folders", nil, 200, nil, bearer(readTok.Token), noCSRF)
	e.do("GET", "/documents", nil, 200, nil, bearer(readTok.Token), noCSRF)
	for _, m := range []struct{ method, path string }{
		{"POST", "/folders"}, {"PATCH", "/folders/" + finance.ID}, {"DELETE", "/folders/" + finance.ID},
		{"PUT", "/document-types/x/fields"}, {"POST", "/auth/tokens"},
	} {
		e.do(m.method, m.path, map[string]string{"name": "Nope"}, 403, &er, bearer(readTok.Token), noCSRF)
		if er.Error.Code != "insufficient_scope" {
			t.Fatalf("%s %s: code = %s", m.method, m.path, er.Error.Code)
		}
	}
	// Cookie sessions are unaffected.
	e.do("PATCH", "/folders/"+finance.ID, map[string]string{"name": "Finance"}, 200, nil)

	// --- taxonomy ---
	var sub store.Folder
	e.do("POST", "/folders", map[string]any{"name": "2025", "parentId": finance.ID}, 201, &sub)
	if sub.Path != "/Finance/2025" || *sub.ParentID != finance.ID {
		t.Fatalf("sub = %+v", sub)
	}
	e.do("POST", "/folders", map[string]any{"name": "2025", "parentId": finance.ID}, 409, nil)
	var tax store.Tag
	e.do("POST", "/tags", map[string]string{"name": "Tax"}, 201, &tax)
	if tax.Color == "" {
		t.Fatal("tag color not defaulted")
	}
	e.do("POST", "/tags", map[string]string{"name": "Bad", "color": "red"}, 400, nil)
	var acme store.NamedEntity
	e.do("POST", "/correspondents", map[string]string{"name": "ACME"}, 201, &acme)
	var receiptType store.NamedEntity
	e.do("POST", "/document-types", map[string]string{"name": "Receipt"}, 201, &receiptType)
	e.do("PATCH", "/document-types/"+receiptType.ID, map[string]string{"name": "Receipts"}, 200, &receiptType)
	if receiptType.Name != "Receipts" {
		t.Fatal("rename failed")
	}

	// --- SSE: subscribe before uploading ---
	sseEvents := e.subscribe()

	// --- upload ---
	var up struct {
		Items []store.Document `json:"items"`
	}
	pdf := testPDF("Electricity invoice January amount due 120 EUR")
	e.do("POST", "/documents", newUpload(map[string][]byte{"invoice.pdf": pdf, "receipt.png": testPNG(800, 600)},
		map[string]string{"folderId": sub.ID}), 201, &up)
	if len(up.Items) != 2 {
		t.Fatalf("uploaded %d", len(up.Items))
	}
	var invoice, receipt store.Document
	for _, d := range up.Items {
		if d.FolderID == nil || *d.FolderID != sub.ID || d.Status != store.StatusPending || len(d.Checksum) != 64 || d.TagIDs == nil {
			t.Fatalf("uploaded doc = %+v", d)
		}
		switch d.OriginalFilename {
		case "invoice.pdf":
			invoice = d
		case "receipt.png":
			receipt = d
		}
	}
	if invoice.MimeType != "application/pdf" || receipt.MimeType != "image/png" || invoice.Title != "invoice" {
		t.Fatalf("mime/title: %+v %+v", invoice, receipt)
	}

	// Duplicate upload returns the existing document flagged.
	var dup struct {
		Items []map[string]any `json:"items"`
	}
	e.do("POST", "/documents", newUpload(map[string][]byte{"again.pdf": pdf}, map[string]string{"title": "Ignored"}), 201, &dup)
	if dup.Items[0]["id"] != invoice.ID || dup.Items[0]["duplicate"] != true {
		t.Fatalf("dup = %+v", dup.Items[0])
	}
	e.do("POST", "/documents", newUpload(map[string][]byte{"empty.txt": {}}, nil), 400, nil)
	e.do("POST", "/documents", newUpload(map[string][]byte{"x.txt": []byte("x")}, map[string]string{"folderId": "nope"}), 400, nil)
	e.do("POST", "/documents", map[string]string{"not": "multipart"}, 400, nil)

	invoice = e.waitReady(invoice.ID)
	receipt = e.waitReady(receipt.ID)
	if receipt.PageCount == nil || *receipt.PageCount != 1 {
		t.Fatalf("receipt page count = %v", receipt.PageCount)
	}

	// SSE delivered job progress through to done.
	stages := map[string]bool{}
	deadline := time.After(10 * time.Second)
	for !stages["done"] {
		select {
		case ev := <-sseEvents:
			if ev.name == "job" {
				var je events.JobEvent
				_ = json.Unmarshal([]byte(ev.data), &je)
				stages[je.Stage] = true
			}
		case <-deadline:
			t.Fatalf("no done event; saw %v", stages)
		}
	}
	if !stages["queued"] || !stages["thumbnail"] {
		t.Fatalf("stages = %v", stages)
	}

	// --- list ---
	var list docList
	e.do("GET", "/documents", nil, 200, &list)
	if list.Total != 2 || len(list.Items) != 2 || list.NextCursor != nil {
		t.Fatalf("list = %+v", list)
	}
	e.do("GET", "/documents?limit=1&sort=title", nil, 200, &list)
	if list.Total != 2 || len(list.Items) != 1 || list.NextCursor == nil || list.Items[0].Title != "invoice" {
		t.Fatalf("page 1 = %+v", list)
	}
	e.do("GET", "/documents?limit=1&sort=title&cursor="+url.QueryEscape(*list.NextCursor), nil, 200, &list)
	if len(list.Items) != 1 || list.Items[0].Title != "receipt" || list.NextCursor != nil {
		t.Fatalf("page 2 = %+v", list)
	}
	e.do("GET", "/documents?folderId="+sub.ID, nil, 200, &list)
	if list.Total != 2 {
		t.Fatalf("folder list total = %d", list.Total)
	}
	e.do("GET", "/documents?unfiled=true", nil, 200, &list)
	if list.Total != 0 {
		t.Fatalf("unfiled total = %d", list.Total)
	}
	e.do("GET", "/documents?sort=bogus", nil, 400, nil)
	e.do("GET", "/documents?cursor=@@@", nil, 400, nil)

	// --- search ---
	var sr struct {
		Items []struct {
			Document store.Document `json:"document"`
			Snippet  string         `json:"snippet"`
		} `json:"items"`
		Total int `json:"total"`
	}
	e.do("GET", "/search?q=invoice", nil, 200, &sr)
	if sr.Total != 1 || sr.Items[0].Document.ID != invoice.ID || !strings.Contains(sr.Items[0].Snippet, "<mark>") {
		t.Fatalf("search = %+v", sr)
	}
	if invoice.PageCount != nil { // pdftotext available: content is searchable
		e.do("GET", "/search?q="+url.QueryEscape(`"amount due"`), nil, 200, &sr)
		if sr.Total != 1 {
			t.Fatalf("phrase search = %+v", sr)
		}
		var content struct {
			Text string `json:"text"`
		}
		e.do("GET", "/documents/"+invoice.ID+"/content", nil, 200, &content)
		if !strings.Contains(content.Text, "Electricity") {
			t.Fatalf("content = %q", content.Text)
		}
	}
	e.do("GET", "/search?q=folder:finance", nil, 200, &sr)
	if sr.Total != 2 {
		t.Fatalf("folder filter total = %d", sr.Total)
	}
	e.do("GET", "/search?q=receipt&folderId="+finance.ID, nil, 200, &sr)
	if sr.Total != 1 {
		t.Fatalf("folder param total = %d", sr.Total)
	}

	// --- files ---
	resp = e.do("GET", "/documents/"+receipt.ID+"/thumbnail", nil, 200, nil)
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/") {
		t.Fatalf("thumbnail content-type %q", ct)
	}
	thumb, _, err := image.Decode(resp.Body)
	if err != nil || thumb.Bounds().Dx() > 400 {
		t.Fatalf("thumbnail decode: %v", err)
	}
	resp = e.do("GET", "/documents/"+invoice.ID+"/preview", nil, 206, nil, withHeader("Range", "bytes=0-4"))
	if body, _ := io.ReadAll(resp.Body); string(body) != "%PDF-" {
		t.Fatalf("range body %q", body)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "inline") {
		t.Fatalf("disposition %q", resp.Header.Get("Content-Disposition"))
	}
	resp = e.do("GET", "/documents/"+invoice.ID+"/download?original=true", nil, 200, nil)
	if d := resp.Header.Get("Content-Disposition"); !strings.Contains(d, "attachment") || !strings.Contains(d, "invoice.pdf") {
		t.Fatalf("download disposition %q", d)
	}
	if body, _ := io.ReadAll(resp.Body); !bytes.Equal(body, pdf) {
		t.Fatal("download body mismatch")
	}

	// --- patch ---
	var patched store.Document
	e.do("PATCH", "/documents/"+invoice.ID, map[string]any{
		"title": "Power bill", "tagIds": []string{tax.ID}, "correspondentId": acme.ID, "documentTypeId": receiptType.ID,
		"documentDate": "2025-01-31", "asn": 7, "notes": "paid",
	}, 200, &patched)
	if patched.Title != "Power bill" || len(patched.TagIDs) != 1 || *patched.ASN != 7 || *patched.DocumentDate != "2025-01-31" || patched.Notes != "paid" {
		t.Fatalf("patched = %+v", patched)
	}
	e.do("PATCH", "/documents/"+receipt.ID, map[string]any{"asn": 7}, 409, nil)
	e.do("PATCH", "/documents/"+receipt.ID, map[string]any{"documentDate": "31/01/2025"}, 400, nil)
	e.do("PATCH", "/documents/"+receipt.ID, map[string]any{"tagIds": []string{"missing"}}, 400, nil)
	e.do("PATCH", "/documents/"+invoice.ID, map[string]any{"correspondentId": nil, "asn": nil, "folderId": nil}, 200, &patched)
	if patched.CorrespondentID != nil || patched.ASN != nil || patched.FolderID != nil || patched.Title != "Power bill" {
		t.Fatalf("cleared = %+v", patched)
	}
	e.do("GET", "/search?q=tag:tax", nil, 200, &sr)
	if sr.Total != 1 {
		t.Fatalf("tag search total = %d", sr.Total)
	}
	e.do("GET", "/search?q=power", nil, 200, &sr)
	if sr.Total != 1 {
		t.Fatalf("renamed search total = %d", sr.Total)
	}

	var stats store.Stats
	e.do("GET", "/stats", nil, 200, &stats)
	if stats.Documents != 2 || stats.Folders != 2 || stats.Tags != 1 || stats.Inbox != 0 || stats.StorageBytes == 0 {
		t.Fatalf("stats = %+v", stats)
	}
	e.do("GET", "/documents?inbox=true", nil, 200, &list)
	if list.Total != stats.Inbox {
		t.Fatalf("inbox list total = %d, stats.inbox = %d", list.Total, stats.Inbox)
	}
	e.do("GET", "/documents?unfiled=true", nil, 200, &list)
	if list.Total != 1 {
		t.Fatalf("tagged unfiled doc missing from unfiled list: total = %d", list.Total)
	}

	// --- bulk ---
	var bulk struct {
		Updated int `json:"updated"`
	}
	e.do("POST", "/documents/bulk", map[string]any{"ids": []string{invoice.ID, receipt.ID}, "action": "addTags", "tagIds": []string{tax.ID}}, 200, &bulk)
	if bulk.Updated != 2 {
		t.Fatalf("bulk updated = %d", bulk.Updated)
	}
	e.do("POST", "/documents/bulk", map[string]any{"ids": []string{invoice.ID}, "action": "move", "folderId": finance.ID}, 200, &bulk)
	e.do("POST", "/documents/bulk", map[string]any{"ids": []string{invoice.ID}, "action": "nope"}, 400, nil)
	var tags struct {
		Items []store.Tag `json:"items"`
	}
	e.do("GET", "/tags", nil, 200, &tags)
	if len(tags.Items) != 1 || tags.Items[0].DocumentCount != 2 {
		t.Fatalf("tags = %+v", tags)
	}

	// --- folders: move, cycle, delete ---
	e.do("PATCH", "/folders/"+finance.ID, map[string]any{"parentId": sub.ID}, 400, &er)
	if er.Error.Code != "folder_cycle" {
		t.Fatalf("cycle code = %s", er.Error.Code)
	}
	var archive store.Folder
	e.do("POST", "/folders", map[string]string{"name": "Archive"}, 201, &archive)
	e.do("PATCH", "/folders/"+sub.ID, map[string]any{"parentId": archive.ID, "name": "Y2025"}, 200, &sub)
	if sub.Path != "/Archive/Y2025" {
		t.Fatalf("moved path = %s", sub.Path)
	}
	var folders struct {
		Items []store.Folder `json:"items"`
	}
	e.do("GET", "/folders", nil, 200, &folders)
	if len(folders.Items) != 3 {
		t.Fatalf("folders = %+v", folders)
	}
	e.do("DELETE", "/folders/"+archive.ID, nil, 204, nil)
	var r store.Document
	e.do("GET", "/documents/"+receipt.ID, nil, 200, &r)
	if r.FolderID != nil {
		t.Fatal("receipt not unfiled after folder delete")
	}
	e.do("GET", "/stats", nil, 200, &stats)
	if stats.Folders != 1 {
		t.Fatalf("folders after delete = %d", stats.Folders)
	}

	// --- trash ---
	e.do("DELETE", "/documents/"+receipt.ID, nil, 204, nil)
	e.do("DELETE", "/documents/"+receipt.ID, nil, 404, nil)
	var trash struct {
		Items []store.Document `json:"items"`
	}
	e.do("GET", "/trash", nil, 200, &trash)
	if len(trash.Items) != 1 || trash.Items[0].ID != receipt.ID {
		t.Fatalf("trash = %+v", trash)
	}
	e.do("GET", "/documents", nil, 200, &list)
	if list.Total != 1 {
		t.Fatalf("list after trash = %d", list.Total)
	}
	e.do("POST", "/documents/"+receipt.ID+"/restore", nil, 200, &r)
	if r.ID != receipt.ID {
		t.Fatal("restore returned wrong doc")
	}
	e.do("POST", "/documents/bulk", map[string]any{"ids": []string{receipt.ID}, "action": "delete"}, 200, &bulk)
	e.do("DELETE", "/trash/"+receipt.ID, nil, 204, nil)
	e.do("GET", "/documents/"+receipt.ID, nil, 404, nil)

	// --- settings & system (admin) ---
	var settings map[string]any
	e.do("GET", "/settings", nil, 200, &settings)
	if settings["ocrMode"] != "skip" {
		t.Fatalf("settings = %+v", settings)
	}
	e.do("PATCH", "/settings", map[string]any{"ocrLanguages": []string{"eng", "deu"}, "theme": "dark"}, 200, &settings)
	if settings["theme"] != "dark" {
		t.Fatalf("patched settings = %+v", settings)
	}
	var sys struct {
		Version  string            `json:"version"`
		Database string            `json:"database"`
		Queue    store.QueueCounts `json:"queue"`
	}
	e.do("GET", "/system/status", nil, 200, &sys)
	if sys.Version != "test" || (sys.Database != "sqlite" && sys.Database != "postgres") {
		t.Fatalf("system = %+v", sys)
	}

	// Members cannot change settings.
	e.do("POST", "/users", map[string]string{"username": "bob", "password": "bobspassword"}, 201, nil)
	jar, _ := cookiejar.New(nil)
	e.client = &http.Client{Jar: jar}
	e.do("POST", "/auth/login", map[string]string{"username": "bob", "password": "bobspassword"}, 200, nil)
	e.do("GET", "/settings", nil, 403, nil)
	e.do("GET", "/documents", nil, 200, &list)

	// --- SPA & health ---
	get := func(path string) *http.Response {
		resp, err := http.Get(e.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	if r := get("/healthz"); r.StatusCode != 200 {
		t.Fatalf("healthz = %d", r.StatusCode)
	}
	if r := get("/folders/abc"); r.StatusCode != 200 || r.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("spa fallback = %d %q", r.StatusCode, r.Header.Get("Cache-Control"))
	}
	if r := get("/assets/app-1.js"); !strings.Contains(r.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("asset cache = %q", r.Header.Get("Cache-Control"))
	}
	if r := get("/assets/missing.js"); r.StatusCode != 404 {
		t.Fatalf("missing asset = %d", r.StatusCode)
	}
	if r := get("/api/v2/whatever"); r.StatusCode != 404 || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("unknown api = %d", r.StatusCode)
	}
}

type sseEvent struct{ name, data string }

// subscribe opens the SSE stream with the env's cookies.
func (e *testEnv) subscribe() <-chan sseEvent {
	e.t.Helper()
	req, _ := http.NewRequest("GET", e.base+"/events", nil)
	client := &http.Client{Jar: e.client.Jar}
	resp, err := client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		e.t.Fatalf("events: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	ch := make(chan sseEvent, 256)
	go func() {
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		var ev sseEvent
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				ev.name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				ev.data = strings.TrimPrefix(line, "data: ")
			case line == "" && ev.name != "":
				select {
				case ch <- ev:
				default:
				}
				ev = sseEvent{}
			}
		}
	}()
	return ch
}
