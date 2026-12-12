package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/smart"
	"github.com/crate-docs/crate/internal/store"
)

func (s *Server) haRoutes(r chi.Router) {
	r.Get("/ha/summary", s.handle(s.haSummary))
}

type haBackup struct {
	Enabled bool `json:"enabled"`
	// Status is ok, overdue, failed, never, running or disabled.
	Status      string     `json:"status"`
	LastSuccess *time.Time `json:"lastSuccess"`
	LastFailure string     `json:"lastFailure,omitempty"`
}

type haSummary struct {
	// Inbox counts unfiled, untagged documents.
	Inbox        int           `json:"inbox"`
	NeedsReview  int           `json:"needsReview"`
	Documents    int           `json:"documents"`
	ExpiringSoon smart.HADates `json:"expiringSoon"`
	BillsDue     smart.HADates `json:"billsDue"`
	// Gaps counts open missing-document findings.
	Gaps int `json:"gaps"`
	// Backup is null when backups are not available on this server.
	Backup      *haBackup `json:"backup"`
	GeneratedAt time.Time `json:"generatedAt"`
}

// haSummary returns a flat, cheap summary for Home Assistant REST sensors.
// It needs only a read-scope API token and honours what that user can see.
// ?expiringDays= and ?billsDays= change the look-ahead windows.
func (s *Server) haSummary(w http.ResponseWriter, r *http.Request) error {
	// Home Assistant dashboards are shared screens: sensitive and secret
	// documents stay out of the counts and the dated lists.
	ctx := r.Context()
	if v := viewerFrom(ctx); v != nil {
		hv := *v
		hv.HideSensitive = true
		ctx = access.WithViewer(ctx, &hv)
		r = r.WithContext(ctx)
	}
	days := func(name string, def int) int {
		if n, err := strconv.Atoi(r.URL.Query().Get(name)); err == nil && n >= 1 && n <= 365 {
			return n
		}
		return def
	}
	expiringDays, billsDays := days("expiringDays", smart.DefaultExpiringDays), days("billsDays", smart.DefaultBillsDays)
	now := time.Now()

	st, err := s.store.GetStats(ctx)
	if err != nil {
		return err
	}
	out := haSummary{Inbox: st.Inbox, NeedsReview: st.NeedsReview, Documents: st.Documents, GeneratedAt: now.UTC()}

	today := now.Format("2006-01-02") // the server's calendar day
	dates, err := s.store.CalendarDates(ctx, store.CalendarFilters{}, today, 20000)
	if err != nil {
		return err
	}
	sum := smart.SummarizeHADates(dates, now, expiringDays, billsDays)
	out.ExpiringSoon, out.BillsDue = sum.Expiring, sum.Bills

	out.Gaps, err = s.openGapCount(r)
	if err != nil {
		return err
	}

	if s.rel != nil && s.rel.Backup != nil {
		h := s.rel.Backup.Health(ctx)
		b := &haBackup{Enabled: h.Enabled, LastSuccess: h.LastSuccess, LastFailure: h.LastFailure}
		switch {
		case h.Running:
			b.Status = "running"
		case !h.Enabled:
			b.Status = "disabled"
		case h.LastFailure != "":
			b.Status = "failed"
		case h.Never:
			b.Status = "never"
		case h.Overdue:
			b.Status = "overdue"
		default:
			b.Status = "ok"
		}
		out.Backup = b
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// openGapCount counts open gaps (expired snoozes included) on documents the
// caller can see.
func (s *Server) openGapCount(r *http.Request) (int, error) {
	all, err := s.store.ListGaps(r.Context())
	if err != nil {
		return 0, err
	}
	var ids []string
	for _, g := range all {
		if id := gapDocID(g); id != "" {
			ids = append(ids, id)
		}
	}
	visible, err := s.store.VisibleDocumentIDs(r.Context(), ids)
	if err != nil {
		return 0, err
	}
	now, n := time.Now(), 0
	for _, g := range all {
		if id := gapDocID(g); id != "" && !visible[id] {
			continue
		}
		if g.EffectiveStatus(now) == store.GapOpen {
			n++
		}
	}
	return n, nil
}
