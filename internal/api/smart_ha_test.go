package api

import (
	"context"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

func TestHASummaryAPI(t *testing.T) {
	for _, kind := range smartKinds() {
		t.Run(kind, func(t *testing.T) {
			e := newTestEnv(t, kind)
			e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret"}, 201, nil)
			haSummaryAPI(t, e)
		})
	}
}

func haSummaryAPI(t *testing.T, e *testEnv) {
	ctx := context.Background()
	var expiry, due store.FieldDefinition
	e.do("POST", "/fields", map[string]string{"name": "Expiry date", "type": "date"}, 201, &expiry)
	e.do("POST", "/fields", map[string]string{"name": "Due date", "type": "date"}, 201, &due)

	mk := func(title string) *store.Document {
		d := &store.Document{Title: title, OriginalFilename: title + ".pdf", MimeType: "application/pdf", Size: 1,
			Checksum: store.NewID(), OriginalKey: "originals/" + store.NewID(), Status: store.StatusReady}
		if err := e.store.CreateDocument(ctx, d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	day := func(n int) string { return time.Now().AddDate(0, 0, n).Format("2006-01-02") }

	passport, far, bill, late := mk("Passport"), mk("Lease"), mk("Electricity bill"), mk("Old bill")
	e.do("PATCH", "/documents/"+passport.ID, map[string]any{"fields": map[string]any{expiry.Key: day(10)}}, 200, nil)
	e.do("PATCH", "/documents/"+far.ID, map[string]any{"fields": map[string]any{expiry.Key: day(200)}}, 200, nil)
	e.do("PATCH", "/documents/"+bill.ID, map[string]any{"fields": map[string]any{due.Key: day(3)}}, 200, nil)
	e.do("PATCH", "/documents/"+late.ID, map[string]any{"fields": map[string]any{due.Key: day(-5)}}, 200, nil)

	var tok struct {
		Token string `json:"token"`
	}
	e.do("POST", "/auth/tokens", map[string]string{"name": "ha"}, 201, &tok) // read scope

	var sum haSummary
	e.do("GET", "/ha/summary", nil, 200, &sum, bearer(tok.Token), noCSRF)
	if sum.Documents != 4 || sum.Inbox != 4 {
		t.Fatalf("counts = %+v", sum)
	}
	if sum.ExpiringSoon.Count != 1 || sum.ExpiringSoon.Next[0].DocumentID != passport.ID || sum.ExpiringSoon.Next[0].Days != 10 {
		t.Fatalf("expiring = %+v", sum.ExpiringSoon)
	}
	if sum.BillsDue.Count != 1 || sum.BillsDue.Next[0].DocumentID != bill.ID {
		t.Fatalf("bills = %+v", sum.BillsDue)
	}
	if sum.Gaps != 0 {
		t.Fatalf("gaps = %d", sum.Gaps)
	}
	if sum.Backup != nil {
		t.Fatalf("no backup service is configured: %+v", sum.Backup)
	}

	// Wider windows pick up the lease; bad values fall back to the defaults.
	e.do("GET", "/ha/summary?expiringDays=365&billsDays=nope", nil, 200, &sum, bearer(tok.Token), noCSRF)
	if sum.ExpiringSoon.Count != 2 || sum.BillsDue.Count != 1 {
		t.Fatalf("windows = %+v", sum)
	}

	// Filing a document takes it out of the inbox.
	var folder store.Folder
	e.do("POST", "/folders", map[string]string{"name": "Home"}, 201, &folder)
	e.do("PATCH", "/documents/"+far.ID, map[string]any{"folderId": folder.ID}, 200, nil)
	e.do("GET", "/ha/summary", nil, 200, &sum, bearer(tok.Token), noCSRF)
	if sum.Inbox != 3 {
		t.Fatalf("inbox = %d", sum.Inbox)
	}

	// The endpoint is not public.
	e.do("GET", "/ha/summary", nil, 401, nil, bearer("crate_bogus"))
}
