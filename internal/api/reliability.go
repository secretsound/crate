package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/backup"
	"github.com/crate-docs/crate/internal/gate"
	"github.com/crate-docs/crate/internal/integrity"
	"github.com/crate-docs/crate/internal/obs"
	"github.com/crate-docs/crate/internal/proxy"
	"github.com/crate-docs/crate/internal/sidecar"
	"github.com/crate-docs/crate/internal/store"
	"github.com/crate-docs/crate/internal/sysconf"
	"github.com/crate-docs/crate/internal/updates"
)

// Reliability bundles the services behind the System, Data and Logs admin
// pages, /metrics and the reverse proxy handling. Nil answers 503.
type Reliability struct {
	Config    *sysconf.Manager
	Proxy     *proxy.Handler
	Integrity *integrity.Service
	Backup    *backup.Service
	Sidecar   *sidecar.Service
	Updates   *updates.Checker
	Ring      *obs.Ring
	Sampler   *obs.Sampler
	Gate      *gate.Gate
	// Ctx lives as long as the server; background runs started from a
	// request use it so they outlive the request.
	Ctx context.Context
	// ACME describes the built-in HTTPS (read-only here: it comes from env/config).
	ACMEDomain string
	// Workers is the number of processing workers.
	Workers int

	mu          sync.Mutex
	sidecarRun  bool
	sidecarLast *sidecarResult
	restoreMu   sync.Mutex
}

type sidecarResult struct {
	sidecar.Result
	At    time.Time `json:"at"`
	Error string    `json:"error,omitempty"`
}

func (s *Server) relUnavailable() error {
	return &apiError{http.StatusServiceUnavailable, "unavailable", "reliability features are not available"}
}

func (s *Server) relCtx() context.Context {
	if s.rel != nil && s.rel.Ctx != nil {
		return s.rel.Ctx
	}
	return context.Background()
}

// reliabilityPublicRoutes registers the endpoints usable before login.
func (s *Server) reliabilityPublicRoutes(r chi.Router) {
	r.Post("/setup/restore", s.handle(s.setupRestore))
}

// reliabilityAdminRoutes registers the admin-only endpoints.
func (s *Server) reliabilityAdminRoutes(r chi.Router) {
	r.Get("/system/config", s.handle(s.getSystemConfig))
	r.Put("/system/config", s.handle(s.putSystemConfig))
	r.Get("/system/resources", s.handle(s.systemResources))
	r.Get("/system/health", s.handle(s.systemHealth))

	r.Get("/system/integrity", s.handle(s.getIntegrity))
	r.Post("/system/integrity/run", s.handle(s.runIntegrity))
	r.Get("/system/integrity/{id}", s.handle(s.getIntegrityRun))

	r.Get("/system/sidecars", s.handle(s.getSidecars))
	r.Post("/system/sidecars/rebuild", s.handle(s.rebuildSidecars))

	r.Get("/system/updates", s.handle(s.getUpdates))
	r.Post("/system/updates/check", s.handle(s.checkUpdates))
	r.Post("/system/updates/dismiss", s.handle(s.dismissUpdates))

	s.backupRoutes(r)
	s.logRoutes(r)
}

// ---- configuration ------------------------------------------------------------

type metricsView struct {
	Enabled  bool `json:"enabled"`
	TokenSet bool `json:"tokenSet"`
}

type configView struct {
	Sidecars sysconf.SidecarConfig `json:"sidecars"`
	Scrub    sysconf.ScrubConfig   `json:"scrub"`
	Metrics  metricsView           `json:"metrics"`
	Updates  sysconf.UpdatesConfig `json:"updates"`
	Proxy    sysconf.ProxyConfig   `json:"proxy"`
	// Detected shows how this very request reached Crate, so admins can
	// verify the proxy settings.
	Detected struct {
		RemoteAddr string `json:"remoteAddr"`
		Client     string `json:"client"`
		Trusted    bool   `json:"trusted"`
		HTTPS      bool   `json:"https"`
		Host       string `json:"host"`
	} `json:"detected"`
	ACMEDomain string `json:"acmeDomain,omitempty"`
}

