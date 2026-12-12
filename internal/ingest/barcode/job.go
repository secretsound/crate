// Package barcode reads separator, ASN and payment codes from ingested
// scans. Pages are rasterized with pdftoppm when it is installed; without
// it, PDFs skip detection and continue through the normal pipeline.
package barcode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/pdfops"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
)

// JobType is the queue name for barcode detection.
const JobType = "barcode"

// Payload identifies the document to scan.
type Payload struct {
	DocumentID string `json:"documentId"`
}

// CoverMeta is the metadata a cover sheet assigns to the pages after it.
type CoverMeta struct {
	Name           string
	FolderID       *string
	DocumentTypeID *string
	TagIDs         []string
	EntityIDs      []string
	Location       string
}

// CoverResolver looks up and redeems the token of a scanned cover sheet.
// It returns an error for unknown, expired or already used sheets.
type CoverResolver interface {
	Redeem(ctx context.Context, token string) (*CoverMeta, error)
}

// SetCovers enables printable cover sheets.
func (p *Processor) SetCovers(c CoverResolver) { p.covers = c }

// Processor scans a new document before the processing pipeline.
type Processor struct {
	covers   CoverResolver
	ing      *ingest.Service
	files    storage.Storage
	pdfToPPM string
	log      *slog.Logger
	// raster is replaced in tests. The default uses pdftoppm for PDFs and
	// the file itself for images.
	raster func(ctx context.Context, path, mime string) ([]string, error)
}

func New(ing *ingest.Service, files storage.Storage, pdfToPPM string, log *slog.Logger) *Processor {
	if log == nil {
		log = slog.Default()
	}
	return &Processor{ing: ing, files: files, pdfToPPM: pdfToPPM, log: log}
}

// Available reports whether PDF pages can be rasterized.
func (p *Processor) Available() bool { return p != nil && p.pdfToPPM != "" }

// Enabled reports the barcodesEnabled setting, which defaults to on.
func (p *Processor) Enabled(ctx context.Context) bool {
	if p == nil || p.ing == nil {
		return false
	}
	settings, err := p.ing.Store().GetSettings(ctx)
	if err != nil {
		return true
	}
	raw, ok := settings["barcodesEnabled"]
	if !ok {
		return true
	}
	var on bool
	if json.Unmarshal(raw, &on) != nil {
		return true
	}
	return on
}

// PreStage queues barcode detection for PDFs and images.
func (p *Processor) PreStage(doc *store.Document) (string, any, bool) {
	if p == nil || doc == nil || !candidate(doc.MimeType) || !p.Enabled(context.Background()) {
		return "", nil, false
	}
	return JobType, Payload{DocumentID: doc.ID}, true
}

func candidate(mime string) bool {
	switch mime {
	case "application/pdf", "image/jpeg", "image/png", "image/gif", "image/webp", "image/tiff", "image/bmp":
		return true
	default:
		return false
	}
}

