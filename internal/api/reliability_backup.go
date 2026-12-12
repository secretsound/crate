package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/backup"
	"github.com/crate-docs/crate/internal/obs"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/store"
)

func (s *Server) backupRoutes(r chi.Router) {
	r.Get("/backups/config", s.handle(s.getBackupConfig))
	r.Put("/backups/config", s.handle(s.putBackupConfig))
	r.Get("/backups", s.handle(s.listBackups))
	r.Post("/backups/run", s.handle(s.runBackup))
	r.Post("/backups/test-target", s.handle(s.testBackupTarget))
	r.Get("/backups/remotes", s.handle(s.backupRemotes))
	r.Get("/backups/{id}/download", s.handle(s.downloadBackup))
	r.Post("/backups/{id}/verify", s.handle(s.verifyBackup))
}

func (s *Server) backupSvc() (*backup.Service, error) {
	if s.rel == nil || s.rel.Backup == nil {
		return nil, s.relUnavailable()
	}
	return s.rel.Backup, nil
}

func (s *Server) getBackupConfig(w http.ResponseWriter, r *http.Request) error {
	b, err := s.backupSvc()
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, b.View())
	return nil
}

func (s *Server) putBackupConfig(w http.ResponseWriter, r *http.Request) error {
	b, err := s.backupSvc()
	if err != nil {
		return err
	}
	var in struct {
		backup.Config
		Passphrase   string `json:"passphrase"`
		S3Secret     string `json:"s3Secret"`
		SFTPPassword string `json:"sftpPassword"`
		SFTPKey      string `json:"sftpKey"`
	}
	if err := decodeJSON(r, &in); err != nil {
		return err
	}
	sec := backup.Secrets{Passphrase: in.Passphrase, S3Secret: in.S3Secret, SFTPPassword: in.SFTPPassword, SFTPKey: in.SFTPKey}
	if err := b.SetConfig(r.Context(), in.Config, sec); err != nil {
		if errors.Is(err, backup.ErrNoPassphrase) {
			return badRequest("set a backup passphrase before turning scheduled backups on")
		}
		return badRequest("%s", err.Error())
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "backup.config", "system", "", map[string]any{
		"enabled": in.Enabled, "target": in.Target.Kind, "schedule": in.Schedule, "passphraseChanged": in.Passphrase != "",
	})
	writeJSON(w, http.StatusOK, b.View())
	return nil
}

func (s *Server) listBackups(w http.ResponseWriter, r *http.Request) error {
	b, err := s.backupSvc()
	if err != nil {
		return err
	}
	hist, err := b.History(r.Context(), 50)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": hist, "health": b.Health(r.Context()), "running": b.Running()})
	return nil
}

func (s *Server) runBackup(w http.ResponseWriter, r *http.Request) error {
	b, err := s.backupSvc()
	if err != nil {
		return err
	}
	if b.Running() {
		return &apiError{http.StatusConflict, "busy", backup.ErrBusy.Error()}
	}
	if b.Config().PassphraseSealed == "" {
		return badRequest("set a backup passphrase first")
	}
	go func() {
		if _, err := b.RunNow(s.relCtx(), "manual"); err != nil && !errors.Is(err, backup.ErrBusy) {
			s.log.Warn("manual backup failed", "err", err)
		}
	}()
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "backup.run", "system", "", nil)
	time.Sleep(150 * time.Millisecond)
	writeJSON(w, http.StatusAccepted, map[string]any{"running": b.Running()})
	return nil
}

func (s *Server) testBackupTarget(w http.ResponseWriter, r *http.Request) error {
	b, err := s.backupSvc()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := b.TestTarget(ctx); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return nil
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) backupRemotes(w http.ResponseWriter, r *http.Request) error {
	if s.sources == nil || s.sources.Cloud == nil {
		writeJSON(w, http.StatusOK, items[any]{Items: []any{}})
		return nil
	}
	list, err := s.sources.Cloud.Remotes(r.Context())
	if err != nil {
		return err
	}
	out := make([]any, 0, len(list))
	for _, x := range list {
		out = append(out, x)
	}
	writeJSON(w, http.StatusOK, items[any]{Items: out})
	return nil
}

