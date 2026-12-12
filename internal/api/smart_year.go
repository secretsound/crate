package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/smart"
)

func (s *Server) yearRoutes(r chi.Router) {
	r.Get("/year-in-review/{year}", s.handle(s.yearInReview))
}

// yearInReview summarises one calendar year of the archive. It only counts
// and sums; no document text is read, so documents excluded from AI are
// included exactly like any other.
func (s *Server) yearInReview(w http.ResponseWriter, r *http.Request) error {
	year, err := strconv.Atoi(chi.URLParam(r, "year"))
	if err != nil || year < 1970 || year > time.Now().Year()+1 {
		return badRequest("pick a year between 1970 and next year")
	}
	docs, err := s.store.YearDocuments(r.Context(), year)
	if err != nil {
		return err
	}
	from := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	resolved, err := s.store.CountResolvedGaps(r.Context(), from, from.AddDate(1, 0, 0))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, smart.BuildYearReview(year, docs, resolved))
	return nil
}
