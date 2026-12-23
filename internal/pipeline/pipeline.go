// Package pipeline turns an uploaded original into a searchable document:
// text extraction, OCR (archive PDF/A), thumbnail and full-text indexing.
package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
)

// JobType is the queue job type handled by Processor.
const JobType = "process_document"

// Payload is the job payload for JobType.
type Payload struct {
	DocumentID string `json:"documentId"`
}

// maxContentBytes caps stored extracted text per document.
const maxContentBytes = 8 << 20

// Options configure the processor.
type Options struct {
	TmpDir       string
	OCRLanguages string // default tesseract languages, e.g. "eng+deu"
	LowResource  bool
	ThumbWidth   int
	// Passwords returns saved passwords to try on encrypted PDFs.
	Passwords func(ctx context.Context) []string
}

// Hooks let other packages take over parts of processing.
type Hooks struct {
	// BeforeProcess runs after the source file is available locally. If it
	// reports handled, the regular pipeline is skipped (e.g. ZIP archives
	// that are unpacked into separate documents).
	BeforeProcess func(ctx context.Context, doc *store.Document, srcPath string) (handled bool, err error)
}

// Processor runs the pipeline for one document per job.
type Processor struct {
	store   *store.Store
	storage storage.Storage
	broker  *events.Broker
	tools   Tools
	log     *slog.Logger
	opts    Options
	hooks   Hooks
	// backends connect the optional OCR engines (vision model, remote).
	backends OCRBackends
}

// SetHooks installs processing hooks. Call before the queue runs.
func (p *Processor) SetHooks(h Hooks) { p.hooks = h }

func New(s *store.Store, st storage.Storage, b *events.Broker, tools Tools, log *slog.Logger, opts Options) *Processor {
	if opts.ThumbWidth <= 0 {
		opts.ThumbWidth = 400
		if opts.LowResource {
			opts.ThumbWidth = 240 // smaller thumbnails: less CPU, memory and disk
		}
	}
	if opts.OCRLanguages == "" {
		opts.OCRLanguages = "eng"
	}
	return &Processor{store: s, storage: st, broker: b, tools: tools, log: log, opts: opts}
}

// Tools returns the detected external tools.
func (p *Processor) Tools() Tools { return p.tools }

type kind int

const (
	kindOther kind = iota
	kindPDF
	kindImage
	kindText
	kindAudio // voice memos, transcribed when an endpoint is configured
)

func kindOf(mime string) kind {
	switch {
	case mime == "application/pdf":
		return kindPDF
	case strings.HasPrefix(mime, "image/"):
		return kindImage
	case IsAudioMIME(mime):
		return kindAudio
	case strings.HasPrefix(mime, "text/"), mime == "application/json", mime == "application/xml":
		return kindText
	}
	return kindOther
}

// ocrSettings are read from DB-backed settings on every job so changes in
// the UI apply without a restart.
type ocrSettings struct {
	Languages string
	Mode      string // skip (default), redo, force, off
}

func (p *Processor) loadOCRSettings(ctx context.Context) ocrSettings {
	s := ocrSettings{Languages: p.opts.OCRLanguages, Mode: "skip"}
	all, err := p.store.GetSettings(ctx)
	if err != nil {
		return s
	}
	if raw, ok := all["ocrLanguages"]; ok {
		var list []string
		var str string
		if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
			s.Languages = strings.Join(list, "+")
		} else if json.Unmarshal(raw, &str) == nil && str != "" {
			s.Languages = str
		}
	}
	if raw, ok := all["ocrMode"]; ok {
		var m string
		if json.Unmarshal(raw, &m) == nil {
			switch m {
			case "skip", "redo", "force", "off":
				s.Mode = m
			}
		}
	}
	if !validLangs.MatchString(s.Languages) {
		s.Languages = "eng"
	}
	return s
}

var validLangs = regexp.MustCompile(`^[a-z_]{3,}(\+[a-z_]{3,})*$`)

