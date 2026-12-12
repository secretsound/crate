// Package retention applies per-Kind retention rules. A rule says "keep N
// years from the document date (or the date it was added), then move it to
// the Trash, flag it for review or just notify". Retention never deletes
// anything permanently: the worst it does is move a document to the Trash,
// where the normal Trash retention and restore apply.
package retention

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/notify"
	"github.com/crate-docs/crate/internal/store"
)

// Settings keys.
const (
	// SettingEnabled turns the daily job on. It can only be set with an
	// explicit confirmation.
	SettingEnabled = "retentionEnabled"
	// SettingLastRun stores the outcome of the latest run.
	SettingLastRun = "retentionLastRun"
	// ReviewTag is the tag given to documents flagged for review.
	ReviewTag = "Retention review"
)

// Notifier delivers the summary to people. *notify.Service satisfies it.
type Notifier interface {
	NotifyUsers(ctx context.Context, userIDs []string, m notify.Message, ref notify.Ref) error
	AppURL(ctx context.Context) string
}

// Service plans and applies retention.
type Service struct {
	st          *store.Store
	broker      *events.Broker
	notifier    Notifier
	log         *slog.Logger
	lowResource bool

	// Now is replaceable in tests.
	Now func() time.Time
}

// New returns a service. broker and notifier may be nil.
func New(st *store.Store, broker *events.Broker, notifier Notifier, lowResource bool, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{st: st, broker: broker, notifier: notifier, log: log, lowResource: lowResource, Now: time.Now}
}

// ErrNotEnabled is returned when a run is requested while retention is off.
var ErrNotEnabled = errors.New("retention is not enabled")

// ErrConfirm is returned when enabling retention without confirmation.
var ErrConfirm = errors.New("enabling retention needs confirmation")

// Batch limits per run. Low-resource mode works in small steps.
func (s *Service) batch() int {
	if s.lowResource {
		return 25
	}
	return 500
}

// Enabled reports whether the daily job is switched on.
func (s *Service) Enabled(ctx context.Context) bool {
	settings, err := s.st.GetSettings(ctx)
	if err != nil {
		return false
	}
	var on bool
	if raw, ok := settings[SettingEnabled]; ok {
		_ = json.Unmarshal(raw, &on)
	}
	return on
}

// SetEnabled switches the job on or off. Turning it on needs confirm.
func (s *Service) SetEnabled(ctx context.Context, on, confirm bool) error {
	if on && !confirm {
		return ErrConfirm
	}
	b, _ := json.Marshal(on)
	return s.st.PatchSettings(ctx, map[string]json.RawMessage{SettingEnabled: b})
}

// Item is a document in a preview or run result.
type Item = store.RetentionCandidate

// KindPreview is the preview of one policy.
type KindPreview struct {
	PolicyID  string `json:"policyId"`
	KindID    string `json:"kindId"`
	KindName  string `json:"kindName"`
	KeepYears int    `json:"keepYears"`
	Basis     string `json:"basis"`
	Action    string `json:"action"`
	Count     int    `json:"count"`
}

// Preview is the dry-run result: what a run would do right now.
type Preview struct {
	Enabled bool          `json:"enabled"`
	Total   int           `json:"total"`
	Kinds   []KindPreview `json:"kinds"`
	// Items lists the first documents (oldest first), capped.
	Items     []Item     `json:"items"`
	Truncated bool       `json:"truncated"`
	LastRun   *RunResult `json:"lastRun,omitempty"`
}

// PreviewLimit caps the number of listed documents.
const PreviewLimit = 200

// Preview lists what a run would affect without changing anything.
func (s *Service) Preview(ctx context.Context) (*Preview, error) {
	policies, err := s.st.ListRetentionPolicies(ctx)
	if err != nil {
		return nil, err
	}
	today := s.Now().UTC()
	out := &Preview{Enabled: s.Enabled(ctx), Kinds: []KindPreview{}, Items: []Item{}, LastRun: s.LastRun(ctx)}
	for _, p := range policies {
		if p.KeepYears <= 0 {
			continue
		}
		room := PreviewLimit - len(out.Items)
		if room < 0 {
			room = 0
		}
		items, total, err := s.st.RetentionCandidates(ctx, *p, today, room)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, items...)
		out.Total += total
		if total > len(items) {
			out.Truncated = true
		}
		out.Kinds = append(out.Kinds, KindPreview{PolicyID: p.ID, KindID: p.DocumentTypeID, KindName: p.KindName,
			KeepYears: p.KeepYears, Basis: p.Basis, Action: p.Action, Count: total})
	}
	return out, nil
}

// RunResult summarises one run.
type RunResult struct {
	At       time.Time `json:"at"`
	Trashed  int       `json:"trashed"`
	Reviewed int       `json:"reviewed"`
	Notified int       `json:"notified"`
	Failed   int       `json:"failed"`
	// More is true when the batch limit stopped the run early; the next run
	// continues.
	More bool `json:"more"`
}

// Total is the number of documents acted on.
func (r RunResult) Total() int { return r.Trashed + r.Reviewed + r.Notified }

// LastRun returns the outcome of the latest run, if any.
func (s *Service) LastRun(ctx context.Context) *RunResult {
	settings, err := s.st.GetSettings(ctx)
	if err != nil {
		return nil
	}
	raw, ok := settings[SettingLastRun]
	if !ok {
		return nil
	}
	var r RunResult
	if json.Unmarshal(raw, &r) != nil {
		return nil
	}
	return &r
}

func (s *Service) saveLastRun(ctx context.Context, r RunResult) {
	b, _ := json.Marshal(r)
	if err := s.st.PatchSettings(ctx, map[string]json.RawMessage{SettingLastRun: b}); err != nil {
		s.log.Warn("retention: save last run", "err", err)
	}
}

