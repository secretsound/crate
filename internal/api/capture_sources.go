package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/ingest/scanner"
	"github.com/crate-docs/crate/internal/ingest/telegram"
	"github.com/crate-docs/crate/internal/store"
)

// ---- network scanners (eSCL / AirScan)

func (s *Server) needScanner() (*scanner.Service, error) {
	if s.sources == nil || s.sources.Scanner == nil {
		return nil, s.sourcesUnavailable()
	}
	return s.sources.Scanner, nil
}

// scannerRoutes are open to every signed-in user: anyone may scan.
func (s *Server) scannerRoutes(r chi.Router) {
	r.Get("/scanners", s.handle(s.listScanners))
	r.Get("/scanners/{id}/status", s.handle(s.scannerStatus))
	r.Get("/scans", s.handle(s.listScans))
	r.Post("/scans", s.handle(s.startScan))
	r.Get("/scans/{id}", s.handle(s.getScan))
	r.Post("/scans/{id}/cancel", s.handle(s.cancelScan))
	r.Post("/scans/{id}/continue", s.handle(s.continueScan))
}

// scannerAdminRoutes manage scanners and scan profiles.
func (s *Server) scannerAdminRoutes(r chi.Router) {
	r.Get("/scanners/discover", s.handle(s.discoverScanners))
	r.Post("/scanners/probe", s.handle(s.probeScanner))
	r.Post("/scanners", s.handle(s.createScanner))
	r.Patch("/scanners/{id}", s.handle(s.patchScanner))
	r.Post("/scanners/{id}/refresh", s.handle(s.refreshScanner))
	r.Delete("/scanners/{id}", s.handle(s.deleteScanner))
	r.Post("/scan-profiles", s.handle(s.createScanProfile))
	r.Patch("/scan-profiles/{id}", s.handle(s.patchScanProfile))
	r.Delete("/scan-profiles/{id}", s.handle(s.deleteScanProfile))
}

type scannerView struct {
	*scanner.Scanner
	Profiles []*scanner.Profile `json:"profiles"`
	// Busy is true while a scan job runs on this scanner.
	Busy bool `json:"busy"`
}

func (s *Server) scannerViews(r *http.Request, svc *scanner.Service) ([]scannerView, error) {
	scanners, err := svc.Repo.ListScanners(r.Context())
	if err != nil {
		return nil, err
	}
	profiles, err := svc.Repo.ListProfiles(r.Context(), "")
	if err != nil {
		return nil, err
	}
	busy := map[string]bool{}
	for _, j := range svc.Jobs() {
		switch j.State {
		case scanner.StateStarting, scanner.StateScanning, scanner.StateFlip, scanner.StateProcessing:
			busy[j.ScannerID] = true
		}
	}
	out := make([]scannerView, 0, len(scanners))
	for _, sc := range scanners {
		v := scannerView{Scanner: sc, Profiles: []*scanner.Profile{}, Busy: busy[sc.ID]}
		for _, p := range profiles {
			if p.ScannerID == sc.ID {
				v.Profiles = append(v.Profiles, p)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Server) listScanners(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needScanner()
	if err != nil {
		return err
	}
	list, err := s.scannerViews(r, svc)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[scannerView]{Items: list})
	return nil
}

func (s *Server) discoverScanners(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.needScanner(); err != nil {
		return err
	}
	wait := 3 * time.Second
	if n, err := strconv.Atoi(r.URL.Query().Get("seconds")); err == nil && n >= 1 && n <= 10 {
		wait = time.Duration(n) * time.Second
	}
	found, err := scanner.Discover(r.Context(), wait)
	if err != nil {
		// Discovery is best effort: report an empty list with the reason.
		writeJSON(w, http.StatusOK, map[string]any{"items": []scanner.Found{}, "error": err.Error()})
		return nil
	}
	if found == nil {
		found = []scanner.Found{}
	}
	// Hide scanners that are already saved.
	saved, err := s.sources.Scanner.Repo.ListScanners(r.Context())
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, sc := range saved {
		known[sc.Address] = true
	}
	out := make([]scanner.Found, 0, len(found))
	for _, f := range found {
		if !known[f.Address] {
			out = append(out, f)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
	return nil
}

type scannerWrite struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

func (s *Server) probeScanner(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needScanner()
	if err != nil {
		return err
	}
	var body scannerWrite
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	addr, caps, err := svc.Probe(r.Context(), body.Address)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"address": addr, "capabilities": caps})
	return nil
}

func (s *Server) createScanner(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needScanner()
	if err != nil {
		return err
	}
	var body scannerWrite
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	addr, caps, err := svc.Probe(r.Context(), body.Address)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = caps.MakeAndModel
	}
	if name == "" {
		name = addr
	}
	sc, err := svc.Repo.CreateScanner(r.Context(), name, addr, caps)
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "scanner.create", "scanner", sc.ID, map[string]any{"name": sc.Name})
	writeJSON(w, http.StatusCreated, scannerView{Scanner: sc, Profiles: []*scanner.Profile{}})
	return nil
}