func (s *Server) configView(r *http.Request) configView {
	c := s.rel.Config.Get()
	v := configView{Sidecars: c.Sidecars, Scrub: c.Scrub, Updates: c.Updates, Proxy: c.Proxy, ACMEDomain: s.rel.ACMEDomain}
	v.Metrics = metricsView{Enabled: c.Metrics.Enabled, TokenSet: c.Metrics.TokenSealed != ""}
	info := proxy.From(r.Context())
	v.Detected.RemoteAddr = info.Peer.String()
	v.Detected.Client = clientIP(r)
	v.Detected.Trusted = info.Trusted
	v.Detected.HTTPS = proxy.HTTPS(r)
	v.Detected.Host = r.Host
	if !info.Peer.IsValid() {
		v.Detected.RemoteAddr = r.RemoteAddr
	}
	return v
}

func (s *Server) getSystemConfig(w http.ResponseWriter, r *http.Request) error {
	if s.rel == nil {
		return s.relUnavailable()
	}
	writeJSON(w, http.StatusOK, s.configView(r))
	return nil
}

func (s *Server) putSystemConfig(w http.ResponseWriter, r *http.Request) error {
	if s.rel == nil {
		return s.relUnavailable()
	}
	var in struct {
		Sidecars sysconf.SidecarConfig `json:"sidecars"`
		Scrub    sysconf.ScrubConfig   `json:"scrub"`
		Metrics  struct {
			Enabled    bool   `json:"enabled"`
			Token      string `json:"token"`
			ClearToken bool   `json:"clearToken"`
		} `json:"metrics"`
		Updates sysconf.UpdatesConfig `json:"updates"`
		Proxy   sysconf.ProxyConfig   `json:"proxy"`
	}
	if err := decodeJSON(r, &in); err != nil {
		return err
	}
	cur := s.rel.Config.Get()
	next := sysconf.Config{Sidecars: in.Sidecars, Scrub: in.Scrub, Updates: in.Updates, Proxy: in.Proxy, Metrics: cur.Metrics}
	next.Metrics.Enabled = in.Metrics.Enabled
	switch {
	case in.Metrics.ClearToken:
		next.Metrics.TokenSealed = ""
	case in.Metrics.Token != "":
		if len(in.Metrics.Token) < 16 {
			return badRequest("use a metrics token of at least 16 characters")
		}
		if len(in.Metrics.Token) > 256 {
			return badRequest("metrics token is too long")
		}
		sealed, err := s.rel.Config.SealToken(in.Metrics.Token)
		if err != nil {
			return err
		}
		next.Metrics.TokenSealed = sealed
	}
	if err := s.rel.Config.Set(r.Context(), next); err != nil {
		return badRequest("%s", err.Error())
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "system.config", "system", "", map[string]any{
		"sidecars": next.Sidecars.Enabled, "scrub": next.Scrub.Enabled, "metrics": next.Metrics.Enabled,
		"updates": next.Updates.Enabled, "trustedProxies": len(next.Proxy.TrustedProxies), "forwardAuth": next.Proxy.ForwardAuth.Enabled,
	})
	writeJSON(w, http.StatusOK, s.configView(r))
	return nil
}

// ---- resources and health -------------------------------------------------------

func (s *Server) dbBytes(ctx context.Context) int64 {
	if s.store.Dialect == store.Postgres {
		var n int64
		if err := s.store.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&n); err == nil {
			return n
		}
		return 0
	}
	p := sqliteFile(s.cfg.DatabaseURL)
	var total int64
	for _, suffix := range []string{"", "-wal"} {
		if fi, err := os.Stat(p + suffix); err == nil {
			total += fi.Size()
		}
	}
	return total
}

func sqliteFile(u string) string {
	for _, p := range []string{"sqlite://", "sqlite3://", "sqlite:", "file:"} {
		if strings.HasPrefix(u, p) {
			u = strings.TrimPrefix(u, p)
			break
		}
	}
	if i := strings.IndexByte(u, '?'); i >= 0 {
		u = u[:i]
	}
	return u
}

