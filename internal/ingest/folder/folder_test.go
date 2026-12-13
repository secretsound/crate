package folder_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/ingest/folder"
	"github.com/crate-docs/crate/internal/ingest/ingesttest"
	"github.com/crate-docs/crate/internal/ingest/runs"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
	"github.com/crate-docs/crate/internal/store/storetest"
)

type fix struct {
	m    *folder.Manager
	st   *store.Store
	data string
}

func eachDB(t *testing.T, fn func(*testing.T, *fix)) {
	t.Helper()
	t.Run("sqlite", func(t *testing.T) { fn(t, openFix(t, "sqlite")) })
	if storetest.PostgresURL() != "" {
		t.Run("postgres", func(t *testing.T) { fn(t, openFix(t, "postgres")) })
	}
}

func openFix(t *testing.T, kind string) *fix {
	t.Helper()
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	var st *store.Store
	var data string
	var ing *ingest.Service
	if kind == "postgres" {
		data = t.TempDir()
		var err error
		st, err = store.Open(ctx, storetest.SchemaURL(t, storetest.PostgresURL()))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		if err := st.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		files, err := storage.NewLocal(data)
		if err != nil {
			t.Fatal(err)
		}
		ing = ingest.New(st, files, jobs.New(st, log, 1), events.NewBroker(), log, filepath.Join(data, "tmp"))
	} else {
		env := ingesttest.New(t)
		st, data, ing = env.Store, env.DataDir, env.Ingest
	}
	m := folder.NewManager(folder.NewRepo(st), ing, runs.New(st), folder.Config{
		DataDir: data, ConsumeDir: filepath.Join(data, "consume"),
		ConsumeEnabled: true, ConsumePoll: 5 * time.Second,
	}, log)
	return &fix{m: m, st: st, data: data}
}