func (s *Server) patchScanner(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needScanner()
	if err != nil {
		return err
	}
	var p patchFields
	if err := decodeJSON(r, &p); err != nil {
		return err
	}
	name, err := p.optString("name")
	if err != nil {
		return err
	}
	address, err := p.optString("address")
	if err != nil {
		return err
	}
	var addr *string
	var caps *scanner.Capabilities
	if address.Set && address.Value != nil {
		a, c, err := svc.Probe(r.Context(), *address.Value)
		if err != nil {
			return err
		}
		addr, caps = &a, c
	}
	sc, err := svc.Repo.UpdateScanner(r.Context(), chi.URLParam(r, "id"), name.Value, addr, caps)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, sc)
	return nil
}

// refreshScanner re-reads the capabilities from the device.
func (s *Server) refreshScanner(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needScanner()
	if err != nil {
		return err
	}
	sc, err := svc.Repo.GetScanner(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	addr, caps, err := svc.Probe(r.Context(), sc.Address)
	if err != nil {
		return err
	}
	sc, err = svc.Repo.UpdateScanner(r.Context(), sc.ID, nil, &addr, caps)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, sc)
	return nil
}

func (s *Server) deleteScanner(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needScanner()
	if err != nil {
		return err
	}
	if err := svc.Repo.DeleteScanner(r.Context(), chi.URLParam(r, "id")); err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "scanner.delete", "scanner", chi.URLParam(r, "id"), nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) scannerStatus(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needScanner()
	if err != nil {
		return err
	}
	sc, err := svc.Repo.GetScanner(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	st, err := svc.NewClient(sc.Address).Status(ctx)
	if err != nil {
		// An unreachable scanner is a normal answer, not a server error.
		writeJSON(w, http.StatusOK, map[string]any{"online": false, "error": err.Error()})
		return nil
	}
	writeJSON(w, http.StatusOK, map[string]any{"online": true, "state": st.State, "adfState": st.AdfState})
	return nil
}

func (s *Server) createScanProfile(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needScanner()
	if err != nil {
		return err
	}
	var p scanner.Profile
	if err := decodeJSON(r, &p); err != nil {
		return err
	}
	out, err := svc.Repo.CreateProfile(r.Context(), p)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, out)
	return nil
}