// Run applies retention once. It requires retention to be enabled, handles at
// most one batch of documents, and sends one summary notification.
func (s *Service) Run(ctx context.Context) (*RunResult, error) {
	if !s.Enabled(ctx) {
		return nil, ErrNotEnabled
	}
	policies, err := s.st.ListRetentionPolicies(ctx)
	if err != nil {
		return nil, err
	}
	today := s.Now().UTC()
	res := &RunResult{At: today}
	budget := s.batch()
	var tagID string
	for _, p := range policies {
		if p.KeepYears <= 0 || budget <= 0 {
			continue
		}
		items, total, err := s.st.RetentionCandidates(ctx, *p, today, budget)
		if err != nil {
			return nil, err
		}
		if total > len(items) {
			res.More = true
		}
		for _, it := range items {
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			budget--
			if err := s.apply(ctx, it, &tagID); err != nil {
				res.Failed++
				s.log.Warn("retention: apply", "document", it.DocumentID, "err", err)
				continue
			}
			switch it.Action {
			case store.RetentionTrash:
				res.Trashed++
			case store.RetentionReview:
				res.Reviewed++
			default:
				res.Notified++
			}
		}
	}
	s.saveLastRun(ctx, *res)
	if res.Total() > 0 {
		s.summarize(ctx, *res)
	}
	return res, nil
}

func (s *Service) apply(ctx context.Context, it Item, tagID *string) error {
	switch it.Action {
	case store.RetentionTrash:
		if err := s.st.TrashDocument(ctx, it.DocumentID); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	case store.RetentionReview:
		if *tagID == "" {
			id, err := s.reviewTag(ctx)
			if err != nil {
				return err
			}
			*tagID = id
		}
		doc, err := s.st.GetDocument(ctx, it.DocumentID)
		if err != nil {
			return err
		}
		has := false
		for _, t := range doc.TagIDs {
			if t == *tagID {
				has = true
			}
		}
		if !has {
			tags := append(append([]string{}, doc.TagIDs...), *tagID)
			if err := s.st.UpdateDocument(ctx, it.DocumentID, store.DocumentPatch{TagIDs: store.Optional[[]string]{Set: true, Value: &tags}}); err != nil {
				return err
			}
		}
	}
	if err := s.st.SetRetentionFlag(ctx, it.DocumentID, it.PolicyID, it.Action, it.DueOn); err != nil {
		return err
	}
	_ = s.st.Audit(ctx, nil, "retention."+it.Action, "document", it.DocumentID, map[string]any{"kind": it.KindName, "dueOn": it.DueOn, "keepYears": it.KeepYears})
	if s.broker != nil {
		s.broker.Emit(events.DomainEvent{Type: events.RetentionDue, DocumentID: it.DocumentID, Data: map[string]any{
			"action": it.Action, "kind": it.KindName, "dueOn": it.DueOn, "keepYears": it.KeepYears,
		}})
	}
	return nil
}

// reviewTag returns the ID of the review tag, creating it when missing.
func (s *Service) reviewTag(ctx context.Context) (string, error) {
	tags, err := s.st.ListTags(ctx)
	if err != nil {
		return "", err
	}
	for _, t := range tags {
		if strings.EqualFold(t.Name, ReviewTag) {
			return t.ID, nil
		}
	}
	t, err := s.st.CreateTag(ctx, ReviewTag, "", nil)
	if err != nil {
		return "", err
	}
	return t.ID, nil
}

// summarize sends one notification to every active administrator.
func (s *Service) summarize(ctx context.Context, r RunResult) {
	if s.notifier == nil {
		return
	}
	users, err := s.st.ListUsers(ctx)
	if err != nil {
		return
	}
	var ids []string
	for _, u := range users {
		if u.Role == store.RoleAdmin && !u.Disabled {
			ids = append(ids, u.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	var parts []string
	if r.Trashed > 0 {
		parts = append(parts, fmt.Sprintf("%d moved to the Trash", r.Trashed))
	}
	if r.Reviewed > 0 {
		parts = append(parts, fmt.Sprintf("%d tagged “%s” for review", r.Reviewed, ReviewTag))
	}
	if r.Notified > 0 {
		parts = append(parts, fmt.Sprintf("%d reached their retention date", r.Notified))
	}
	m := notify.Message{
		Title:    fmt.Sprintf("Retention: %d document(s) due", r.Total()),
		Body:     strings.Join(parts, ", ") + ". Nothing was deleted permanently.",
		Priority: "low",
		Event:    events.RetentionDue,
	}
	if base := s.notifier.AppURL(ctx); base != "" {
		m.Link = base + "/retention"
	}
	if err := s.notifier.NotifyUsers(ctx, ids, m, notify.Ref{Level: "info"}); err != nil {
		s.log.Warn("retention: notify", "err", err)
	}
}

// Loop checks hourly and runs once per local day, after 03:00. In
// low-resource mode it also waits until the job queue is idle.
func (s *Service) Loop(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(3 * time.Minute):
	}
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		s.tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) tick(ctx context.Context) {
	if !s.Enabled(ctx) {
		return
	}
	now := s.Now()
	if now.Hour() < 3 {
		return
	}
	if last := s.LastRun(ctx); last != nil && sameDay(last.At.Local(), now.Local()) && !last.More {
		return
	}
	if s.lowResource {
		if c, err := s.st.QueueCounts(ctx); err != nil || c.Pending+c.Running > 0 {
			return
		}
	}
	if _, err := s.Run(ctx); err != nil && ctx.Err() == nil {
		s.log.Warn("retention run failed", "err", err)
	}
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}
