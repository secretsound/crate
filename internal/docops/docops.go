// Package docops implements non-destructive document file operations:
// page edits (rotate, delete, reorder), split, merge, duplex collation,
// page extraction, version history and restore, ZIP expansion and saved
// PDF passwords. Every edit stores a new file version and reprocesses the
// document; older versions are kept so any edit can be undone.
package docops

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/pdfops"
	"github.com/crate-docs/crate/internal/pipeline"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
)

var (
	// ErrBusy is returned while a document is still being processed.
	ErrBusy = errors.New("document is still being processed")
	// ErrUnsupported is returned for files that have no PDF rendition.
	ErrUnsupported = errors.New("page operations need a PDF or image document")
	// ErrInvalid wraps invalid operation arguments.
	ErrInvalid = errors.New("invalid operation")
)

// Deps are the service's collaborators.
type Deps struct {
	Store   *store.Store
	Storage storage.Storage
	Ingest  *ingest.Service
	Queue   *jobs.Queue
	Broker  *events.Broker
	Log     *slog.Logger
	// DataDir locates the secret key used to encrypt saved PDF passwords.
	DataDir string
	TmpDir  string
}

// Service performs document file operations.
type Service struct {
	store   *store.Store
	storage storage.Storage
	ingest  *ingest.Service
	queue   *jobs.Queue
	broker  *events.Broker
	log     *slog.Logger
	tmpDir  string
	box     *secrets.Box
}

// New creates the service and registers the ZIP expander with ingest.
func New(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	if d.TmpDir == "" {
		d.TmpDir = os.TempDir()
	}
	s := &Service{store: d.Store, storage: d.Storage, ingest: d.Ingest, queue: d.Queue, broker: d.Broker, log: d.Log, tmpDir: d.TmpDir}
	if d.DataDir != "" {
		box, err := secrets.Load(d.DataDir)
		if err != nil {
			d.Log.Warn("secret key unavailable; saved PDF passwords are disabled", "err", err)
		} else {
			s.box = box
		}
	}
	if d.Ingest != nil {
		for _, m := range zipTypes {
			d.Ingest.RegisterExpander(m, s.expandZip)
		}
	}
	return s
}

func (s *Service) workDir() (string, func(), error) {
	dir, err := os.MkdirTemp(s.tmpDir, "docops-*")
	if err != nil {
		return "", nil, err
	}
	return dir, func() { _ = os.RemoveAll(dir) }, nil
}

func (s *Service) load(ctx context.Context, id string) (*store.Document, error) {
	d, err := s.store.GetDocument(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.DeletedAt != nil {
		return nil, store.ErrNotFound
	}
	if d.Status == store.StatusPending || d.Status == store.StatusProcessing {
		return nil, ErrBusy
	}
	return d, nil
}

// fetch copies a stored object into dir/name.
func (s *Service) fetch(ctx context.Context, key, dir, name string) (string, error) {
	rc, _, err := s.storage.Open(ctx, key)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, rc); err != nil {
		f.Close()
		return "", err
	}
	return path, f.Close()
}

// workingPDF returns a local PDF of the document's current content. The
// archive PDF (with its OCR text layer) is preferred; images are wrapped
// into a PDF.
func (s *Service) workingPDF(ctx context.Context, d *store.Document, dir, name string) (string, error) {
	if d.ArchiveKey != nil && *d.ArchiveKey != "" {
		return s.fetch(ctx, *d.ArchiveKey, dir, name)
	}
	key, mime := d.OriginalKey, d.MimeType
	if d.VersionKey != nil && *d.VersionKey != "" {
		key, mime = *d.VersionKey, "application/pdf"
	}
	switch {
	case mime == "application/pdf":
		return s.fetch(ctx, key, dir, name)
	case strings.HasPrefix(mime, "image/") && mime != "image/heic" && mime != "image/heif":
		img, err := s.fetch(ctx, key, dir, "src-"+name+imageExt(mime))
		if err != nil {
			return "", err
		}
		out := filepath.Join(dir, name)
		if err := pdfops.ImagesToPDF(ctx, out, img); err != nil {
			return "", fmt.Errorf("%w: %v", ErrUnsupported, err)
		}
		return out, nil
	}
	return "", ErrUnsupported
}

