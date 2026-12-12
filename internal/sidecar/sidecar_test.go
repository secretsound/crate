package sidecar

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/store"
)

func open(t *testing.T) (*store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(context.Background(), "sqlite://"+filepath.Join(dir, "crate.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, dir
}

func read(t *testing.T, path string) Sidecar {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var sc Sidecar
	if err := json.Unmarshal(b, &sc); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	return sc
}

func TestRelPath(t *testing.T) {
	cases := []struct {
		folder, name, id string
		withID           bool
		want             string
	}{
		{"", "a.pdf", "x", false, "_unfiled/a.pdf.crate.json"},
		{"Finance/Tax 2024", "b.pdf", "x", false, "Finance/Tax 2024/b.pdf.crate.json"},
		{"Fin/..", "../../etc/passwd", "x", false, "Fin/_/passwd.crate.json"},
		{"", `we:ird*na?me.pdf`, "x", false, "_unfiled/we_ird_na_me.pdf.crate.json"},
		{"", "same.pdf", "01HABCDEFGH12345678", true, "_unfiled/same.pdf.12345678.crate.json"},
		{"", ".hidden", "x", false, "_unfiled/_hidden.crate.json"},
	}
	for _, c := range cases {
		got := RelPath(c.folder, c.name, c.id, c.withID)
		if got != c.want {
			t.Errorf("RelPath(%q,%q) = %q, want %q", c.folder, c.name, got, c.want)
		}
		if strings.Contains(got, "..") && !strings.Contains(c.folder, "..") {
			t.Errorf("escape in %q", got)
		}
	}
}

func TestRebuildWritesSidecarsAndKeepsThemInSync(t *testing.T) {
	ctx := context.Background()
	st, dir := open(t)
	fin, err := st.CreateFolder(ctx, "Finance", nil)
	if err != nil {
		t.Fatal(err)
	}
	tag, err := st.CreateTag(ctx, "tax", "#ff0000", nil)
	if err != nil {
		t.Fatal(err)
	}
	asn := int64(42)
	filed := &store.Document{Title: "Tax return", OriginalFilename: "return.pdf", MimeType: "application/pdf", Size: 10,
		Checksum: "abc123", OriginalKey: "originals/abc123", FolderID: &fin.ID, ASN: &asn, Notes: "check box 3", Source: "upload"}
	loose := &store.Document{Title: "Loose", OriginalFilename: "loose.pdf", MimeType: "application/pdf", Size: 5,
		Checksum: "def456", OriginalKey: "originals/def456"}
	secret := &store.Document{Title: "Secret", OriginalFilename: "secret.pdf", MimeType: "application/pdf", Size: 5,
		Checksum: "999", OriginalKey: "originals/999"}
	for _, d := range []*store.Document{filed, loose, secret} {
		if err := st.CreateDocument(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	sens := "secret"
	if err := st.UpdateDocument(ctx, secret.ID, store.DocumentPatch{Sensitivity: store.Optional[string]{Set: true, Value: &sens}}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateDocument(ctx, filed.ID, store.DocumentPatch{TagIDs: store.Optional[[]string]{Set: true, Value: &[]string{tag.ID}}}); err != nil {
		t.Fatal(err)
	}

	svc := New(Options{Store: st, DataDir: dir, Debounce: 10 * time.Millisecond})
	res, err := svc.Rebuild(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Written != 2 || res.Failed != 0 {
		t.Fatalf("rebuild = %+v", res)
	}
	root := filepath.Join(dir, DirName)
	sc := read(t, filepath.Join(root, "Finance", "return.pdf.crate.json"))
	if sc.Title != "Tax return" || sc.SHA256 != "abc123" || sc.Folder != "Finance" || sc.Notes != "check box 3" ||
		sc.ASN == nil || *sc.ASN != 42 || len(sc.Tags) != 1 || sc.Tags[0] != "tax" || sc.Source.Type != "upload" ||
		sc.SchemaVersion != Version || sc.Files["original"] != "originals/abc123" {
		t.Fatalf("sidecar = %+v", sc)
	}
	read(t, filepath.Join(root, "_unfiled", "loose.pdf.crate.json"))
	if _, err := os.Stat(filepath.Join(root, "_unfiled", "secret.pdf.crate.json")); err == nil {
		t.Fatal("a secret document was mirrored to plain text")
	}
	if _, err := os.Stat(filepath.Join(root, "README.txt")); err != nil {
		t.Fatalf("mirror has no README: %v", err)
	}

	// Second run changes nothing.
	if res, _ = svc.Rebuild(ctx); res.Written != 0 || res.Failed != 0 {
		t.Fatalf("idempotent rebuild = %+v", res)
	}

	// A metadata change reaches the file through the (debounced) event hook.
	title := "Tax return 2024"
	if err := st.UpdateDocument(ctx, filed.ID, store.DocumentPatch{Title: store.Optional[string]{Set: true, Value: &title}}); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go svc.Run(runCtx)
	svc.OnDomain(events.DomainEvent{Type: events.DocumentUpdated, DocumentID: filed.ID})
	deadline := time.Now().Add(5 * time.Second)
	for {
		if read(t, filepath.Join(root, "Finance", "return.pdf.crate.json")).Title == title {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("sidecar was not updated after the metadata change")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Moving to another folder moves the file; trashing removes it.
	if err := st.UpdateDocument(ctx, filed.ID, store.DocumentPatch{FolderID: store.Optional[string]{Set: true}}); err != nil {
		t.Fatal(err)
	}
	if err := st.TrashDocument(ctx, loose.ID); err != nil {
		t.Fatal(err)
	}
	res, err = svc.Rebuild(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Removed < 1 {
		t.Fatalf("rebuild after changes = %+v", res)
	}
	read(t, filepath.Join(root, "_unfiled", "return.pdf.crate.json"))
	for _, gone := range []string{filepath.Join("Finance", "return.pdf.crate.json"), filepath.Join("_unfiled", "loose.pdf.crate.json")} {
		if _, err := os.Stat(filepath.Join(root, gone)); err == nil {
			t.Fatalf("%s should be gone", gone)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "Finance")); err == nil {
		t.Fatal("empty folder left behind")
	}
}

func TestDisabledDoesNotQueue(t *testing.T) {
	st, dir := open(t)
	svc := New(Options{Store: st, DataDir: dir, Enabled: func() bool { return false }})
	svc.Touch("x")
	svc.mu.Lock()
	n := len(svc.pending)
	svc.mu.Unlock()
	if n != 0 {
		t.Fatal("touch queued work while disabled")
	}
}
