package automation

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/jobs"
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

func testEngine(t *testing.T, st *store.Store) (*Engine, *jobs.Queue) {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	q := jobs.New(st, log, 1)
	e := New(st, q, events.NewBroker(), nil, log)
	e.Register(q)
	fixed := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	e.Now = func() time.Time { return fixed }
	return e, q
}

func insertDoc(t *testing.T, st *store.Store, d *store.Document) *store.Document {
	t.Helper()
	if d.OriginalFilename == "" {
		d.OriginalFilename = "file.pdf"
	}
	if d.MimeType == "" {
		d.MimeType = "application/pdf"
	}
	if d.OriginalKey == "" {
		d.OriginalKey = "orig/" + d.Title
	}
	if d.Checksum == "" {
		d.Checksum = "sum-" + d.Title
	}
	if d.Status == "" {
		d.Status = store.StatusReady
	}
	if d.Source == "" {
		d.Source = "upload"
	}
	if err := st.CreateDocument(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	return d
}

func tagAction(id string) Action {
	return Action{Type: ActionAddTags, Params: rawJSON(map[string]any{"tagIds": []string{id}})}
}

func TestDateReachedIdempotent(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	e, _ := testEngine(t, st)
	date := "2026-07-15" // 30 days after the frozen "today"
	doc := insertDoc(t, st, &store.Document{Title: "Passport", DocumentDate: &date, Source: "upload"})
	other := "2026-01-01"
	insertDoc(t, st, &store.Document{Title: "Old", DocumentDate: &other})

	rule, err := e.Create(ctx, &Rule{
		Name: "Expiry", Enabled: true,
		Trigger: Trigger{Type: TriggerDateReached, Field: DateFieldDocumentDate, Offset: "-30d"},
		Actions: []Action{{Type: ActionAddNote, Params: rawJSON(map[string]any{"template": "Renew {{document.title}}"})}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	n, err := e.SweepDates(ctx)
	if err != nil || n != 1 {
		t.Fatalf("first sweep = %d, %v", n, err)
	}
	n, err = e.SweepDates(ctx)
	if err != nil || n != 0 {
		t.Fatalf("second sweep = %d, %v (want 0)", n, err)
	}
	var jobs int
	if err := st.QueryRow(ctx, `SELECT COUNT(*) FROM jobs WHERE type = ?`, JobRun).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 1 {
		t.Fatalf("queued jobs = %d, want 1", jobs)
	}
	var fired int
	if err := st.QueryRow(ctx, `SELECT COUNT(*) FROM automation_date_fired WHERE rule_id = ? AND document_id = ?`, rule.ID, doc.ID).Scan(&fired); err != nil {
		t.Fatal(err)
	}
	if fired != 1 {
		t.Fatalf("fired rows = %d", fired)
	}
}

func TestDateReachedSkipsUnmatched(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	e, _ := testEngine(t, st)
	date := "2026-07-15"
	insertDoc(t, st, &store.Document{Title: "Upload", DocumentDate: &date, Source: "upload"})
	_, err := e.Create(ctx, &Rule{
		Name: "Email only", Enabled: true,
		Trigger:    Trigger{Type: TriggerDateReached, Offset: "-30d"},
		Conditions: Node{Op: "and", Items: []Node{{Field: FieldSource, Operator: "is", Value: rawJSON([]string{"email"})}}},
		Actions:    []Action{{Type: ActionAddNote, Params: rawJSON(map[string]any{"template": "hi"})}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	n, err := e.SweepDates(ctx)
	if err != nil || n != 0 {
		t.Fatalf("sweep = %d, %v", n, err)
	}
	var fired int
	_ = st.QueryRow(ctx, `SELECT COUNT(*) FROM automation_date_fired`).Scan(&fired)
	if fired != 0 {
		t.Fatal("unmatched document should not be claimed")
	}
}

type memFields struct {
	dated []DatedDocument
	vals  map[string]map[string]string
}

func (m memFields) FieldValues(_ context.Context, id string) (map[string]string, error) {
	if m.vals == nil {
		return map[string]string{}, nil
	}
	return m.vals[id], nil
}
func (m memFields) DocumentsWithDate(context.Context, string, string, string) ([]DatedDocument, error) {
	return m.dated, nil
}
func (m memFields) Fields(context.Context) ([]FieldInfo, error) {
	return []FieldInfo{{Key: "expiry_date", Name: "Expiry", Type: "date"}}, nil
}

func TestDateReachedCustomField(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	e, _ := testEngine(t, st)
	doc := insertDoc(t, st, &store.Document{Title: "Warranty"})
	e.SetFieldProvider(memFields{dated: []DatedDocument{{DocumentID: doc.ID, Date: "2026-07-15"}}})
	if _, err := e.Create(ctx, &Rule{
		Name: "Field date", Enabled: true,
		Trigger: Trigger{Type: TriggerDateReached, Field: "expiry_date", Offset: "-30d"},
		Actions: []Action{{Type: ActionAddNote, Params: rawJSON(map[string]any{"template": "soon"})}},
	}, nil); err != nil {
		t.Fatal(err)
	}
	// Create also sweeps in the background, so either sweep may claim the date.
	if n, err := e.SweepRule(ctx, mustRule(t, e, "Field date")); err != nil || n > 1 {
		t.Fatalf("first = %d %v", n, err)
	}
	var fired int
	if err := st.QueryRow(ctx, `SELECT COUNT(*) FROM automation_date_fired`).Scan(&fired); err != nil || fired != 1 {
		t.Fatalf("claims = %d %v", fired, err)
	}
	if n, err := e.SweepDates(ctx); err != nil || n != 0 {
		t.Fatalf("second = %d %v", n, err)
	}
}

func mustRule(t *testing.T, e *Engine, name string) *Rule {
	t.Helper()
	rules, err := e.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("rule %q not found", name)
	return nil
}

func TestLoopProtection(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	e, _ := testEngine(t, st)
	e.MaxDepth = 1
	tag, err := st.CreateTag(ctx, "Bills", "#6366f1", nil)
	if err != nil {
		t.Fatal(err)
	}
	doc := insertDoc(t, st, &store.Document{Title: "Bill"})
	rule, err := e.Create(ctx, &Rule{
		Name: "Tag updates", Enabled: true,
		Trigger: Trigger{Type: TriggerDocumentUpdated},
		Actions: []Action{tagAction(tag.ID)},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	before := *doc
	after := *doc
	e.onDomain(events.DomainEvent{Type: events.DocumentUpdated, DocumentID: doc.ID, Before: &before, After: &after, Depth: 1})
	runs, err := e.Runs(ctx, rule.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].Status != StatusSkipped || runs[0].Error == "" {
		t.Fatalf("runs = %+v", runs)
	}
	var jobs int
	_ = st.QueryRow(ctx, `SELECT COUNT(*) FROM jobs`).Scan(&jobs)
	if jobs != 0 {
		t.Fatalf("depth limit should not enqueue, jobs=%d", jobs)
	}

	// A rule does not re-trigger itself through its own changes.
	e.MaxDepth = 5
	e.onDomain(events.DomainEvent{Type: events.DocumentUpdated, DocumentID: doc.ID, Before: &before, After: &after, Chain: []string{rule.ID}})
	_ = st.QueryRow(ctx, `SELECT COUNT(*) FROM jobs`).Scan(&jobs)
	if jobs != 0 {
		t.Fatal("rule in the chain should be skipped")
	}

	e.onDomain(events.DomainEvent{Type: events.DocumentUpdated, DocumentID: doc.ID, Before: &before, After: &after})
	payload, _ := json.Marshal(invocation{RuleID: rule.ID, DocumentID: doc.ID, Trigger: TriggerDocumentUpdated})
	if err := e.handleRun(ctx, &store.Job{Payload: payload}); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetDocument(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.TagIDs) != 1 || got.TagIDs[0] != tag.ID {
		t.Fatalf("tags = %v", got.TagIDs)
	}
	// The follow-up event is in the rule's chain, so it must not enqueue again.
	_ = st.QueryRow(ctx, `SELECT COUNT(*) FROM jobs WHERE type = ?`, JobRun).Scan(&jobs)
	if jobs != 1 {
		t.Fatalf("jobs = %d, want 1 (the original enqueue)", jobs)
	}
}

func TestDryRunDoesNotMutate(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	e, _ := testEngine(t, st)
	tag, err := st.CreateTag(ctx, "Bills", "#6366f1", nil)
	if err != nil {
		t.Fatal(err)
	}
	doc := insertDoc(t, st, &store.Document{Title: "Bill", OriginalFilename: "bill.pdf", Source: "email"})
	if _, err := st.Exec(ctx, `UPDATE documents SET content = ? WHERE id = ?`, "please pay invoice 42", doc.ID); err != nil {
		t.Fatal(err)
	}
	rule := &Rule{
		Name: "File bills", Enabled: true,
		Trigger: Trigger{Type: TriggerDocumentAdded, Sources: []string{"email"}},
		Conditions: Node{Op: "and", Items: []Node{
			{Field: FieldContent, Operator: "matches", Value: rawJSON(`invoice \d+`)},
			{Field: FieldMimeType, Operator: "is", Value: rawJSON([]string{"application/pdf"})},
		}},
		Actions: []Action{tagAction(tag.ID)},
	}
	res, err := e.Test(ctx, rule, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Matched || res.Status != StatusSuccess || len(res.Actions) != 1 || !res.Actions[0].Changed {
		t.Fatalf("result = %+v", res)
	}
	got, _ := st.GetDocument(ctx, doc.ID)
	if len(got.TagIDs) != 0 {
		t.Fatalf("dry run wrote tags %v", got.TagIDs)
	}
	var runs int
	_ = st.QueryRow(ctx, `SELECT COUNT(*) FROM automation_runs`).Scan(&runs)
	if runs != 0 {
		t.Fatal("dry run should not record history")
	}
}

func TestAddedFiresOnceAfterProcessing(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	e, _ := testEngine(t, st)
	doc := insertDoc(t, st, &store.Document{Title: "Mail", Status: store.StatusPending, Source: "email"})
	if _, err := e.Create(ctx, &Rule{
		Name: "On add", Enabled: true,
		Trigger: Trigger{Type: TriggerDocumentAdded, Sources: []string{"email"}},
		Actions: []Action{{Type: ActionAddNote, Params: rawJSON(map[string]any{"template": "hello"})}},
	}, nil); err != nil {
		t.Fatal(err)
	}
	e.onDomain(events.DomainEvent{Type: events.DocumentAdded, DocumentID: doc.ID, Source: "email"})
	var jobs int
	_ = st.QueryRow(ctx, `SELECT COUNT(*) FROM jobs`).Scan(&jobs)
	if jobs != 0 {
		t.Fatal("document.added should wait until processing finishes")
	}
	e.onDomain(events.DomainEvent{Type: events.DocumentProcessed, DocumentID: doc.ID, Source: "email"})
	_ = st.QueryRow(ctx, `SELECT COUNT(*) FROM jobs WHERE type = ?`, JobRun).Scan(&jobs)
	if jobs != 1 {
		t.Fatalf("jobs after processed = %d", jobs)
	}
	e.onDomain(events.DomainEvent{Type: events.DocumentProcessed, DocumentID: doc.ID, Source: "email"})
	_ = st.QueryRow(ctx, `SELECT COUNT(*) FROM jobs WHERE type = ?`, JobRun).Scan(&jobs)
	if jobs != 1 {
		t.Fatalf("document.added fired again, jobs=%d", jobs)
	}
}

func TestSourceFilter(t *testing.T) {
	tr := Trigger{Type: TriggerDocumentAdded, Sources: []string{"email"}}
	e := &Engine{}
	if e.triggerMatches(context.Background(), tr, events.DomainEvent{Source: "upload"}) {
		t.Fatal("upload should not match an email-only trigger")
	}
	if !e.triggerMatches(context.Background(), tr, events.DomainEvent{Source: "email"}) {
		t.Fatal("email should match")
	}
}