func (s *Server) downloadBackup(w http.ResponseWriter, r *http.Request) error {
	b, err := s.backupSvc()
	if err != nil {
		return err
	}
	rc, run, size, err := b.Open(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("backup")
		}
		return err
	}
	defer rc.Close()
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "backup.download", "system", run.ID, nil)
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": run.Name}))
	h.Set("Content-Length", strconv.FormatInt(size, 10))
	h.Set("Cache-Control", "no-store")
	_, _ = io.Copy(w, rc)
	return nil
}

func (s *Server) verifyBackup(w http.ResponseWriter, r *http.Request) error {
	b, err := s.backupSvc()
	if err != nil {
		return err
	}
	run, c, err := b.Verify(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return notFound("backup")
		case errors.Is(err, backup.ErrNoPassphrase):
			return badRequest("%s", err.Error())
		case errors.Is(err, backup.ErrWrongPassphrase), errors.Is(err, backup.ErrCorrupt), errors.Is(err, backup.ErrNotBackup):
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error(), "run": run})
			return nil
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error(), "run": run})
		return nil
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "run": run, "contents": map[string]any{
		"createdAt": c.Manifest.CreatedAt, "version": c.Manifest.CrateVersion, "dialect": c.Manifest.Dialect,
		"documents": c.Summary.Documents, "files": c.Summary.Files, "bytes": c.Summary.Bytes,
		"missing": c.Summary.Missing, "secretKey": c.Manifest.SecretKey,
	}})
	return nil
}

// ---- restore from the setup wizard --------------------------------------------------------

// setupRestore restores a backup into a fresh instance (no users yet). The
// multipart form must carry the passphrase field before the file so the
// upload can be streamed without being stored first.
func (s *Server) setupRestore(w http.ResponseWriter, r *http.Request) error {
	if s.rel == nil {
		return s.relUnavailable()
	}
	s.rel.restoreMu.Lock()
	defer s.rel.restoreMu.Unlock()
	ctx := r.Context()
	if n, err := s.store.CountUsers(ctx); err != nil {
		return err
	} else if n > 0 {
		return &apiError{http.StatusConflict, "already_setup", "Crate has already been set up"}
	}
	key := clientIP(r) + "|restore"
	if s.limiter.blocked(key) {
		return &apiError{http.StatusTooManyRequests, "rate_limited", "too many failed attempts; try again later"}
	}
	mr, err := r.MultipartReader()
	if err != nil {
		return badRequest("send the backup as multipart/form-data")
	}
	var pass string
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			return badRequest("the backup file is missing")
		}
		if err != nil {
			return badRequest("could not read the upload: %v", err)
		}
		switch part.FormName() {
		case "passphrase":
			b, _ := io.ReadAll(io.LimitReader(part, 4096))
			pass = string(b)
			continue
		case "file":
		default:
			continue
		}
		if pass == "" {
			return badRequest("send the passphrase before the file")
		}
		contents, err := backup.Restore(ctx, part, pass, backup.RestoreOptions{DataDir: s.cfg.DataDir, DatabaseURL: s.cfg.DatabaseURL, Live: s.store})
		if err != nil {
			switch {
			case errors.Is(err, backup.ErrWrongPassphrase):
				s.limiter.fail(key)
				return &apiError{http.StatusUnprocessableEntity, "wrong_passphrase", "that passphrase does not open this backup"}
			case errors.Is(err, backup.ErrNotBackup):
				return &apiError{http.StatusUnprocessableEntity, "not_a_backup", "this is not a Crate backup file"}
			case errors.Is(err, backup.ErrCorrupt):
				return &apiError{http.StatusUnprocessableEntity, "damaged_backup", "the backup is damaged or incomplete; nothing was changed"}
			}
			s.log.Error("restore failed", "err", err)
			return &apiError{http.StatusInternalServerError, "restore_failed", "restoring failed: " + err.Error()}
		}
		s.limiter.succeed(key)
		s.afterRestore(ctx)
		s.log.Info("restored from backup", "createdAt", contents.Manifest.CreatedAt, "version", contents.Manifest.CrateVersion,
			"documents", contents.Summary.Documents)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "documents": contents.Summary.Documents, "createdAt": contents.Manifest.CreatedAt,
			"version": contents.Manifest.CrateVersion,
		})
		return nil
	}
}

