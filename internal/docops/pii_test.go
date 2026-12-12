package docops

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/pdfops"
	"github.com/crate-docs/crate/internal/smart"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
)

func TestPIIDetectAndRedactPipeline(t *testing.T) {
	for _, b := range []string{"pdftotext", "pdftoppm"} {
		if _, err := exec.LookPath(b); err != nil {
			t.Skipf("%s not installed", b)
		}
	}
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, "sqlite://"+filepath.Join(dir, "crate.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	files, err := storage.NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	svc := New(Deps{Store: st, Storage: files, Queue: jobs.New(st, log, 1), Broker: events.NewBroker(), Log: log, TmpDir: dir})

	src := filepath.Join(dir, "src.pdf")
	if err := pdfops.TextToPDF(src, "Payment card 4111 1111 1111 1111\nPlain line about rent"); err != nil {
		t.Fatal(err)
	}
	key := "originals/" + store.NewID()
	if err := files.PutFile(ctx, key, src); err != nil {
		t.Fatal(err)
	}
	d := &store.Document{Title: "Card", OriginalFilename: "card.pdf", MimeType: "application/pdf", Size: 1,
		Checksum: store.NewID(), OriginalKey: key, Status: store.StatusReady}
	if err := st.CreateDocument(ctx, d); err != nil {
		t.Fatal(err)
	}

	rep, err := svc.PII(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Mode != "boxes" || !rep.Redactable || len(rep.Findings) != 1 {
		t.Fatalf("report = %+v", rep)
	}
	f := rep.Findings[0]
	if f.Kind != smart.PIICard || f.Page != 1 || len(f.Boxes) != 1 {
		t.Fatalf("finding = %+v", f)
	}

	var regions []pdfops.RedactRegion
	for _, b := range f.Boxes {
		regions = append(regions, pdfops.RedactRegion{Page: f.Page, X: b.X, Y: b.Y, W: b.W, H: b.H})
	}
	if _, err := svc.Redact(ctx, d.ID, nil, nil); err == nil {
		t.Error("redacting nothing should fail")
	}
	got, err := svc.Redact(ctx, d.ID, regions, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != store.StatusPending || got.CurrentVersion != 2 {
		t.Fatalf("status %s version %d", got.Status, got.CurrentVersion)
	}
	// Reading the new version back finds nothing (the page is an image now) and
	// the file no longer contains the number.
	vkey := *got.VersionKey
	rc, _, err := files.Open(ctx, vkey)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	raw, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(vkey)))
	if strings.Contains(string(raw), "4111") {
		t.Error("card number still in the new version")
	}
	out, _ := exec.Command("pdftotext", filepath.Join(dir, filepath.FromSlash(vkey)), "-").Output()
	if strings.Contains(string(out), "4111") || strings.Contains(string(out), "rent") {
		t.Errorf("flattened page still has text: %q", out)
	}
}
