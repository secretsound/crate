package api

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/ingest/ftp"
	"github.com/crate-docs/crate/internal/ingest/webdav"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/notify"
	"github.com/crate-docs/crate/internal/pipeline"
	"github.com/crate-docs/crate/internal/storage"

	"github.com/crate-docs/crate/internal/ingest/cover"
	"github.com/crate-docs/crate/internal/ingest/scanner"
	"github.com/crate-docs/crate/internal/ingest/telegram"
	"github.com/crate-docs/crate/internal/retention"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/store"
)

const fakeCaps = `<?xml version="1.0" encoding="UTF-8"?>
<scan:ScannerCapabilities xmlns:scan="http://schemas.hp.com/imaging/escl/2011/05/03" xmlns:pwg="http://www.pwg.org/schemas/2010/12/sm">
  <pwg:MakeAndModel>Acme OfficeJet 9000</pwg:MakeAndModel>
  <scan:Platen><scan:PlatenInputCaps>
    <scan:MaxWidth>2550</scan:MaxWidth><scan:MaxHeight>3507</scan:MaxHeight>
    <scan:SettingProfiles><scan:SettingProfile>
      <scan:ColorModes><scan:ColorMode>RGB24</scan:ColorMode></scan:ColorModes>
      <scan:DocumentFormats><pwg:DocumentFormat>application/pdf</pwg:DocumentFormat></scan:DocumentFormats>
      <scan:SupportedResolutions><scan:DiscreteResolutions>
        <scan:DiscreteResolution><scan:XResolution>300</scan:XResolution><scan:YResolution>300</scan:YResolution></scan:DiscreteResolution>
      </scan:DiscreteResolutions></scan:SupportedResolutions>
    </scan:SettingProfile></scan:SettingProfiles>
  </scan:PlatenInputCaps></scan:Platen>
</scan:ScannerCapabilities>`

// captureServices are the capture collaborators a test can reach into.
type captureServices struct {
	Telegram *telegram.Service
}

