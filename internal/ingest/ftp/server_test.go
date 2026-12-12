package ftp

import (
	"bytes"
	"context"
	"net"
	"testing"
	"time"

	goftp "github.com/jlaffaye/ftp"

	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/ingest/credential"
	"github.com/crate-docs/crate/internal/ingest/ingesttest"
	"github.com/crate-docs/crate/internal/store"
)

func TestStorIngests(t *testing.T) {
	env := ingesttest.New(t)
	ctx := context.Background()
	hash, err := auth.HashPassword("password123")
	if err != nil {
		t.Fatal(err)
	}
	admin := &store.User{Username: "ada", DisplayName: "Ada", PasswordHash: hash}
	if err := env.Store.CreateFirstAdmin(ctx, admin); err != nil {
		t.Fatal(err)
	}
	if _, err := credential.SetScanner(ctx, env.Store, "scanner", ptr("scanner-pass")); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := New(env.Store, env.Ingest, env.Log)
	if err := srv.StartListener(ctx, ln, ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Stop)

	c, err := goftp.Dial(ln.Addr().String(), goftp.DialWithTimeout(5*time.Second), goftp.DialWithDisabledEPSV(true))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Quit()
	if err := c.Login("scanner", "scanner-pass"); err != nil {
		t.Fatal(err)
	}
	if err := c.Stor("scan.txt", bytes.NewReader([]byte("from the printer"))); err != nil {
		t.Fatal(err)
	}
	docs := env.Docs(t)
	if len(docs) != 1 || docs[0].Source != "ftp" || docs[0].OriginalFilename != "scan.txt" {
		t.Fatalf("docs %+v", docs)
	}
	if docs[0].OwnerID == nil || *docs[0].OwnerID != admin.ID {
		t.Fatalf("owner %v", docs[0].OwnerID)
	}
}

func ptr[T any](v T) *T { return &v }
