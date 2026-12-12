package main

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/crate-docs/crate/internal/ai"
	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/mcp"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/store"
)

func setupAI(cfg config.Config, st *store.Store, queue *jobs.Queue, broker *events.Broker, ing *ingest.Service, log *slog.Logger) (*ai.Service, http.Handler, error) {
	box, err := secrets.Load(cfg.DataDir)
	if err != nil {
		return nil, nil, err
	}
	svc := ai.New(st, box, log.With("component", "ai"))
	svc.SetLowResource(cfg.LowResource)
	if err := svc.MigrateLegacy(context.Background()); err != nil {
		log.Warn("migrate ai settings", "err", err)
	}
	svc.Register(queue)
	svc.Bind(broker)
	return svc, mcp.Handler(mcp.Deps{Store: st, AI: svc, Ingest: ing, Log: log.With("component", "mcp")}), nil
}
