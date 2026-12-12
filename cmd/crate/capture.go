package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"

	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/ingest/cover"
	"github.com/crate-docs/crate/internal/ingest/scanner"
	"github.com/crate-docs/crate/internal/ingest/telegram"
	"github.com/crate-docs/crate/internal/retention"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/store"
)

// captureSvc owns the capture and organizing services: network scanners,
// the Telegram bot, printable cover sheets and the retention job.
type captureSvc struct {
	telegram  *telegram.Service
	retention *retention.Service
}

// setupCapture creates the services and plugs them into the API's source
// collaborators and the barcode processor (cover sheets).
func setupCapture(cfg config.Config, st *store.Store, ing *ingest.Service, src *sourceSvc, auto *automationSvc, broker *events.Broker, log *slog.Logger) (*captureSvc, error) {
	box, err := secrets.Load(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("load secret key: %w", err)
	}
	prepareConsumeDir(cfg, log)

	covers := cover.NewRepo(st)
	if src.api.Barcode != nil {
		src.api.Barcode.SetCovers(covers)
	}
	tg := telegram.NewService(telegram.NewRepo(st, box), ing, log.With("component", "telegram"))
	tg.AppURL = auto.notify.AppURL
	ret := retention.New(st, broker, auto.notify, cfg.LowResource, log.With("component", "retention"))

	src.api.Scanner = scanner.NewService(scanner.NewRepo(st), ing, log.With("component", "scanner"))
	src.api.Telegram = tg
	src.api.Covers = covers
	src.api.Retention = ret
	return &captureSvc{telegram: tg, retention: ret}, nil
}

// start runs the Telegram poller and the daily retention check until ctx ends.
func (c *captureSvc) start(ctx context.Context, wg *sync.WaitGroup) {
	wg.Add(2)
	go func() { defer wg.Done(); c.telegram.Run(ctx) }()
	go func() { defer wg.Done(); c.retention.Loop(ctx) }()
}

// prepareConsumeDir creates the consume folder so that other users (a Samba
// share, a scanner's FTP account, the host's file manager) can drop files in
// it: group-writable with the setgid bit, regardless of the process umask.
// Failures are logged only; the folder may live on a mount we cannot chmod.
func prepareConsumeDir(cfg config.Config, log *slog.Logger) {
	if !cfg.ConsumeEnabled || cfg.ConsumeDir == "" {
		return
	}
	if err := os.MkdirAll(cfg.ConsumeDir, 0o775); err != nil {
		log.Warn("could not create consume folder", "dir", cfg.ConsumeDir, "err", err)
		return
	}
	if err := os.Chmod(cfg.ConsumeDir, os.ModeSetgid|0o775); err != nil {
		log.Debug("could not set consume folder permissions", "dir", cfg.ConsumeDir, "err", err)
	}
}
