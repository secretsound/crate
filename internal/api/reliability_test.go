package api

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/backup"
	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/integrity"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/obs"
	"github.com/crate-docs/crate/internal/pipeline"
	"github.com/crate-docs/crate/internal/proxy"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/sidecar"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
	"github.com/crate-docs/crate/internal/sysconf"
)

type relEnv struct {
	*testEnv
	dir  string
	ring *obs.Ring
	log  *slog.Logger
	rel  *Reliability
}

// newRelEnv builds a server with the reliability services wired (SQLite).
func newRelEnv(t *testing.T) *relEnv {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	dbURL := "sqlite://" + filepath.Join(dir, "crate.db")
	st, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	files, err := storage.NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	box, err := secrets.New(key)
	if err != nil {
		t.Fatal(err)
	}
	ring := obs.NewRing(100)
	log := slog.New(ring.Handler(slog.NewTextHandler(io.Discard, nil)))
	cfg := config.Default()
	cfg.DataDir, cfg.DatabaseURL = dir, dbURL
	broker := events.NewBroker()
	tools := pipeline.DetectTools()
	queue := jobs.New(st, log, 1)
	ing := ingest.New(st, files, queue, broker, log, filepath.Join(dir, "tmp"))

	sys, err := sysconf.New(ctx, st, box)
	if err != nil {
		t.Fatal(err)
	}
	ph := proxy.New(sys.Get().Proxy)
	sys.OnChange(func(c sysconf.Config) { ph.Update(c.Proxy) })
	bk, err := backup.New(ctx, backup.Options{Store: st, Files: files, Box: box, Broker: broker, Log: log, DataDir: dir,
		DatabaseURL: dbURL, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	rel := &Reliability{
		Config: sys, Proxy: ph, Backup: bk, Ring: ring, Sampler: obs.NewSampler(), Ctx: ctx,
		Integrity: integrity.New(integrity.Options{Store: st, Files: files, Broker: broker, Log: log,
			Config: func() sysconf.ScrubConfig { return sys.Get().Scrub }}),
		Sidecar: sidecar.New(sidecar.Options{Store: st, DataDir: dir, Log: log}),
	}
	s := New(Deps{Config: cfg, Store: st, Storage: files, Broker: broker, Queue: queue, Ingest: ing, Tools: tools, Log: log,
		Version: "test", Reliability: rel})
	s.heartbeat = 30 * time.Millisecond
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(func() { broker.Close(); srv.Close() })
	jar, _ := cookiejar.New(nil)
	return &relEnv{
		testEnv: &testEnv{t: t, srv: srv, client: &http.Client{Jar: jar, Timeout: 30 * time.Second}, store: st, base: srv.URL + "/api/v1"},
		dir:     dir, ring: ring, log: log, rel: rel,
	}
}

func (e *relEnv) setup() {
	e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret"}, 201, nil)
}

func (e *relEnv) rawGet(path string, opts ...reqOpt) (int, string) {
	req, _ := http.NewRequest("GET", e.srv.URL+path, nil)
	for _, o := range opts {
		o(req)
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestMetricsEndpoint(t *testing.T) {
	e := newRelEnv(t)
	e.setup()
	// Off by default.
	if code, _ := e.rawGet("/metrics"); code != 404 {
		t.Fatalf("default /metrics = %d, want 404", code)
	}
	cfg := map[string]any{
		"sidecars": map[string]any{"enabled": true}, "scrub": map[string]any{"enabled": true, "schedule": "weekly"},
		"updates": map[string]any{"enabled": false},
		"proxy":   map[string]any{"trustedProxies": []string{}, "forwardAuth": map[string]any{}},
		"metrics": map[string]any{"enabled": true, "token": "0123456789abcdef-token"},
	}
	e.do("PUT", "/system/config", cfg, 200, nil)
	if code, _ := e.rawGet("/metrics"); code != 401 {
		t.Fatalf("no token = %d, want 401", code)
	}
	if code, _ := e.rawGet("/metrics", bearer("wrong-wrong-wrong-wrong")); code != 401 {
		t.Fatalf("bad token = %d, want 401", code)
	}
	code, body := e.rawGet("/metrics", bearer("0123456789abcdef-token"))
	if code != 200 {
		t.Fatalf("metrics = %d: %s", code, body)
	}
	for _, want := range []string{"crate_documents", "crate_jobs", "crate_storage_bytes", "go_goroutines", "# TYPE"} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics lack %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "0123456789abcdef-token") {
		t.Fatal("token leaked into metrics")
	}
	// Token is never returned by the config API.
	var view struct {
		Metrics struct {
			Enabled  bool `json:"enabled"`
			TokenSet bool `json:"tokenSet"`
		} `json:"metrics"`
	}
	e.do("GET", "/system/config", nil, 200, &view)
	if !view.Metrics.Enabled || !view.Metrics.TokenSet {
		t.Fatalf("view = %+v", view)
	}
}

func TestLogsAPI(t *testing.T) {
	e := newRelEnv(t)
	e.setup()
	e.log.Info("hello from the test", "component", "t")
	e.log.Warn("something odd happened", "n", 3)
	e.log.Error("boom exploded")

	var out struct {
		Entries []obs.Entry `json:"entries"`
	}
	e.do("GET", "/logs?level=warn", nil, 200, &out)
	if len(out.Entries) < 2 {
		t.Fatalf("warn+ = %+v", out.Entries)
	}
	for _, en := range out.Entries {
		if en.Level == "INFO" || en.Level == "DEBUG" {
			t.Fatalf("level filter leaked %+v", en)
		}
	}
	e.do("GET", "/logs?q=BOOM", nil, 200, &out)
	if len(out.Entries) != 1 || !strings.Contains(out.Entries[0].Msg, "boom") {
		t.Fatalf("text filter = %+v", out.Entries)
	}
	e.do("GET", "/logs?level=nonsense", nil, 400, nil)

	resp := e.do("GET", "/logs/download?level=info", nil, 200, nil)
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "boom exploded") || !strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("download = %q %v", b, resp.Header)
	}

	// Follow mode: a line logged after connecting arrives on the stream.
	req, _ := http.NewRequest("GET", e.base+"/logs/stream?level=info", nil)
	req.Header.Set("X-Requested-With", "crate")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	sr, err := e.client.Do(req.WithContext(ctx))
	if err != nil {
		t.Fatal(err)
	}
	defer sr.Body.Close()
	if sr.StatusCode != 200 || !strings.HasPrefix(sr.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("stream = %d %v", sr.StatusCode, sr.Header)
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		e.log.Info("live line 12345")
	}()
	sc := bufio.NewScanner(sr.Body)
	found := false
	for sc.Scan() {
		if strings.Contains(sc.Text(), "live line 12345") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("followed line never arrived: %v", sc.Err())
	}
}

func TestLogsAdminOnly(t *testing.T) {
	e := newRelEnv(t)
	e.setup()
	e.do("POST", "/users", map[string]string{"username": "bob", "password": "bobspassword"}, 201, nil)
	jar, _ := cookiejar.New(nil)
	bob := &testEnv{t: t, srv: e.srv, store: e.store, base: e.base, client: &http.Client{Jar: jar}}
	bob.do("POST", "/auth/login", map[string]string{"username": "bob", "password": "bobspassword"}, 200, nil)
	for _, p := range []string{"/logs", "/logs/download", "/system/config", "/system/resources", "/backups", "/backups/config", "/system/integrity"} {
		bob.do("GET", p, nil, 403, nil)
	}
	bob.do("POST", "/backups/run", nil, 403, nil)
	anon := &testEnv{t: t, srv: e.srv, store: e.store, base: e.base, client: &http.Client{}}
	anon.do("GET", "/logs", nil, 401, nil)
}

func (e *relEnv) setProxy(trusted []string, fa map[string]any) {
	e.do("PUT", "/system/config", map[string]any{
		"sidecars": map[string]any{"enabled": true}, "scrub": map[string]any{"enabled": true, "schedule": "weekly"},
		"updates": map[string]any{"enabled": false},
		"proxy":   map[string]any{"trustedProxies": trusted, "forwardAuth": fa},
	}, 200, nil)
}

func TestForwardAuth(t *testing.T) {
	e := newRelEnv(t)
	e.setup()
	anon := &testEnv{t: t, srv: e.srv, store: e.store, base: e.base, client: &http.Client{}}
	hdr := []reqOpt{withHeader("Remote-User", "carol"), withHeader("Remote-Email", "carol@example.com"), withHeader("Remote-Groups", "crate-admins,staff")}

	// Off by default: header is ignored.
	anon.do("GET", "/auth/me", nil, 401, nil, hdr...)

	// Enabled but the peer (127.0.0.1) is not a trusted proxy: still ignored, so
	// a client cannot log in as anyone by sending the header.
	e.setProxy([]string{"10.0.0.0/8"}, map[string]any{"enabled": true, "autoProvision": true})
	anon.do("GET", "/auth/me", nil, 401, nil, hdr...)

	// Trusted proxy, but auto-provisioning off and the user unknown.
	e.setProxy([]string{"127.0.0.0/8", "::1"}, map[string]any{"enabled": true})
	anon.do("GET", "/auth/me", nil, 401, nil, hdr...)

	// Auto-provision on, with an admin group.
	e.setProxy([]string{"127.0.0.0/8", "::1"}, map[string]any{"enabled": true, "autoProvision": true, "adminGroup": "crate-admins"})
	var me struct {
		Username string `json:"username"`
		Role     string `json:"role"`
		Email    string `json:"email"`
	}
	anon.do("GET", "/auth/me", nil, 200, &me, hdr...)
	if me.Username != "carol" || me.Role != "admin" || me.Email != "carol@example.com" {
		t.Fatalf("me = %+v", me)
	}
	// Without the header there is no session.
	anon.do("GET", "/auth/me", nil, 401, nil)
	// The provisioned account has no usable password.
	anon.do("POST", "/auth/login", map[string]string{"username": "carol", "password": "anything-at-all"}, 401, nil)
	// Invalid usernames are rejected rather than provisioned.
	anon.do("GET", "/auth/me", nil, 401, nil, withHeader("Remote-User", "bad name/../x"))
}

func TestForwardAuthNeedsTrustedProxy(t *testing.T) {
	e := newRelEnv(t)
	e.setup()
	e.do("PUT", "/system/config", map[string]any{
		"sidecars": map[string]any{"enabled": true}, "scrub": map[string]any{"enabled": true, "schedule": "weekly"},
		"updates": map[string]any{"enabled": false},
		"proxy":   map[string]any{"trustedProxies": []string{}, "forwardAuth": map[string]any{"enabled": true}},
	}, 400, nil)
	e.do("PUT", "/system/config", map[string]any{
		"sidecars": map[string]any{"enabled": true}, "scrub": map[string]any{"enabled": true, "schedule": "weekly"},
		"updates": map[string]any{"enabled": false},
		"proxy":   map[string]any{"trustedProxies": []string{"not-a-cidr"}, "forwardAuth": map[string]any{}},
	}, 400, nil)
}

func TestSetupRestoreFromBackup(t *testing.T) {
	ctx := context.Background()
	// Source instance: has a user and a document; make a backup.
	srcDir := t.TempDir()
	srcURL := "sqlite://" + filepath.Join(srcDir, "crate.db")
	src, err := store.Open(ctx, srcURL)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if err := src.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	hash, _ := auth.HashPassword("restored-password")
	if err := src.CreateUser(ctx, &store.User{Username: "olduser", DisplayName: "Old", PasswordHash: hash, Role: store.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	files, _ := storage.NewLocal(srcDir)
	key := bytes.Repeat([]byte{3}, 32)
	box, _ := secrets.New(key)
	_ = os.WriteFile(filepath.Join(srcDir, "secret.key"), []byte("x\n"), 0o600)
	svc, err := backup.New(ctx, backup.Options{Store: src, Files: files, Box: box, DataDir: srcDir, DatabaseURL: srcURL, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	cfg := svc.DefaultConfig()
	cfg.Target.Dir = filepath.Join(srcDir, "backups")
	if err := svc.SetConfig(ctx, cfg, backup.Secrets{Passphrase: "restore-passphrase"}); err != nil {
		t.Fatal(err)
	}
	run, err := svc.RunNow(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	blob, err := os.ReadFile(filepath.Join(srcDir, "backups", run.Name))
	if err != nil {
		t.Fatal(err)
	}

	e := newRelEnv(t)
	var st struct {
		NeedsSetup bool `json:"needsSetup"`
		CanRestore bool `json:"canRestore"`
	}
	e.do("GET", "/setup/status", nil, 200, &st)
	if !st.NeedsSetup || !st.CanRestore {
		t.Fatalf("setup status = %+v", st)
	}
	post := func(pass string, file []byte, want int) {
		t.Helper()
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		_ = w.WriteField("passphrase", pass)
		fw, _ := w.CreateFormFile("file", "backup.crbk")
		_, _ = fw.Write(file)
		_ = w.Close()
		e.do("POST", "/setup/restore", &multipartBody{buf: buf, ctype: w.FormDataContentType()}, want, nil)
	}
	post("wrong passphrase", blob, 422)
	post("restore-passphrase", blob[:len(blob)/2], 422)
	// Nothing changed after the failures.
	e.do("GET", "/setup/status", nil, 200, &st)
	if !st.NeedsSetup {
		t.Fatal("failed restore changed the instance")
	}
	post("restore-passphrase", blob, 200)

	e.do("POST", "/auth/login", map[string]string{"username": "olduser", "password": "restored-password"}, 200, nil)
	// Restore is only possible on a fresh instance.
	post("restore-passphrase", blob, 409)
}
