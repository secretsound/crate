package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/crate-docs/crate/internal/api"
	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/docops"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/ingest/barcode"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/obs"
	"github.com/crate-docs/crate/internal/pipeline"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/smart"
	"github.com/crate-docs/crate/internal/sso"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
	"github.com/crate-docs/crate/web"
)

func serveCmd() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	// Recent log lines are kept in memory for the admin log viewer.
	ring := obs.NewRing(2000)
	log := slog.New(ring.Handler(newLogger(cfg).Handler()))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Info("starting crate", "version", fullVersion(), "dataDir", cfg.DataDir, "listen", cfg.Listen,
		"database", cfg.DatabaseDialect(), "workers", cfg.Workers, "lowResource", cfg.LowResource, "config", cfg.ConfigFile)

	for _, d := range []string{cfg.DataDir, filepath.Join(cfg.DataDir, "tmp")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", d, err)
		}
	}
	tmpDir := filepath.Join(cfg.DataDir, "tmp")
	cleanTmp(tmpDir)

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	files, err := storage.NewLocal(cfg.DataDir)
	if err != nil {
		return err
	}

	tools := pipeline.DetectTools()
	if missing := tools.Missing(); len(missing) > 0 {
		log.Warn("optional tools not found; related features are degraded", "missing", missing)
	}

	broker := events.NewBroker()
	queue := jobs.New(st, log.With("component", "jobs"), cfg.Workers)
	queue.SetStall([]string{pipeline.JobType, barcode.JobType}, pipeline.ProcessStall)
	var pdfPasswords func(context.Context) []string
	proc := pipeline.New(st, files, broker, tools, log.With("component", "pipeline"), pipeline.Options{
		TmpDir: tmpDir, OCRLanguages: cfg.OCRLanguages, LowResource: cfg.LowResource,
		Passwords: func(ctx context.Context) []string {
			if pdfPasswords == nil {
				return nil
			}
			return pdfPasswords(ctx)
		},
	})
	queue.Register(pipeline.JobType, proc.Handle)
	queue.OnFailure(proc.HandleFailure)
	ing := ingest.New(st, files, queue, broker, log.With("component", "ingest"), tmpDir)
	ops := docops.New(docops.Deps{
		Store: st, Storage: files, Ingest: ing, Queue: queue, Broker: broker,
		Log: log.With("component", "docops"), DataDir: cfg.DataDir, TmpDir: tmpDir,
	})
	pdfPasswords = ops.Passwords
	auto, err := setupAutomation(cfg, st, queue, broker, log)
	if err != nil {
		return err
	}
	sources, err := setupSources(cfg, st, files, ing, queue, broker, tools, tmpDir, log)
	if err != nil {
		return err
	}
	capture, err := setupCapture(cfg, st, ing, sources, auto, broker, log)
	if err != nil {
		return err
	}
	aiSvc, mcpHandler, err := setupAI(cfg, st, queue, broker, ing, log)
	if err != nil {
		return err
	}

	proc.SetOCRBackends(pipeline.OCRBackends{
		Vision: aiSvc, AllowRemote: aiSvc.AllowRemote,
		RemoteToken: func(ctx context.Context) string { return aiSvc.OpenSecret(ctx, pipeline.RemoteSecretKey) },
		VoiceToken:  func(ctx context.Context) string { return aiSvc.OpenSecret(ctx, pipeline.VoiceSecretKey) },
	})

	rel, relRT, err := setupReliability(ctx, cfg, st, files, broker, sources, ring, tmpDir, log)
	if err != nil {
		return err
	}

	ssoBox, err := secrets.Load(cfg.DataDir)
	if err != nil {
		return err
	}

	srv := api.New(api.Deps{
		SSO:    sso.New(st, ssoBox, cfg),
		Config: cfg, Store: st, Storage: files, Broker: broker, Queue: queue, Ingest: ing,
		Tools: tools, Log: log, Version: fullVersion(), Web: web.Dist(),
		Automation: auto.engine, Notify: auto.notify, FileOps: ops, Sources: sources.api,
		AI: aiSvc, MCP: mcpHandler, Reliability: rel,
	})

	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       2 * time.Minute,
		BaseContext:       func(net.Listener) context.Context { return context.WithoutCancel(ctx) },
	}
	httpSrv.RegisterOnShutdown(broker.Close)

	bgCtx, cancelBg := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		queue.Run(bgCtx)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		janitor(bgCtx, st, ing, log)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		watchStuckDocuments(bgCtx, st, queue, log.With("component", "jobs"))
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		smart.NewGapService(st, broker, log.With("component", "gaps")).Run(bgCtx)
	}()
	auto.start(bgCtx, &wg)
	sources.start(bgCtx, &wg)
	capture.start(bgCtx, &wg)
	relRT.start(bgCtx, &wg)

	errCh := make(chan error, 1)
	go func() {
		ln, err := net.Listen("tcp", cfg.Listen)
		if err != nil {
			errCh <- err
			return
		}
		log.Info("listening", "addr", ln.Addr().String(), "basePath", cfg.BasePath)
		errCh <- httpSrv.Serve(ln)
	}()
	if relRT.acme != nil {
		// Built-in HTTPS next to the plain listener (which stays for health
		// checks and reverse proxies).
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := relRT.acme.Serve(bgCtx, srv.Handler(), log); err != nil {
				log.Error("automatic https stopped", "err", err)
			}
		}()
	}

	select {
	case err := <-errCh:
		cancelBg()
		wg.Wait()
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		log.Warn("http shutdown", "err", err)
	}
	cancelBg()
	wg.Wait()
	if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	log.Info("bye")
	return nil
}