func imageExt(mime string) string {
	switch mime {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/tiff":
		return ".tif"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	}
	return ".img"
}

func randSuffix() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// commitVersion stores path as a new version of d and queues reprocessing.
func (s *Service) commitVersion(ctx context.Context, d *store.Document, path, reason string, userID *string) (*store.Version, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	var pc *int
	if n, err := pdfops.PageCount(ctx, path); err == nil {
		pc = &n
	}
	key := fmt.Sprintf("versions/%s/%s.pdf", d.ID, randSuffix())
	if err := s.storage.PutFile(ctx, key, path); err != nil {
		return nil, fmt.Errorf("store version: %w", err)
	}
	v, err := s.store.AddVersion(ctx, d, key, "application/pdf", fi.Size(), pc, reason, userID)
	if err != nil {
		_ = s.storage.Delete(ctx, key)
		return nil, err
	}
	_ = s.store.LogProcessing(ctx, d.ID, nil, "info", "version", fmt.Sprintf("version %d: %s", v.Version, reason))
	_ = s.store.Audit(ctx, userID, "document.version", "document", d.ID, map[string]any{"version": v.Version, "reason": reason})
	return v, s.reprocess(ctx, d.ID)
}

func (s *Service) reprocess(ctx context.Context, id string) error {
	if err := s.store.SetDocumentStatus(ctx, id, store.StatusPending, nil); err != nil {
		return err
	}
	if _, err := s.queue.Enqueue(ctx, pipeline.JobType, &id, pipeline.Payload{DocumentID: id}); err != nil {
		return err
	}
	s.broker.Document("updated", id)
	return nil
}

// Edit applies a page edit list (the new page order with rotations; pages
// not listed are deleted) and stores the result as a new version.
func (s *Service) Edit(ctx context.Context, id string, edits []pdfops.PageEdit, reason string, userID *string) (*store.Document, error) {
	if len(edits) == 0 {
		return nil, fmt.Errorf("%w: a document needs at least one page", ErrInvalid)
	}
	d, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	dir, done, err := s.workDir()
	if err != nil {
		return nil, err
	}
	defer done()
	in, err := s.workingPDF(ctx, d, dir, "in.pdf")
	if err != nil {
		return nil, err
	}
	out := filepath.Join(dir, "out.pdf")
	if err := pdfops.Edit(ctx, in, out, edits); err != nil {
		return nil, wrapPDF(err)
	}
	if reason == "" {
		reason = "pages edited"
	}
	if _, err := s.commitVersion(ctx, d, out, reason, userID); err != nil {
		return nil, err
	}
	return s.store.GetDocument(ctx, id)
}

