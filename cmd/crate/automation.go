package main

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/crate-docs/crate/internal/automation"
	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/notify"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/store"
)

type automationSvc struct {
	engine *automation.Engine
	notify *notify.Service
}

// setupAutomation creates the notifier and rule engine and registers the
// engine's job handlers. It must run before the queue starts.
func setupAutomation(cfg config.Config, st *store.Store, queue *jobs.Queue, broker *events.Broker, log *slog.Logger) (*automationSvc, error) {
	box, err := secrets.Load(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("load secret key: %w", err)
	}
	n := notify.New(st, box, broker, log.With("component", "notify"))
	e := automation.New(st, queue, broker, n, log.With("component", "automation"))
	e.Register(queue)
	return &automationSvc{engine: e, notify: n}, nil
}

// start runs the scheduler and notification outbox until ctx ends.
func (a *automationSvc) start(ctx context.Context, wg *sync.WaitGroup) {
	wg.Add(2)
	go func() { defer wg.Done(); a.engine.Start(ctx) }()
	go func() { defer wg.Done(); a.notify.Run(ctx) }()
}
