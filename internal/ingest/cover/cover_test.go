package cover

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/ingest/barcode"
	"github.com/crate-docs/crate/internal/ingest/ingesttest"
	"github.com/crate-docs/crate/internal/store"
)

func TestCreateRedeemAndLimits(t *testing.T) {
	env := ingesttest.New(t)
	ctx := context.Background()
	repo := NewRepo(env.Store)
	clock := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	repo.now = func() time.Time { return clock }

	folder, err := env.Store.EnsureFolderPath(ctx, []string{"Insurance"})
	if err != nil {
		t.Fatal(err)
	}
	tag, err := env.Store.CreateTag(ctx, "policy", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	ent, err := env.Store.CreatePerson(ctx, &store.Person{Name: "Ada"})
	if err != nil {
		t.Fatal(err)
	}

	sheet, err := repo.Create(ctx, Input{
		Name: "Policy docs", FolderID: &folder.ID, TagIDs: []string{tag.ID, tag.ID}, EntityIDs: []string{ent.ID},
		Location: "  Box   7 ", OneTime: true, ExpiresInDays: 7,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(sheet.Token) != 12 || !strings.HasPrefix(sheet.Payload, barcode.CoverPrefix) || sheet.Location != "Box 7" || len(sheet.TagIDs) != 1 || sheet.Status != "active" {
		t.Fatalf("sheet = %+v", sheet)
	}
	if tok, ok := barcode.ParseCover(sheet.Payload); !ok || tok != sheet.Token {
		t.Fatalf("payload %q does not round-trip: %q %v", sheet.Payload, tok, ok)
	}
	if locs, _ := env.Store.ListLocations(ctx, "box 7"); len(locs) != 1 {
		t.Fatalf("location should join the managed list: %+v", locs)
	}

	meta, err := repo.Redeem(ctx, strings.ToLower(sheet.Token))
	if err != nil {
		t.Fatal(err)
	}
	if meta.FolderID == nil || *meta.FolderID != folder.ID || len(meta.TagIDs) != 1 || len(meta.EntityIDs) != 1 || meta.Location != "Box 7" {
		t.Fatalf("meta = %+v", meta)
	}
	if _, err := repo.Redeem(ctx, sheet.Token); !errors.Is(err, ErrUsed) {
		t.Fatalf("second redeem err = %v", err)
	}
	got, _ := repo.Get(ctx, sheet.ID)
	if got.Status != "used" || got.UseCount != 1 || got.UsedAt == nil {
		t.Fatalf("after use: %+v", got)
	}

	// Reusable sheets keep working and count uses; expiry ends them.
	reusable, err := repo.Create(ctx, Input{Name: "Receipts", ExpiresInDays: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := repo.Redeem(ctx, reusable.Token); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ = repo.Get(ctx, reusable.ID); got.UseCount != 3 {
		t.Fatalf("use count = %d", got.UseCount)
	}
	clock = clock.Add(48 * time.Hour)
	if _, err := repo.Redeem(ctx, reusable.Token); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired redeem err = %v", err)
	}
	if got, _ = repo.Get(ctx, reusable.ID); got.Status != "expired" {
		t.Fatalf("status = %q", got.Status)
	}
	if _, err := repo.Redeem(ctx, "NOSUCHTOKEN"); !errors.Is(err, ErrUnknown) {
		t.Fatalf("unknown redeem err = %v", err)
	}

	// Deleted tags are skipped at scan time; unknown ones are rejected up front.
	keep, err := repo.Create(ctx, Input{TagIDs: []string{tag.ID}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.Store.DeleteTag(ctx, tag.ID); err != nil {
		t.Fatal(err)
	}
	meta, err = repo.Redeem(ctx, keep.Token)
	if err != nil || len(meta.TagIDs) != 0 {
		t.Fatalf("deleted tag should be dropped: %+v %v", meta, err)
	}
	if _, err := repo.Create(ctx, Input{TagIDs: []string{"missing"}}, nil); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("unknown tag err = %v", err)
	}
	if list, _ := repo.List(ctx, ""); len(list) != 3 {
		t.Fatalf("list = %d", len(list))
	}
	if err := repo.Delete(ctx, keep.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Redeem(ctx, keep.Token); !errors.Is(err, ErrUnknown) {
		t.Fatalf("deleted sheet err = %v", err)
	}
}