// cleanTmp removes leftovers from a previous run.
func cleanTmp(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		_ = os.RemoveAll(filepath.Join(dir, e.Name()))
	}
}

// watchStuckDocuments puts documents back on the queue when processing was
// interrupted. The first pass runs shortly after startup, once jobs left
// running by the previous process have been returned to the queue.
func watchStuckDocuments(ctx context.Context, st *store.Store, q *jobs.Queue, log *slog.Logger) {
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(2 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-ticker.C:
		}
		if _, err := pipeline.RecoverStuck(ctx, st, q, log); err != nil && ctx.Err() == nil {
			log.Warn("stuck document check", "err", err)
		}
	}
}

// janitor runs periodic housekeeping: expired sessions, finished jobs and
// trash retention.
func janitor(ctx context.Context, st *store.Store, ing *ingest.Service, log *slog.Logger) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if n, err := st.DeleteExpiredSessions(ctx); err == nil && n > 0 {
			log.Debug("removed expired sessions", "count", n)
		}
		_ = st.DeleteFinishedJobs(ctx, time.Now().Add(-7*24*time.Hour))
		purgeOldTrash(ctx, st, ing, log)
		pruneAccessData(ctx, st, log)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func purgeOldTrash(ctx context.Context, st *store.Store, ing *ingest.Service, log *slog.Logger) {
	days := 30
	if settings, err := st.GetSettings(ctx); err == nil {
		if raw, ok := settings["trashRetentionDays"]; ok {
			_ = json.Unmarshal(raw, &days)
		}
	}
	if days <= 0 {
		return
	}
	ids, err := st.TrashedBefore(ctx, time.Now().Add(-time.Duration(days)*24*time.Hour))
	if err != nil {
		return
	}
	for _, id := range ids {
		if err := ing.Purge(ctx, id); err != nil {
			log.Warn("purge trashed document", "document", id, "err", err)
		}
	}
	if len(ids) > 0 {
		log.Info("purged old trash", "count", len(ids), "retentionDays", days)
	}
}

// pruneAccessData applies the audit retention setting (default 365 days, 0
// keeps everything) and removes long-dead share links.
func pruneAccessData(ctx context.Context, st *store.Store, log *slog.Logger) {
	days := 365
	if settings, err := st.GetSettings(ctx); err == nil {
		if raw, ok := settings["auditRetentionDays"]; ok {
			_ = json.Unmarshal(raw, &days)
		}
	}
	if n, err := st.PruneAudit(ctx, days); err == nil && n > 0 {
		log.Info("pruned audit log", "count", n, "retentionDays", days)
	}
	_, _ = st.PruneShareLinks(ctx, 30*24*time.Hour)
}
