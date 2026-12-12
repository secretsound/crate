package api

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/store"
)

func (s *Server) auditRoutes(r chi.Router) {
	r.Get("/documents/{id}/activity", s.handle(s.documentActivity))
	r.Group(func(r chi.Router) {
		r.Use(requireAdmin)
		r.Get("/audit", s.handle(s.listAudit))
		r.Get("/audit/actions", s.handle(s.auditActions))
	})
}

// auditView records that the caller opened a document, at most once per ten
// minutes per user and document so that page reloads do not flood the log.
func (s *Server) auditView(r *http.Request, d *store.Document) {
	uid := userIDPtr(r.Context())
	if s.store.RecentAudit(r.Context(), uid, "document.view", d.ID, 10*time.Minute) {
		return
	}
	s.auditDoc(r, "document.view", d, map[string]string{"title": d.Title})
}

// documentActivity lists the events recorded for one document. Guests and
// API tokens limited to reading still see only what the document's viewers may.
func (s *Server) documentActivity(w http.ResponseWriter, r *http.Request) error {
	if v := viewerFrom(r.Context()); !v.Full() {
		if err := s.canEditDoc(r, docIDParam(r)); err != nil {
			return err
		}
	}
	d, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	list, total, err := s.store.ListAudit(r.Context(), store.AuditFilter{DocumentID: d.ID, Limit: intQuery(r, "limit", 100), Offset: intQuery(r, "offset", 0)})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list, "total": total})
	return nil
}

func intQuery(r *http.Request, key string, def int) int {
	if n, err := strconv.Atoi(r.URL.Query().Get(key)); err == nil && n >= 0 {
		return n
	}
	return def
}

func auditFilterFromQuery(r *http.Request) (store.AuditFilter, error) {
	q := r.URL.Query()
	f := store.AuditFilter{DocumentID: q.Get("documentId"), UserID: q.Get("userId"), Action: q.Get("action"),
		Limit: intQuery(r, "limit", 100), Offset: intQuery(r, "offset", 0)}
	parse := func(key string, end bool) (time.Time, error) {
		v := q.Get(key)
		if v == "" {
			return time.Time{}, nil
		}
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			return t, nil
		}
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			return t, badRequest("%s must be YYYY-MM-DD or RFC 3339", key)
		}
		if end {
			t = t.AddDate(0, 0, 1)
		}
		return t, nil
	}
	var err error
	if f.From, err = parse("from", false); err != nil {
		return f, err
	}
	f.To, err = parse("to", true)
	return f, err
}

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) error {
	f, err := auditFilterFromQuery(r)
	if err != nil {
		return err
	}
	if r.URL.Query().Get("format") == "csv" {
		return s.auditCSV(w, r, f)
	}
	list, total, err := s.store.ListAudit(r.Context(), f)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list, "total": total})
	return nil
}

// auditCSV streams every matching entry (up to 100,000) as CSV.
func (s *Server) auditCSV(w http.ResponseWriter, r *http.Request, f store.AuditFilter) error {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="crate-audit.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"time", "user", "action", "entity", "entityId", "documentId", "ip", "userAgent", "data"})
	f.Limit, f.Offset = 1000, 0
	for written := 0; written < 100000; {
		list, _, err := s.store.ListAudit(r.Context(), f)
		if err != nil || len(list) == 0 {
			break
		}
		for _, e := range list {
			doc := ""
			if e.DocumentID != nil {
				doc = *e.DocumentID
			}
			_ = cw.Write([]string{e.CreatedAt.UTC().Format(time.RFC3339), e.UserName, e.Action, e.EntityType, e.EntityID, doc, e.IP, e.UserAgent, csvSafe(string(e.Data))})
		}
		written += len(list)
		f.Offset += len(list)
		if len(list) < f.Limit {
			break
		}
	}
	cw.Flush()
	return cw.Error()
}

// csvSafe stops spreadsheet formula injection from user-controlled text.
func csvSafe(v string) string {
	if v != "" && (v[0] == '=' || v[0] == '+' || v[0] == '-' || v[0] == '@') {
		return "'" + v
	}
	return v
}

func (s *Server) auditActions(w http.ResponseWriter, r *http.Request) error {
	list, err := s.store.AuditActions(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[string]{Items: list})
	return nil
}
