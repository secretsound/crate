package retention

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/notify"
	"github.com/crate-docs/crate/internal/store"
	"github.com/crate-docs/crate/internal/store/storetest"
)

type fakeNotifier struct {
	users []string
	msgs  []notify.Message
}

func (f *fakeNotifier) NotifyUsers(_ context.Context, ids []string, m notify.Message, _ notify.Ref) error {
	f.users = ids
	f.msgs = append(f.msgs, m)
	return nil
}
func (f *fakeNotifier) AppURL(context.Context) string { return "https://crate.test" }

type env struct {
	st     *store.Store
	svc    *Service
	notif  *fakeNotifier
	events []events.DomainEvent
	admin  string
}

func setup(t *testing.T, low bool) *env {
	t.Helper()
	ctx := context.Background()
	dbURL := "sqlite://" + filepath.Join(t.TempDir(), "crate.db")
	if pg := storetest.PostgresURL(); pg != "" {
		dbURL = storetest.SchemaURL(t, pg)
	}
	st, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := &env{st: st, notif: &fakeNotifier{}}
	broker := events.NewBroker()
	broker.OnDomain(func(ev events.DomainEvent) { e.events = append(e.events, ev) })
	e.svc = New(st, broker, e.notif, low, nil)
	e.svc.Now = func() time.Time { return time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC) }
	u := &store.User{Username: "root", DisplayName: "Root", Role: store.RoleAdmin, PasswordHash: "x"}
	if err := st.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	e.admin = u.ID
	return e
}

func (e *env) kind(t *testing.T, name string) string {
	t.Helper()
	k, err := e.st.CreateEntity(context.Background(), store.DocumentTypes, name)
	if err != nil {
		t.Fatal(err)
	}
	return k.ID
}

func (e *env) doc(t *testing.T, title, kind, date string) *store.Document {
	t.Helper()
	ctx := context.Background()
	d := &store.Document{Title: title, OriginalFilename: title + ".pdf", MimeType: "application/pdf", Size: 1,
		Checksum: store.NewID(), OriginalKey: "originals/" + store.NewID(), Status: store.StatusReady}
	if err := e.st.CreateDocument(ctx, d); err != nil {
		t.Fatal(err)
	}
	p := store.DocumentPatch{DocumentTypeID: store.Optional[string]{Set: true, Value: &kind}}
	if date != "" {
		p.DocumentDate = store.Optional[string]{Set: true, Value: &date}
	}
	if err := e.st.UpdateDocument(ctx, d.ID, p); err != nil {
		t.Fatal(err)
	}
	return d
}

func (e *env) policy(t *testing.T, kind string, years int, action, basis string) {
	t.Helper()
	if _, err := e.st.PutRetentionPolicy(context.Background(), store.RetentionPolicy{DocumentTypeID: kind, KeepYears: years, Action: action, Basis: basis}); err != nil {
		t.Fatal(err)
	}
}

func TestPreviewListsOnlyDueDocumentsAndChangesNothing(t *testing.T) {
	ctx := context.Background()
	e := setup(t, false)
	inv := e.kind(t, "Invoice")
	e.policy(t, inv, 7, store.RetentionTrash, "")
	old := e.doc(t, "Old invoice", inv, "2015-03-01")
	e.doc(t, "Recent invoice", inv, "2024-03-01")
	e.doc(t, "Undated invoice", inv, "") // added today, not due
	other := e.kind(t, "Letter")
	e.doc(t, "Old letter", other, "2001-01-01") // Kind without a rule

	p, err := e.svc.Preview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if p.Total != 1 || len(p.Items) != 1 || p.Items[0].DocumentID != old.ID || p.Items[0].DueOn != "2022-03-01" {
		t.Fatalf("preview = %+v", p)
	}
	if p.Enabled || len(p.Kinds) != 1 || p.Kinds[0].Count != 1 {
		t.Fatalf("kinds = %+v enabled=%v", p.Kinds, p.Enabled)
	}
	if got, _ := e.st.GetDocument(ctx, old.ID); got.DeletedAt != nil {
		t.Fatal("preview must not trash anything")
	}
	if len(e.events) != 0 {
		t.Fatalf("preview emitted %d events", len(e.events))
	}
}

