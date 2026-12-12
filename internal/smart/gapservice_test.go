package smart

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/store"
	"github.com/crate-docs/crate/internal/store/storetest"
)

func gapStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	url := "sqlite://" + filepath.Join(t.TempDir(), "crate.db")
	// With CRATE_TEST_POSTGRES_URL set the suite runs on Postgres instead,
	// isolated in its own schema.
	if pg := os.Getenv("CRATE_TEST_POSTGRES_URL"); pg != "" {
		url = storetest.SchemaURL(t, pg)
	}
	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func addDoc(t *testing.T, st *store.Store, title, corr, kind, date string) *store.Document {
	t.Helper()
	ctx := context.Background()
	doc := &store.Document{Title: title, OriginalFilename: title + ".pdf", MimeType: "application/pdf", Size: 1,
		Checksum: store.NewID(), OriginalKey: "originals/" + store.NewID(), Status: store.StatusReady}
	if err := st.CreateDocument(ctx, doc); err != nil {
		t.Fatal(err)
	}
	patch := store.DocumentPatch{DocumentDate: store.Optional[string]{Set: true, Value: &date}}
	if corr != "" {
		patch.CorrespondentID = store.Optional[string]{Set: true, Value: &corr}
	}
	if kind != "" {
		patch.DocumentTypeID = store.Optional[string]{Set: true, Value: &kind}
	}
	if err := st.UpdateDocument(ctx, doc.ID, patch); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestGapServiceLifecycle(t *testing.T) {
	ctx := context.Background()
	st := gapStore(t)
	broker := events.NewBroker()
	var got []events.DomainEvent
	broker.OnDomain(func(e events.DomainEvent) { got = append(got, e) })

	chase, err := st.CreateEntity(ctx, store.Correspondents, "Chase")
	if err != nil {
		t.Fatal(err)
	}
	kind, err := st.CreateEntity(ctx, store.DocumentTypes, "Statement")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"2025-01", "2025-02", "2025-04", "2025-05", "2025-06"} {
		addDoc(t, st, "Statement "+m, chase.ID, kind.ID, m+"-05")
	}
	// Excluded: soft deleted documents must not count as present.
	svc := NewGapService(st, broker, slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc.Now = func() time.Time { return time.Date(2025, 6, 20, 0, 0, 0, 0, time.UTC) }

	res, err := svc.Scan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Found != 1 || res.New != 1 {
		t.Fatalf("scan = %+v", res)
	}
	if len(got) != 1 || got[0].Type != events.GapDetected {
		t.Fatalf("events = %+v", got)
	}
	data := got[0].Data
	if data["from"] != "Chase" || data["period"] != "March 2025" || data["cadence"] != "monthly" || data["documentKind"] != "Statement" {
		t.Fatalf("event data = %v", data)
	}
	if got[0].Error == "" {
		t.Error("event has no title")
	}

	// A second scan changes nothing and stays quiet.
	if res, err = svc.Scan(ctx); err != nil || res.New != 0 || res.Reopened != 0 || res.Resolved != 0 || len(got) != 1 {
		t.Fatalf("second scan = %+v %v events=%d", res, err, len(got))
	}
	gaps, err := st.ListGaps(ctx)
	if err != nil || len(gaps) != 1 {
		t.Fatalf("gaps = %v %v", gaps, err)
	}
	g := gaps[0]
	if g.Status != store.GapOpen || g.Correspondent != "Chase" || g.KindName != "Statement" || g.Cadence != "monthly" {
		t.Fatalf("gap = %+v", g)
	}

	// Dismissed gaps stay dismissed on later scans ...
	if err := st.SetGapStatus(ctx, g.ID, store.GapDismissed, nil); err != nil {
		t.Fatal(err)
	}
	if res, err = svc.Scan(ctx); err != nil || res.Reopened != 0 || len(got) != 1 {
		t.Fatalf("dismissed scan = %+v %v", res, err)
	}
	if cur, _ := st.GetGap(ctx, g.ID); cur.Status != store.GapDismissed {
		t.Fatalf("status = %s", cur.Status)
	}
	// ... until a further period goes missing for the same year.
	svc.Now = func() time.Time { return time.Date(2025, 8, 20, 0, 0, 0, 0, time.UTC) }
	if res, err = svc.Scan(ctx); err != nil || res.Reopened != 1 || len(got) != 2 {
		t.Fatalf("newer scan = %+v %v events=%d", res, err, len(got))
	}
	cur, _ := st.GetGap(ctx, g.ID)
	var stored Gap
	_ = json.Unmarshal(cur.Data, &stored)
	if cur.Status != store.GapOpen || len(stored.Periods) != 2 {
		t.Fatalf("gap = %+v periods=%v", cur, stored.Periods)
	}

	// Snoozed gaps read as open once the snooze runs out.
	past := time.Now().Add(-time.Hour)
	if err := st.SetGapStatus(ctx, g.ID, store.GapSnoozed, &past); err != nil {
		t.Fatal(err)
	}
	cur, _ = st.GetGap(ctx, g.ID)
	if cur.EffectiveStatus(time.Now()) != store.GapOpen {
		t.Error("expired snooze should be open")
	}
	future := time.Now().Add(24 * time.Hour)
	_ = st.SetGapStatus(ctx, g.ID, store.GapSnoozed, &future)
	cur, _ = st.GetGap(ctx, g.ID)
	if cur.EffectiveStatus(time.Now()) != store.GapSnoozed {
		t.Error("snooze should hold")
	}

	// Adding the missing documents resolves the gap.
	for _, m := range []string{"2025-03", "2025-07", "2025-08"} {
		addDoc(t, st, "Statement "+m, chase.ID, kind.ID, m+"-05")
	}
	svc.Now = func() time.Time { return time.Date(2025, 8, 20, 0, 0, 0, 0, time.UTC) }
	if res, err = svc.Scan(ctx); err != nil || res.Resolved != 1 || res.Found != 0 {
		t.Fatalf("resolve scan = %+v %v", res, err)
	}
	cur, _ = st.GetGap(ctx, g.ID)
	if cur.Status != store.GapResolved || cur.ResolvedAt == nil {
		t.Fatalf("gap = %+v", cur)
	}
	n, err := st.CountResolvedGaps(ctx, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("resolved count = %d %v", n, err)
	}
}

func TestGapServiceRenewal(t *testing.T) {
	ctx := context.Background()
	st := gapStore(t)
	ins, _ := st.CreateEntity(ctx, store.Correspondents, "Allstate")
	kind, _ := st.CreateEntity(ctx, store.DocumentTypes, "Car insurance")
	f, err := st.CreateFieldDefinition(ctx, &store.FieldDefinition{Name: "Expiry date", Type: store.FieldDate})
	if err != nil {
		t.Fatal(err)
	}
	mk := func(title, docDate, expiry string) {
		doc := addDoc(t, st, title, ins.ID, kind.ID, docDate)
		raw, _ := json.Marshal(expiry)
		if err := st.SetDocumentFields(ctx, doc.ID, map[string]json.RawMessage{f.Key: raw}); err != nil {
			t.Fatal(err)
		}
	}
	mk("Policy 2023", "2023-04-02", "2024-03-31")
	mk("Policy 2024", "2024-04-01", "2025-03-31")

	svc := NewGapService(st, nil, nil)
	svc.Now = func() time.Time { return time.Date(2025, 5, 1, 0, 0, 0, 0, time.UTC) }
	res, err := svc.Scan(ctx)
	if err != nil || res.New != 1 {
		t.Fatalf("scan = %+v %v", res, err)
	}
	gaps, _ := st.ListGaps(ctx)
	if len(gaps) != 1 || gaps[0].Kind != "renewal" || gaps[0].ExpectedDate == nil || *gaps[0].ExpectedDate != "2025-03-31" {
		t.Fatalf("gaps = %+v", gaps)
	}

	// The renewal arrives.
	mk("Policy 2025", "2025-04-20", "2026-03-31")
	if res, err = svc.Scan(ctx); err != nil || res.Resolved != 1 {
		t.Fatalf("scan = %+v %v", res, err)
	}
}
