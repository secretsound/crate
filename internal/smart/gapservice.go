package smart

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/store"
)

// maxGapEvents caps gap.detected events per scan so a first run on a large
// archive does not flood notification rules.
const maxGapEvents = 25

// GapService runs gap detection and keeps the results table up to date.
type GapService struct {
	st     *store.Store
	broker *events.Broker
	log    *slog.Logger
	// Now is replaceable in tests.
	Now func() time.Time
}

// scanMu serialises scans process-wide so the daily job and a manual scan
// from the API never insert the same gap twice.
var scanMu sync.Mutex

// NewGapService returns a service. broker may be nil.
func NewGapService(st *store.Store, broker *events.Broker, log *slog.Logger) *GapService {
	if log == nil {
		log = slog.Default()
	}
	return &GapService{st: st, broker: broker, log: log, Now: time.Now}
}

// ScanResult summarises one detection run.
type ScanResult struct {
	Found    int `json:"found"`
	New      int `json:"new"`
	Reopened int `json:"reopened"`
	Resolved int `json:"resolved"`
}

// Run scans shortly after start and then once a day until ctx ends.
func (g *GapService) Run(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(2 * time.Minute):
	}
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		if _, err := g.Scan(ctx); err != nil && ctx.Err() == nil {
			g.log.Warn("gap scan failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Detect computes the current gaps without touching the database.
func (g *GapService) Detect(ctx context.Context) ([]Gap, error) {
	docs, err := g.st.GapDocuments(ctx)
	if err != nil {
		return nil, err
	}
	today := g.Now()

	type groupKey struct{ corr, kind string }
	groups := map[groupKey]*Series{}
	var order []groupKey
	for _, d := range docs {
		k := groupKey{d.CorrespondentID, d.KindID}
		s := groups[k]
		if s == nil {
			s = &Series{CorrespondentID: d.CorrespondentID, Correspondent: d.Correspondent, KindID: d.KindID, Kind: d.Kind}
			groups[k] = s
			order = append(order, k)
		}
		s.Docs = append(s.Docs, Occurrence{DocID: d.ID, Title: d.Title, Date: d.Date})
	}
	series := make([]Series, 0, len(order))
	for _, k := range order {
		series = append(series, *groups[k])
	}
	out := DetectPeriodGaps(series, today)

	exp, err := g.st.GapExpiries(ctx)
	if err != nil {
		return nil, err
	}
	type renewKey struct{ corr, kind, field string }
	renew := map[renewKey]*RenewalSeries{}
	var rorder []renewKey
	for _, e := range exp {
		if DateKind(e.FieldKey, e.FieldName) != "expiry" || (e.CorrespondentID == "" && e.KindID == "") {
			continue
		}
		k := renewKey{e.CorrespondentID, e.KindID, e.FieldKey}
		s := renew[k]
		if s == nil {
			s = &RenewalSeries{CorrespondentID: e.CorrespondentID, Correspondent: e.Correspondent, KindID: e.KindID, Kind: e.Kind,
				FieldKey: e.FieldKey, FieldName: e.FieldName}
			if grp := groups[groupKey{e.CorrespondentID, e.KindID}]; grp != nil {
				s.AllDocs = grp.Docs
			}
			renew[k] = s
			rorder = append(rorder, k)
		}
		s.Docs = append(s.Docs, ExpiryDoc{DocID: e.ID, Title: e.Title, Expiry: e.Expiry, DocDate: e.Date})
		if s.AllDocs == nil || groups[groupKey{e.CorrespondentID, e.KindID}] == nil {
			s.AllDocs = append(s.AllDocs, Occurrence{DocID: e.ID, Title: e.Title, Date: e.Date})
		}
	}
	rs := make([]RenewalSeries, 0, len(rorder))
	for _, k := range rorder {
		rs = append(rs, *renew[k])
	}
	return append(out, DetectRenewalGaps(rs, today)...), nil
}

// Scan detects gaps, stores them and emits gap.detected for new findings.
func (g *GapService) Scan(ctx context.Context) (ScanResult, error) {
	scanMu.Lock()
	defer scanMu.Unlock()
	var res ScanResult
	found, err := g.Detect(ctx)
	if err != nil {
		return res, err
	}
	res.Found = len(found)
	keep := map[string]bool{}
	emitted := 0
	for _, gap := range found {
		keep[gap.Key] = true
		in := inputOf(gap)
		old, err := g.st.GapByKey(ctx, gap.Key)
		switch {
		case err == store.ErrNotFound:
			stored, err := g.st.InsertGap(ctx, in)
			if err != nil {
				return res, err
			}
			res.New++
			emitted = g.emit(stored, gap, emitted)
		case err != nil:
			return res, err
		default:
			newer := isNewer(old, gap)
			reopen := old.Status == store.GapResolved || (old.Status == store.GapDismissed && newer)
			if err := g.st.RefreshGap(ctx, old.ID, in, reopen); err != nil {
				return res, err
			}
			if reopen {
				res.Reopened++
			}
			if reopen || (newer && old.EffectiveStatus(g.Now()) == store.GapOpen) {
				if fresh, err := g.st.GetGap(ctx, old.ID); err == nil {
					emitted = g.emit(fresh, gap, emitted)
				}
			}
		}
	}
	if res.Resolved, err = g.st.ResolveGapsExcept(ctx, keep); err != nil {
		return res, err
	}
	return res, nil
}

func inputOf(gap Gap) store.GapInput {
	data, _ := json.Marshal(gap)
	label := ""
	if len(gap.Periods) > 0 {
		label = strings.Join(gap.Periods, ",")
	}
	return store.GapInput{
		Kind: gap.Kind, DedupeKey: gap.Key, Title: gap.Title, Summary: gap.Summary,
		CorrespondentID: gap.CorrespondentID, DocumentTypeID: gap.KindID, Cadence: string(gap.Cadence),
		PeriodLabel: label, ExpectedDate: gap.Expected, Data: data,
	}
}

// isNewer reports whether the detection found something the stored gap did
// not know about: a further missing period or a different expiry.
func isNewer(old *store.Gap, gap Gap) bool {
	var prev Gap
	if err := json.Unmarshal(old.Data, &prev); err != nil {
		return true
	}
	if gap.Kind == GapRenewal {
		return prev.Expected != gap.Expected
	}
	for _, p := range gap.Periods {
		if !slices.Contains(prev.Periods, p) {
			return true
		}
	}
	return false
}

// emit sends gap.detected unless the per-scan cap is reached.
func (g *GapService) emit(stored *store.Gap, gap Gap, n int) int {
	if g.broker == nil || n >= maxGapEvents {
		return n
	}
	g.broker.Emit(events.DomainEvent{
		Type:  events.GapDetected,
		Error: gap.Title,
		Data:  EventData(stored, gap),
	})
	return n + 1
}

// EventData is the template data of a gap.detected event. Rules reference
// it as {{.Data.title}}, {{.Data.from}} and so on.
func EventData(stored *store.Gap, gap Gap) map[string]any {
	return map[string]any{
		"id":           stored.ID,
		"type":         gap.Kind,
		"title":        gap.Title,
		"summary":      gap.Summary,
		"from":         gap.Correspondent,
		"documentKind": gap.KindName,
		"cadence":      string(gap.Cadence),
		"year":         gap.Year,
		"period":       strings.Join(periodLabels(gap), ", "),
		"periods":      gap.Periods,
		"expected":     gap.Expected,
		"field":        gap.FieldName,
	}
}

func periodLabels(gap Gap) []string {
	out := make([]string, len(gap.Periods))
	for i, p := range gap.Periods {
		out[i] = periodLabel(p, gap.Cadence)
	}
	return out
}
