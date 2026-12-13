package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/ingest/folder"
	"github.com/crate-docs/crate/internal/ingest/runs"
)

func TestFolderSourcesAPI(t *testing.T) {
	e := newSourcesEnv(t)
	e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret", "displayName": "Ada"}, 201, nil)

	var bad errorBody
	e.do("POST", "/sources/folders", map[string]any{"name": "Relative", "path": "scans"}, 400, &bad)
	if !strings.Contains(bad.Error.Message, "absolute") {
		t.Fatalf("relative: %+v", bad)
	}

	var listed struct {
		Items []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Path    string `json:"path"`
			Builtin bool   `json:"builtin"`
		} `json:"items"`
	}
	e.do("GET", "/sources/folders", nil, 200, &listed)
	if len(listed.Items) != 1 || !listed.Items[0].Builtin || listed.Items[0].Name != folder.BuiltinName {
		t.Fatalf("list %+v", listed.Items)
	}
	data := filepath.Dir(listed.Items[0].Path)
	e.do("POST", "/sources/folders/check", map[string]any{"path": filepath.Join(data, "originals")}, 400, &bad)
	if !strings.Contains(bad.Error.Message, "own storage") {
		t.Fatalf("originals: %+v", bad)
	}
	e.do("POST", "/sources/folders/check", map[string]any{"path": data}, 400, &bad)
	if !strings.Contains(bad.Error.Message, "data directory") {
		t.Fatalf("data dir: %+v", bad)
	}
	missing := filepath.Join(t.TempDir(), "not-mounted")
	e.do("POST", "/sources/folders/check", map[string]any{"path": missing}, 400, &bad)
	if !strings.Contains(bad.Error.Message, "no such directory") {
		t.Fatalf("missing: %+v", bad)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "scan.pdf"), []byte("scanned-page"), 0o644); err != nil {
		t.Fatal(err)
	}
	var src folder.Source
	e.do("POST", "/sources/folders", map[string]any{
		"name": "Inbox", "path": dir, "minAgeSeconds": 0,
	}, 201, &src)
	if src.PostAction != folder.PostMove || src.Path != dir {
		t.Fatalf("created %+v", src)
	}
	var run runs.Run
	e.do("POST", "/sources/folders/"+src.ID+"/run", map[string]any{}, 200, &run)
	if run.Imported != 1 || run.Status != "ok" {
		t.Fatalf("run status %q imported %d", run.Status, run.Imported)
	}
	if _, err := os.Stat(filepath.Join(dir, "processed", "scan.pdf")); err != nil {
		t.Fatal(err)
	}
	e.do("PATCH", "/sources/folders/consume", map[string]any{"path": dir}, 400, &bad)
	if !strings.Contains(bad.Error.Message, "CRATE_CONSUME_DIR") {
		t.Fatalf("builtin path: %+v", bad)
	}
	e.do("DELETE", "/sources/folders/consume", nil, 400, &bad)
	e.do("DELETE", "/sources/folders/"+src.ID, nil, 204, nil)
}
