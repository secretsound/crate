package automation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/crate-docs/crate/internal/store"
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", store.ErrInvalidInput, fmt.Sprintf(format, args...))
}

// Validate normalizes and checks a rule.
func Validate(r *Rule) error {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		return invalid("name is required")
	}
	if len([]rune(r.Name)) > 120 {
		return invalid("name is too long")
	}
	if len(r.Description) > 2000 {
		return invalid("description is too long")
	}
	t := &r.Trigger
	if !slices.Contains(TriggerTypes, t.Type) {
		return invalid("unknown trigger %q", t.Type)
	}
	for _, s := range t.Sources {
		if !slices.Contains(Sources, s) {
			return invalid("unknown source %q", s)
		}
	}
	switch t.Type {
	case TriggerDateReached:
		if t.Field == "" {
			t.Field = DateFieldDocumentDate
		}
		if _, err := OffsetDays(t.Offset); err != nil {
			return invalid("%v", err)
		}
	case TriggerSchedule:
		if strings.TrimSpace(t.Cron) == "" {
			return invalid("schedule needs a cron expression")
		}
		if _, err := ParseCron(t.Cron); err != nil {
			return invalid("invalid schedule %q: %v", t.Cron, err)
		}
		if t.Mode == "" {
			t.Mode = ModeOnce
		}
		if t.Mode != ModeOnce && t.Mode != ModeDigest && t.Mode != ModeEach {
			return invalid("schedule mode must be once, digest or each")
		}
	}
	if err := ValidateConditions(r.Conditions); err != nil {
		return invalid("%v", err)
	}
	if len(r.Actions) == 0 {
		return invalid("add at least one action")
	}
	if len(r.Actions) > 30 {
		return invalid("too many actions (max 30)")
	}
	for i := range r.Actions {
		a := &r.Actions[i]
		at, ok := actionType(a.Type)
		if !ok {
			return invalid("unknown action %q", a.Type)
		}
		if err := at.Validate(a.Params); err != nil {
			return invalid("action %d (%s): %v", i+1, a.Type, err)
		}
		if a.ID == "" {
			a.ID = fmt.Sprintf("a%d", i+1)
		}
	}
	return nil
}

// List returns all rules.
func (e *Engine) List(ctx context.Context) ([]*Rule, error) { return e.repo.list(ctx) }

// Get returns one rule.
func (e *Engine) Get(ctx context.Context, id string) (*Rule, error) { return e.repo.get(ctx, id) }

// Create validates and stores a rule.
func (e *Engine) Create(ctx context.Context, r *Rule, createdBy *string) (*Rule, error) {
	if err := Validate(r); err != nil {
		return nil, err
	}
	r.ID = store.NewID()
	r.CreatedBy = createdBy
	if err := e.repo.create(ctx, r); err != nil {
		return nil, err
	}
	e.ruleChanged(ctx, r.ID)
	return e.repo.get(ctx, r.ID)
}

// Update replaces a rule's definition.
func (e *Engine) Update(ctx context.Context, id string, r *Rule) (*Rule, error) {
	if err := Validate(r); err != nil {
		return nil, err
	}
	r.ID = id
	if err := e.repo.update(ctx, r); err != nil {
		return nil, err
	}
	e.ruleChanged(ctx, id)
	return e.repo.get(ctx, id)
}

// SetEnabled toggles a rule.
func (e *Engine) SetEnabled(ctx context.Context, id string, enabled bool) (*Rule, error) {
	r, err := e.repo.get(ctx, id)
	if err != nil {
		return nil, err
	}
	r.Enabled = enabled
	if err := e.repo.update(ctx, r); err != nil {
		return nil, err
	}
	e.ruleChanged(ctx, id)
	return e.repo.get(ctx, id)
}

// Delete removes a rule and its history.
func (e *Engine) Delete(ctx context.Context, id string) error {
	if err := e.repo.delete(ctx, id); err != nil {
		return err
	}
	e.ruleChanged(ctx, id)
	return nil
}

// Runs returns a rule's recent run history.
func (e *Engine) Runs(ctx context.Context, id string, limit int) ([]Run, error) {
	if _, err := e.repo.get(ctx, id); err != nil {
		return nil, err
	}
	return e.repo.runs(ctx, id, limit)
}

