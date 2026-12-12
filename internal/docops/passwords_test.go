package docops

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/crate-docs/crate/internal/store"
)

func TestPDFPasswordsRoundTrip(t *testing.T) {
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
	svc := New(Deps{Store: st, DataDir: dir, Log: slog.New(slog.DiscardHandler)})

	if err := svc.SetPasswords(ctx, []string{"  ", "secret", "secret", "other"}); err != nil {
		t.Fatal(err)
	}
	got := svc.Passwords(ctx)
	if len(got) != 2 || got[0] != "secret" || got[1] != "other" {
		t.Fatalf("passwords = %#v", got)
	}
	if svc.PasswordCount(ctx) != 2 {
		t.Fatalf("count = %d", svc.PasswordCount(ctx))
	}
	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(settings[PasswordsSetting])
	if raw == "" || raw == "null" {
		t.Fatal("expected a sealed password setting")
	}
	if json.Valid([]byte(raw)) {
		var plain []string
		if json.Unmarshal(settings[PasswordsSetting], &plain) == nil && len(plain) > 0 {
			t.Fatalf("passwords stored in plaintext: %s", raw)
		}
	}
	if err := svc.SetPasswords(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if svc.Passwords(ctx) != nil || svc.PasswordCount(ctx) != 0 {
		t.Fatalf("cleared = %#v", svc.Passwords(ctx))
	}
}
