package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/smart"
	"github.com/crate-docs/crate/internal/store"
)

func (s *Server) gapRoutes(r chi.Router) {
	r.Get("/gaps", s.handle(s.listGaps))
	r.Post("/gaps/scan", s.handle(s.scanGaps))
	r.Post("/gaps/{id}/dismiss", s.handle(s.dismissGap))
	r.Post("/gaps/{id}/snooze", s.handle(s.snoozeGap))
	r.Post("/gaps/{id}/reopen", s.handle(s.reopenGap))
}

type gapView struct {
	*store.Gap
	// State is the status that applies right now: an expired snooze reads open.
	State string `json:"state"`
}

type gapList struct {
	Items  []gapView      `json:"items"`
	Counts map[string]int `json:"counts"`
}

func (s *Server) gapService() *smart.GapService {
	return smart.NewGapService(s.store, s.broker, s.log)
}

// listGaps returns gaps filtered by ?status= (open by default; "all" for every
// one). Snoozes that ran out count as open.
func (s *Server) listGaps(w http.ResponseWriter, r *http.Request) error {
	all, err := s.store.ListGaps(r.Context())
	if err != nil {
		return err
	}
	want := r.URL.Query().Get("status")
	if want == "" {
		want = store.GapOpen
	}
	switch want {
	case store.GapOpen, store.GapSnoozed, store.GapDismissed, store.GapResolved, "all":
	default:
		return badRequest("status must be open, snoozed, dismissed, resolved or all")
	}
	// A gap is only shown to people who can see the document it is based on.
	var ids []string
	for _, g := range all {
		if id := gapDocID(g); id != "" {
			ids = append(ids, id)
		}
	}
	visible, err := s.store.VisibleDocumentIDs(r.Context(), ids)
	if err != nil {
		return err
	}
	now := time.Now()
	out := gapList{Items: []gapView{}, Counts: map[string]int{store.GapOpen: 0, store.GapSnoozed: 0, store.GapDismissed: 0, store.GapResolved: 0}}
	for _, g := range all {
		if id := gapDocID(g); id != "" && !visible[id] {
			continue
		}
		state := g.EffectiveStatus(now)
		out.Counts[state]++
		if want == "all" || want == state {
			out.Items = append(out.Items, gapView{Gap: g, State: state})
		}
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// gapDocID is the latest document of the series a gap was found in.
func gapDocID(g *store.Gap) string {
	var d struct {
		LastDocID string `json:"lastDocId"`
	}
	_ = json.Unmarshal(g.Data, &d)
	return d.LastDocID
}

func (s *Server) scanGaps(w http.ResponseWriter, r *http.Request) error {
	res, err := s.gapService().Scan(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

func (s *Server) gapStatus(w http.ResponseWriter, r *http.Request, status string, until *time.Time) error {
	id := chi.URLParam(r, "id")
	g0, err := s.store.GetGap(r.Context(), id)
	if err != nil {
		return err
	}
	if doc := gapDocID(g0); doc != "" {
		// A gap can only be changed by someone who can see the document it is based on.
		if _, err := s.store.GetDocument(r.Context(), doc); err != nil {
			return store.ErrNotFound
		}
	}
	if err := s.store.SetGapStatus(r.Context(), id, status, until); err != nil {
		return err
	}
	g, err := s.store.GetGap(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, gapView{Gap: g, State: g.EffectiveStatus(time.Now())})
	return nil
}

func (s *Server) dismissGap(w http.ResponseWriter, r *http.Request) error {
	return s.gapStatus(w, r, store.GapDismissed, nil)
}

func (s *Server) reopenGap(w http.ResponseWriter, r *http.Request) error {
	return s.gapStatus(w, r, store.GapOpen, nil)
}

func (s *Server) snoozeGap(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Days int `json:"days"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			return err
		}
	}
	if body.Days == 0 {
		body.Days = 30
	}
	if body.Days < 1 || body.Days > 365 {
		return badRequest("days must be between 1 and 365")
	}
	until := time.Now().AddDate(0, 0, body.Days)
	return s.gapStatus(w, r, store.GapSnoozed, &until)
}