func wrapPDF(err error) error {
	if errors.Is(err, pdfops.ErrInvalidPages) {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if errors.Is(err, pdfops.ErrEncrypted) {
		return fmt.Errorf("%w: the PDF is password protected", ErrInvalid)
	}
	return err
}

// Split cuts a document into parts starting at the given 1-based pages
// (the first part always starts at page 1). The original document keeps
// the first part as a new version; the other parts become new documents
// with the same folder, tags, correspondent, kind and people.
func (s *Service) Split(ctx context.Context, id string, starts []int, userID *string) ([]*store.Document, error) {
	d, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	dir, done, err := s.workDir()
	if err != nil {
		return nil, err
	}
	defer done()
	in, err := s.workingPDF(ctx, d, dir, "in.pdf")
	if err != nil {
		return nil, err
	}
	return s.splitPrepared(ctx, d, in, dir, starts, "split into %d documents", userID)
}

// createFrom ingests a local PDF as a new document that inherits src's
// organization.
func (s *Service) createFrom(ctx context.Context, src *store.Document, path, title string, userID *string) (*store.Document, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	owner := src.OwnerID
	if owner == nil {
		owner = userID
	}
	name := strings.TrimSuffix(src.OriginalFilename, filepath.Ext(src.OriginalFilename))
	if name == "" {
		name = "document"
	}
	nd, err := s.ingest.IngestReader(ctx, f, fmt.Sprintf("%s-%s.pdf", name, randSuffix()), ingest.Options{
		Title: title, FolderID: src.FolderID, OwnerID: owner, Source: "split", SourceDetail: src.ID,
		TagIDs: src.TagIDs, CorrespondentID: src.CorrespondentID, DocumentTypeID: src.DocumentTypeID,
		SkipExpand: true, SkipPreStage: true, SpaceID: src.SpaceID, Sensitivity: src.Sensitivity,
	})
	if err != nil {
		return nil, err
	}
	if nd.Duplicate {
		return nd, nil
	}
	people := append([]string{}, src.PersonIDs...)
	patch := store.DocumentPatch{Org: store.OrgPatch{
		PersonIDs:         store.Optional[[]string]{Set: true, Value: &people},
		ToCorrespondentID: store.Optional[string]{Set: src.ToCorrespondentID != nil, Value: src.ToCorrespondentID},
	}}
	if err := s.store.UpdateDocument(ctx, nd.ID, patch); err != nil {
		s.log.Warn("copy organization to split part", "document", nd.ID, "err", err)
	}
	s.copyFields(ctx, src.ID, nd.ID)
	return s.store.GetDocument(ctx, nd.ID)
}

func (s *Service) copyFields(ctx context.Context, from, to string) {
	vals, err := s.store.GetDocumentFieldValuesByID(ctx, from)
	if err != nil || len(vals) == 0 {
		return
	}
	raw := make(map[string]json.RawMessage, len(vals))
	for k, v := range vals {
		b, err := json.Marshal(v)
		if err != nil {
			continue
		}
		raw[k] = b
	}
	if len(raw) == 0 {
		return
	}
	if err := s.store.SetDocumentFields(ctx, to, raw); err != nil {
		s.log.Warn("copy fields to split part", "document", to, "err", err)
	}
}

// Arrange rewrites pages and optionally splits the result in one step, so a
// review-queue edit does not race the reprocess job. edits is the new page
// order (source pages, with rotation); pages left out are deleted. An empty
// edits list leaves the file unchanged. splitAt lists 1-based start pages of
// the edited document (page 1 is implied).
func (s *Service) Arrange(ctx context.Context, id string, edits []pdfops.PageEdit, splitAt []int, userID *string) ([]*store.Document, error) {
	if len(edits) == 0 {
		if !hasSplit(splitAt) {
			return nil, fmt.Errorf("%w: nothing to change", ErrInvalid)
		}
		return s.Split(ctx, id, splitAt, userID)
	}
	d, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	dir, done, err := s.workDir()
	if err != nil {
		return nil, err
	}
	defer done()
	in, err := s.workingPDF(ctx, d, dir, "in.pdf")
	if err != nil {
		return nil, err
	}
	edited := filepath.Join(dir, "edited.pdf")
	if err := pdfops.Edit(ctx, in, edited, edits); err != nil {
		return nil, wrapPDF(err)
	}
	if !hasSplit(splitAt) {
		if _, err := s.commitVersion(ctx, d, edited, "pages edited", userID); err != nil {
			return nil, err
		}
		got, err := s.store.GetDocument(ctx, id)
		if err != nil {
			return nil, err
		}
		return []*store.Document{got}, nil
	}
	return s.splitPrepared(ctx, d, edited, dir, splitAt, "edited pages and split into %d documents", userID)
}

func hasSplit(starts []int) bool {
	for _, n := range starts {
		if n > 1 {
			return true
		}
	}
	return false
}

// splitPrepared cuts path (already a PDF in dir) and commits the pieces.
// reasonFmt is a fmt string taking the number of parts.
func (s *Service) splitPrepared(ctx context.Context, d *store.Document, path, dir string, starts []int, reasonFmt string, userID *string) ([]*store.Document, error) {
	n, err := pdfops.PageCount(ctx, path)
	if err != nil {
		return nil, wrapPDF(err)
	}
	ranges, err := pdfops.SplitRanges(n, starts)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if len(ranges) < 2 {
		return nil, fmt.Errorf("%w: choose at least one split point", ErrInvalid)
	}
	parts, err := pdfops.Split(ctx, path, filepath.Join(dir, "parts"), starts)
	if err != nil {
		return nil, wrapPDF(err)
	}
	out := []*store.Document{}
	for i, part := range parts[1:] {
		title := fmt.Sprintf("%s (%d)", d.Title, i+2)
		nd, err := s.createFrom(ctx, d, part, title, userID)
		if err != nil {
			return out, err
		}
		out = append(out, nd)
	}
	reason := fmt.Sprintf(reasonFmt, len(parts))
	if _, err := s.commitVersion(ctx, d, parts[0], reason, userID); err != nil {
		return out, err
	}
	first, err := s.store.GetDocument(ctx, d.ID)
	if err != nil {
		return out, err
	}
	return append([]*store.Document{first}, out...), nil
}

// Extract copies the given pages into a new document. With remove set,
// the pages are also removed from the source (as a new version).
func (s *Service) Extract(ctx context.Context, id string, pages []int, remove bool, title string, userID *string) (*store.Document, error) {
	d, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("%w: choose at least one page", ErrInvalid)
	}
	dir, done, err := s.workDir()
	if err != nil {
		return nil, err
	}
	defer done()
	in, err := s.workingPDF(ctx, d, dir, "in.pdf")
	if err != nil {
		return nil, err
	}
	n, err := pdfops.PageCount(ctx, in)
	if err != nil {
		return nil, wrapPDF(err)
	}
	if remove && len(pages) >= n {
		return nil, fmt.Errorf("%w: cannot move every page out of a document", ErrInvalid)
	}
	out := filepath.Join(dir, "extract.pdf")
	if err := pdfops.Extract(ctx, in, out, pages); err != nil {
		return nil, wrapPDF(err)
	}
	if strings.TrimSpace(title) == "" {
		title = d.Title + " (extract)"
	}
	nd, err := s.createFrom(ctx, d, out, title, userID)
	if err != nil {
		return nil, err
	}
	if remove {
		rest := filepath.Join(dir, "rest.pdf")
		if err := pdfops.Delete(ctx, in, rest, pages); err != nil {
			return nd, wrapPDF(err)
		}
		if _, err := s.commitVersion(ctx, d, rest, fmt.Sprintf("moved %d page(s) to a new document", len(pages)), userID); err != nil {
			return nd, err
		}
	}
	return nd, nil
}