// afterRestore refreshes everything that was loaded from the old database or
// secret key.
func (s *Server) afterRestore(ctx context.Context) {
	log := func(what string, err error) {
		if err != nil {
			s.log.Warn("after restore: "+what, "err", err)
		}
	}
	log("migrate", s.store.Migrate(ctx))
	log("secret key", secrets.ReloadAll(s.cfg.DataDir))
	if s.rel.Config != nil {
		log("system config", s.rel.Config.Reload(ctx))
		if s.rel.Proxy != nil {
			s.rel.Proxy.Update(s.rel.Config.Get().Proxy)
		}
	}
	if s.rel.Backup != nil {
		log("backup config", s.rel.Backup.Reload(ctx))
	}
}

// ---- logs ------------------------------------------------------------------------------------

func (s *Server) logRoutes(r chi.Router) {
	r.Get("/logs", s.handle(s.getLogs))
	r.Get("/logs/stream", s.streamLogs)
	r.Get("/logs/download", s.handle(s.downloadLogs))
}

func (s *Server) logFilter(r *http.Request) (slog.Level, string, error) {
	level := slog.LevelInfo
	if v := r.URL.Query().Get("level"); v != "" {
		l, ok := obs.ParseLevel(v)
		if !ok {
			return level, "", badRequest("unknown log level %q", v)
		}
		level = l
	}
	text := r.URL.Query().Get("q")
	if len(text) > 200 {
		return level, "", badRequest("filter text is too long")
	}
	return level, text, nil
}

func (s *Server) getLogs(w http.ResponseWriter, r *http.Request) error {
	if s.rel == nil || s.rel.Ring == nil {
		return s.relUnavailable()
	}
	level, text, err := s.logFilter(r)
	if err != nil {
		return err
	}
	after, _ := strconv.ParseUint(r.URL.Query().Get("after"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	entries := s.rel.Ring.Query(after, level, text, limit)
	if entries == nil {
		entries = []obs.Entry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "capacity": s.rel.Ring.Cap()})
	return nil
}

func (s *Server) downloadLogs(w http.ResponseWriter, r *http.Request) error {
	if s.rel == nil || s.rel.Ring == nil {
		return s.relUnavailable()
	}
	level, text, err := s.logFilter(r)
	if err != nil {
		return err
	}
	entries := s.rel.Ring.Query(0, level, text, s.rel.Ring.Cap())
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="crate-%s.log"`, time.Now().Format("20060102-150405")))
	h.Set("Cache-Control", "no-store")
	var b strings.Builder
	for _, e := range entries {
		b.WriteString(e.Line())
		b.WriteByte('\n')
	}
	_, _ = io.WriteString(w, b.String())
	return nil
}

// streamLogs follows the log as Server-Sent Events.
func (s *Server) streamLogs(w http.ResponseWriter, r *http.Request) {
	if s.rel == nil || s.rel.Ring == nil {
		s.writeErr(w, r, s.relUnavailable())
		return
	}
	level, text, err := s.logFilter(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	after, _ := strconv.ParseUint(r.URL.Query().Get("after"), 10, 64)
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	// Subscribe before reading the backlog so nothing falls in the gap; the
	// sequence number drops duplicates.
	ch, cancel := s.rel.Ring.Subscribe()
	defer cancel()
	fmt.Fprint(w, "retry: 3000\n: connected\n\n")
	last := after
	send := func(e obs.Entry) bool {
		if e.Seq <= last {
			return true
		}
		last = e.Seq
		if !obs.Match(e, level, text) {
			return true
		}
		b, _ := json.Marshal(e)
		_, err := fmt.Fprintf(w, "event: log\ndata: %s\n\n", b)
		return err == nil
	}
	for _, e := range s.rel.Ring.Query(after, level, text, 200) {
		if !send(e) {
			return
		}
	}
	if rc.Flush() != nil {
		return
	}
	hb := time.NewTicker(s.heartbeat)
	defer hb.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e, ok := <-ch:
			if !ok {
				return
			}
			if !send(e) || rc.Flush() != nil {
				return
			}
		case <-hb.C:
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		}
	}
}
