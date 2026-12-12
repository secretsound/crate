package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/crate-docs/crate/internal/api"
	"github.com/crate-docs/crate/internal/backup"
	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/gate"
	"github.com/crate-docs/crate/internal/integrity"
	"github.com/crate-docs/crate/internal/obs"
	"github.com/crate-docs/crate/internal/proxy"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/sidecar"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
	"github.com/crate-docs/crate/internal/sysconf"
	"github.com/crate-docs/crate/internal/updates"
)

type reliabilityRuntime struct {
	acme  *proxy.Manager
	start func(ctx context.Context, wg *sync.WaitGroup)
}

// setupReliability wires backups, integrity checks, sidecars, the update
// notifier, reverse proxy handling and the optional built-in HTTPS.
func setupReliability(ctx context.Context, cfg config.Config, st *store.Store, files storage.Storage, broker *events.Broker,
	sources *sourceSvc, ring *obs.Ring, tmpDir string, log *slog.Logger) (*api.Reliability, *reliabilityRuntime, error) {

	box, err := secrets.Load(cfg.DataDir)
	if err != nil {
		return nil, nil, fmt.Errorf("load secret key: %w", err)
	}
	sys, err := sysconf.New(ctx, st, box)
	if err != nil {
		return nil, nil, fmt.Errorf("load system settings: %w", err)
	}
	ph := proxy.New(sys.Get().Proxy)
	sys.OnChange(func(c sysconf.Config) { ph.Update(c.Proxy) })

	// One shared limit for heavy background work (scrub, backup, sidecars);
	// a single slot in low-resource mode.
	g := gate.ForMode(cfg.LowResource)
	busy := func(ctx context.Context) bool {
		c, err := st.QueueCounts(ctx)
		return err == nil && c.Pending+c.Running > 0
	}

	integ := integrity.New(integrity.Options{
		Store: st, Files: files, Broker: broker, Gate: g, Log: log.With("component", "integrity"),
		Config: func() sysconf.ScrubConfig { return sys.Get().Scrub }, LowRes: cfg.LowResource, Busy: busy,
	})
	side := sidecar.New(sidecar.Options{
		Store: st, DataDir: cfg.DataDir, Gate: g, Log: log.With("component", "sidecar"),
		Enabled: func() bool { return sys.Get().Sidecars.Enabled },
	})
	broker.OnDomain(side.OnDomain)

	var remote backup.RemoteOpener
	if sources != nil && sources.cloud != nil {
		remote = sources.cloud.OpenRemote
	}
	bk, err := backup.New(ctx, backup.Options{
		Store: st, Files: files, Box: box, Broker: broker, Gate: g, Log: log.With("component", "backup"),
		DataDir: cfg.DataDir, TmpDir: tmpDir, DatabaseURL: cfg.DatabaseURL, Version: fullVersion(),
		LowRes: cfg.LowResource, Remote: remote, Busy: busy,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("backups: %w", err)
	}
	upd, err := updates.New(ctx, updates.Options{
		Store: st, Version: fullVersion(), Log: log.With("component", "updates"),
		Config: func() sysconf.UpdatesConfig { return sys.Get().Updates },
	})
	if err != nil {
		return nil, nil, fmt.Errorf("update notifier: %w", err)
	}

	acme := proxy.ACME{
		Domain:   strings.TrimSpace(os.Getenv("CRATE_ACME_DOMAIN")),
		Email:    strings.TrimSpace(os.Getenv("CRATE_ACME_EMAIL")),
		Staging:  os.Getenv("CRATE_ACME_STAGING") == "true" || os.Getenv("CRATE_ACME_STAGING") == "1",
		CertDir:  filepath.Join(cfg.DataDir, "certs"),
		HTTPAddr: os.Getenv("CRATE_ACME_HTTP_ADDR"), HTTPSAddr: os.Getenv("CRATE_ACME_HTTPS_ADDR"),
	}
	rt := &reliabilityRuntime{}
	if acme.Enabled() {
		m, err := proxy.NewManager(acme)
		if err != nil {
			return nil, nil, fmt.Errorf("automatic https: %w", err)
		}
		rt.acme = m
	}

	rel := &api.Reliability{
		Config: sys, Proxy: ph, Integrity: integ, Backup: bk, Sidecar: side, Updates: upd,
		Ring: ring, Sampler: obs.NewSampler(), Gate: g, Ctx: ctx, ACMEDomain: acme.Domain, Workers: cfg.Workers,
	}
	rt.start = func(ctx context.Context, wg *sync.WaitGroup) {
		for _, run := range []func(context.Context){integ.Start, bk.Start, upd.Start, side.Run} {
			wg.Add(1)
			go func(f func(context.Context)) { defer wg.Done(); f(ctx) }(run)
		}
	}
	return rel, rt, nil
}