// Handle reads barcodes and either annotates the document or splits it.
// A missing rasterizer is not an error: the document continues to processing.
func (p *Processor) Handle(ctx context.Context, job *store.Job) error {
	var pl Payload
	if err := json.Unmarshal(job.Payload, &pl); err != nil || pl.DocumentID == "" {
		return fmt.Errorf("barcode payload: %w", err)
	}
	doc, err := p.ing.Store().GetDocument(ctx, pl.DocumentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if doc.DeletedAt != nil || !candidate(doc.MimeType) {
		return p.finish(ctx, doc)
	}
	dir, err := os.MkdirTemp(p.tmpDir(), "barcode-job-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "original"+extOf(doc.OriginalFilename, doc.MimeType))
	if err := materialize(ctx, p.files, doc.OriginalKey, src); err != nil {
		p.log.Warn("barcode could not read original", "document", doc.ID, "err", err)
		return p.finish(ctx, doc)
	}
	images, err := p.rasterize(ctx, src, doc.MimeType)
	if err != nil {
		if !errors.Is(err, ErrNoRaster) {
			p.log.Warn("barcode raster failed; continuing without it", "document", doc.ID, "err", err)
		} else {
			p.log.Debug("barcode detection skipped", "document", doc.ID, "err", err)
		}
		return p.finish(ctx, doc)
	}
	pages := make([]Page, len(images))
	for i, img := range images {
		codes, err := decodeFile(img)
		if err != nil {
			p.log.Debug("barcode page unreadable", "document", doc.ID, "page", i+1, "err", err)
			continue
		}
		pages[i].Codes = codes
	}
	pieces, rewrite := Plan(pages)
	pageCount := 1
	if doc.MimeType == "application/pdf" {
		if n, err := pdfops.PageCount(ctx, src); err == nil && n > 0 {
			pageCount = n
		}
	}
	if rewrite && len(images) != pageCount {
		p.log.Warn("barcode page count did not match the file; not splitting", "document", doc.ID, "images", len(images), "pages", pageCount)
		rewrite = false
		if len(pieces) > 0 {
			merged := Piece{}
			for _, pc := range pieces {
				if merged.ASN == nil {
					merged.ASN = pc.ASN
				}
				if len(merged.Payment) == 0 {
					merged.Payment = pc.Payment
				}
				if merged.Cover == "" {
					merged.Cover = pc.Cover
				}
			}
			pieces = []Piece{merged}
		}
	}
	if !rewrite {
		if len(pieces) == 1 {
			p.applyMeta(ctx, doc.ID, pieces[0])
		}
		return p.finish(ctx, doc)
	}
	if len(pieces) == 0 {
		p.log.Info("barcode separator with no documents; discarding scan", "document", doc.ID)
		return p.discard(ctx, doc)
	}
	type built struct {
		path  string
		piece Piece
	}
	var parts []built
	for i, pc := range pieces {
		dst := filepath.Join(dir, fmt.Sprintf("part-%02d.pdf", i+1))
		if doc.MimeType != "application/pdf" {
			return p.finish(ctx, doc)
		}
		if err := pdfops.Extract(ctx, src, dst, pc.Pages); err != nil {
			p.log.Warn("barcode split failed; keeping the whole scan", "document", doc.ID, "err", err)
			return p.finish(ctx, doc)
		}
		parts = append(parts, built{dst, pc})
	}
	for i, part := range parts {
		if err := p.ingestPart(ctx, doc, part.path, part.piece, i, len(parts)); err != nil {
			return err
		}
	}
	return p.discard(ctx, doc)
}

func (p *Processor) ingestPart(ctx context.Context, doc *store.Document, path string, pc Piece, index, n int) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	title := doc.Title
	name := doc.OriginalFilename
	detail := doc.SourceDetail
	if n > 1 {
		title = fmt.Sprintf("%s (part %d)", doc.Title, index+1)
		base := strings.TrimSuffix(doc.OriginalFilename, filepath.Ext(doc.OriginalFilename))
		name = fmt.Sprintf("%s-part%d.pdf", base, index+1)
		if detail != "" {
			detail += " · "
		}
		detail += fmt.Sprintf("split %d/%d", index+1, n)
	}
	opts := ingest.Options{
		Title: title, FolderID: doc.FolderID, OwnerID: doc.OwnerID,
		Source: doc.Source, SourceDetail: detail, TagIDs: append([]string(nil), doc.TagIDs...),
		CorrespondentID: doc.CorrespondentID, DocumentTypeID: doc.DocumentTypeID,
		Notes: doc.Notes, PaymentInfo: pc.Payment, SkipExpand: true, SkipPreStage: true,
		Location: doc.Location, SourceURL: doc.SourceURL, EntityIDs: append([]string(nil), doc.EntityIDs...),
		SpaceID: doc.SpaceID, Sensitivity: doc.Sensitivity,
	}
	p.applyCover(ctx, &opts, pc.Cover)
	child, err := p.ing.IngestReader(ctx, f, name, opts)
	if err != nil {
		return err
	}
	if child.Duplicate || pc.ASN == nil {
		return nil
	}
	if err := p.ing.Store().UpdateDocument(ctx, child.ID, store.DocumentPatch{ASN: store.Optional[int64]{Set: true, Value: pc.ASN}}); err != nil {
		p.log.Warn("could not set ASN from barcode", "document", child.ID, "asn", *pc.ASN, "err", err)
	}
	return nil
}

// applyCover redeems a cover sheet and lets its metadata take precedence over
// what the scan arrived with. Tags and entities are added to existing ones.
func (p *Processor) applyCover(ctx context.Context, opts *ingest.Options, token string) {
	if token == "" || p.covers == nil {
		return
	}
	meta, err := p.covers.Redeem(ctx, token)
	if err != nil || meta == nil {
		p.log.Warn("cover sheet not applied", "err", err)
		return
	}
	if meta.FolderID != nil {
		opts.FolderID = meta.FolderID
	}
	if meta.DocumentTypeID != nil {
		opts.DocumentTypeID = meta.DocumentTypeID
	}
	if meta.Location != "" {
		opts.Location = meta.Location
	}
	opts.TagIDs = mergeIDs(opts.TagIDs, meta.TagIDs)
	opts.EntityIDs = mergeIDs(opts.EntityIDs, meta.EntityIDs)
	if opts.SourceDetail != "" {
		opts.SourceDetail += " · "
	}
	opts.SourceDetail += "cover sheet"
	if meta.Name != "" {
		opts.SourceDetail += " " + meta.Name
	}
}

func mergeIDs(a, b []string) []string {
	out := append([]string(nil), a...)
	for _, id := range b {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func (p *Processor) applyMeta(ctx context.Context, id string, pc Piece) {
	if pc.ASN != nil {
		if err := p.ing.Store().UpdateDocument(ctx, id, store.DocumentPatch{ASN: store.Optional[int64]{Set: true, Value: pc.ASN}}); err != nil {
			p.log.Warn("could not set ASN from barcode", "document", id, "asn", *pc.ASN, "err", err)
		}
	}
	if len(pc.Payment) > 0 {
		if _, err := p.ing.Store().Exec(ctx, `UPDATE documents SET payment_info = ? WHERE id = ?`, string(pc.Payment), id); err != nil {
			p.log.Warn("could not store payment barcode", "document", id, "err", err)
		}
	}
}

func (p *Processor) finish(ctx context.Context, doc *store.Document) error {
	return p.ing.QueueProcessing(ctx, doc)
}

func (p *Processor) discard(ctx context.Context, doc *store.Document) error {
	if err := p.ing.Store().TrashDocument(ctx, doc.ID); err != nil {
		return err
	}
	return p.ing.Purge(ctx, doc.ID)
}

func materialize(ctx context.Context, files storage.Storage, key, dst string) error {
	if lp, ok := files.(storage.LocalPather); ok {
		src, err := lp.LocalPath(key)
		if err != nil {
			return err
		}
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		return copyTo(dst, in)
	}
	rc, _, err := files.Open(ctx, key)
	if err != nil {
		return err
	}
	defer rc.Close()
	return copyTo(dst, rc)
}

func copyTo(dst string, r io.Reader) error {
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func extOf(name, mime string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if ext != "" && len(ext) <= 8 {
		return ext
	}
	switch mime {
	case "application/pdf":
		return ".pdf"
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	default:
		return ""
	}
}