// Handle is the jobs.Handler for JobType.
func (p *Processor) Handle(ctx context.Context, job *store.Job) error {
	var pl Payload
	if err := json.Unmarshal(job.Payload, &pl); err != nil || pl.DocumentID == "" {
		return jobs.Permanent(fmt.Errorf("bad payload: %s", job.Payload))
	}
	doc, err := p.store.GetDocument(ctx, pl.DocumentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil // purged meanwhile
	}
	if err != nil {
		return err
	}
	log := p.log.With("document", doc.ID, "file", doc.OriginalFilename)
	progress := func(stage string, pct int) {
		p.broker.Job(events.JobEvent{JobID: job.ID, DocumentID: doc.ID, Filename: doc.OriginalFilename, Stage: stage, Progress: pct})
	}

	if err := p.store.SetDocumentStatus(ctx, doc.ID, store.StatusProcessing, nil); err != nil {
		return err
	}
	p.broker.Document("updated", doc.ID)

	work, err := os.MkdirTemp(p.opts.TmpDir, "job-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	srcKey, mime := doc.OriginalKey, doc.MimeType
	if doc.VersionKey != nil && *doc.VersionKey != "" {
		// Edited versions (page edits, splits, merges) are always PDFs.
		srcKey, mime = *doc.VersionKey, "application/pdf"
	}
	src, err := p.localFile(ctx, srcKey, work)
	if err != nil {
		return fmt.Errorf("open original: %w", err)
	}
	if p.hooks.BeforeProcess != nil {
		if handled, err := p.hooks.BeforeProcess(ctx, doc, src); handled || err != nil {
			return err
		}
	}
	plog := func(level, stage, msg string) {
		_ = p.store.LogProcessing(ctx, doc.ID, &job.ID, level, stage, msg)
	}
	plog("info", events.StageQueued, fmt.Sprintf("processing started (attempt %d)", job.Attempts))

	conv := p.convert(ctx, log, src, mime, doc.OriginalFilename, work)
	if conv.note != "" {
		plog("info", "convert", conv.note)
	}
	if conv.kind == kindAudio {
		p.transcribeMemo(ctx, log, doc, src, work, plog, &conv)
	}
	if conv.pdf == "" && doc.VersionKey != nil && conv.kind == kindPDF {
		// Use a copy of the edited version as the archive when OCR is off
		// or unavailable; PutFile moves files and src may be the stored one.
		if cp, err := copyInto(conv.path, work, "version.pdf"); err == nil {
			conv.pdf = cp
		}
	}
	src = conv.path
	res := store.ProcessingResult{}
	k := conv.kind

	// 1. Text extraction.
	progress(events.StageExtracting, 10)
	switch k {
	case kindPDF:
		res.Content = p.pdfText(ctx, log, src)
		res.PageCount = p.pdfPageCount(ctx, src)
	case kindAudio:
		res.Content = conv.text
	case kindText:
		res.Content = readTextFile(src)
		one := 1
		res.PageCount = &one
	case kindImage:
		one := 1
		res.PageCount = &one
	}

	// 2. OCR into an archival PDF/A.
	thumbSrc, thumbKind := src, k
	var pdfLocal string // PDF rendition used for the page model
	if k == kindPDF {
		pdfLocal = src
	}
	if k == kindPDF || k == kindImage {
		progress(events.StageOCR, 30)
		ocr := p.loadOCRSettings(ctx)
		archive, text, ocrOverride := p.routeOCR(ctx, log, doc.ExcludeFromAI, src, k, ocr, work, plog)
		if archive != "" {
			if conv.pdf != "" {
				conv.pdf = "" // OCR output supersedes the plain conversion
			}
			key := storage.ArchiveKey(doc.ID)
			if err := p.storage.PutFile(ctx, key, archive); err != nil {
				return fmt.Errorf("store archive: %w", err)
			}
			res.ArchiveKey = &key
			plog("info", events.StageOCR, "OCR finished; archive PDF created")
			if local, err := p.localFile(ctx, key, work); err == nil {
				thumbSrc, thumbKind, pdfLocal = local, kindPDF, local
				if t := p.pdfText(ctx, log, local); len(strings.TrimSpace(t)) > len(strings.TrimSpace(res.Content)) {
					res.Content = t
				}
				if k == kindPDF && res.PageCount == nil {
					res.PageCount = p.pdfPageCount(ctx, local)
				}
			}
		} else if ocr.Mode != "off" && !p.tools.OCRAvailable() && text == "" {
			plog("info", events.StageOCR, "OCR skipped: ocrmypdf is not installed")
		}
		if text != "" && (ocrOverride || strings.TrimSpace(res.Content) == "") {
			res.Content = text
		}
	}
	if res.ArchiveKey == nil && conv.pdf != "" {
		key := storage.ArchiveKey(doc.ID)
		if err := p.storage.PutFile(ctx, key, conv.pdf); err != nil {
			return fmt.Errorf("store archive: %w", err)
		}
		res.ArchiveKey = &key
		if local, err := p.localFile(ctx, key, work); err == nil {
			thumbSrc, thumbKind, pdfLocal = local, kindPDF, local
			if t := p.pdfText(ctx, log, local); strings.TrimSpace(res.Content) == "" {
				res.Content = t
			}
			if pc := p.pdfPageCount(ctx, local); pc != nil {
				res.PageCount = pc
			}
		}
	}

	// 3. Thumbnails and page model.
	progress(events.StageThumbnail, 75)
	if thumb, ext := p.thumbnail(ctx, log, thumbSrc, thumbKind, work); thumb != "" {
		key := storage.ThumbnailKey(doc.ID, ext)
		if err := p.storage.PutFile(ctx, key, thumb); err != nil {
			return fmt.Errorf("store thumbnail: %w", err)
		}
		res.ThumbnailKey = &key
	} else {
		plog("warn", events.StageThumbnail, "no thumbnail could be rendered for this file type")
	}
	imgPath := ""
	if pdfLocal == "" && k == kindImage {
		imgPath = src
	}
	pages, firstImg := p.buildPages(ctx, log, doc.ID, pdfLocal, imgPath, normalizeText(res.Content), work)
	if pages != nil {
		p.dropStalePageThumbs(ctx, doc.ID, len(pages))
		if err := p.store.ReplacePages(ctx, doc.ID, pages); err != nil {
			log.Warn("save pages", "err", err)
		}
		if res.PageCount == nil || *res.PageCount != len(pages) {
			n := len(pages)
			res.PageCount = &n
		}
	}

	// 4. Index and finish.
	progress(events.StageIndexing, 90)
	res.Content = normalizeText(res.Content)
	if err := p.store.SaveProcessingResult(ctx, doc.ID, res); err != nil {
		return err
	}
	p.fingerprint(ctx, log, doc, firstImg, res.Content)
	// The first successful run is when a new arrival enters the inbox.
	// An MCP upload was filed on purpose, so it stays out.
	if first, err := p.store.EnsureOriginalVersion(ctx, doc); err == nil && first && !mcpUpload(doc) {
		_, _ = p.store.SetNeedsReview(ctx, []string{doc.ID}, true)
	}
	plog("info", events.StageDone, fmt.Sprintf("done: %d pages, %d characters of text", len(pages), len(res.Content)))
	progress(events.StageDone, 100)
	p.broker.Document("updated", doc.ID)
	p.broker.Emit(events.DomainEvent{Type: events.DocumentProcessed, DocumentID: doc.ID, Source: doc.Source})
	log.Info("document processed", "chars", len(res.Content), "archive", res.ArchiveKey != nil, "thumbnail", res.ThumbnailKey != nil, "pages", len(pages))
	return nil
}

// mcpUpload reports a document created by the built-in MCP server.
// The tool records source api and source detail mcp. A ZIP unpack or
// barcode split keeps that detail and appends a suffix ("mcp taxes.zip",
// "mcp · split 1/2"); those files were filed the same way.
func mcpUpload(doc *store.Document) bool {
	if doc == nil || doc.Source != "api" {
		return false
	}
	const detail = "mcp"
	return doc.SourceDetail == detail || strings.HasPrefix(doc.SourceDetail, detail+" ")
}

// HandleFailure is the jobs.FailureHook for JobType.
func (p *Processor) HandleFailure(ctx context.Context, job *store.Job, err error, final bool) {
	var pl Payload
	if json.Unmarshal(job.Payload, &pl) != nil || pl.DocumentID == "" {
		return
	}
	doc, gerr := p.store.GetDocument(ctx, pl.DocumentID)
	if gerr != nil {
		return
	}
	msg := err.Error()
	level := "warn"
	if final {
		level = "error"
	}
	_ = p.store.LogProcessing(ctx, doc.ID, &job.ID, level, events.StageFailed, msg)
	ev := events.JobEvent{JobID: job.ID, DocumentID: doc.ID, Filename: doc.OriginalFilename, Error: msg}
	if final {
		_ = p.store.SetDocumentStatus(ctx, doc.ID, store.StatusFailed, &msg)
		ev.Stage, ev.Progress = events.StageFailed, 100
	} else {
		_ = p.store.SetDocumentStatus(ctx, doc.ID, store.StatusPending, nil)
		ev.Stage = events.StageQueued
	}
	p.broker.Job(ev)
	p.broker.Document("updated", doc.ID)
	if final {
		p.broker.Emit(events.DomainEvent{Type: events.ProcessingFailed, DocumentID: doc.ID, Source: doc.Source, Error: msg})
	}
}

// localFile returns a filesystem path for a storage key, copying into dir
// when the backend has no local paths.
func (p *Processor) localFile(ctx context.Context, key, dir string) (string, error) {
	if lp, ok := p.storage.(storage.LocalPather); ok {
		path, err := lp.LocalPath(key)
		if err != nil {
			return "", err
		}
		if _, err := os.Stat(path); err != nil {
			return "", err
		}
		return path, nil
	}
	r, _, err := p.storage.Open(ctx, key)
	if err != nil {
		return "", err
	}
	defer r.Close()
	f, err := os.CreateTemp(dir, "src-*")
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := io.Copy(f, r); err != nil {
		return "", err
	}
	return f.Name(), nil
}

func (p *Processor) pdfText(ctx context.Context, log *slog.Logger, path string) string {
	if p.tools.PDFToText == "" {
		return ""
	}
	out, err := run(ctx, 3*time.Minute, p.tools.PDFToText, "-enc", "UTF-8", "-q", path, "-")
	if err != nil {
		log.Warn("pdftotext failed", "err", err)
		return ""
	}
	return string(out)
}

var pdfPagesLine = regexp.MustCompile(`(?m)^Pages:\s+(\d+)`)
var pdfPageObj = regexp.MustCompile(`/Type\s*/Page[^s]`)

func (p *Processor) pdfPageCount(ctx context.Context, path string) *int {
	if p.tools.PDFInfo != "" {
		if out, err := run(ctx, time.Minute, p.tools.PDFInfo, path); err == nil {
			if m := pdfPagesLine.FindSubmatch(out); m != nil {
				if n, err := strconv.Atoi(string(m[1])); err == nil {
					return &n
				}
			}
		}
	}
	// Fallback: count page objects. Not exact for compressed object
	// streams, so only trust a positive result.
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 64<<20))
	if err != nil {
		return nil
	}
	if n := len(pdfPageObj.FindAllIndex(b, -1)); n > 0 {
		return &n
	}
	return nil
}

