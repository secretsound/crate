package cloud

import (
	"archive/zip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/ingest/ingesttest"
	"github.com/crate-docs/crate/internal/ingest/runs"
	"github.com/crate-docs/crate/internal/store"
)

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newTestManager(t *testing.T) (*Manager, *ingesttest.Env) {
	env := ingesttest.New(t)
	return NewManager(NewRepo(env.Store, env.Box), env.Ingest, runs.New(env.Store), env.Log), env
}

func localSource(t *testing.T, m *Manager, root string, cfg Config) *Source {
	t.Helper()
	cfg.RemotePath = root
	if err := cfg.Normalize(FindProvider("local")); err != nil {
		t.Fatal(err)
	}
	src := &Source{Name: "NAS", Provider: "local", Enabled: true, Config: cfg}
	if err := m.Repo.Save(context.Background(), src, nil); err != nil {
		t.Fatal(err)
	}
	if !src.Connected {
		t.Fatal("local source should count as connected")
	}
	return src
}

func folderPaths(t *testing.T, env *ingesttest.Env) map[string]string {
	t.Helper()
	fs, err := env.Store.ListFolders(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range fs {
		out[f.ID] = f.Path
	}
	return out
}

func TestSyncLocal(t *testing.T) {
	ctx := context.Background()
	m, env := newTestManager(t)
	root := t.TempDir()
	write(t, root, "invoice.pdf", "%PDF-1.4 invoice")
	write(t, root, "Taxes/2025/w2.pdf", "%PDF-1.4 w2")
	write(t, root, "Copies/invoice-copy.pdf", "%PDF-1.4 invoice") // same content
	write(t, root, ".hidden/secret.pdf", "%PDF-1.4 hidden")
	write(t, root, "draft.tmp", "tmp")
	write(t, root, "Photos/cat.jpg", "jpeg")

	tag, _ := env.Store.CreateTag(ctx, "Cloud", "", nil)
	src := localSource(t, m, root, Config{MapFolders: true, Exclude: []string{"Photos/**"}, TagIDs: []string{tag.ID}})

	run, err := m.RunSource(ctx, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Imported != 2 || run.Skipped != 1 || run.Failed != 0 {
		t.Fatalf("run = imported %d skipped %d failed %d", run.Imported, run.Skipped, run.Failed)
	}
	docs := env.Docs(t)
	if len(docs) != 2 {
		t.Fatalf("docs = %d", len(docs))
	}
	paths := folderPaths(t, env)
	var w2 *store.Document
	for _, d := range docs {
		if d.Source != "cloud" || !strings.HasPrefix(d.SourceDetail, "NAS: ") || !slices.Contains(d.TagIDs, tag.ID) {
			t.Errorf("doc %s: source %q detail %q tags %v", d.Title, d.Source, d.SourceDetail, d.TagIDs)
		}
		if d.Title == "w2" {
			w2 = d
		}
	}
	if w2 == nil || w2.FolderID == nil || paths[*w2.FolderID] != "/Taxes/2025" {
		t.Fatalf("w2 folder = %+v (%v)", w2, paths)
	}

	// Unchanged files are skipped without downloading.
	run, err = m.RunSource(ctx, src.ID)
	if err != nil || run.Imported != 0 || run.Skipped != 0 {
		t.Fatalf("second run = %+v, %v", run, err)
	}

	// A changed file is imported again.
	write(t, root, "invoice.pdf", "%PDF-1.4 invoice v2")
	future := time.Now().Add(time.Hour)
	_ = os.Chtimes(filepath.Join(root, "invoice.pdf"), future, future)
	run, err = m.RunSource(ctx, src.ID)
	if err != nil || run.Imported != 1 {
		t.Fatalf("third run = %+v, %v", run, err)
	}
	if _, err := os.Stat(filepath.Join(root, "invoice.pdf")); err != nil {
		t.Fatal("keep post-action must not touch files")
	}
}

func TestSyncPostActions(t *testing.T) {
	ctx := context.Background()
	m, env := newTestManager(t)

	root := t.TempDir()
	write(t, root, "a.pdf", "%PDF a")
	write(t, root, "sub/b.pdf", "%PDF b")
	mv := localSource(t, m, root, Config{PostAction: PostMove, ProcessedPath: "Done"})
	run, err := m.RunSource(ctx, mv.ID)
	if err != nil || run.Imported != 2 {
		t.Fatalf("move run = %+v, %v", run, err)
	}
	for _, rel := range []string{"a.pdf", "sub/b.pdf"} {
		if _, err := os.Stat(filepath.Join(root, rel)); !os.IsNotExist(err) {
			t.Errorf("%s still in place", rel)
		}
		if _, err := os.Stat(filepath.Join(root, "Done", rel)); err != nil {
			t.Errorf("%s not moved: %v", rel, err)
		}
	}
	// Files in the processed folder are never imported again.
	run, err = m.RunSource(ctx, mv.ID)
	if err != nil || run.Imported+run.Skipped != 0 {
		t.Fatalf("second move run = %+v, %v", run, err)
	}

	root2 := t.TempDir()
	write(t, root2, "c.pdf", "%PDF c")
	write(t, root2, "dupe.pdf", "%PDF a") // duplicate of a.pdf by content
	del := localSource(t, m, root2, Config{PostAction: PostDelete})
	run, err = m.RunSource(ctx, del.ID)
	if err != nil || run.Imported != 1 || run.Skipped != 1 {
		t.Fatalf("delete run = %+v, %v", run, err)
	}
	if entries, _ := os.ReadDir(root2); len(entries) != 0 {
		t.Errorf("files left after delete: %v", entries)
	}
	if n := len(env.Docs(t)); n != 3 {
		t.Fatalf("docs = %d, want 3", n)
	}
}

func TestBrowseAndRemotes(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	root := t.TempDir()
	write(t, root, "Scans/x.pdf", "x")
	write(t, root, "readme.txt", "x")
	src := localSource(t, m, root, Config{})
	list, err := m.Browse(ctx, src, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || !list[0].IsDir || list[0].Name != "Scans" || list[1].Name != "readme.txt" {
		t.Fatalf("browse = %+v", list)
	}
	remotes, err := m.Remotes(ctx)
	if err != nil || len(remotes) != 1 || remotes[0].ID != src.ID {
		t.Fatalf("remotes = %+v, %v", remotes, err)
	}
	f, done, err := m.OpenRemote(ctx, src.ID, "Scans")
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	if _, err := f.NewObject(ctx, "x.pdf"); err != nil {
		t.Fatalf("remote object: %v", err)
	}
}

func TestMatcher(t *testing.T) {
	m := newMatcher([]string{"*.pdf", "Scans/**"}, []string{"**/private/**"})
	cases := map[string]bool{
		"a.pdf": true, "deep/dir/b.PDF": true, "Scans/x.jpg": true, "Scans/sub/y.png": true,
		"photo.jpg": false, ".DS_Store": false, ".git/a.pdf": false, "x/private/z.pdf": false, "~$doc.pdf": false,
	}
	for p, want := range cases {
		if got := m.Allowed(p); got != want {
			t.Errorf("Allowed(%q) = %v, want %v", p, got, want)
		}
	}
	if !newMatcher(nil, nil).Allowed("anything/at/all.bin") {
		t.Error("empty include should allow everything")
	}
}

func TestTakeout(t *testing.T) {
	ctx := context.Background()
	m, env := newTestManager(t)
	zpath := filepath.Join(t.TempDir(), "takeout-001.zip")
	f, _ := os.Create(zpath)
	zw := zip.NewWriter(f)
	for name, body := range map[string]string{
		"Takeout/Drive/Taxes/2024.pdf":   "%PDF 2024",
		"Takeout/Drive/lease.pdf":        "%PDF lease",
		"Takeout/Mail/All mail.mbox":     "From x",
		"Takeout/archive_browser.html":   "<html>",
		"Takeout/My Drive/Car/title.pdf": "%PDF title",
	} {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	f.Close()

	run := m.runs.Start(ctx, TakeoutSourceType, "t1")
	if err := m.ImportTakeout(ctx, zpath, "takeout-001.zip", TakeoutOptions{MapFolders: true}, run); err != nil {
		t.Fatal(err)
	}
	if run.Imported != 3 {
		t.Fatalf("imported = %d", run.Imported)
	}
	paths := folderPaths(t, env)
	var got []string
	for _, d := range env.Docs(t) {
		p := ""
		if d.FolderID != nil {
			p = paths[*d.FolderID]
		}
		got = append(got, p+"/"+d.OriginalFilename)
	}
	slices.Sort(got)
	if want := []string{"/Car/title.pdf", "/Taxes/2024.pdf", "/lease.pdf"}; !slices.Equal(got, want) {
		t.Fatalf("imported = %v, want %v", got, want)
	}
	if _, err := os.Stat(zpath); !os.IsNotExist(err) {
		t.Error("archive should be removed")
	}

	empty := filepath.Join(t.TempDir(), "x.zip")
	ef, _ := os.Create(empty)
	ew := zip.NewWriter(ef)
	w, _ := ew.Create("Takeout/Photos/a.jpg")
	w.Write([]byte("x"))
	ew.Close()
	ef.Close()
	if err := m.ImportTakeout(ctx, empty, "x.zip", TakeoutOptions{}, run); err == nil || !strings.Contains(err.Error(), "no Google Drive files") {
		t.Fatalf("expected no-drive error, got %v", err)
	}
}

func TestOAuthFlows(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)

	newSrc := func(provider string) *Source {
		s := &Source{Name: provider, Provider: provider, Enabled: true}
		_ = s.Config.Normalize(FindProvider(provider))
		if err := m.Repo.Save(ctx, s, nil); err != nil {
			t.Fatal(err)
		}
		if s.Connected {
			t.Fatal("new OAuth source must not be connected")
		}
		return s
	}

	// Google needs the user's own client.
	drive := newSrc("drive")
	if _, err := m.StartOAuth(ctx, StartRequest{SourceID: drive.ID}); err == nil {
		t.Fatal("expected error without client ID")
	}
	res, err := m.StartOAuth(ctx, StartRequest{SourceID: drive.ID, ClientID: "cid.apps.googleusercontent.com", ClientSecret: "shh",
		RedirectURL: "https://crate.example.com/api/v1/sources/oauth/callback"})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(res.AuthURL)
	if res.Flow != FlowRedirect || u.Query().Get("client_id") != "cid.apps.googleusercontent.com" ||
		u.Query().Get("access_type") != "offline" || u.Query().Get("redirect_uri") != "https://crate.example.com/api/v1/sources/oauth/callback" {
		t.Fatalf("drive start = %+v", res)
	}
	if _, err := m.StartOAuth(ctx, StartRequest{SourceID: drive.ID, ClientID: "x", RedirectURL: "https://evil.example/cb"}); err == nil {
		t.Fatal("expected redirect URL validation error")
	}

	// Token exchange against a fake provider.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("code") != "the-code" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "refresh_token": "rt", "token_type": "Bearer", "expires_in": 3600})
	}))
	defer srv.Close()
	m.oauthMu.Lock()
	m.pending[res.State].cfg.Endpoint.TokenURL = srv.URL
	m.oauthMu.Unlock()
	q, err := ParseCallback("https://crate.example.com/api/v1/sources/oauth/callback?state=" + res.State + "&code=the-code&scope=x")
	if err != nil {
		t.Fatal(err)
	}
	src, err := m.CompleteOAuth(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if !src.Connected || src.Options["client_id"] != "cid.apps.googleusercontent.com" {
		t.Fatalf("source after oauth = %+v", src)
	}
	sec, _ := m.Repo.Secrets(src)
	if !strings.Contains(sec["token"], `"refresh_token":"rt"`) || sec["client_secret"] != "shh" {
		t.Fatalf("secrets = %v", sec)
	}
	// States are single-use.
	if _, err := m.CompleteOAuth(ctx, q); err == nil {
		t.Fatal("expected expired state error")
	}

	// Dropbox uses rclone's shared app and the paste flow.
	dbx := newSrc("dropbox")
	res, err = m.StartOAuth(ctx, StartRequest{SourceID: dbx.ID})
	if err != nil {
		t.Fatal(err)
	}
	u, _ = url.Parse(res.AuthURL)
	if res.Flow != FlowPaste || u.Query().Get("redirect_uri") != "http://localhost:53682/" || u.Query().Get("token_access_type") != "offline" || u.Query().Get("client_id") == "" {
		t.Fatalf("dropbox start = %+v", res)
	}

	// Tokens from `rclone authorize` can be pasted directly.
	box := newSrc("box")
	src, err = m.SetToken(ctx, box.ID, `Paste the following into your remote machine --->
{"access_token":"a","token_type":"bearer","refresh_token":"r","expiry":"2030-01-01T00:00:00Z"}
<---End paste`)
	if err != nil || !src.Connected {
		t.Fatalf("set token = %+v, %v", src, err)
	}
	if _, err := m.SetToken(ctx, box.ID, "nonsense"); err == nil {
		t.Fatal("expected invalid token error")
	}
}

func TestSecretsNotSerialized(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	s := &Source{Name: "dav", Provider: "webdav", Enabled: true, Config: Config{Options: map[string]string{"url": "https://dav.example", "user": "me", "pass": "leak"}}}
	if err := s.Config.Normalize(FindProvider("webdav")); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Options["pass"]; ok {
		t.Fatal("secret option kept in plain config")
	}
	if err := m.Repo.Save(ctx, s, map[string]string{"pass": "hunter2"}); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(s)
	if strings.Contains(string(b), "hunter2") || strings.Contains(string(b), "leak") {
		t.Fatalf("secret in JSON: %s", b)
	}
	got, _ := m.Repo.Get(ctx, s.ID)
	sec, _ := m.Repo.Secrets(got)
	if sec["pass"] != "hunter2" || !got.Connected {
		t.Fatalf("stored = %+v %v", got, sec)
	}
}
