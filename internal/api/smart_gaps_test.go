package api

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

type gapListResp struct {
	Items []struct {
		ID            string   `json:"id"`
		Kind          string   `json:"kind"`
		Title         string   `json:"title"`
		State         string   `json:"state"`
		Correspondent string   `json:"correspondent"`
		Cadence       string   `json:"cadence"`
		PeriodLabel   string   `json:"periodLabel"`
		Status        string   `json:"status"`
		SnoozedUntil  *string  `json:"snoozedUntil"`
		Periods       []string `json:"-"`
	} `json:"items"`
	Counts map[string]int `json:"counts"`
}

func TestGapsAPI(t *testing.T) {
	for _, kind := range smartKinds() {
		t.Run(kind, func(t *testing.T) {
			e := newTestEnv(t, kind)
			e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret"}, 201, nil)
			gapsAPI(t, e)
		})
	}
}

func gapsAPI(t *testing.T, e *testEnv) {
	ctx := context.Background()
	var from, kind store.NamedEntity
	e.do("POST", "/correspondents", map[string]string{"name": "Chase"}, 201, &from)
	e.do("POST", "/document-types", map[string]string{"name": "Statement"}, 201, &kind)
	// Twelve months back from last month, with one month missing in the middle.
	var missing string
	now := nowMonth()
	for i := 8; i >= 1; i-- {
		m := now.AddDate(0, -i, 0)
		if i == 4 {
			missing = m.Format("2006-01")
			continue
		}
		d := &store.Document{Title: fmt.Sprintf("Statement %s", m.Format("2006-01")), OriginalFilename: "s.pdf", MimeType: "application/pdf", Size: 1,
			Checksum: store.NewID(), OriginalKey: "originals/" + store.NewID(), Status: store.StatusReady}
		if err := e.store.CreateDocument(ctx, d); err != nil {
			t.Fatal(err)
		}
		e.do("PATCH", "/documents/"+d.ID, map[string]any{"correspondentId": from.ID, "documentTypeId": kind.ID, "documentDate": m.Format("2006-01") + "-05"}, 200, nil)
	}

	var res struct{ Found, New int }
	e.do("POST", "/gaps/scan", nil, 200, &res)
	if res.Found != 1 || res.New != 1 {
		t.Fatalf("scan = %+v", res)
	}
	var list gapListResp
	e.do("GET", "/gaps", nil, 200, &list)
	if len(list.Items) != 1 || list.Counts["open"] != 1 {
		t.Fatalf("list = %+v", list)
	}
	g := list.Items[0]
	if g.Correspondent != "Chase" || g.Cadence != "monthly" || g.PeriodLabel != missing || g.State != "open" {
		t.Fatalf("gap = %+v (want %s)", g, missing)
	}

	// Snooze hides it from the open list, reopen brings it back.
	var snoozed struct{ State string }
	e.do("POST", "/gaps/"+g.ID+"/snooze", map[string]int{"days": 14}, 200, &snoozed)
	if snoozed.State != "snoozed" {
		t.Fatalf("state = %s", snoozed.State)
	}
	e.do("GET", "/gaps", nil, 200, &list)
	if len(list.Items) != 0 || list.Counts["snoozed"] != 1 {
		t.Fatalf("after snooze = %+v", list)
	}
	e.do("POST", "/gaps/"+g.ID+"/snooze", map[string]int{"days": 0}, 200, nil) // default 30 days
	e.do("POST", "/gaps/"+g.ID+"/snooze", map[string]int{"days": 4000}, 400, nil)
	e.do("POST", "/gaps/"+g.ID+"/dismiss", nil, 200, nil)
	e.do("GET", "/gaps?status=dismissed", nil, 200, &list)
	if len(list.Items) != 1 {
		t.Fatalf("dismissed = %+v", list)
	}
	e.do("GET", "/gaps?status=bogus", nil, 400, nil)
	e.do("POST", "/gaps/"+g.ID+"/reopen", nil, 200, nil)
	e.do("GET", "/gaps?status=all", nil, 200, &list)
	if len(list.Items) != 1 || list.Items[0].State != "open" {
		t.Fatalf("all = %+v", list)
	}
	e.do("POST", "/gaps/missing/dismiss", nil, 404, nil)

	// Rescanning is idempotent; read-only tokens cannot change gaps.
	e.do("POST", "/gaps/scan", nil, 200, &res)
	if res.New != 0 {
		t.Fatalf("rescan = %+v", res)
	}
	var tok struct{ Token string }
	e.do("POST", "/auth/tokens", map[string]string{"name": "ro", "scope": "read"}, 201, &tok)
	e.do("GET", "/gaps", nil, 200, nil, bearer(tok.Token), noCSRF)
	e.do("POST", "/gaps/"+g.ID+"/dismiss", nil, 403, nil, bearer(tok.Token), noCSRF)
}

// nowMonth is the first day of the current month, in UTC.
func nowMonth() time.Time {
	n := time.Now().UTC()
	return time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, time.UTC)
}