func TestAddedBasisUsesCreationDate(t *testing.T) {
	ctx := context.Background()
	e := setup(t, false)
	k := e.kind(t, "Receipt")
	e.policy(t, k, 3, store.RetentionNotify, store.RetentionBasisAdded)
	e.doc(t, "Old date, new upload", k, "2001-01-01")
	p, _ := e.svc.Preview(ctx)
	if p.Total != 0 {
		t.Fatalf("added basis ignored the upload date: %+v", p)
	}
	e.svc.Now = func() time.Time { return time.Now().AddDate(4, 0, 0) }
	p, _ = e.svc.Preview(ctx)
	if p.Total != 1 {
		t.Fatalf("after 4 years total = %d", p.Total)
	}
}

func TestEnablingNeedsConfirmationAndRunNeedsEnabled(t *testing.T) {
	ctx := context.Background()
	e := setup(t, false)
	if _, err := e.svc.Run(ctx); !errors.Is(err, ErrNotEnabled) {
		t.Fatalf("run while disabled: %v", err)
	}
	if err := e.svc.SetEnabled(ctx, true, false); !errors.Is(err, ErrConfirm) {
		t.Fatalf("enable without confirm: %v", err)
	}
	if e.svc.Enabled(ctx) {
		t.Fatal("must stay disabled")
	}
	if err := e.svc.SetEnabled(ctx, true, true); err != nil || !e.svc.Enabled(ctx) {
		t.Fatalf("enable: %v", err)
	}
	if err := e.svc.SetEnabled(ctx, false, false); err != nil || e.svc.Enabled(ctx) {
		t.Fatalf("disable: %v", err)
	}
}