// archiveTotals counts documents and stored bytes without per-user filtering
// (used by admin-only views and the metrics endpoint).
func (s *Server) archiveTotals(ctx context.Context) (docs, bytes int64) {
	_ = s.store.QueryRow(ctx, `SELECT COUNT(*), CAST(COALESCE(SUM(size), 0) AS BIGINT) FROM documents WHERE deleted_at IS NULL`).Scan(&docs, &bytes)
	return
}

func (s *Server) jobCounts(ctx context.Context) map[string]int64 {
	out := map[string]int64{"pending": 0, "running": 0, "failed": 0}
	rows, err := s.store.Query(ctx, `SELECT status, COUNT(*) FROM jobs GROUP BY status`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var st string
		var n int64
		if rows.Scan(&st, &n) == nil {
			out[st] = n
		}
	}
	return out
}

func (s *Server) systemResources(w http.ResponseWriter, r *http.Request) error {
	if s.rel == nil {
		return s.relUnavailable()
	}
	ctx := r.Context()
	docs, bytes := s.archiveTotals(ctx)
	disk := map[string]any{"known": false}
	if free, total, ok := obs.DiskFree(s.cfg.DataDir); ok {
		disk = map[string]any{"known": true, "freeBytes": free, "totalBytes": total}
	}
	gateCap := 0
	if s.rel.Gate != nil {
		gateCap = s.rel.Gate.Cap()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"resources":      s.rel.Sampler.Read(),
		"documents":      docs,
		"storageBytes":   bytes,
		"databaseBytes":  s.dbBytes(ctx),
		"jobs":           s.jobCounts(ctx),
		"disk":           disk,
		"lowResource":    s.cfg.LowResource,
		"workers":        s.rel.Workers,
		"heavyTaskSlots": gateCap,
	})
	return nil
}

// systemHealth feeds the warning cards on the home page.
func (s *Server) systemHealth(w http.ResponseWriter, r *http.Request) error {
	if s.rel == nil {
		return s.relUnavailable()
	}
	ctx := r.Context()
	out := map[string]any{}
	if s.rel.Backup != nil {
		out["backup"] = s.rel.Backup.Health(ctx)
	}
	if s.rel.Integrity != nil {
		last, err := s.rel.Integrity.Latest(ctx)
		if err != nil {
			return err
		}
		if last != nil {
			out["integrity"] = map[string]any{
				"status": last.Status, "problemCount": last.ProblemCount, "finishedAt": last.FinishedAt,
				"filesChecked": last.FilesChecked, "id": last.ID,
			}
		}
	}
	if s.rel.Updates != nil {
		st := s.rel.Updates.Status()
		out["update"] = map[string]any{"available": st.Available, "notice": st.Notice, "latest": st.Latest, "url": st.URL}
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// ---- integrity ------------------------------------------------------------------

func (s *Server) getIntegrity(w http.ResponseWriter, r *http.Request) error {
	if s.rel == nil || s.rel.Integrity == nil {
		return s.relUnavailable()
	}
	ctx := r.Context()
	latest, err := s.rel.Integrity.Latest(ctx)
	if err != nil {
		return err
	}
	hist, err := s.rel.Integrity.History(ctx, 10)
	if err != nil {
		return err
	}
	var next *time.Time
	if n := s.rel.Integrity.Next(ctx); !n.IsZero() {
		next = &n
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"latest": latest, "history": hist, "next": next, "progress": s.rel.Integrity.Status(),
	})
	return nil
}

func (s *Server) getIntegrityRun(w http.ResponseWriter, r *http.Request) error {
	if s.rel == nil || s.rel.Integrity == nil {
		return s.relUnavailable()
	}
	run, err := s.rel.Integrity.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, run)
	return nil
}