// Merge appends the documents (in order) into the first one, which gets a
// new version; the others are moved to the trash.
func (s *Service) Merge(ctx context.Context, ids []string, userID *string) (*store.Document, error) {
	if len(ids) < 2 {
		return nil, fmt.Errorf("%w: choose at least two documents", ErrInvalid)
	}
	seen := map[string]bool{}
	docs := make([]*store.Document, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			return nil, fmt.Errorf("%w: a document is listed twice", ErrInvalid)
		}
		seen[id] = true
		d, err := s.load(ctx, id)
		if err != nil {
			return nil, err
		}
		docs = append(docs, d)
	}
	dir, done, err := s.workDir()
	if err != nil {
		return nil, err
	}
	defer done()
	ins := make([]string, len(docs))
	for i, d := range docs {
		if ins[i], err = s.workingPDF(ctx, d, dir, fmt.Sprintf("in-%d.pdf", i)); err != nil {
			return nil, fmt.Errorf("%s: %w", d.Title, err)
		}
	}
	out := filepath.Join(dir, "merged.pdf")
	if err := pdfops.Merge(ctx, out, ins...); err != nil {
		return nil, wrapPDF(err)
	}
	return s.finishCombine(ctx, docs, out, fmt.Sprintf("merged %d documents", len(docs)), userID)
}