// ocr runs OCRmyPDF to produce an archive PDF/A. It returns the archive path
// (or "") and, for images without OCRmyPDF, text from tesseract.
func (p *Processor) ocr(ctx context.Context, log *slog.Logger, src string, k kind, s ocrSettings, work string) (archive, text string) {
	if s.Mode == "off" {
		return "", ""
	}
	if p.tools.OCRmyPDF == "" {
		if k == kindImage && p.tools.Tesseract != "" {
			out, err := run(ctx, 10*time.Minute, p.tools.Tesseract, src, "stdout", "-l", s.Languages)
			if err != nil {
				log.Warn("tesseract failed", "err", err)
				return "", ""
			}
			return "", string(out)
		}
		log.Warn("ocrmypdf not found; skipping OCR and archive PDF")
		return "", ""
	}
	out := filepath.Join(work, "archive.pdf")
	jobsN := "2"
	if p.opts.LowResource {
		jobsN = "1"
	}
	args := []string{"--output-type", "pdfa", "--jobs", jobsN, "-l", s.Languages, "--quiet"}
	switch s.Mode {
	case "redo":
		args = append(args, "--redo-ocr")
	case "force":
		args = append(args, "--force-ocr")
	default:
		args = append(args, "--skip-text")
	}
	if k == kindImage {
		args = append(args, "--image-dpi", "300")
	}
	args = append(args, src, out)
	_, err := run(ctx, 30*time.Minute, p.tools.OCRmyPDF, args...)
	if err != nil {
		var ee *ExecError
		// Exit code 10: PDF/A conversion failed but a valid PDF was written.
		if errors.As(err, &ee) && ee.ExitCode() == 10 && fileExists(out) {
			log.Warn("ocrmypdf could not produce PDF/A; keeping regular PDF")
			return out, ""
		}
		if ctx.Err() == nil {
			log.Warn("ocrmypdf failed; continuing without archive", "err", err)
		}
		return "", ""
	}
	if !fileExists(out) {
		return "", ""
	}
	return out, ""
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Size() > 0
}

func readTextFile(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, maxContentBytes))
	return string(b)
}

// normalizeText makes extracted text safe to store and index.
func normalizeText(s string) string {
	if len(s) > maxContentBytes {
		s = s[:maxContentBytes]
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	s = strings.ReplaceAll(s, "\x00", "")
	s = strings.ReplaceAll(s, "\f", "\n\n")
	return string(bytes.TrimSpace([]byte(s)))
}

// copyInto copies src into dir/name and returns the new path.
func copyInto(src, dir, name string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	dst := filepath.Join(dir, name)
	out, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return "", err
	}
	return dst, out.Close()
}

// dropStalePageThumbs deletes thumbnails of pages beyond the new count.
func (p *Processor) dropStalePageThumbs(ctx context.Context, docID string, n int) {
	old, err := p.store.ListPages(ctx, docID, false)
	if err != nil {
		return
	}
	for _, pg := range old {
		if pg.Number > n && pg.ThumbnailKey != nil {
			_ = p.storage.Delete(ctx, *pg.ThumbnailKey)
		}
	}
}
