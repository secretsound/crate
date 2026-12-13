package main

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/crate-docs/crate/internal/api"
	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/ingest/barcode"
	"github.com/crate-docs/crate/internal/ingest/cloud"
	"github.com/crate-docs/crate/internal/ingest/email"
	"github.com/crate-docs/crate/internal/ingest/filerequest"
	"github.com/crate-docs/crate/internal/ingest/folder"
	"github.com/crate-docs/crate/internal/ingest/ftp"
	"github.com/crate-docs/crate/internal/ingest/runs"
	"github.com/crate-docs/crate/internal/ingest/webdav"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/pipeline"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
)

// sourceSvc owns the ingestion sources started alongside the server.
type sourceSvc struct {
	api     *api.Sources
	email   *email.Manager
	cloud   *cloud.Manager
	ftp     *ftp.Server
	folders *folder.Manager
}

// setupSources wires email, cloud, barcodes, WebDAV, FTP and file requests.
// Barcode detection is registered on the queue and must happen before it starts.
func setupSources(cfg config.Config, st *store.Store, files storage.Storage, ing *ingest.Service, queue *jobs.Queue, broker *events.Broker, tools pipeline.Tools, tmpDir string, log *slog.Logger) (*sourceSvc, error) {
	box, err := secrets.Load(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("load secret key: %w", err)
	}
	tracker := runs.New(st)
	em := email.NewManager(email.NewRepo(st, box), ing, tracker, email.DetectRenderer(tmpDir), log.With("component", "email"))
	ing.RegisterExpander("message/rfc822", em.ExpandEML)
	cm := cloud.NewManager(cloud.NewRepo(st, box), ing, tracker, log.With("component", "cloud"))
	limit := cfg.MaxUploadMB << 20
	fr := filerequest.New(filerequest.NewRepo(st), ing, broker, log.With("component", "filerequest"), limit)
	bp := barcode.New(ing, files, tools.PDFToPPM, log.With("component", "barcode"))
	queue.Register(barcode.JobType, bp.Handle)
	ing.SetPreStage(bp.PreStage)
	dav := webdav.New(ing, cfg.BasePath+"/dav/inbox", limit)
	ftpSrv := ftp.New(st, ing, log.With("component", "ftp"))
	folders := folder.NewManager(folder.NewRepo(st), ing, tracker, folder.Config{
		DataDir: cfg.DataDir, ConsumeDir: cfg.ConsumeDir, ConsumeEnabled: cfg.ConsumeEnabled,
		ConsumePoll: cfg.ConsumePollInterval, ConsumeSubdirs: cfg.ConsumeSubdirsAsFolders,
	}, log.With("component", "folder"))
	return &sourceSvc{
		email: em, cloud: cm, ftp: ftpSrv, folders: folders,
		api: &api.Sources{
			Email: em, Cloud: cm, Requests: fr, Runs: tracker, FTP: ftpSrv, Barcode: bp, WebDAV: dav, Folders: folders,
		},
	}, nil
}

// start polls mail and cloud sources and serves FTP until ctx ends.
func (s *sourceSvc) start(ctx context.Context, wg *sync.WaitGroup) {
	wg.Add(4)
	go func() { defer wg.Done(); s.email.Run(ctx) }()
	go func() { defer wg.Done(); s.cloud.Run(ctx) }()
	go func() { defer wg.Done(); s.ftp.Run(ctx) }()
	go func() { defer wg.Done(); s.folders.Run(ctx) }()
}
