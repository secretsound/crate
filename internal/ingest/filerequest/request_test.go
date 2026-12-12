package filerequest

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest/ingesttest"
	"github.com/crate-docs/crate/internal/store"
)

func TestLimitsPasswordAndEvent(t *testing.T) {
	env := ingesttest.New(t)
	ctx := context.Background()
	svc := New(NewRepo(env.Store), env.Ingest, env.Broker, env.Log, 8<<20)
	svc.SetUploadLimit(2, time.Hour)
	pw := "tax-docs"
	req := &Request{Title: "Tax papers", Message: "PDFs only", MaxFiles: 2, MaxFileMB: 1, Enabled: true}
	if err := svc.Repo.Save(ctx, req, &pw); err != nil {
		t.Fatal(err)
	}
	var got events.DomainEvent
	env.Broker.OnDomain(func(e events.DomainEvent) {
		if e.Type == events.FileRequestUploaded {
			got = e
		}
	})

	if _, err := svc.Accept(ctx, req.Token, UploadInput{Filename: "a.txt", Body: strings.NewReader("hello"), Password: "nope", Remote: "1.2.3.4"}); !errors.Is(err, ErrPassword) {
		t.Fatalf("password: %v", err)
	}
	doc, err := svc.Accept(ctx, req.Token, UploadInput{Filename: "a.txt", Body: strings.NewReader("hello tax"), Password: pw, UploaderName: "Sam", Note: "Q1", Remote: "1.2.3.4"})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Source != "filerequest" || doc.SourceDetail != "Tax papers" || doc.Notes != "Q1" {
		t.Fatalf("doc source=%s detail=%s notes=%s", doc.Source, doc.SourceDetail, doc.Notes)
	}
	if got.Type != events.FileRequestUploaded || got.DocumentID != doc.ID || got.Data["uploader"] != "Sam" {
		t.Fatalf("event %+v", got)
	}
	// document.added is emitted by ingest as well.
	big := bytes.Repeat([]byte("x"), 1<<20+1)
	if _, err := svc.Accept(ctx, req.Token, UploadInput{Filename: "big.bin", Body: bytes.NewReader(big), Password: pw, Remote: "2.2.2.2"}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("size: %v", err)
	}
	if _, err := svc.Accept(ctx, req.Token, UploadInput{Filename: "b.txt", Body: strings.NewReader("second"), Password: pw, Remote: "9.9.9.9"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Accept(ctx, req.Token, UploadInput{Filename: "c.txt", Body: strings.NewReader("third"), Password: pw, Remote: "8.8.8.8"}); !errors.Is(err, ErrFull) {
		t.Fatalf("max files: %v", err)
	}
	// The first remote already used its two allowed attempts (bad password + success).
	fresh := &Request{Title: "More", Enabled: true}
	if err := svc.Repo.Save(ctx, fresh, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Accept(ctx, fresh.Token, UploadInput{Filename: "d.txt", Body: strings.NewReader("again"), Remote: "1.2.3.4"}); !errors.Is(err, ErrRate) {
		t.Fatalf("rate: %v", err)
	}

	past := time.Now().Add(-time.Hour)
	expired := &Request{Title: "Old", Enabled: true, ExpiresAt: &past}
	if err := svc.Repo.Save(ctx, expired, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Accept(ctx, expired.Token, UploadInput{Filename: "e.txt", Body: strings.NewReader("late"), Remote: "7.7.7.7"}); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired: %v", err)
	}
	pub, err := svc.Public(ctx, req.Token, "5.5.5.5")
	if err != nil || !pub.Closed || pub.Remaining == nil || *pub.Remaining != 0 || !pub.RequiresPassword {
		t.Fatalf("public %+v err=%v", pub, err)
	}
	uploads, err := svc.Repo.ListUploads(ctx, req.ID)
	if err != nil || len(uploads) != 2 {
		t.Fatalf("uploads=%d err=%v", len(uploads), err)
	}
	docs := env.Docs(t)
	if len(docs) != 2 {
		t.Fatalf("docs = %d, oversized file must not have been stored", len(docs))
	}
	_ = store.ErrNotFound
}