// newCaptureServerEnv is a sources environment with the scanner, Telegram,
// cover sheet and retention services wired in like cmd/crate does.
func newCaptureServerEnv(t *testing.T, kind string) (*testEnv, *captureServices) {
	t.Helper()
	dataDir := t.TempDir()
	st := openStore(t, kind)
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
	n := notify.New(st, box, broker, log)
	tg := telegram.NewService(telegram.NewRepo(st, box), ing, log)
	sources := &Sources{
		FTP:       ftp.New(st, ing, log),
		WebDAV:    webdav.New(ing, "/dav/inbox", cfg.MaxUploadMB<<20),
		Scanner:   scanner.NewService(scanner.NewRepo(st), ing, log),
		Telegram:  tg,
		Covers:    cover.NewRepo(st),
		Retention: retention.New(st, broker, n, false, log),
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
	return &testEnv{t: t, srv: srv, client: &http.Client{Jar: jar, Timeout: 30 * time.Second}, store: st, base: srv.URL + "/api/v1"}, &captureServices{Telegram: tg}
}

func TestCaptureAPI(t *testing.T) { eachAccessKind(t, testCaptureAPI) }

func testCaptureAPI(t *testing.T, kind string) {
	e, svcs := newCaptureServerEnv(t, kind)
	e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret", "displayName": "Ada"}, 201, nil)
	var me struct {
		ID string `json:"id"`
	}
	e.do("GET", "/auth/me", nil, 200, &me)

	t.Run("locations and ASN", func(t *testing.T) {
		var up struct {
			Items []store.Document `json:"items"`
		}
		e.do("POST", "/documents", newUpload(map[string][]byte{"a.pdf": testPDF("first box document")}, nil), 201, &up)
		e.do("POST", "/documents", newUpload(map[string][]byte{"b.pdf": testPDF("second box document")}, nil), 201, &up)
		var a, b store.Document
		for _, d := range up.Items {
			if d.OriginalFilename == "b.pdf" {
				b = d
			}
		}
		var list struct {
			Items []store.Document `json:"items"`
		}
		e.do("GET", "/documents", nil, 200, &list)
		for _, d := range list.Items {
			if d.OriginalFilename == "a.pdf" {
				a = d
			}
		}
		if a.ID == "" || b.ID == "" {
			t.Fatalf("documents %+v %+v", a, b)
		}

		var loc store.Location
		e.do("POST", "/locations", map[string]string{"name": "Box 3"}, 201, &loc)
		e.do("POST", "/locations", map[string]string{"name": "box 3"}, 409, nil)
		e.do("POST", "/locations", map[string]string{"name": " "}, 400, nil)
		var locs struct {
			Items []*store.Location `json:"items"`
		}
		e.do("GET", "/locations?q=bo", nil, 200, &locs)
		if len(locs.Items) != 1 || locs.Items[0].Name != "Box 3" {
			t.Fatalf("locations %+v", locs.Items)
		}

		var patched store.Document
		e.do("PATCH", "/documents/"+a.ID, map[string]any{"location": "Box 3", "paperStatus": "shred_ok", "asn": 5}, 200, &patched)
		if patched.Location != "Box 3" || patched.Paper != "shred_ok" || patched.ASN == nil || *patched.ASN != 5 {
			t.Fatalf("patched %+v", patched)
		}
		e.do("POST", "/documents/bulk", map[string]any{"ids": []string{b.ID}, "action": "setLocation", "location": "Shelf 2"}, 200, nil)
		e.do("POST", "/documents/bulk", map[string]any{"ids": []string{b.ID}, "action": "setPaperStatus", "paperStatus": "keep_original"}, 200, nil)

		e.do("GET", "/documents?location="+"Box+3", nil, 200, &list)
		if len(list.Items) != 1 || list.Items[0].ID != a.ID {
			t.Fatalf("location filter %+v", list.Items)
		}
		e.do("GET", "/documents?paper=keep_original", nil, 200, &list)
		if len(list.Items) != 1 || list.Items[0].ID != b.ID || list.Items[0].Location != "Shelf 2" {
			t.Fatalf("paper filter %+v", list.Items)
		}
		// A new location used on a document shows up in the managed list.
		e.do("GET", "/locations", nil, 200, &locs)
		if len(locs.Items) != 2 {
			t.Fatalf("expected Shelf 2 to be added to the list: %+v", locs.Items)
		}

		var next map[string]int64
		e.do("GET", "/asn/next", nil, 200, &next)
		if next["asn"] != 6 {
			t.Fatalf("next asn %v", next)
		}
		var free struct {
			Items []int64 `json:"items"`
		}
		e.do("GET", "/asn/free?from=3&limit=4", nil, 200, &free)
		if fmt.Sprint(free.Items) != "[3 4 6 7]" {
			t.Fatalf("free asns %v", free.Items)
		}
		var found map[string]any
		e.do("GET", "/asn/5", nil, 200, &found)
		if found["id"] != a.ID {
			t.Fatalf("asn lookup %v", found)
		}
		e.do("GET", "/asn/99", nil, 404, nil)
		e.do("GET", "/asn/zero", nil, 400, nil)

		e.do("PATCH", "/locations/"+loc.ID, map[string]string{"name": "Archive box 3"}, 200, nil)
		e.do("DELETE", "/locations/"+loc.ID, nil, 204, nil)
	})

	t.Run("cover sheets", func(t *testing.T) {
		var tag store.Tag
		e.do("POST", "/tags", map[string]string{"name": "taxes"}, 201, &tag)
		var sheet cover.Sheet
		e.do("POST", "/cover-sheets", map[string]any{
			"name": "Tax pile", "tagIds": []string{tag.ID}, "location": "Box 3", "oneTime": true, "expiresInDays": 30,
		}, 201, &sheet)
		if !strings.HasPrefix(sheet.Payload, "CRATE-COVER:") || !sheet.OneTime || sheet.Token == "" {
			t.Fatalf("sheet %+v", sheet)
		}
		var list struct {
			Items []*cover.Sheet `json:"items"`
		}
		e.do("GET", "/cover-sheets", nil, 200, &list)
		if len(list.Items) != 1 || list.Items[0].ID != sheet.ID {
			t.Fatalf("list %+v", list.Items)
		}
		e.do("POST", "/cover-sheets", map[string]any{"name": "Bad", "tagIds": []string{"nope"}}, 400, nil)
		e.do("DELETE", "/cover-sheets/"+sheet.ID, nil, 204, nil)
		e.do("DELETE", "/cover-sheets/"+sheet.ID, nil, 404, nil)
	})

	t.Run("web clipper", func(t *testing.T) {
		var tok struct {
			Token string `json:"token"`
		}
		e.do("POST", "/auth/tokens", map[string]string{"name": "clipper", "scope": "write"}, 201, &tok)
		var ro struct {
			Token string `json:"token"`
		}
		e.do("POST", "/auth/tokens", map[string]string{"name": "reader", "scope": "read"}, 201, &ro)
		body := map[string]any{
			"url": "https://user:pw@example.com/articles/1?x=1#frag", "title": "An article",
			"selection": "the important bit", "html": "<html><body><h1>An article</h1><p>Hello clipped world</p></body></html>",
			"tags": []string{"Reading"},
		}
		e.do("POST", "/clip", body, 403, nil, bearer(ro.Token))
		e.do("POST", "/clip", map[string]any{"url": "ftp://example.com", "html": "<p>x</p>"}, 400, nil, bearer(tok.Token))
		e.do("POST", "/clip", map[string]any{"url": "https://example.com"}, 400, nil, bearer(tok.Token))
		var doc store.Document
		e.do("POST", "/clip", body, 201, &doc, bearer(tok.Token))
		if doc.SourceURL != "https://example.com/articles/1?x=1" || doc.Title != "An article" || doc.Source != "clip" || doc.SourceDetail != "example.com" {
			t.Fatalf("clipped doc %+v", doc)
		}
		if !strings.Contains(doc.Notes, "the important bit") || len(doc.TagIDs) != 1 {
			t.Fatalf("notes/tags %+v", doc)
		}
		var got store.Document
		e.do("GET", "/documents/"+doc.ID, nil, 200, &got)
		if got.SourceURL != doc.SourceURL {
			t.Fatalf("sourceUrl not persisted: %+v", got)
		}
	})

	t.Run("scan to folder details", func(t *testing.T) {
		var info map[string]any
		e.do("GET", "/sources/scan-to-folder", nil, 200, &info)
		for _, k := range []string{"consume", "smb", "webdav", "ftp"} {
			if info[k] == nil {
				t.Fatalf("missing %q in %v", k, info)
			}
		}
	})

	t.Run("retention", func(t *testing.T) {
		var presets struct {
			Items []retention.Preset `json:"items"`
		}
		e.do("GET", "/retention/presets", nil, 200, &presets)
		if len(presets.Items) < 3 {
			t.Fatalf("presets %+v", presets.Items)
		}
		var res retention.ApplyResult
		e.do("POST", "/retention/presets/us/apply", nil, 200, &res)
		if res.Created == 0 {
			t.Fatalf("apply result %+v", res)
		}
		e.do("POST", "/retention/presets/nope/apply", nil, 400, nil)
		var pols struct {
			Items []*store.RetentionPolicy `json:"items"`
		}
		e.do("GET", "/retention/policies", nil, 200, &pols)
		if len(pols.Items) == 0 {
			t.Fatal("no policies after preset")
		}
		kind := pols.Items[0].DocumentTypeID
		e.do("PUT", "/retention/policies/"+kind, map[string]any{"keepYears": 3, "basis": "added", "action": "review", "paperDefault": "shred_ok"}, 200, nil)
		e.do("PUT", "/retention/policies/"+kind, map[string]any{"keepYears": -1, "basis": "added", "action": "review"}, 400, nil)
		e.do("PUT", "/retention/policies/"+kind, map[string]any{"keepYears": 3, "basis": "added", "action": "delete"}, 400, nil)

		var prev retention.Preview
		e.do("GET", "/retention/preview", nil, 200, &prev)

		var settings map[string]any
		e.do("GET", "/retention/settings", nil, 200, &settings)
		if settings["enabled"] != false || settings["disclaimer"] == "" {
			t.Fatalf("settings %v", settings)
		}
		e.do("POST", "/retention/run", nil, 409, nil)
		e.do("PUT", "/retention/settings", map[string]any{"enabled": true}, 400, nil)
		e.do("PUT", "/retention/settings", map[string]any{"enabled": true, "confirm": true}, 200, &settings)
		if settings["enabled"] != true {
			t.Fatalf("settings %v", settings)
		}
		e.do("POST", "/retention/run", nil, 200, nil)
		e.do("GET", "/retention/flags", nil, 200, nil)
		e.do("DELETE", "/retention/policies/"+kind, nil, 204, nil)
	})

	t.Run("scanners", func(t *testing.T) {
		fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/ScannerCapabilities"):
				_, _ = io.WriteString(w, fakeCaps)
			case strings.HasSuffix(r.URL.Path, "/ScannerStatus"):
				_, _ = io.WriteString(w, `<scan:ScannerStatus xmlns:scan="x" xmlns:pwg="y"><pwg:State>Idle</pwg:State></scan:ScannerStatus>`)
			default:
				http.NotFound(w, r)
			}
		}))
		defer fake.Close()
		addr := fake.URL + "/eSCL"

		e.do("POST", "/scanners/probe", map[string]string{"address": "not a url"}, 400, nil)
		var probe struct {
			Address      string               `json:"address"`
			Capabilities scanner.Capabilities `json:"capabilities"`
		}
		e.do("POST", "/scanners/probe", map[string]string{"address": addr}, 200, &probe)
		if probe.Capabilities.MakeAndModel != "Acme OfficeJet 9000" {
			t.Fatalf("probe %+v", probe)
		}
		var sc scannerView
		e.do("POST", "/scanners", map[string]string{"address": addr}, 201, &sc)
		if sc.Name != "Acme OfficeJet 9000" {
			t.Fatalf("scanner %+v", sc.Scanner)
		}
		var st map[string]any
		e.do("GET", "/scanners/"+sc.ID+"/status", nil, 200, &st)
		if st["online"] != true || st["state"] != "Idle" {
			t.Fatalf("status %v", st)
		}
		var p scanner.Profile
		e.do("POST", "/scan-profiles", map[string]any{
			"scannerId": sc.ID, "name": "Letters", "source": "flatbed", "dpi": 300, "colorMode": "color", "format": "pdf",
		}, 201, &p)
		e.do("POST", "/scan-profiles", map[string]any{"scannerId": sc.ID, "name": "", "source": "flatbed", "dpi": 300}, 400, nil)
		e.do("PATCH", "/scan-profiles/"+p.ID, map[string]any{
			"scannerId": sc.ID, "name": "Letters 2", "source": "flatbed", "dpi": 300, "colorMode": "color", "format": "pdf",
		}, 200, &p)
		var list struct {
			Items []scannerView `json:"items"`
		}
		e.do("GET", "/scanners", nil, 200, &list)
		if len(list.Items) != 1 || len(list.Items[0].Profiles) != 1 || list.Items[0].Profiles[0].Name != "Letters 2" {
			t.Fatalf("list %+v", list.Items)
		}
		e.do("POST", "/scans", map[string]string{}, 400, nil)
		e.do("POST", "/scans", map[string]string{"profileId": "nope"}, 404, nil)
		e.do("GET", "/scans/nope", nil, 404, nil)
		e.do("POST", "/scans/nope/cancel", nil, 404, nil)
		e.do("GET", "/scanners/discover?seconds=1", nil, 200, nil)
		e.do("DELETE", "/scan-profiles/"+p.ID, nil, 204, nil)
		e.do("DELETE", "/scanners/"+sc.ID, nil, 204, nil)
	})

	t.Run("telegram", func(t *testing.T) {
		bot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/getMe") && strings.Contains(r.URL.Path, "/bot123:good/"):
				_, _ = io.WriteString(w, `{"ok":true,"result":{"id":1,"username":"crate_bot"}}`)
			default:
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"ok":false,"error_code":401,"description":"Unauthorized"}`)
			}
		}))
		defer bot.Close()
		svcs.Telegram.BaseURL = bot.URL

		var v struct {
			Config  telegram.Config    `json:"config"`
			Allowed []telegram.Allowed `json:"allowed"`
		}
		e.do("GET", "/sources/telegram", nil, 200, &v)
		if v.Config.HasToken || v.Config.Enabled {
			t.Fatalf("fresh config %+v", v.Config)
		}
		e.do("PUT", "/sources/telegram", map[string]any{"enabled": true}, 400, nil)
		e.do("PUT", "/sources/telegram", map[string]any{"token": "123:bad"}, 400, nil)
		e.do("PUT", "/sources/telegram", map[string]any{"token": "123:good"}, 200, &v)
		if !v.Config.HasToken || v.Config.BotUsername != "crate_bot" {
			t.Fatalf("config %+v", v.Config)
		}
		raw, _ := e.client.Get(e.base + "/sources/telegram")
		data, _ := io.ReadAll(raw.Body)
		raw.Body.Close()
		if strings.Contains(string(data), "123:good") {
			t.Fatal("the bot token must never be returned")
		}
		e.do("PUT", "/sources/telegram", map[string]any{"enabled": true}, 200, &v)
		if !v.Config.Enabled {
			t.Fatalf("config %+v", v.Config)
		}

		var a telegram.Allowed
		e.do("POST", "/sources/telegram/allowed", map[string]any{"telegramId": 4242, "label": "Ada phone", "userId": me.ID}, 201, &a)
		e.do("POST", "/sources/telegram/allowed", map[string]any{"telegramId": 4242, "userId": me.ID}, 409, nil)
		e.do("POST", "/sources/telegram/allowed", map[string]any{"telegramId": 0, "userId": me.ID}, 400, nil)
		e.do("POST", "/sources/telegram/allowed", map[string]any{"telegramId": 7, "userId": "nobody"}, 400, nil)
		e.do("GET", "/sources/telegram", nil, 200, &v)
		if len(v.Allowed) != 1 || v.Allowed[0].Username != "admin" {
			t.Fatalf("allowed %+v", v.Allowed)
		}
		e.do("DELETE", "/sources/telegram/allowed/"+a.ID, nil, 204, nil)
		e.do("DELETE", "/sources/telegram/token", nil, 200, &v)
		if v.Config.HasToken || v.Config.Enabled {
			t.Fatalf("token not cleared: %+v", v.Config)
		}
	})

	t.Run("admin only", func(t *testing.T) {
		e.do("POST", "/users", map[string]any{"username": "bob", "password": "supersecret"}, 201, nil)
		jar, _ := cookiejar.New(nil)
		bob := &testEnv{t: t, srv: e.srv, client: &http.Client{Jar: jar, Timeout: 30 * time.Second}, store: e.store, base: e.base}
		bob.do("POST", "/auth/login", map[string]string{"username": "bob", "password": "supersecret"}, 200, nil)
		for _, c := range []struct{ method, path string }{
			{"GET", "/retention/preview"}, {"GET", "/sources/scan-to-folder"}, {"GET", "/sources/telegram"},
			{"POST", "/scanners/probe"}, {"POST", "/locations/x"},
		} {
			req, _ := http.NewRequest(c.method, bob.base+c.path, strings.NewReader("{}"))
			req.Header.Set("X-Requested-With", "crate")
			req.Header.Set("Content-Type", "application/json")
			resp, err := bob.client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 403 && resp.StatusCode != 404 && resp.StatusCode != 405 {
				t.Fatalf("%s %s as member: %d", c.method, c.path, resp.StatusCode)
			}
		}
		// Every signed-in user can list scanners and use labels.
		bob.do("GET", "/scanners", nil, 200, nil)
		bob.do("GET", "/asn/next", nil, 200, nil)
		bob.do("GET", "/locations", nil, 200, nil)
	})
}