// Test evaluates r against a document (or, for document-less rules, the
// current situation) and reports what would happen, without side effects.
func (e *Engine) Test(ctx context.Context, r *Rule, documentID string) (*Result, error) {
	if r.Name == "" {
		r.Name = "Untitled automation"
	}
	if err := Validate(r); err != nil {
		return nil, err
	}
	inv := invocation{RuleID: r.ID, Trigger: r.Trigger.Type}
	if documentID != "" {
		doc, err := e.st.GetDocument(ctx, documentID)
		if err != nil {
			return nil, err
		}
		inv.DocumentID = doc.ID
		if r.Trigger.Type == TriggerDateReached {
			inv.ReminderDate = e.dateValue(ctx, r.Trigger.Field, doc)
		}
		if r.Trigger.Type == TriggerProcessingFailed && doc.Error != nil {
			inv.Error = *doc.Error
		}
		return e.execute(ctx, r, doc, inv, true), nil
	}
	if r.Trigger.DocumentScoped() {
		return nil, invalid("choose a document to test with")
	}
	if r.Trigger.Type == TriggerSchedule && r.Trigger.Mode == ModeDigest {
		since := e.Now().AddDate(0, 0, -7)
		if r.LastRunAt != nil {
			since = *r.LastRunAt
		}
		docs, err := e.matchingDocuments(ctx, r, since)
		if err != nil {
			return nil, err
		}
		inv.documents = docs
	}
	return e.execute(ctx, r, nil, inv, true), nil
}

func (e *Engine) dateValue(ctx context.Context, field string, d *store.Document) string {
	if field == "" || field == DateFieldDocumentDate {
		if d.DocumentDate != nil {
			return *d.DocumentDate
		}
		return ""
	}
	if e.fields != nil {
		if vals, err := e.fields.FieldValues(ctx, d.ID); err == nil {
			return vals[field]
		}
	}
	return ""
}

// RunNow queues a manual run of a rule.
func (e *Engine) RunNow(ctx context.Context, id string) error {
	if _, err := e.repo.get(ctx, id); err != nil {
		return err
	}
	_, err := e.queue.Enqueue(ctx, JobManual, nil, invocation{RuleID: id, Trigger: "manual"})
	return err
}

// FieldList returns custom fields for the rule builder.
func (e *Engine) FieldList(ctx context.Context) []FieldInfo {
	if e.fields == nil {
		return []FieldInfo{}
	}
	list, err := e.fields.Fields(ctx)
	if err != nil || list == nil {
		return []FieldInfo{}
	}
	return list
}

// ---- scheduling

// Start runs the scheduler (cron rules, daily date.reached sweep, run
// history pruning) until ctx is done.
func (e *Engine) Start(ctx context.Context) {
	e.cronMu.Lock()
	e.cron = cron.New(cron.WithParser(cronParser))
	_, _ = e.cron.AddFunc("0 7 * * *", func() { e.sweepAll(ctx) })
	_, _ = e.cron.AddFunc("30 3 * * *", func() {
		if err := e.repo.pruneRuns(ctx, e.Now().AddDate(0, 0, -90)); err != nil {
			e.log.Warn("automation: prune runs", "err", err)
		}
	})
	e.cronMu.Unlock()
	e.reloadSchedules(ctx)
	e.cron.Start()
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
		e.sweepAll(ctx)
	}()
	<-ctx.Done()
	<-e.cron.Stop().Done()
}

func (e *Engine) ruleChanged(ctx context.Context, id string) {
	e.reloadSchedules(ctx)
	r, err := e.repo.get(ctx, id)
	if err == nil && r.Enabled && r.Trigger.Type == TriggerDateReached {
		go func() {
			if _, err := e.SweepRule(context.WithoutCancel(ctx), r); err != nil {
				e.log.Warn("automation: date sweep", "rule", r.ID, "err", err)
			}
		}()
	}
}