// Collate interleaves a scan of front sides with a scan of back sides
// (scanned in reverse order, as produced by single-sided feeders) into the
// front document.
func (s *Service) Collate(ctx context.Context, frontID, backID string, userID *string) (*store.Document, error) {
	if frontID == backID {
		return nil, fmt.Errorf("%w: choose two different documents", ErrInvalid)
	}
	front, err := s.load(ctx, frontID)
	if err != nil {
		return nil, err
	}
	back, err := s.load(ctx, backID)
	if err != nil {
		return nil, err
	}
	dir, done, err := s.workDir()
	if err != nil {
		return nil, err
	}
	defer done()
	f, err := s.workingPDF(ctx, front, dir, "front.pdf")
	if err != nil {
		return nil, err
	}
	b, err := s.workingPDF(ctx, back, dir, "back.pdf")
	if err != nil {
		return nil, err
	}
	out := filepath.Join(dir, "collated.pdf")
	if err := pdfops.Collate(ctx, f, b, out); err != nil {
		return nil, wrapPDF(err)
	}
	return s.finishCombine(ctx, []*store.Document{front, back}, out, "collated duplex scan", userID)
}

func (s *Service) finishCombine(ctx context.Context, docs []*store.Document, out, reason string, userID *string) (*store.Document, error) {
	first := docs[0]
	if _, err := s.commitVersion(ctx, first, out, reason, userID); err != nil {
		return nil, err
	}
	for _, d := range docs[1:] {
		if err := s.store.TrashDocument(ctx, d.ID); err != nil {
			s.log.Warn("trash merged document", "document", d.ID, "err", err)
			continue
		}
		_ = s.store.Audit(ctx, userID, "document.merged", "document", d.ID, map[string]any{"into": first.ID})
		s.broker.Document("deleted", d.ID)
	}
	return s.store.GetDocument(ctx, first.ID)
}

// Restore makes an older version current again by recording it as a new
// version, so the restore itself can be undone.
func (s *Service) Restore(ctx context.Context, id string, version int, userID *string) (*store.Document, error) {
	d, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	v, err := s.store.GetVersion(ctx, id, version)
	if err != nil {
		return nil, err
	}
	if v.Version == d.CurrentVersion {
		return d, nil
	}
	if _, err := s.store.AddVersion(ctx, d, v.FileKey, v.MimeType, v.Size, v.PageCount, fmt.Sprintf("restored version %d", v.Version), userID); err != nil {
		return nil, err
	}
	_ = s.store.LogProcessing(ctx, id, nil, "info", "version", fmt.Sprintf("restored version %d", v.Version))
	_ = s.store.Audit(ctx, userID, "document.version.restore", "document", id, map[string]any{"version": v.Version})
	if err := s.reprocess(ctx, id); err != nil {
		return nil, err
	}
	return s.store.GetDocument(ctx, id)
}

// PurgeFiles deletes stored files that belonged only to a purged document
// (versions and page thumbnails). keys must be collected before the
// document row is deleted.
func (s *Service) PurgeFiles(ctx context.Context, keys []string) {
	for _, k := range keys {
		n, err := s.store.CountKeyRefs(ctx, k)
		if err != nil || n > 0 {
			continue
		}
		if err := s.storage.Delete(ctx, k); err != nil && !errors.Is(err, storage.ErrNotFound) {
			s.log.Warn("delete stored file", "key", k, "err", err)
		}
	}
}