func (s *Server) runIntegrity(w http.ResponseWriter, r *http.Request) error {
	if s.rel == nil || s.rel.Integrity == nil {
		return s.relUnavailable()
	}
	if s.rel.Integrity.Status().Running {
		return &apiError{http.StatusConflict, "busy", integrity.ErrBusy.Error()}
	}
	go func() {
		if _, err := s.rel.Integrity.RunNow(s.relCtx(), "manual"); err != nil && !errors.Is(err, integrity.ErrBusy) {
			s.log.Warn("integrity check failed", "err", err)
		}
	}()
	// Give a quick run (small archives) a moment so the UI can show a result at once.
	time.Sleep(150 * time.Millisecond)
	writeJSON(w, http.StatusAccepted, map[string]any{"progress": s.rel.Integrity.Status()})
	return nil
}

// ---- sidecars ---------------------------------------------------------------------

func (s *Server) sidecarsView(ctx context.Context) map[string]any {
	files, last := s.rel.Sidecar.Stats(ctx)
	s.rel.mu.Lock()
	defer s.rel.mu.Unlock()
	return map[string]any{
		"enabled": s.rel.Config.Get().Sidecars.Enabled, "root": s.rel.Sidecar.Root(), "files": files,
		"lastWritten": last, "running": s.rel.sidecarRun, "lastRebuild": s.rel.sidecarLast,
	}
}

func (s *Server) getSidecars(w http.ResponseWriter, r *http.Request) error {
	if s.rel == nil || s.rel.Sidecar == nil {
		return s.relUnavailable()
	}
	writeJSON(w, http.StatusOK, s.sidecarsView(r.Context()))
	return nil
}

func (s *Server) rebuildSidecars(w http.ResponseWriter, r *http.Request) error {
	if s.rel == nil || s.rel.Sidecar == nil {
		return s.relUnavailable()
	}
	s.rel.mu.Lock()
	if s.rel.sidecarRun {
		s.rel.mu.Unlock()
		return &apiError{http.StatusConflict, "busy", "sidecars are already being rebuilt"}
	}
	s.rel.sidecarRun = true
	s.rel.mu.Unlock()
	go func() {
		res, err := s.rel.Sidecar.Rebuild(s.relCtx())
		out := &sidecarResult{Result: res, At: time.Now()}
		if err != nil {
			out.Error = err.Error()
			s.log.Warn("sidecar rebuild failed", "err", err)
		}
		s.rel.mu.Lock()
		s.rel.sidecarRun, s.rel.sidecarLast = false, out
		s.rel.mu.Unlock()
	}()
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "system.sidecars.rebuild", "system", "", nil)
	time.Sleep(150 * time.Millisecond)
	writeJSON(w, http.StatusAccepted, s.sidecarsView(r.Context()))
	return nil
}

// ---- updates ------------------------------------------------------------------------

func (s *Server) getUpdates(w http.ResponseWriter, r *http.Request) error {
	if s.rel == nil || s.rel.Updates == nil {
		return s.relUnavailable()
	}
	writeJSON(w, http.StatusOK, s.rel.Updates.Status())
	return nil
}

func (s *Server) checkUpdates(w http.ResponseWriter, r *http.Request) error {
	if s.rel == nil || s.rel.Updates == nil {
		return s.relUnavailable()
	}
	if !s.rel.Config.Get().Updates.Enabled {
		return badRequest("turn on update checks first")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := s.rel.Updates.Check(ctx); err != nil {
		// The error is stored in the status; show it rather than failing the request.
		s.log.Info("update check failed", "err", err)
	}
	writeJSON(w, http.StatusOK, s.rel.Updates.Status())
	return nil
}

func (s *Server) dismissUpdates(w http.ResponseWriter, r *http.Request) error {
	if s.rel == nil || s.rel.Updates == nil {
		return s.relUnavailable()
	}
	if err := s.rel.Updates.Dismiss(r.Context()); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, s.rel.Updates.Status())
	return nil
}

// ---- metrics -------------------------------------------------------------------------

// mountMetrics adds GET /metrics. It answers 404 unless an admin enabled it
// and, when a token is set, requires it as a Bearer token.
func (s *Server) mountMetrics(app chi.Router) {
	if s.rel == nil {
		return
	}
	app.Get("/metrics", s.metrics)
}