func (f *fix) docs(t *testing.T) []*store.Document {
	t.Helper()
	docs, _, _, err := f.st.ListDocuments(context.Background(), store.DocumentFilter{Sort: "createdAt", Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	return docs
}

func writeAged(t *testing.T, dir, name, body string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCheckPathRules(t *testing.T) {
	data := t.TempDir()
	for _, name := range []string{"originals", "archive", "thumbnails", "backups"} {
		if err := os.MkdirAll(filepath.Join(data, name, "nested"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	scans := filepath.Join(data, "scans")
	if err := os.MkdirAll(scans, 0o755); err != nil {
		t.Fatal(err)
	}
	consume := filepath.Join(data, "consume")
	if err := os.MkdirAll(consume, 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := folder.CheckPath("scans", data, folder.PostMove); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("relative: %v", err)
	}
	if _, err := folder.CheckPath(data, data, folder.PostKeep); err == nil || !strings.Contains(err.Error(), "data directory") {
		t.Fatalf("data dir: %v", err)
	}
	for _, name := range []string{"originals", "archive", "thumbnails", "backups"} {
		p := filepath.Join(data, name)
		if _, err := folder.CheckPath(p, data, folder.PostKeep); err == nil || !strings.Contains(err.Error(), "own storage") {
			t.Fatalf("%s: %v", name, err)
		}
		nested := filepath.Join(p, "nested")
		if _, err := folder.CheckPath(nested, data, folder.PostKeep); err == nil {
			t.Fatalf("nested %s accepted", name)
		}
	}
	// ".." after cleaning still lands inside storage.
	if _, err := folder.CheckPath(filepath.Join(scans, "..", "originals"), data, folder.PostKeep); err == nil {
		t.Fatal("dotdot into originals accepted")
	}
	if got, err := folder.CheckPath(scans, data, folder.PostMove); err != nil || got != scans {
		t.Fatalf("scans: %v %s", err, got)
	}
	if _, err := folder.CheckPath(consume, data, folder.PostMove); err != nil {
		t.Fatalf("consume subfolder: %v", err)
	}
	missing := filepath.Join(data, "no-such-mount")
	if _, err := folder.CheckPath(missing, data, folder.PostMove); err == nil || !strings.Contains(err.Error(), "no such directory") {
		t.Fatalf("missing: %v", err)
	}

	link := filepath.Join(t.TempDir(), "via-link")
	if err := os.Symlink(filepath.Join(data, "originals"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := folder.CheckPath(link, data, folder.PostKeep); err == nil || !strings.Contains(err.Error(), "own storage") {
		t.Fatalf("symlink: %v", err)
	}

	if os.Geteuid() == 0 {
		t.Log("skipping permission check: running as root")
		return
	}
	locked := filepath.Join(t.TempDir(), "locked")
	if err := os.Mkdir(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	_, err := folder.CheckPath(locked, data, folder.PostMove)
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("permission: %v", err)
	}
	if !strings.Contains(err.Error(), "/mnt/scans") {
		t.Fatalf("permission hint: %v", err)
	}
}

func TestImportMovesAndSkipsDuplicate(t *testing.T) {
	eachDB(t, func(t *testing.T, fx *fix) {
		ctx := context.Background()
		dir := t.TempDir()
		writeAged(t, dir, "bill.pdf", "invoice-body")
		zero := 0
		src, err := fx.m.Create(ctx, &folder.Source{Name: "Scans", Path: dir, Enabled: true}, &zero)
		if err != nil {
			t.Fatal(err)
		}
		if src.PostAction != folder.PostMove || src.MinAgeSeconds != 0 || src.PollSeconds != folder.DefaultPollSeconds {
			t.Fatalf("defaults: %+v", src)
		}
		run, err := fx.m.RunSource(ctx, src.ID)
		if err != nil {
			t.Fatal(err)
		}
		if run.Imported != 1 || run.Status != "ok" {
			t.Fatalf("run %+v", run)
		}
		if _, err := os.Stat(filepath.Join(dir, "bill.pdf")); !os.IsNotExist(err) {
			t.Fatalf("original still present: %v", err)
		}
		moved := filepath.Join(dir, "processed", "bill.pdf")
		if _, err := os.Stat(moved); err != nil {
			t.Fatal(err)
		}
		docs := fx.docs(t)
		if len(docs) != 1 || docs[0].Source != events.SourceFolder {
			t.Fatalf("docs %+v", docs)
		}
		// Same bytes again: imported once, then skipped, and still moved aside.
		writeAged(t, dir, "copy.pdf", "invoice-body")
		run, err = fx.m.RunSource(ctx, src.ID)
		if err != nil {
			t.Fatal(err)
		}
		if run.Imported != 0 || run.Skipped != 1 {
			t.Fatalf("second run %+v", run)
		}
		if len(fx.docs(t)) != 1 {
			t.Fatalf("duplicated document")
		}
		if _, err := os.Stat(filepath.Join(dir, "processed", "copy.pdf")); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSubfoldersBecomeCrateFolders(t *testing.T) {
	eachDB(t, func(t *testing.T, fx *fix) {
		ctx := context.Background()
		dir := t.TempDir()
		writeAged(t, filepath.Join(dir, "Taxes", "2024"), "return.pdf", "tax-return")
		zero := 0
		src, err := fx.m.Create(ctx, &folder.Source{
			Name: "Taxes", Path: dir, Enabled: true, SubdirsAsFolders: true,
		}, &zero)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fx.m.RunSource(ctx, src.ID); err != nil {
			t.Fatal(err)
		}
		docs := fx.docs(t)
		if len(docs) != 1 || docs[0].FolderID == nil {
			t.Fatalf("docs %+v", docs)
		}
		folderRow, err := fx.st.GetFolder(ctx, *docs[0].FolderID)
		if err != nil {
			t.Fatal(err)
		}
		if folderRow.Path != "/Taxes/2024" {
			t.Fatalf("path %q", folderRow.Path)
		}
	})
}

func TestTwoFoldersAndBuiltinConsume(t *testing.T) {
	eachDB(t, func(t *testing.T, fx *fix) {
		ctx := context.Background()
		a := t.TempDir()
		b := t.TempDir()
		writeAged(t, a, "a.pdf", "from-a")
		writeAged(t, b, "b.pdf", "from-b")
		// A loose file the default filter ignores, plus one it accepts.
		writeAged(t, a, "notes.dat", "not-a-document")
		zero := 0
		sa, err := fx.m.Create(ctx, &folder.Source{Name: "A", Path: a, Enabled: true}, &zero)
		if err != nil {
			t.Fatal(err)
		}
		sb, err := fx.m.Create(ctx, &folder.Source{Name: "B", Path: b, Enabled: true}, &zero)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fx.m.RunSource(ctx, sa.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := fx.m.RunSource(ctx, sb.ID); err != nil {
			t.Fatal(err)
		}
		if len(fx.docs(t)) != 2 {
			t.Fatalf("docs %d", len(fx.docs(t)))
		}
		if _, err := os.Stat(filepath.Join(a, "notes.dat")); err != nil {
			t.Fatalf("unsupported file was taken: %v", err)
		}

		consume := filepath.Join(fx.data, "consume")
		writeAged(t, consume, "drop.dat", "builtin-file")
		if _, err := fx.m.RunSource(ctx, folder.BuiltinID); err != nil {
			t.Fatal(err)
		}
		docs := fx.docs(t)
		if len(docs) != 3 {
			t.Fatalf("docs %d", len(docs))
		}
		var builtin *store.Document
		for _, d := range docs {
			if d.Source == events.SourceConsume {
				builtin = d
			}
		}
		if builtin == nil {
			t.Fatal("builtin import missing")
		}
		if _, err := os.Stat(filepath.Join(consume, "drop.dat")); !os.IsNotExist(err) {
			t.Fatalf("builtin file not deleted: %v", err)
		}
		if err := fx.m.Delete(ctx, folder.BuiltinID); err == nil || !strings.Contains(err.Error(), "built in") {
			t.Fatalf("delete builtin: %v", err)
		}
		// A second source cannot take the consume path.
		if _, err := fx.m.Create(ctx, &folder.Source{Name: "Again", Path: consume, Enabled: true}, &zero); err == nil {
			t.Fatal("duplicate consume path accepted")
		}
	})
}

func TestMinAgeAndPattern(t *testing.T) {
	eachDB(t, func(t *testing.T, fx *fix) {
		ctx := context.Background()
		dir := t.TempDir()
		fresh := filepath.Join(dir, "fresh.pdf")
		if err := os.WriteFile(fresh, []byte("just-now"), 0o644); err != nil {
			t.Fatal(err)
		}
		writeAged(t, dir, "old.txt", "notes")
		age := 30
		src, err := fx.m.Create(ctx, &folder.Source{
			Name: "Filtered", Path: dir, Enabled: true, Pattern: "*.pdf",
		}, &age)
		if err != nil {
			t.Fatal(err)
		}
		run, err := fx.m.RunSource(ctx, src.ID)
		if err != nil {
			t.Fatal(err)
		}
		if run.Imported != 0 || len(fx.docs(t)) != 0 {
			t.Fatalf("young file imported: %+v", run)
		}
		old := time.Now().Add(-time.Hour)
		if err := os.Chtimes(fresh, old, old); err != nil {
			t.Fatal(err)
		}
		run, err = fx.m.RunSource(ctx, src.ID)
		if err != nil {
			t.Fatal(err)
		}
		if run.Imported != 1 || len(fx.docs(t)) != 1 {
			t.Fatalf("aged pdf: %+v docs %d", run, len(fx.docs(t)))
		}
		if _, err := os.Stat(filepath.Join(dir, "old.txt")); err != nil {
			t.Fatal("pattern should have left the text file")
		}
	})
}

func TestBuiltinPathIsLocked(t *testing.T) {
	eachDB(t, func(t *testing.T, fx *fix) {
		ctx := context.Background()
		src, err := fx.m.Get(ctx, folder.BuiltinID)
		if err != nil {
			t.Fatal(err)
		}
		if !src.Builtin || !src.PathLocked || src.Name != folder.BuiltinName || src.PostAction != folder.PostDelete {
			t.Fatalf("builtin %+v", src)
		}
		other := t.TempDir()
		raw, err := json.Marshal(other)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fx.m.Update(ctx, src, map[string]json.RawMessage{"path": raw}); err == nil || !strings.Contains(err.Error(), "CRATE_CONSUME_DIR") {
			t.Fatalf("path edit: %v", err)
		}
	})
}

func TestMissingDirSurfaced(t *testing.T) {
	eachDB(t, func(t *testing.T, fx *fix) {
		missing := filepath.Join(fx.data, "not-mounted")
		_, err := fx.m.Create(context.Background(), &folder.Source{Name: "Gone", Path: missing, Enabled: true}, nil)
		if err == nil || !errors.Is(err, store.ErrInvalidInput) || !strings.Contains(err.Error(), "no such directory") {
			t.Fatalf("missing: %v", err)
		}
	})
}