func (e *Engine) reloadSchedules(ctx context.Context) {
	e.cronMu.Lock()
	defer e.cronMu.Unlock()
	if e.cron == nil {
		return
	}
	for id, entry := range e.cronEntries {
		e.cron.Remove(entry)
		delete(e.cronEntries, id)
	}
	rules, err := e.repo.enabledByTrigger(ctx, TriggerSchedule)
	if err != nil {
		e.log.Warn("automation: load schedules", "err", err)
		return
	}
	for _, r := range rules {
		sched, err := ParseCron(r.Trigger.Cron)
		if err != nil {
			continue
		}
		id := r.ID
		e.cronEntries[id] = e.cron.Schedule(sched, cron.FuncJob(func() {
			if _, err := e.queue.Enqueue(context.WithoutCancel(ctx), JobSchedule, nil, invocation{RuleID: id, Trigger: TriggerSchedule}); err != nil {
				e.log.Warn("automation: enqueue schedule", "rule", id, "err", err)
			}
		}))
	}
}

func (e *Engine) sweepAll(ctx context.Context) {
	n, err := e.SweepDates(ctx)
	if err != nil && ctx.Err() == nil {
		e.log.Warn("automation: date sweep", "err", err)
	}
	if n > 0 {
		e.log.Info("automation: date reminders queued", "count", n)
	}
}

// SweepDates queues date.reached runs that are due. It is idempotent: each
// rule fires at most once per document and date.
func (e *Engine) SweepDates(ctx context.Context) (int, error) {
	rules, err := e.repo.enabledByTrigger(ctx, TriggerDateReached)
	if err != nil {
		return 0, err
	}
	total := 0
	var errs []error
	for _, r := range rules {
		n, err := e.SweepRule(ctx, r)
		total += n
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.Name, err))
		}
	}
	return total, errors.Join(errs...)
}

// SweepRule queues due date.reached runs for one rule. A date is due from
// date+offset until the date itself for reminders before it (negative
// offsets), or for a 7-day grace period otherwise, so a server that was
// down still catches up without reminding about long-past dates.
func (e *Engine) SweepRule(ctx context.Context, r *Rule) (int, error) {
	off, err := OffsetDays(r.Trigger.Offset)
	if err != nil {
		return 0, err
	}
	grace := max(7, -off)
	now := e.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	from := today.AddDate(0, 0, -off-grace).Format("2006-01-02")
	to := today.AddDate(0, 0, -off).Format("2006-01-02")

	var dated []DatedDocument
	field := r.Trigger.Field
	if field == "" || field == DateFieldDocumentDate {
		rows, err := e.st.Query(ctx, `SELECT id, document_date FROM documents
			WHERE deleted_at IS NULL AND document_date >= ? AND document_date <= ?`, from, to)
		if err != nil {
			return 0, err
		}
		for rows.Next() {
			var d DatedDocument
			if rows.Scan(&d.DocumentID, &d.Date) == nil {
				dated = append(dated, d)
			}
		}
		rows.Close()
	} else if e.fields != nil {
		if dated, err = e.fields.DocumentsWithDate(ctx, field, from, to); err != nil {
			return 0, err
		}
	}

	n := 0
	for _, dd := range dated {
		doc, err := e.st.GetDocument(ctx, dd.DocumentID)
		if err != nil || doc.DeletedAt != nil {
			continue
		}
		ok, _, err := Evaluate(ctx, r.Conditions, e.subject(ctx, doc, ""))
		if err != nil || !ok {
			continue
		}
		date := dd.Date
		if len(date) > 10 {
			date = date[:10]
		}
		claimed, err := e.repo.claimDate(ctx, r.ID, doc.ID, date)
		if err != nil {
			return n, err
		}
		if !claimed {
			continue
		}
		e.enqueue(ctx, JobRun, invocation{RuleID: r.ID, DocumentID: doc.ID, Trigger: TriggerDateReached, ReminderDate: date})
		n++
	}
	return n, nil
}

// NextRun returns when a schedule rule will next run.
func NextRun(r *Rule, now time.Time) *time.Time {
	if r.Trigger.Type != TriggerSchedule || !r.Enabled {
		return nil
	}
	s, err := ParseCron(r.Trigger.Cron)
	if err != nil {
		return nil
	}
	t := s.Next(now)
	return &t
}