func TestRunAppliesActionsFlagsOnceAndNotifies(t *testing.T) {
	ctx := context.Background()
	e := setup(t, false)
	inv, rec, bank := e.kind(t, "Invoice"), e.kind(t, "Receipt"), e.kind(t, "Bank statement")
	e.policy(t, inv, 7, store.RetentionTrash, "")
	e.policy(t, rec, 3, store.RetentionReview, "")
	e.policy(t, bank, 5, store.RetentionNotify, "")
	a := e.doc(t, "Invoice 2010", inv, "2010-05-05")
	b := e.doc(t, "Receipt 2015", rec, "2015-05-05")
	c := e.doc(t, "Statement 2012", bank, "2012-05-05")
	keep := e.doc(t, "Invoice 2025", inv, "2025-05-05")
	if err := e.svc.SetEnabled(ctx, true, true); err != nil {
		t.Fatal(err)
	}

	res, err := e.svc.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Trashed != 1 || res.Reviewed != 1 || res.Notified != 1 || res.More {
		t.Fatalf("result = %+v", res)
	}
	da, _ := e.st.GetDocument(ctx, a.ID)
	if da.DeletedAt == nil {
		t.Fatal("trash action did not trash")
	}
	db, _ := e.st.GetDocument(ctx, b.ID)
	if db.DeletedAt != nil || len(db.TagIDs) != 1 {
		t.Fatalf("review action: deleted=%v tags=%v", db.DeletedAt, db.TagIDs)
	}
	dc, _ := e.st.GetDocument(ctx, c.ID)
	if dc.DeletedAt != nil || len(dc.TagIDs) != 0 {
		t.Fatal("notify action must only notify")
	}
	if dk, _ := e.st.GetDocument(ctx, keep.ID); dk.DeletedAt != nil {
		t.Fatal("document not yet due was trashed")
	}
	if len(e.events) != 3 {
		t.Fatalf("events = %d", len(e.events))
	}
	for _, ev := range e.events {
		if ev.Type != events.RetentionDue || ev.DocumentID == "" || ev.Data["action"] == nil {
			t.Fatalf("event = %+v", ev)
		}
	}
	if len(e.notif.msgs) != 1 || len(e.notif.users) != 1 || e.notif.users[0] != e.admin {
		t.Fatalf("notifications = %+v to %v", e.notif.msgs, e.notif.users)
	}
	if m := e.notif.msgs[0]; m.Link != "https://crate.test/retention" || m.Event != events.RetentionDue {
		t.Fatalf("message = %+v", m)
	}
	flags, _ := e.st.ListRetentionFlags(ctx, 10)
	if len(flags) != 2 { // the trashed document is no longer listed
		t.Fatalf("flags = %+v", flags)
	}

	// A second run finds nothing new, so nothing repeats and no mail is sent.
	res, err = e.svc.Run(ctx)
	if err != nil || res.Total() != 0 || len(e.notif.msgs) != 1 || len(e.events) != 3 {
		t.Fatalf("second run = %+v %v (msgs %d events %d)", res, err, len(e.notif.msgs), len(e.events))
	}
	// A trashed document can be restored and is not trashed again.
	if err := e.st.RestoreDocument(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if da, _ = e.st.GetDocument(ctx, a.ID); da.DeletedAt != nil {
		t.Fatal("restored document was trashed again")
	}
	if last := e.svc.LastRun(ctx); last == nil {
		t.Fatal("last run not saved")
	}
}

func TestLowResourceWorksInSmallBatches(t *testing.T) {
	ctx := context.Background()
	e := setup(t, true)
	k := e.kind(t, "Invoice")
	e.policy(t, k, 1, store.RetentionNotify, "")
	for i := 0; i < 30; i++ {
		e.doc(t, fmt.Sprintf("Invoice %d", i), k, "2010-01-01")
	}
	if err := e.svc.SetEnabled(ctx, true, true); err != nil {
		t.Fatal(err)
	}
	res, err := e.svc.Run(ctx)
	if err != nil || res.Notified != 25 || !res.More {
		t.Fatalf("first batch = %+v %v", res, err)
	}
	res, err = e.svc.Run(ctx)
	if err != nil || res.Notified != 5 || res.More {
		t.Fatalf("second batch = %+v %v", res, err)
	}
}

func TestTickRunsOncePerDayAfterThreeAM(t *testing.T) {
	ctx := context.Background()
	e := setup(t, false)
	k := e.kind(t, "Invoice")
	e.policy(t, k, 1, store.RetentionNotify, "")
	e.doc(t, "Old", k, "2010-01-01")
	_ = e.svc.SetEnabled(ctx, true, true)

	e.svc.Now = func() time.Time { return time.Date(2026, 12, 11, 1, 0, 0, 0, time.Local) }
	e.svc.tick(ctx)
	if len(e.events) != 0 {
		t.Fatal("ran before 03:00")
	}
	e.svc.Now = func() time.Time { return time.Date(2026, 12, 11, 4, 0, 0, 0, time.Local) }
	e.svc.tick(ctx)
	if len(e.events) != 1 {
		t.Fatalf("events after first tick = %d", len(e.events))
	}
	e.doc(t, "Old 2", k, "2010-01-01")
	e.svc.tick(ctx)
	if len(e.events) != 1 {
		t.Fatal("ran twice in one day")
	}
	e.svc.Now = func() time.Time { return time.Date(2026, 12, 12, 4, 0, 0, 0, time.Local) }
	e.svc.tick(ctx)
	if len(e.events) != 2 {
		t.Fatalf("next day events = %d", len(e.events))
	}
}

func TestPresetsApplyCreateKindsAndKeepExistingRules(t *testing.T) {
	ctx := context.Background()
	e := setup(t, false)
	for _, p := range Presets() {
		if p.Disclaimer == "" || len(p.Rules) == 0 {
			t.Fatalf("preset %s incomplete", p.ID)
		}
	}
	inv := e.kind(t, "invoice") // matched case-insensitively
	e.policy(t, inv, 99, store.RetentionTrash, "")
	res, err := e.svc.ApplyPreset(ctx, "de", false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Skipped != 1 || res.KindsCreated == 0 || res.Created == 0 {
		t.Fatalf("result = %+v", res)
	}
	if p, _ := e.st.GetRetentionPolicy(ctx, inv); p.KeepYears != 99 {
		t.Fatalf("existing rule overwritten: %+v", p)
	}
	res, err = e.svc.ApplyPreset(ctx, "de", true)
	if err != nil || res.Updated != 10 || res.Created != 0 {
		t.Fatalf("overwrite = %+v %v", res, err)
	}
	if p, _ := e.st.GetRetentionPolicy(ctx, inv); p.KeepYears != 8 || p.Action != store.RetentionReview {
		t.Fatalf("rule = %+v", p)
	}
	// Deeds and birth certificates default to keep-original and never expire.
	kinds, _ := e.st.ListEntities(ctx, store.DocumentTypes)
	for _, k := range kinds {
		if k.Name == "Deed" || k.Name == "Birth certificate" {
			p, err := e.st.GetRetentionPolicy(ctx, k.ID)
			if err != nil || p.PaperDefault != store.PaperKeepOriginal || p.KeepYears != 0 {
				t.Fatalf("%s policy = %+v %v", k.Name, p, err)
			}
		}
	}
	if enabled := e.svc.Enabled(ctx); enabled {
		t.Fatal("applying a preset must not enable the job")
	}
	if _, err := e.svc.ApplyPreset(ctx, "xx", false); !errors.Is(err, store.ErrInvalidInput) {
		t.Fatalf("unknown preset: %v", err)
	}
}
