// Package automation runs "when / if / then" rules: triggers (document
// events, dates, schedules, system events), AND/OR condition trees and
// ordered actions, executed on the job queue with run history and loop
// protection.
package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/notify"
	"github.com/crate-docs/crate/internal/store"
)

// Job types handled by the engine.
const (
	JobRun      = "automation.run"
	JobSchedule = "automation.schedule"
	JobManual   = "automation.manual"
)

// DefaultMaxDepth is how many automations may trigger each other in a chain.
const DefaultMaxDepth = 5

// Enqueuer queues background jobs (jobs.Queue).
type Enqueuer interface {
	Enqueue(ctx context.Context, typ string, documentID *string, payload any) (*store.Job, error)
}

// Engine evaluates and runs rules.
type Engine struct {
	st     *store.Store
	repo   *repo
	queue  Enqueuer
	broker *events.Broker
	notify *notify.Service
	log    *slog.Logger
	fields FieldProvider

	MaxDepth int
	Now      func() time.Time

	cronMu      sync.Mutex
	cron        *cron.Cron
	cronEntries map[string]cron.EntryID
}

// New creates an engine and subscribes it to the broker's domain events.
func New(st *store.Store, queue Enqueuer, broker *events.Broker, n *notify.Service, log *slog.Logger) *Engine {
	e := &Engine{
		st: st, repo: &repo{st: st}, queue: queue, broker: broker, notify: n, log: log,
		fields: StoreFields{St: st}, MaxDepth: DefaultMaxDepth, Now: time.Now,
		cronEntries: map[string]cron.EntryID{},
	}
	if broker != nil {
		broker.OnDomain(e.onDomain)
	}
	return e
}

// SetFieldProvider replaces the custom field lookup (nil disables fields).
func (e *Engine) SetFieldProvider(fp FieldProvider) { e.fields = fp }

// Register adds the engine's job handlers to the queue.
func (e *Engine) Register(r *jobs.Queue) {
	r.Register(JobRun, e.handleRun)
	r.Register(JobSchedule, e.handleSchedule)
	r.Register(JobManual, e.handleManual)
}

// invocation is what caused a run (also the job payload).
type invocation struct {
	RuleID       string         `json:"ruleId"`
	DocumentID   string         `json:"documentId,omitempty"`
	Trigger      string         `json:"trigger"`
	Depth        int            `json:"depth,omitempty"`
	Chain        []string       `json:"chain,omitempty"`
	Source       string         `json:"source,omitempty"`
	Field        string         `json:"field,omitempty"`
	Error        string         `json:"error,omitempty"`
	ReminderDate string         `json:"reminderDate,omitempty"`
	Data         map[string]any `json:"data,omitempty"`

	documents []*store.Document
}

// ---- event dispatch

func (e *Engine) onDomain(ev events.DomainEvent) {
	ctx := context.Background()
	switch ev.Type {
	case events.DocumentAdded:
		if err := e.repo.recordSource(ctx, ev.DocumentID, ev.Source, ev.Depth); err != nil {
			e.log.Warn("automation: record document source", "document", ev.DocumentID, "err", err)
			return
		}
		// Processing usually finishes later and fires document.added then; if
		// it already finished, fire now.
		if d, err := e.st.GetDocument(ctx, ev.DocumentID); err == nil && (d.Status == store.StatusReady || d.Status == store.StatusFailed) {
			e.fireAdded(ctx, ev)
		}
	case events.DocumentProcessed:
		e.fireAdded(ctx, ev)
		e.fire(ctx, TriggerDocumentProcessed, ev)
	case events.ProcessingFailed:
		e.fireAdded(ctx, ev)
		e.fire(ctx, TriggerProcessingFailed, ev)
	case events.DocumentUpdated:
		if ev.Before == nil || ev.After == nil {
			e.fire(ctx, TriggerDocumentUpdated, ev)
			return
		}
		if len(addedTags(ev.Before, ev.After)) > 0 {
			e.fire(ctx, TriggerDocumentTagged, ev)
		}
		if !samePtr(ev.Before.FolderID, ev.After.FolderID) {
			e.fire(ctx, TriggerDocumentMoved, ev)
		}
		e.fire(ctx, TriggerDocumentUpdated, ev)
	case events.FieldChanged:
		e.fire(ctx, TriggerFieldChanged, ev)
	case events.RetentionDue:
		e.fire(ctx, TriggerRetentionDue, ev)
	case events.BackupFailed, events.StorageLow, events.IntegrityFailed, events.GapDetected:
		e.fire(ctx, ev.Type, ev)
	}
}