func (s *Server) patchScanProfile(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needScanner()
	if err != nil {
		return err
	}
	var p scanner.Profile
	if err := decodeJSON(r, &p); err != nil {
		return err
	}
	out, err := svc.Repo.UpdateProfile(r.Context(), chi.URLParam(r, "id"), p)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) deleteScanProfile(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needScanner()
	if err != nil {
		return err
	}
	if err := svc.Repo.DeleteProfile(r.Context(), chi.URLParam(r, "id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) listScans(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needScanner()
	if err != nil {
		return err
	}
	own := s.ownOnly(r)
	jobs := []scanner.Job{}
	for _, j := range svc.Jobs() {
		if own == "" || j.OwnerID == own {
			jobs = append(jobs, j)
		}
	}
	writeJSON(w, http.StatusOK, items[scanner.Job]{Items: jobs})
	return nil
}

func (s *Server) startScan(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needScanner()
	if err != nil {
		return err
	}
	var body struct {
		ProfileID string `json:"profileId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if body.ProfileID == "" {
		return badRequest("profileId is required")
	}
	job, err := svc.Start(r.Context(), body.ProfileID, userIDPtr(r.Context()))
	if err != nil {
		if errors.Is(err, scanner.ErrJobActive) {
			return &apiError{http.StatusConflict, "busy", err.Error()}
		}
		if errors.Is(err, store.ErrNotFound) {
			return notFound("scan profile")
		}
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "scan.start", "scanner", job.ScannerID, map[string]any{"profile": job.ProfileName})
	writeJSON(w, http.StatusAccepted, job)
	return nil
}

func (s *Server) getScan(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needScanner()
	if err != nil {
		return err
	}
	job, ok := svc.JobByID(chi.URLParam(r, "id"))
	if !ok || !s.mayUseScan(r, job) {
		return notFound("scan")
	}
	writeJSON(w, http.StatusOK, job)
	return nil
}

func (s *Server) cancelScan(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needScanner()
	if err != nil {
		return err
	}
	if job, ok := svc.JobByID(chi.URLParam(r, "id")); ok && !s.mayUseScan(r, job) {
		return notFound("scan")
	}
	if err := svc.Cancel(chi.URLParam(r, "id")); err != nil {
		if errors.Is(err, scanner.ErrNoJob) {
			return notFound("scan")
		}
		return err
	}
	job, _ := svc.JobByID(chi.URLParam(r, "id"))
	writeJSON(w, http.StatusOK, job)
	return nil
}

func (s *Server) continueScan(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needScanner()
	if err != nil {
		return err
	}
	if job, ok := svc.JobByID(chi.URLParam(r, "id")); ok && !s.mayUseScan(r, job) {
		return notFound("scan")
	}
	if err := svc.Continue(chi.URLParam(r, "id")); err != nil {
		if errors.Is(err, scanner.ErrNoJob) {
			return &apiError{http.StatusConflict, "not_waiting", "this scan is not waiting for the stack to be flipped"}
		}
		return err
	}
	job, _ := svc.JobByID(chi.URLParam(r, "id"))
	writeJSON(w, http.StatusOK, job)
	return nil
}

// ---- Telegram bot

func (s *Server) needTelegram() (*telegram.Service, error) {
	if s.sources == nil || s.sources.Telegram == nil {
		return nil, s.sourcesUnavailable()
	}
	return s.sources.Telegram, nil
}

func (s *Server) telegramRoutes(r chi.Router) {
	r.Get("/sources/telegram", s.handle(s.getTelegram))
	r.Put("/sources/telegram", s.handle(s.putTelegram))
	r.Delete("/sources/telegram/token", s.handle(s.deleteTelegramToken))
	r.Post("/sources/telegram/allowed", s.handle(s.addTelegramAllowed))
	r.Delete("/sources/telegram/allowed/{id}", s.handle(s.deleteTelegramAllowed))
}

func (s *Server) telegramView(r *http.Request, svc *telegram.Service) (map[string]any, error) {
	cfg, err := svc.Repo.Config(r.Context())
	if err != nil {
		return nil, err
	}
	allowed, err := svc.Repo.ListAllowed(r.Context())
	if err != nil {
		return nil, err
	}
	return map[string]any{"config": cfg, "allowed": allowed}, nil
}

func (s *Server) getTelegram(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needTelegram()
	if err != nil {
		return err
	}
	v, err := s.telegramView(r, svc)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, v)
	return nil
}

// putTelegram sets the bot token (verified with Telegram, then sealed) and/or
// switches polling on or off.
func (s *Server) putTelegram(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needTelegram()
	if err != nil {
		return err
	}
	var body struct {
		Token   *string `json:"token"`
		Enabled *bool   `json:"enabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	ctx := r.Context()
	if body.Token != nil && strings.TrimSpace(*body.Token) != "" {
		username, err := svc.Verify(ctx, *body.Token)
		if err != nil {
			return err
		}
		if err := svc.Repo.SetToken(ctx, strings.TrimSpace(*body.Token), username); err != nil {
			return err
		}
		_ = s.store.Audit(ctx, userIDPtr(ctx), "telegram.token", "telegram", "", map[string]any{"bot": username})
	}
	if body.Enabled != nil {
		if *body.Enabled {
			if cfg, err := svc.Repo.Config(ctx); err != nil {
				return err
			} else if !cfg.HasToken {
				return badRequest("add the bot token before turning the bot on")
			}
		}
		if err := svc.Repo.SetEnabled(ctx, *body.Enabled); err != nil {
			return err
		}
	}
	v, err := s.telegramView(r, svc)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) deleteTelegramToken(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needTelegram()
	if err != nil {
		return err
	}
	if err := svc.Repo.ClearToken(r.Context()); err != nil {
		return err
	}
	v, err := s.telegramView(r, svc)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) addTelegramAllowed(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needTelegram()
	if err != nil {
		return err
	}
	var body struct {
		TelegramID int64  `json:"telegramId"`
		Label      string `json:"label"`
		UserID     string `json:"userId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	a, err := svc.Repo.AddAllowed(r.Context(), body.TelegramID, body.Label, body.UserID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, a)
	return nil
}

func (s *Server) deleteTelegramAllowed(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needTelegram()
	if err != nil {
		return err
	}
	if err := svc.Repo.DeleteAllowed(r.Context(), chi.URLParam(r, "id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// mayUseScan reports whether the caller started the scan or administers Crate.
func (s *Server) mayUseScan(r *http.Request, j scanner.Job) bool {
	own := s.ownOnly(r)
	return own == "" || j.OwnerID == own
}
