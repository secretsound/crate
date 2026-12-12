package scanner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/pdfops"
	"github.com/crate-docs/crate/internal/store"
)

// Job states.
const (
	StateStarting   = "starting"
	StateScanning   = "scanning"
	StateFlip       = "flip" // waiting for the user to flip the stack (manual two-sided)
	StateProcessing = "processing"
	StateDone       = "done"
	StateFailed     = "failed"
	StateCanceled   = "canceled"
)

// ErrJobActive means the scanner already has a running job.
var ErrJobActive = errors.New("this scanner is already running a scan")

// ErrNoJob means the job id is unknown or not waiting.
var ErrNoJob = errors.New("scan not found")

// Job is the visible state of one scan.
type Job struct {
	ID          string `json:"id"`
	ScannerID   string `json:"scannerId"`
	ScannerName string `json:"scannerName"`
	ProfileID   string `json:"profileId"`
	ProfileName string `json:"profileName"`
	State       string `json:"state"`
	Message     string `json:"message"`
	// Pages counts pages received so far (both sides, all passes).
	Pages       int      `json:"pages"`
	DocumentIDs []string `json:"documentIds"`
	// OwnerID is who started the scan; only they and administrators may see or steer it.
	OwnerID    string     `json:"-"`
	Error      string     `json:"error,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
}

func (j Job) active() bool {
	return j.State == StateStarting || j.State == StateScanning || j.State == StateFlip || j.State == StateProcessing
}

type run struct {
	mu     sync.Mutex
	job    Job
	cancel context.CancelFunc
	cont   chan struct{}
}

func (r *run) update(fn func(j *Job)) {
	r.mu.Lock()
	fn(&r.job)
	r.mu.Unlock()
}

func (r *run) snapshot() Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	j := r.job
	j.DocumentIDs = append([]string{}, j.DocumentIDs...)
	return j
}

// Service runs scans and files the results through the ingest pipeline.
type Service struct {
	Repo *Repo
	ing  *ingest.Service
	log  *slog.Logger

	// NewClient is replaceable in tests.
	NewClient func(base string) *Client
	// PollWait is how long to wait before retrying a busy scanner.
	PollWait time.Duration
	// FlipTimeout bounds how long a manual two-sided scan waits for the stack.
	FlipTimeout time.Duration

	mu    sync.Mutex
	runs  map[string]*run
	order []string
}

// NewService returns a scan service.
func NewService(repo *Repo, ing *ingest.Service, log *slog.Logger) *Service {
	return &Service{
		Repo: repo, ing: ing, log: log, NewClient: NewClient,
		PollWait: time.Second, FlipTimeout: 10 * time.Minute,
		runs: map[string]*run{},
	}
}

// Probe connects to an address, reads its capabilities and returns the
// normalized address.
func (s *Service) Probe(ctx context.Context, address string) (string, *Capabilities, error) {
	base, err := NormalizeAddress(address)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %s", store.ErrInvalidInput, err.Error())
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	caps, err := s.NewClient(base).Capabilities(ctx)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %s", store.ErrInvalidInput, err.Error())
	}
	return base, caps, nil
}

// Jobs returns recent scans, newest first.
func (s *Service) Jobs() []Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Job, 0, len(s.order))
	for i := len(s.order) - 1; i >= 0; i-- {
		out = append(out, s.runs[s.order[i]].snapshot())
	}
	return out
}

// JobByID returns one scan.
func (s *Service) JobByID(id string) (Job, bool) {
	s.mu.Lock()
	r := s.runs[id]
	s.mu.Unlock()
	if r == nil {
		return Job{}, false
	}
	return r.snapshot(), true
}

// Start begins scanning with a saved profile and returns immediately.
func (s *Service) Start(ctx context.Context, profileID string, owner *string) (Job, error) {
	prof, err := s.Repo.GetProfile(ctx, profileID)
	if err != nil {
		return Job{}, err
	}
	sc, err := s.Repo.GetScanner(ctx, prof.ScannerID)
	if err != nil {
		return Job{}, err
	}
	s.mu.Lock()
	for _, r := range s.runs {
		if snap := r.snapshot(); snap.ScannerID == sc.ID && snap.active() {
			s.mu.Unlock()
			return Job{}, ErrJobActive
		}
	}
	jctx, cancel := context.WithCancel(context.Background())
	r := &run{cancel: cancel, cont: make(chan struct{}, 1), job: Job{
		ID: store.NewID(), ScannerID: sc.ID, ScannerName: sc.Name, ProfileID: prof.ID, ProfileName: prof.Name,
		State: StateStarting, Message: "Contacting the scanner", DocumentIDs: []string{}, StartedAt: time.Now(),
	}}
	if owner != nil {
		r.job.OwnerID = *owner
	}
	s.runs[r.job.ID] = r
	s.order = append(s.order, r.job.ID)
	for len(s.order) > 20 {
		if old := s.runs[s.order[0]]; old != nil && old.snapshot().active() {
			break
		}
		delete(s.runs, s.order[0])
		s.order = s.order[1:]
	}
	s.mu.Unlock()
	go s.execute(jctx, r, sc, prof, owner)
	return r.snapshot(), nil
}

// Cancel stops a running scan.
func (s *Service) Cancel(id string) error {
	s.mu.Lock()
	r := s.runs[id]
	s.mu.Unlock()
	if r == nil {
		return ErrNoJob
	}
	if !r.snapshot().active() {
		return nil
	}
	r.cancel()
	return nil
}

// Continue resumes a two-sided scan that waits for the flipped stack.
func (s *Service) Continue(id string) error {
	s.mu.Lock()
	r := s.runs[id]
	s.mu.Unlock()
	if r == nil || r.snapshot().State != StateFlip {
		return ErrNoJob
	}
	select {
	case r.cont <- struct{}{}:
	default:
	}
	return nil
}

func (s *Service) execute(ctx context.Context, r *run, sc *Scanner, prof *Profile, owner *string) {
	defer r.cancel()
	ids, err := s.scan(ctx, r, sc, prof, owner)
	now := time.Now()
	r.update(func(j *Job) {
		j.FinishedAt = &now
		j.DocumentIDs = ids
		switch {
		case errors.Is(err, context.Canceled) || ctx.Err() != nil:
			j.State, j.Message = StateCanceled, "Scan canceled"
		case err != nil:
			j.State, j.Message, j.Error = StateFailed, err.Error(), err.Error()
			s.log.Warn("scan failed", "scanner", sc.Name, "err", err)
		default:
			j.State = StateDone
			j.Message = fmt.Sprintf("Scanned %d page%s", j.Pages, plural(j.Pages))
		}
	})
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// settings builds the eSCL request for a profile.
func settings(caps *Capabilities, p *Profile, nativeDuplex bool) Settings {
	in := caps.Input(p.Source, p.Duplex)
	st := Settings{ColorMode: ColorModeFor(p.ColorMode, nil), DPI: p.DPI, Duplex: nativeDuplex}
	st.Input = InputPlaten
	if p.Source == SourceADF {
		st.Input = InputFeeder
	}
	st.Format = "application/pdf"
	if p.Format == "jpeg" {
		st.Format = "image/jpeg"
	}
	if in != nil {
		st.ColorMode = ColorModeFor(p.ColorMode, in.ColorModes)
		st.DPI = NearestResolution(p.DPI, in.Resolutions)
		st.Width, st.Height = in.MaxWidth, in.MaxHeight
		if len(in.Formats) > 0 && !contains(in.Formats, st.Format) && st.Format == "application/pdf" && contains(in.Formats, "image/jpeg") {
			// The scanner cannot make PDFs itself; scan JPEGs and wrap them.
			st.Format = "image/jpeg"
		}
	}
	return st
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if strings.EqualFold(s, v) {
			return true
		}
	}
	return false
}

func (s *Service) scan(ctx context.Context, r *run, sc *Scanner, p *Profile, owner *string) ([]string, error) {
	client := s.NewClient(sc.Address)
	caps, err := client.Capabilities(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	// Remember what the scanner reports now (firmware updates add formats).
	if _, uerr := s.Repo.UpdateScanner(context.Background(), sc.ID, nil, nil, caps); uerr != nil {
		s.log.Debug("could not refresh scanner capabilities", "err", uerr)
	}
	if p.Source == SourceFlatbed && caps.Platen == nil {
		return nil, errors.New("this scanner has no flatbed; edit the profile to use the document feeder")
	}
	if p.Source == SourceADF && caps.Feeder == nil && caps.FeederDuplex == nil {
		return nil, errors.New("this scanner has no document feeder; edit the profile to use the flatbed")
	}
	native := p.Duplex && caps.FeederDuplex != nil
	manual := p.Duplex && !native
	st := settings(caps, p, native)

	if err := os.MkdirAll(s.ing.TmpDir(), 0o755); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(s.ing.TmpDir(), "scan-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	r.update(func(j *Job) { j.State, j.Message = StateScanning, "Scanning" })
	if manual {
		r.update(func(j *Job) { j.Message = "Scanning the front sides" })
	}
	front, err := s.pass(ctx, r, client, st, p.Source == SourceFlatbed)
	if err != nil {
		return nil, err
	}
	var back []*Page
	if manual {
		r.update(func(j *Job) {
			j.State, j.Message = StateFlip, "Turn the stack over, put it back in the feeder and press Continue"
		})
		select {
		case <-r.cont:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(s.FlipTimeout):
			return nil, errors.New("timed out waiting for the flipped stack")
		}
		r.update(func(j *Job) { j.State, j.Message = StateScanning, "Scanning the back sides" })
		if back, err = s.pass(ctx, r, client, st, false); err != nil {
			return nil, err
		}
	}

	r.update(func(j *Job) { j.State, j.Message = StateProcessing, "Filing the scan" })
	return s.file(ctx, dir, r, sc, p, owner, front, back)
}

// pass runs one scan job and collects its pages.
func (s *Service) pass(ctx context.Context, r *run, c *Client, st Settings, single bool) ([]*Page, error) {
	job, err := c.StartJob(ctx, st)
	if err != nil {
		return nil, err
	}
	finished := false
	defer func() {
		if !finished {
			cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = c.Cancel(cctx, job)
		}
	}()
	var pages []*Page
	for len(pages) < 1000 {
		pg, err := c.NextDocument(ctx, job, s.PollWait)
		if err != nil {
			return nil, err
		}
		if pg == nil {
			finished = true
			break
		}
		pages = append(pages, pg)
		r.update(func(j *Job) { j.Pages++ })
		if single {
			// A flatbed job holds exactly one sheet; do not wait for a
			// second NextDocument that some firmware never answers.
			break
		}
	}
	if len(pages) == 0 {
		finished = true
		return nil, errors.New("the scanner returned no pages; is paper loaded in the feeder?")
	}
	return pages, nil
}

func (s *Service) file(ctx context.Context, dir string, r *run, sc *Scanner, p *Profile, owner *string, front, back []*Page) ([]string, error) {
	stamp := time.Now().Format("20060102-1504")
	title := fmt.Sprintf("Scan %s", time.Now().Format("2006-01-02 15:04"))
	opts := ingest.Options{
		Title: title, FolderID: p.FolderID, DocumentTypeID: p.DocumentTypeID, TagIDs: p.TagIDs, EntityIDs: p.EntityIDs,
		OwnerID: owner, Source: "scanner", SourceDetail: sc.Name,
	}

	if p.Format == "jpeg" {
		var ids []string
		pages := append(append([]*Page{}, front...), back...)
		for i, pg := range pages {
			o := opts
			if len(pages) > 1 {
				o.Title = fmt.Sprintf("%s (page %d)", title, i+1)
			}
			doc, err := s.ingestBytes(ctx, pg.Data, fmt.Sprintf("scan-%s-%d.jpg", stamp, i+1), o)
			if err != nil {
				return ids, err
			}
			ids = append(ids, doc.ID)
		}
		return ids, nil
	}

	frontPDF, err := toPDF(ctx, dir, "front", front)
	if err != nil {
		return nil, err
	}
	out := frontPDF
	if len(back) > 0 {
		backPDF, err := toPDF(ctx, dir, "back", back)
		if err != nil {
			return nil, err
		}
		out = filepath.Join(dir, "collated.pdf")
		if err := pdfops.Collate(ctx, frontPDF, backPDF, out); err != nil {
			return nil, fmt.Errorf("combining front and back sides: %w", err)
		}
	}
	f, err := os.Open(out)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	doc, err := s.ing.IngestReader(ctx, f, "scan-"+stamp+".pdf", opts)
	if err != nil {
		return nil, err
	}
	return []string{doc.ID}, nil
}

func (s *Service) ingestBytes(ctx context.Context, data []byte, name string, o ingest.Options) (*store.Document, error) {
	return s.ing.IngestReader(ctx, strings.NewReader(string(data)), name, o)
}

// toPDF writes the pages to dir and returns one PDF: scanner PDFs are merged,
// images are wrapped one per page.
func toPDF(ctx context.Context, dir, name string, pages []*Page) (string, error) {
	var pdfs, imgs []string
	for i, pg := range pages {
		switch {
		case pg.ContentType == "application/pdf" || (len(pg.Data) > 4 && string(pg.Data[:4]) == "%PDF"):
			p := filepath.Join(dir, fmt.Sprintf("%s-%03d.pdf", name, i))
			if err := os.WriteFile(p, pg.Data, 0o600); err != nil {
				return "", err
			}
			pdfs = append(pdfs, p)
		default:
			ext := ".jpg"
			if pg.ContentType == "image/png" {
				ext = ".png"
			}
			p := filepath.Join(dir, fmt.Sprintf("%s-%03d%s", name, i, ext))
			if err := os.WriteFile(p, pg.Data, 0o600); err != nil {
				return "", err
			}
			imgs = append(imgs, p)
		}
	}
	if len(pdfs) > 0 && len(imgs) > 0 {
		return "", errors.New("the scanner returned a mix of PDF and image pages")
	}
	out := filepath.Join(dir, name+".pdf")
	switch {
	case len(imgs) > 0:
		return out, pdfops.ImagesToPDF(ctx, out, imgs...)
	case len(pdfs) == 1:
		return pdfs[0], nil
	default:
		return out, pdfops.Merge(ctx, out, pdfs...)
	}
}
