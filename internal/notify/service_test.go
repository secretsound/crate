package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/store"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "crate.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestSecretRoundTrip(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	box, err := secrets.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	svc := New(st, box, nil, slog.New(slog.DiscardHandler))
	name := "Family hook"
	provider := ProviderWebhook
	secret := "super-secret-value"
	enabled := true
	d, err := svc.CreateDestination(ctx, DestinationInput{
		Name: &name, Provider: &provider, Enabled: &enabled,
		Config:  map[string]any{"url": "https://example.com/hook"},
		Secrets: map[string]*string{"hmacSecret": &secret},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var sealed string
	if err := st.QueryRow(ctx, `SELECT secrets FROM notification_destinations WHERE id = ?`, d.ID).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if sealed == "" || strings.Contains(sealed, secret) || !strings.HasPrefix(sealed, "v1:") {
		t.Fatalf("secret was not sealed: %q", sealed)
	}
	got, err := svc.GetDestination(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Secrets["hmacSecret"] != secret {
		t.Fatalf("opened secret %q", got.Secrets["hmacSecret"])
	}
	if len(got.SecretFields) != 1 || got.SecretFields[0] != "hmacSecret" {
		t.Fatalf("secret fields %v", got.SecretFields)
	}
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), secret) {
		t.Fatalf("API view leaked the secret: %s", raw)
	}

	// A wrong key cannot open the stored value.
	other, err := secrets.New(bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Open(sealed); err == nil {
		t.Fatal("expected decrypt failure with a different key")
	}
}