// fireAdded runs document.added rules once per document, after processing.
func (e *Engine) fireAdded(ctx context.Context, ev events.DomainEvent) {
	source, depth, ok, err := e.repo.claimAdded(ctx, ev.DocumentID)
	if err != nil || !ok {
		return
	}
	added := ev
	added.Type, added.Source = events.DocumentAdded, source
	if depth > added.Depth {
		added.Depth = depth
	}
	e.fire(ctx, TriggerDocumentAdded, added)
}

func addedTags(before, after *store.Document) []string {
	var out []string
	for _, t := range after.TagIDs {
		if !slices.Contains(before.TagIDs, t) {
			out = append(out, t)
		}
	}
	return out
}

func samePtr(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func (e *Engine) fire(ctx context.Context, trigger string, ev events.DomainEvent) {
	rules, err := e.repo.enabledByTrigger(ctx, trigger)
	if err != nil {
		e.log.Warn("automation: load rules", "trigger", trigger, "err", err)
		return
	}
	for _, r := range rules {
		if !e.triggerMatches(ctx, r.Trigger, ev) {
			continue
		}
		// A rule never re-triggers itself through its own changes.
		if slices.Contains(ev.Chain, r.ID) {
			continue
		}
		inv := invocation{
			RuleID: r.ID, DocumentID: ev.DocumentID, Trigger: trigger, Depth: ev.Depth, Chain: ev.Chain,
			Source: ev.Source, Field: ev.Field, Error: ev.Error, Data: ev.Data,
		}
		if ev.Depth >= e.MaxDepth {
			e.recordSkipped(ctx, r, inv, fmt.Sprintf("stopped: %d automations already ran in a chain (loop protection)", ev.Depth))
			continue
		}
		e.enqueue(ctx, JobRun, inv)
	}
}

func (e *Engine) enqueue(ctx context.Context, typ string, inv invocation) {
	var docID *string
	if inv.DocumentID != "" {
		id := inv.DocumentID
		docID = &id
	}
	if _, err := e.queue.Enqueue(ctx, typ, docID, inv); err != nil {
		e.log.Warn("automation: enqueue", "rule", inv.RuleID, "err", err)
	}
}

func (e *Engine) recordSkipped(ctx context.Context, r *Rule, inv invocation, reason string) {
	run := &Run{ID: store.NewID(), RuleID: r.ID, Trigger: inv.Trigger, Status: StatusSkipped, Error: reason,
		Actions: []ActionResult{}, Depth: inv.Depth, CreatedAt: e.Now().UTC()}
	if inv.DocumentID != "" {
		id := inv.DocumentID
		run.DocumentID = &id
	}
	if err := e.repo.recordRun(ctx, run); err != nil {
		e.log.Warn("automation: record run", "err", err)
	}
}

func (e *Engine) triggerMatches(ctx context.Context, t Trigger, ev events.DomainEvent) bool {
	switch t.Type {
	case TriggerDocumentAdded:
		return len(t.Sources) == 0 || slices.Contains(t.Sources, ev.Source)
	case TriggerDocumentTagged:
		if ev.Before == nil || ev.After == nil {
			return false
		}
		added := addedTags(ev.Before, ev.After)
		if len(t.TagIDs) == 0 {
			return len(added) > 0
		}
		for _, id := range added {
			if slices.Contains(t.TagIDs, id) {
				return true
			}
		}
		return false
	case TriggerDocumentMoved:
		if ev.After == nil || t.FolderID == "" {
			return true
		}
		to := ev.After.FolderID
		if to == nil {
			return false
		}
		if *to == t.FolderID {
			return true
		}
		if t.IncludeSubfolders {
			if f, err := e.st.GetFolder(ctx, *to); err == nil {
				return strings.Contains(f.IDPath, "/"+t.FolderID+"/")
			}
		}
		return false
	case TriggerFieldChanged:
		return t.Field == "" || t.Field == ev.Field
	}
	return true
}

// ---- job handlers

func (e *Engine) handleRun(ctx context.Context, job *store.Job) error {
	var inv invocation
	if err := json.Unmarshal(job.Payload, &inv); err != nil || inv.RuleID == "" {
		return nil
	}
	r, err := e.repo.get(ctx, inv.RuleID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !r.Enabled {
		return nil
	}
	var doc *store.Document
	if inv.DocumentID != "" {
		doc, err = e.st.GetDocument(ctx, inv.DocumentID)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		// Retention moves documents to the trash before rules see the event.
		if doc.DeletedAt != nil && inv.Trigger != TriggerRetentionDue {
			return nil
		}
	}
	e.execute(ctx, r, doc, inv, false)
	return nil
}

func (e *Engine) handleSchedule(ctx context.Context, job *store.Job) error {
	var inv invocation
	if err := json.Unmarshal(job.Payload, &inv); err != nil || inv.RuleID == "" {
		return nil
	}
	r, err := e.repo.get(ctx, inv.RuleID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !r.Enabled && inv.Trigger != "manual" {
		return nil
	}
	return e.runScheduled(ctx, r, inv)
}

func (e *Engine) runScheduled(ctx context.Context, r *Rule, inv invocation) error {
	if inv.Trigger == "" {
		inv.Trigger = TriggerSchedule
	}
	switch r.Trigger.Mode {
	case ModeDigest:
		since := e.Now().AddDate(0, 0, -7)
		if r.LastRunAt != nil {
			since = *r.LastRunAt
		}
		docs, err := e.matchingDocuments(ctx, r, since)
		if err != nil {
			return err
		}
		if len(docs) == 0 {
			e.recordSkipped(ctx, r, inv, "no new documents since the last run")
			return nil
		}
		inv.documents = docs
		e.execute(ctx, r, nil, inv, false)
	case ModeEach:
		docs, err := e.matchingDocuments(ctx, r, time.Time{})
		if err != nil {
			return err
		}
		for _, d := range docs {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			i := inv
			i.DocumentID = d.ID
			e.execute(ctx, r, d, i, false)
		}
	default:
		e.execute(ctx, r, nil, inv, false)
	}
	return nil
}

// handleManual runs a rule now: over all matching documents for document
// triggers, or once otherwise.
func (e *Engine) handleManual(ctx context.Context, job *store.Job) error {
	var inv invocation
	if err := json.Unmarshal(job.Payload, &inv); err != nil || inv.RuleID == "" {
		return nil
	}
	r, err := e.repo.get(ctx, inv.RuleID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	inv.Trigger = "manual"
	switch {
	case r.Trigger.Type == TriggerSchedule:
		return e.runScheduled(ctx, r, inv)
	case !r.Trigger.DocumentScoped():
		e.execute(ctx, r, nil, inv, false)
		return nil
	}
	return e.eachDocument(ctx, func(d *store.Document) error {
		i := inv
		i.DocumentID = d.ID
		e.execute(ctx, r, d, i, false)
		return nil
	})
}

// eachDocument calls fn for every live document, newest first.
func (e *Engine) eachDocument(ctx context.Context, fn func(d *store.Document) error) error {
	cursor := ""
	for {
		docs, next, _, err := e.st.ListDocuments(ctx, store.DocumentFilter{Sort: "-createdAt", Limit: 200, Cursor: cursor})
		if err != nil {
			return err
		}
		for _, d := range docs {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := fn(d); err != nil {
				return err
			}
		}
		if next == "" {
			return nil
		}
		cursor = next
	}
}

var errStop = errors.New("stop")

// matchingDocuments returns live documents created after since (zero: all)
// that match the rule's conditions, capped at 500.
func (e *Engine) matchingDocuments(ctx context.Context, r *Rule, since time.Time) ([]*store.Document, error) {
	var out []*store.Document
	err := e.eachDocument(ctx, func(d *store.Document) error {
		if !since.IsZero() && !d.CreatedAt.After(since) {
			return errStop
		}
		ok, _, err := Evaluate(ctx, r.Conditions, e.subject(ctx, d, ""))
		if err != nil {
			return nil
		}
		if ok {
			out = append(out, d)
			if len(out) >= 500 {
				return errStop
			}
		}
		return nil
	})
	if errors.Is(err, errStop) {
		err = nil
	}
	return out, err
}

// ---- execution

// Result is the outcome of a run or dry run.
type Result struct {
	Matched    bool           `json:"matched"`
	Conditions []TraceItem    `json:"conditions"`
	Actions    []ActionResult `json:"actions"`
	Status     string         `json:"status"`
	Error      string         `json:"error,omitempty"`
	// Documents lists the documents a digest would include.
	Documents []DocumentRef `json:"documents,omitempty"`
}

// DocumentRef is a short document reference.
type DocumentRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func (e *Engine) subject(ctx context.Context, d *store.Document, source string) *Subject {
	s := &Subject{Doc: d, Source: d.Source, Now: e.Now()}
	if s.Source == "" {
		s.Source = source
	}
	if s.Source == "" {
		s.Source = e.repo.source(ctx, d.ID)
	}
	var (
		content    string
		contentErr error
		loaded     bool
	)
	s.content = func() (string, error) {
		if !loaded {
			content, contentErr = e.st.GetDocumentContent(ctx, d.ID)
			loaded = true
		}
		return content, contentErr
	}
	if d.FolderID != nil {
		folderID := *d.FolderID
		s.folderIDPth = func() (string, error) {
			f, err := e.st.GetFolder(ctx, folderID)
			if err != nil {
				return "", err
			}
			return f.IDPath, nil
		}
	}
	if e.fields != nil {
		var (
			vals   map[string]string
			valErr error
			done   bool
		)
		s.fields = func() (map[string]string, error) {
			if !done {
				vals, valErr = e.fields.FieldValues(ctx, d.ID)
				done = true
			}
			return vals, valErr
		}
	}
	return s
}

func patchEmpty(p store.DocumentPatch) bool {
	return !p.Title.Set && !p.FolderID.Set && !p.CorrespondentID.Set && !p.DocumentTypeID.Set && !p.TagIDs.Set &&
		!p.DocumentDate.Set && !p.ASN.Set && !p.Notes.Set
}

func cloneDoc(d *store.Document) *store.Document {
	if d == nil {
		return nil
	}
	c := *d
	c.TagIDs = slices.Clone(d.TagIDs)
	return &c
}

func (e *Engine) execute(ctx context.Context, r *Rule, doc *store.Document, inv invocation, dryRun bool) *Result {
	start := time.Now()
	res := &Result{Conditions: []TraceItem{}, Actions: []ActionResult{}}
	fail := func(err error) *Result {
		res.Status, res.Error = StatusFailed, err.Error()
		if !dryRun {
			e.saveRun(ctx, r, doc, inv, res, start)
		}
		return res
	}
	look, err := e.loadLookups(ctx)
	if err != nil {
		return fail(err)
	}
	if doc != nil {
		ok, trace, err := Evaluate(ctx, r.Conditions, e.subject(ctx, doc, inv.Source))
		res.Conditions = trace
		if err != nil {
			return fail(fmt.Errorf("conditions: %w", err))
		}
		if !ok {
			res.Status = StatusSkipped
			return res
		}
	}
	res.Matched = true
	for _, d := range inv.documents {
		res.Documents = append(res.Documents, DocumentRef{ID: d.ID, Title: d.Title})
	}

	working := cloneDoc(doc)
	rc := &RunContext{Engine: e, Rule: r, Trigger: inv.Trigger, DryRun: dryRun, Doc: working, look: look}
	var errs []string
	for _, a := range r.Actions {
		data := e.templateData(ctx, r, working, look, inv)
		rc.Data = &data
		at, ok := actionType(a.Type)
		if !ok {
			ar := ActionResult{ActionID: a.ID, Type: a.Type, Error: "unknown action type " + a.Type}
			res.Actions = append(res.Actions, ar)
			errs = append(errs, ar.Error)
			continue
		}
		if at.NeedsDocument() && working == nil {
			res.Actions = append(res.Actions, ActionResult{ActionID: a.ID, Type: a.Type, Skipped: true, Summary: "needs a document"})
			continue
		}
		ar, err := at.Run(ctx, rc, a.Params)
		ar.ActionID, ar.Type = a.ID, a.Type
		if err != nil {
			ar.Error = err.Error()
			errs = append(errs, a.Type+": "+err.Error())
		}
		res.Actions = append(res.Actions, ar)
	}

	if !dryRun && doc != nil && !patchEmpty(rc.Patch) {
		if err := e.st.UpdateDocument(ctx, doc.ID, rc.Patch); err != nil {
			errs = append(errs, "save document: "+err.Error())
		} else if after, err := e.st.GetDocument(ctx, doc.ID); err == nil {
			_ = e.st.Audit(ctx, nil, "automation.apply", "document", doc.ID, map[string]any{"rule": r.ID, "name": r.Name})
			if e.broker != nil {
				e.broker.Document("updated", doc.ID)
				e.broker.Emit(events.DomainEvent{
					Type: events.DocumentUpdated, DocumentID: doc.ID, Before: doc, After: after,
					Depth: inv.Depth + 1, Chain: append(slices.Clone(inv.Chain), r.ID),
				})
			}
		}
	}
	res.Status = StatusSuccess
	if len(errs) > 0 {
		res.Status, res.Error = StatusFailed, strings.Join(errs, "; ")
	}
	if !dryRun {
		e.saveRun(ctx, r, doc, inv, res, start)
	}
	return res
}

func (e *Engine) saveRun(ctx context.Context, r *Rule, doc *store.Document, inv invocation, res *Result, start time.Time) {
	run := &Run{ID: store.NewID(), RuleID: r.ID, Trigger: inv.Trigger, Status: res.Status, Error: res.Error, Actions: res.Actions,
		DurationMs: time.Since(start).Milliseconds(), Depth: inv.Depth, CreatedAt: e.Now().UTC()}
	if doc != nil {
		id := doc.ID
		run.DocumentID = &id
	}
	if err := e.repo.recordRun(context.WithoutCancel(ctx), run); err != nil {
		e.log.Warn("automation: record run", "rule", r.ID, "err", err)
	}
	if res.Status == StatusFailed {
		e.log.Warn("automation failed", "rule", r.Name, "document", inv.DocumentID, "err", res.Error)
	}
}

// ---- template data

type lookups struct {
	tags, folders, correspondents, documentTypes, users map[string]string
}

func (l *lookups) tagNames(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if n, ok := l.tags[id]; ok {
			out = append(out, n)
		}
	}
	return out
}

func (l *lookups) userNames(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if n, ok := l.users[id]; ok {
			out = append(out, n)
		}
	}
	return out
}

func (e *Engine) loadLookups(ctx context.Context) (*lookups, error) {
	l := &lookups{tags: map[string]string{}, folders: map[string]string{}, correspondents: map[string]string{},
		documentTypes: map[string]string{}, users: map[string]string{}}
	tags, err := e.st.ListTags(ctx)
	if err != nil {
		return nil, err
	}
	for _, t := range tags {
		l.tags[t.ID] = t.Name
	}
	folders, err := e.st.ListFolders(ctx)
	if err != nil {
		return nil, err
	}
	for _, f := range folders {
		l.folders[f.ID] = f.Path
	}
	for table, m := range map[string]map[string]string{store.Correspondents: l.correspondents, store.DocumentTypes: l.documentTypes} {
		list, err := e.st.ListEntities(ctx, table)
		if err != nil {
			return nil, err
		}
		for _, x := range list {
			m[x.ID] = x.Name
		}
	}
	users, err := e.st.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		name := u.DisplayName
		if name == "" {
			name = u.Username
		}
		l.users[u.ID] = name
	}
	return l, nil
}

func deref(p *string, table map[string]string) string {
	if p == nil {
		return ""
	}
	return table[*p]
}

func (e *Engine) docView(ctx context.Context, d *store.Document, l *lookups) notify.DocView {
	v := notify.DocView{
		ID: d.ID, Title: d.Title, Filename: d.OriginalFilename, MimeType: d.MimeType, Size: d.Size,
		Folder: deref(d.FolderID, l.folders), Correspondent: deref(d.CorrespondentID, l.correspondents),
		DocumentType: deref(d.DocumentTypeID, l.documentTypes), Tags: l.tagNames(d.TagIDs),
		Created: d.CreatedAt.Format("2006-01-02"), Notes: d.Notes, Source: d.Source,
	}
	if d.PageCount != nil {
		v.Pages = *d.PageCount
	}
	if d.DocumentDate != nil {
		v.DocumentDate = *d.DocumentDate
	}
	if d.ASN != nil {
		v.ASN = strconv.FormatInt(*d.ASN, 10)
	}
	if e.notify != nil {
		v.Link = e.notify.DocumentLink(ctx, d.ID)
	}
	return v
}

func (e *Engine) templateData(ctx context.Context, r *Rule, d *store.Document, l *lookups, inv invocation) notify.TemplateData {
	now := e.Now()
	data := notify.TemplateData{
		Rule: notify.RuleView{ID: r.ID, Name: r.Name}, Event: inv.Trigger, Error: inv.Error,
		Today: now.Format("2006-01-02"), Now: now, Data: inv.Data, Fields: map[string]string{},
		ReminderDate: inv.ReminderDate,
	}
	if inv.ReminderDate != "" {
		if t, ok := parseDay(inv.ReminderDate); ok {
			data.DaysLeft = int(t.Sub(dayOf(now)).Hours() / 24)
		}
	}
	if e.notify != nil {
		data.AppURL = e.notify.AppURL(ctx)
	}
	if d != nil {
		data.Document, data.HasDocument = e.docView(ctx, d, l), true
		if e.fields != nil {
			if vals, err := e.fields.FieldValues(ctx, d.ID); err == nil {
				data.Fields = vals
			}
		}
	}
	for _, doc := range inv.documents {
		data.Documents = append(data.Documents, e.docView(ctx, doc, l))
	}
	data.Count = len(data.Documents)
	return data
}
