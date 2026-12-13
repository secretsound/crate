package api

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/ingest/barcode"
	"github.com/crate-docs/crate/internal/ingest/cloud"
	"github.com/crate-docs/crate/internal/ingest/email"
	"github.com/crate-docs/crate/internal/ingest/filerequest"
	"github.com/crate-docs/crate/internal/ingest/folder"
	"github.com/crate-docs/crate/internal/ingest/ftp"
	"github.com/crate-docs/crate/internal/ingest/runs"
	"github.com/crate-docs/crate/internal/ingest/webdav"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/pipeline"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
)

func newSourcesEnv(t *testing.T) *testEnv {
	t.Helper()
	dataDir := t.TempDir()
	st := openStore(t, "sqlite")
	files, err := storage.NewLocal(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Default()
	cfg.DataDir = dataDir
	broker := events.NewBroker()
	tools := pipeline.DetectTools()
	tools.OCRmyPDF = ""
	queue := jobs.New(st, log, 1)
	ing := ingest.New(st, files, queue, broker, log, filepath.Join(dataDir, "tmp"))
	if err := os.MkdirAll(ing.TmpDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	box, err := secrets.Load(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	tracker := runs.New(st)
	em := email.NewManager(email.NewRepo(st, box), ing, tracker, email.DetectRenderer(ing.TmpDir()), log)
	ing.RegisterExpander("message/rfc822", em.ExpandEML)
	cm := cloud.NewManager(cloud.NewRepo(st, box), ing, tracker, log)
	fr := filerequest.New(filerequest.NewRepo(st), ing, broker, log, cfg.MaxUploadMB<<20)
	bp := barcode.New(ing, files, "", log)
	queue.Register(barcode.JobType, bp.Handle)
	ing.SetPreStage(bp.PreStage)
	folders := folder.NewManager(folder.NewRepo(st), ing, tracker, folder.Config{
		DataDir: dataDir, ConsumeDir: filepath.Join(dataDir, "consume"),
		ConsumeEnabled: true, ConsumePoll: cfg.ConsumePollInterval,
	}, log)
	sources := &Sources{
		Email: em, Cloud: cm, Requests: fr, Runs: tracker,
		FTP: ftp.New(st, ing, log), Barcode: bp,
		WebDAV:  webdav.New(ing, "/dav/inbox", cfg.MaxUploadMB<<20),
		Folders: folders,
	}
	web := fstest.MapFS{"index.html": {Data: []byte("<html><head></head><body>app</body></html>")}}
	s := New(Deps{
		Config: cfg, Store: st, Storage: files, Broker: broker, Queue: queue, Ingest: ing,
		Tools: tools, Log: log, Version: "test", Web: web, Sources: sources,
	})
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(func() {
		broker.Close()
		srv.Close()
	})
	jar, _ := cookiejar.New(nil)
	return &testEnv{t: t, srv: srv, client: &http.Client{Jar: jar, Timeout: 30 * time.Second}, store: st, base: srv.URL + "/api/v1"}
}

func TestSourcesAPI(t *testing.T) {
	e := newSourcesEnv(t)
	e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret", "displayName": "Ada"}, 201, nil)

	var status map[string]any
	e.do("GET", "/sources/status", nil, 200, &status)
	if status["oauthCallbackPath"] != "/api/v1/sources/oauth/callback" {
		t.Fatalf("callback path %v", status["oauthCallbackPath"])
	}
	webdavInfo, _ := status["webdav"].(map[string]any)
	if webdavInfo["path"] != "/dav/inbox" || webdavInfo["scannerReady"] != false {
		t.Fatalf("webdav %+v", status["webdav"])
	}

	var presets struct {
		Items []email.Preset `json:"items"`
	}
	e.do("GET", "/sources/email/presets", nil, 200, &presets)
	found := false
	for _, p := range presets.Items {
		if p.ID == "icloud" && p.Host == "imap.mail.me.com" {
			found = true
		}
	}
	if !found {
		t.Fatal("iCloud Mail preset missing")
	}

	var account email.Account
	e.do("POST", "/sources/email/accounts", map[string]any{
		"name": "Inbox", "enabled": false, "host": "imap.example.com", "port": 993,
		"security": "tls", "username": "ada@example.com", "preset": "custom",
		"password": "app-password",
		"rules":    []map[string]any{{"name": "PDFs", "folder": "INBOX", "consume": "attachments"}},
	}, 201, &account)
	if account.ID == "" || !account.HasPassword || len(account.Rules) != 1 || account.Rules[0].Folder != "INBOX" {
		t.Fatalf("account %+v", account)
	}
	e.do("PATCH", "/sources/email/accounts/"+account.ID, map[string]any{
		"name": "Inbox renamed", "enabled": false, "host": "imap.example.com", "port": 993,
		"security": "tls", "username": "ada@example.com",
	}, 200, &account)
	if account.Name != "Inbox renamed" || !account.HasPassword || len(account.Rules) != 1 {
		t.Fatalf("patched account lost its secret or rules: %+v", account)
	}
	e.do("DELETE", "/sources/email/accounts/"+account.ID, nil, 204, nil)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("hello from the cloud folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	var src cloud.Source
	e.do("POST", "/sources/cloud", map[string]any{
		"name": "Desk", "provider": "local", "enabled": true, "remotePath": dir, "mode": "once",
	}, 201, &src)
	if !src.Connected || src.Provider != "local" {
		t.Fatalf("source %+v", src)
	}
	var run runs.Run
	e.do("POST", "/sources/cloud/"+src.ID+"/run", map[string]any{}, 200, &run)
	if run.Status != "ok" || run.Imported != 1 {
		t.Fatalf("run status=%s imported=%d message=%s", run.Status, run.Imported, run.Message)
	}
	var docs docList
	e.do("GET", "/documents", nil, 200, &docs)
	if len(docs.Items) != 1 || docs.Items[0].Source != "cloud" || docs.Items[0].OriginalFilename != "note.txt" {
		t.Fatalf("docs %+v", docs.Items)
	}

	var link requestView
	e.do("POST", "/file-requests", map[string]any{
		"title": "Taxes", "enabled": true, "maxFiles": 1, "maxFileMb": 1, "password": "secret",
	}, 201, &link)
	if link.Token == "" || !link.HasPassword || link.URL == "" {
		t.Fatalf("link %+v", link.Request)
	}
	var pub filerequest.Public
	e.do("GET", "/file-requests/public/"+link.Token, nil, 200, &pub)
	if !pub.RequiresPassword || pub.Closed || pub.Title != "Taxes" {
		t.Fatalf("public %+v", pub)
	}
	e.do("POST", "/file-requests/public/"+link.Token, newUpload(map[string][]byte{"a.txt": []byte("nope")}, map[string]string{"password": "wrong"}), 403, nil)
	var uploaded store.Document
	e.do("POST", "/file-requests/public/"+link.Token, newUpload(map[string][]byte{"a.txt": []byte("tax papers")}, map[string]string{"password": "secret", "name": "Sam"}), 201, &uploaded)
	if uploaded.Source != "filerequest" || uploaded.SourceDetail != "Taxes" {
		t.Fatalf("uploaded %+v", uploaded)
	}
	e.do("POST", "/file-requests/public/"+link.Token, newUpload(map[string][]byte{"b.txt": []byte("another")}, map[string]string{"password": "secret"}), 409, nil)
	qr := e.do("GET", "/file-requests/"+link.ID+"/qr", nil, 200, nil)
	if qr.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("qr type %s", qr.Header.Get("Content-Type"))
	}
	pngBody, _ := io.ReadAll(qr.Body)
	if !bytes.HasPrefix(pngBody, []byte("\x89PNG")) {
		t.Fatal("qr is not a png")
	}

	e.do("PATCH", "/sources/settings", map[string]any{"scannerPassword": "scanner-pass", "ftpEnabled": false, "barcodesEnabled": true}, 200, &status)
	webdavInfo, _ = status["webdav"].(map[string]any)
	if webdavInfo["scannerReady"] != true {
		t.Fatalf("scanner not ready: %+v", status["webdav"])
	}
	req, err := http.NewRequest(http.MethodPut, e.srv.URL+"/dav/inbox/scan.txt", bytes.NewReader([]byte("from the scanner")))
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth("scanner", "scanner-pass")
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("webdav put %d", resp.StatusCode)
	}
	e.do("GET", "/documents", nil, 200, &docs)
	var saw bool
	for _, d := range docs.Items {
		if d.Source == "webdav" && d.OriginalFilename == "scan.txt" {
			saw = true
		}
	}
	if !saw {
		t.Fatalf("webdav document missing: %+v", docs.Items)
	}

	var created struct {
		Token string `json:"token"`
	}
	e.do("POST", "/auth/tokens", map[string]string{"name": "script", "scope": "write"}, 201, &created)
	eml := []byte("From: Ada <ada@example.com>\r\nTo: docs@example.com\r\nSubject: Lease renewal\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nThe lease is renewed.\r\n")
	var uploadedDocs struct {
		Items []store.Document `json:"items"`
	}
	e.do("POST", "/documents", newUpload(map[string][]byte{"lease.eml": eml}, nil), 201, &uploadedDocs, bearer(created.Token))
	if len(uploadedDocs.Items) != 1 || uploadedDocs.Items[0].Title != "Lease renewal" || uploadedDocs.Items[0].Source != "api" || uploadedDocs.Items[0].MimeType != "application/pdf" {
		t.Fatalf("eml doc %+v", uploadedDocs.Items)
	}
}
