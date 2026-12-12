package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

// Cross-package checks that user-facing endpoints built on top of the access
// model (calendar feed, Home Assistant, year in review, cover sheets, scans,
// ingest defaults) do not leak other people's or protected documents.

func TestFeaturesRespectAccess(t *testing.T) { eachAccessKind(t, testFeaturesRespectAccess) }

func testFeaturesRespectAccess(t *testing.T, kind string) {
	f := newAccessFixture(t, kind)
	day := time.Now().AddDate(0, 0, 10).Format("2006-01-02")
	var field store.FieldDefinition
	f.owner.do("POST", "/fields", map[string]string{"name": "Renewal date", "type": "date"}, 201, &field)
	setDate := func(_ *actor, id string) {
		if err := f.e.store.SetDocumentFields(context.Background(), id, map[string]json.RawMessage{field.Key: json.RawMessage(`"` + day + `"`)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range []string{"household", "biz"} {
		setDate(f.owner, f.docs[k])
	}
	for _, k := range []string{"adultHouse", "adultPersonal", "sensitive", "secret"} {
		setDate(f.adult, f.docs[k])
	}
	setDate(f.teen, f.docs["teenPersonal"])

	feed := func(a *actor) string {
		t.Helper()
		var created struct{ Path string }
		a.do("POST", "/calendar/feeds", map[string]any{"name": "all"}, 201, &created)
		status, ics := fetchICS(t, a.testEnv, created.Path)
		if status != 200 {
			t.Fatalf("%s feed status %d", a.Username, status)
		}
		return ics
	}
	has := func(blob, word string) bool { return strings.Contains(blob, word) }

	t.Run("calendar feed", func(t *testing.T) {
		ics := feed(f.adult)
		if !has(ics, "adulthouse") || !has(ics, "adultpersonal") {
			t.Errorf("adult feed misses their own documents:\n%s", ics)
		}
		if has(ics, "sensitivedoc") || has(ics, "secretdoc") {
			t.Errorf("sensitive or secret titles in a secret-URL feed:\n%s", ics)
		}
		if ics := feed(f.teen); !has(ics, "teenpersonal") || has(ics, "household") || has(ics, "adulthouse") || has(ics, "adultpersonal") || has(ics, "bizdoc") {
			t.Errorf("teen feed must contain only the teen's documents:\n%s", ics)
		}
		if ics := feed(f.owner); has(ics, "adultpersonal") || has(ics, "teenpersonal") || !has(ics, "bizdoc") {
			t.Errorf("owner feed wrong:\n%s", ics)
		}
	})

	t.Run("feed rate limit", func(t *testing.T) {
		var last int
		for i := 0; i < 12; i++ {
			last, _ = fetchICS(t, f.owner.testEnv, "/cal/not-a-real-token.ics")
		}
		if last != http.StatusTooManyRequests {
			t.Errorf("guessing feed tokens is not throttled: last status %d", last)
		}
	})

	t.Run("home assistant", func(t *testing.T) {
		var tok struct{ Token string }
		f.adult.do("POST", "/auth/tokens", map[string]string{"name": "ha"}, 201, &tok)
		var sum haSummary
		f.adult.do("GET", "/ha/summary", nil, 200, &sum, bearer(tok.Token), noCSRF)
		for _, d := range sum.ExpiringSoon.Next {
			if d.DocumentID == f.docs["sensitive"] || d.DocumentID == f.docs["secret"] {
				t.Errorf("protected document in the HA summary: %+v", d)
			}
		}
		if sum.Documents == 0 {
			t.Errorf("summary empty: %+v", sum)
		}
	})

	t.Run("year in review", func(t *testing.T) {
		year := "/year-in-review/" + time.Now().Format("2006")
		raw := f.adult.do("GET", year, nil, 200, nil)
		body, _ := io.ReadAll(raw.Body)
		if has(string(body), "sensitivedoc") || has(string(body), "secretdoc") {
			t.Errorf("protected titles in the year in review: %s", body)
		}
		raw = f.teen.do("GET", year, nil, 200, nil)
		body, _ = io.ReadAll(raw.Body)
		if has(string(body), "household") || has(string(body), "adulthouse") {
			t.Errorf("teen year in review shows other people's documents: %s", body)
		}
	})

	t.Run("gap detection skips protected documents", func(t *testing.T) {
		ctx := context.Background()
		var corr store.NamedEntity
		f.owner.do("POST", "/correspondents", map[string]string{"name": "Secret Bank"}, 201, &corr)
		f.adult.do("PATCH", "/documents/"+f.docs["secret"], map[string]any{"correspondentId": corr.ID}, 200, nil)
		docs, err := f.e.store.GapDocuments(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range docs {
			if d.ID == f.docs["secret"] || d.ID == f.docs["sensitive"] {
				t.Errorf("protected document %s feeds gap detection", d.ID)
			}
		}
	})

	t.Run("sources that only know an owner", func(t *testing.T) {
		ctx := context.Background()
		for _, src := range []string{"scanner", "telegram", "consume"} {
			mk := func(owner string) *store.Document {
				o := owner
				d := &store.Document{Title: src + "-" + owner, OriginalFilename: "x.pdf", MimeType: "application/pdf", Size: 1,
					Checksum: store.NewID(), OriginalKey: "originals/" + store.NewID(), Status: store.StatusReady, OwnerID: &o, Source: src}
				if err := f.e.store.CreateDocument(ctx, d); err != nil {
					t.Fatal(err)
				}
				return d
			}
			teenDoc, adultDoc := mk(f.teen.ID), mk(f.adult.ID)
			if teenDoc.SpaceID == nil || adultDoc.SpaceID == nil {
				t.Fatalf("%s documents have no space", src)
			}
			if *teenDoc.SpaceID == store.HouseholdSpaceID {
				t.Errorf("%s: a teen's document landed in Household", src)
			}
			teen := f.teen.ids("/documents?limit=100")
			if teen[adultDoc.ID] {
				t.Errorf("%s: teen sees the adult's document", src)
			}
			if !teen[teenDoc.ID] {
				t.Errorf("%s: teen does not see their own document", src)
			}
			if f.adult.ids("/documents?limit=100")[teenDoc.ID] {
				t.Errorf("%s: adult sees the teen's Personal document", src)
			}
		}
	})
}

func TestCaptureRespectsAccess(t *testing.T) { eachAccessKind(t, testCaptureRespectsAccess) }

func testCaptureRespectsAccess(t *testing.T, kind string) {
	e, _ := newCaptureServerEnv(t, kind)
	e.do("POST", "/setup", map[string]string{"username": "owner", "password": "owner-password-1"}, 201, nil)
	owner := &actor{testEnv: e, Username: "owner"}
	adult := newActor(t, e, "alice", "adult")
	teen := newActor(t, e, "tim", "teen")

	t.Run("web clipper", func(t *testing.T) {
		clip := func(a *actor, title string) string {
			var d store.Document
			a.do("POST", "/clip", map[string]any{"url": "https://example.com/" + title, "title": title, "html": "<p>" + title + "</p>"}, 201, &d)
			if d.OwnerID == nil || *d.OwnerID != a.ID || d.SpaceID == nil {
				t.Errorf("clip has owner=%v space=%v", d.OwnerID, d.SpaceID)
			}
			return d.ID
		}
		teenClip, adultClip := clip(teen, "teen-clip"), clip(adult, "adult-clip")
		if teen.ids("/documents?limit=100")[adultClip] {
			t.Error("teen sees the adult's clipped page")
		}
		if adult.ids("/documents?limit=100")[teenClip] {
			t.Error("adult sees the teen's clipped page")
		}
	})
	t.Run("cover sheets are per user", func(t *testing.T) {
		var sheet struct{ ID string }
		adult.do("POST", "/cover-sheets", map[string]any{"name": "Adult sheet"}, 201, &sheet)
		if ids := teen.ids("/cover-sheets"); ids[sheet.ID] {
			t.Error("teen lists another user's cover sheet")
		}
		teen.do("DELETE", "/cover-sheets/"+sheet.ID, nil, 404, nil)
		if ids := adult.ids("/cover-sheets"); !ids[sheet.ID] {
			t.Error("owner of the sheet lost it")
		}
		if ids := owner.ids("/cover-sheets"); !ids[sheet.ID] {
			t.Error("administrator should see every cover sheet")
		}
		owner.do("DELETE", "/cover-sheets/"+sheet.ID, nil, 204, nil)
	})

}
