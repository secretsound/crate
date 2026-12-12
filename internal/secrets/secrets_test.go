package secrets

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSealOpen(t *testing.T) {
	t.Setenv("CRATE_SECRET_KEY", "")
	dir := t.TempDir()
	b, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "secret.key")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", fi, err)
	}
	s, err := b.Seal([]byte("hunter2"))
	if err != nil || s == "" || s == "hunter2" {
		t.Fatalf("seal: %q %v", s, err)
	}
	b2, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := b2.Open(s)
	if err != nil || string(got) != "hunter2" {
		t.Fatalf("open: %q %v", got, err)
	}
	if e, _ := b.Seal(nil); e != "" {
		t.Fatalf("empty seal = %q", e)
	}
	other, _ := New(make([]byte, 32))
	if _, err := other.Open(s); err == nil {
		t.Fatal("expected wrong-key error")
	}
	var v struct{ A string }
	sj, _ := b.SealJSON(map[string]string{"A": "x"})
	if err := b.OpenJSON(sj, &v); err != nil || v.A != "x" {
		t.Fatalf("json: %+v %v", v, err)
	}
}