func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	cfg := s.rel.Config.Get()
	if !cfg.Metrics.Enabled {
		http.NotFound(w, r)
		return
	}
	if cfg.Metrics.TokenSealed != "" {
		want := s.rel.Config.MetricsToken()
		got, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if want == "" || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(got)), []byte(want)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="crate metrics"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}
	ctx := r.Context()
	docs, bytes := s.archiveTotals(ctx)
	snap := obs.Snapshot{
		Version: s.version, Documents: docs, StorageBytes: bytes, DatabaseBytes: s.dbBytes(ctx),
		Jobs: s.jobCounts(ctx), Res: s.rel.Sampler.Read(),
	}
	if s.rel.Backup != nil {
		hist, _ := s.rel.Backup.History(ctx, 1)
		if len(hist) > 0 {
			snap.LastBackupAt = hist[0].StartedAt.Unix()
		}
		if t := s.rel.Backup.LastSuccessAt(ctx); t != nil {
			snap.LastBackupSuccessAt = t.Unix()
		}
	}
	if s.rel.Integrity != nil {
		if last, err := s.rel.Integrity.Latest(ctx); err == nil && last != nil && last.FinishedAt != nil {
			snap.LastScrubAt = last.FinishedAt.Unix()
			snap.LastScrubOK = last.Status == "ok"
			snap.ScrubProblems = int64(last.ProblemCount)
		}
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = obs.WriteProm(w, snap)
}

// ---- forward authentication ---------------------------------------------------------------

var errForwardAuth = errors.New("forward auth")

// forwardAuthUser resolves the user a trusted forward-auth proxy asserted. It
// returns nil when forward auth is off, the peer is not trusted or no user
// header is present; an error means the asserted user cannot be used.
func (s *Server) forwardAuthUser(r *http.Request) (*store.User, error) {
	if s.rel == nil || s.rel.Proxy == nil {
		return nil, nil
	}
	id, ok := s.rel.Proxy.ForwardAuth(r)
	if !ok {
		return nil, nil
	}
	ctx := r.Context()
	fa := s.rel.Config.Get().Proxy.ForwardAuth
	u, err := s.store.GetUserByUsername(ctx, id.Username)
	switch {
	case err == nil:
		if fa.AdminGroup != "" && id.InGroup(fa.AdminGroup) && u.Role != store.RoleAdmin && !u.Disabled {
			role := store.RoleAdmin
			if nu, err := s.store.UpdateUser(ctx, u.ID, store.UserPatch{Role: &role}); err == nil {
				u = nu
			}
		}
		return u, nil
	case !errors.Is(err, store.ErrNotFound):
		return nil, err
	}
	if !fa.AutoProvision {
		return nil, nil
	}
	if !usernameRe.MatchString(id.Username) {
		return nil, errForwardAuth
	}
	// The account has no usable password: it can only be reached through the proxy.
	var rnd [32]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return nil, err
	}
	hash, err := auth.HashPassword(hex.EncodeToString(rnd[:]))
	if err != nil {
		return nil, err
	}
	nu := &store.User{Username: id.Username, DisplayName: id.Username, PasswordHash: hash, Role: store.RoleMember}
	if strings.Contains(id.Email, "@") && len(id.Email) <= 254 {
		nu.Email = id.Email
	}
	if fa.AdminGroup != "" && id.InGroup(fa.AdminGroup) {
		nu.Role = store.RoleAdmin
	}
	if err := s.store.CreateUser(ctx, nu); err != nil {
		if errors.Is(err, store.ErrConflict) { // created concurrently
			return s.store.GetUserByUsername(ctx, id.Username)
		}
		return nil, err
	}
	_ = s.store.Audit(ctx, &nu.ID, "auth.forward_provision", "user", nu.ID, map[string]string{"ip": clientIP(r)})
	s.log.Info("provisioned user from forward auth", "username", nu.Username, "role", nu.Role)
	return nu, nil
}
