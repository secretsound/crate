package api

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

func smartKinds() []string {
	kinds := []string{"sqlite"}
	if os.Getenv("CRATE_TEST_POSTGRES_URL") != "" {
		kinds = append(kinds, "postgres")
	}
	return kinds
}

func TestCalendarFeedAPI(t *testing.T) {
	for _, kind := range smartKinds() {
		t.Run(kind, func(t *testing.T) {
			e := newTestEnv(t, kind)
			e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret"}, 201, nil)
			calendarFeedAPI(t, e)
		})
	}
}

func fetchICS(t *testing.T, e *testEnv, path string) (int, string) {
	t.Helper()
	// No cookies, no CSRF header: the URL is the credential.
	resp, err := http.Get(e.srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == 200 && !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/calendar") {
		t.Fatalf("content type = %q", resp.Header.Get("Content-Type"))
	}
	return resp.StatusCode, string(b)
}

func calendarFeedAPI(t *testing.T, e *testEnv) {
	ctx := context.Background()
	var field store.FieldDefinition
	e.do("POST", "/fields", map[string]string{"name": "Renewal date", "type": "date"}, 201, &field)
	var kindA, kindB store.NamedEntity
	e.do("POST", "/document-types", map[string]string{"name": "Insurance"}, 201, &kindA)
	e.do("POST", "/document-types", map[string]string{"name": "Passport"}, 201, &kindB)

	mk := func(title, kindID, date string) *store.Document {
		d := &store.Document{Title: title, OriginalFilename: title + ".pdf", MimeType: "application/pdf", Size: 1,
			Checksum: store.NewID(), OriginalKey: "originals/" + store.NewID(), Status: store.StatusReady}
		if err := e.store.CreateDocument(ctx, d); err != nil {
			t.Fatal(err)
		}
		e.do("PATCH", "/documents/"+d.ID, map[string]any{"documentTypeId": kindID, "fields": map[string]any{"renewal_date": date}}, 200, nil)
		return d
	}
	future := time.Now().AddDate(0, 3, 0).Format("2006-01-02")
	car := mk("Car insurance", kindA.ID, future)
	mk("Passport", kindB.ID, future)
	mk("Ancient", kindA.ID, "2001-01-01") // too old for the feed

	var created struct {
		ID    string `json:"id"`
		Token string `json:"token"`
		Path  string `json:"path"`
	}
	e.do("POST", "/calendar/feeds", map[string]any{"name": "All"}, 201, &created)
	if created.Token == "" || created.Path != "/cal/"+created.Token+".ics" {
		t.Fatalf("created = %+v", created)
	}

	// The list never reveals the secret and only stores a hash.
	raw := e.do("GET", "/calendar/feeds", nil, 200, nil)
	body, _ := io.ReadAll(raw.Body)
	if strings.Contains(string(body), created.Token) {
		t.Fatal("feed list leaks the token")
	}
	status, ics := fetchICS(t, e, created.Path)
	if status != 200 || strings.Count(ics, "BEGIN:VEVENT") != 2 || !strings.Contains(ics, "SUMMARY:Renewal date: Car insurance") ||
		!strings.Contains(ics, "TRIGGER:-P7D") || !strings.Contains(ics, "TRIGGER:-P1D") || !strings.Contains(ics, "/documents/"+car.ID) {
		t.Fatalf("feed status %d:\n%s", status, ics)
	}
	if strings.Contains(ics, "Ancient") {
		t.Fatal("old events must not be in the feed")
	}

	// Filters: only the Insurance kind.
	var upd struct{ Name string }
	e.do("PATCH", "/calendar/feeds/"+created.ID, map[string]any{"name": "Cars", "filters": map[string]any{"kindIds": []string{kindA.ID}}}, 200, &upd)
	_, ics = fetchICS(t, e, created.Path)
	if strings.Count(ics, "BEGIN:VEVENT") != 1 || !strings.Contains(ics, "Car insurance") || !strings.Contains(ics, "X-WR-CALNAME:Crate: Cars") {
		t.Fatalf("filtered feed:\n%s", ics)
	}

	// Rotating invalidates the old URL.
	var rotated struct {
		Token string `json:"token"`
		Path  string `json:"path"`
	}
	e.do("POST", "/calendar/feeds/"+created.ID+"/rotate", nil, 200, &rotated)
	if rotated.Token == "" || rotated.Token == created.Token {
		t.Fatal("rotate must issue a new token")
	}
	if status, _ := fetchICS(t, e, created.Path); status != 404 {
		t.Fatalf("old token status = %d", status)
	}
	if status, _ := fetchICS(t, e, rotated.Path); status != 200 {
		t.Fatalf("new token status = %d", status)
	}
	if status, _ := fetchICS(t, e, "/cal/nope.ics"); status != 404 {
		t.Fatalf("unknown token status = %d", status)
	}
	if status, _ := fetchICS(t, e, "/cal/"+rotated.Token); status != 404 {
		t.Fatalf("missing .ics suffix status = %d", status)
	}

	// Read tokens cannot create feeds; deleting removes access.
	var tok struct{ Token string }
	e.do("POST", "/auth/tokens", map[string]string{"name": "ro", "scope": "read"}, 201, &tok)
	e.do("POST", "/calendar/feeds", map[string]any{"name": "x"}, 403, nil, bearer(tok.Token), noCSRF)
	e.do("DELETE", "/calendar/feeds/"+created.ID, nil, 204, nil)
	if status, _ := fetchICS(t, e, rotated.Path); status != 404 {
		t.Fatalf("deleted feed status = %d", status)
	}
	e.do("DELETE", "/calendar/feeds/"+created.ID, nil, 404, nil)
}
