// Package ingest accepts new files (uploads, consume folder), stores the
// original content-addressed, creates the document and queues processing.
package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/pipeline"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
)

// Service ingests files.
type Service struct {
	store   *store.Store
	storage storage.Storage
	queue   *jobs.Queue
	broker  *events.Broker
	log     *slog.Logger
	tmpDir  string
}

func New(s *store.Store, st storage.Storage, q *jobs.Queue, b *events.Broker, log *slog.Logger, tmpDir string) *Service {
	return &Service{store: s, storage: st, queue: q, broker: b, log: log, tmpDir: tmpDir}
}

// Spooled is a file staged on local disk with its hash and type known.
type Spooled struct {
	Path     string
	Filename string
	Size     int64
	SHA256   string
	MimeType string
}

// Cleanup removes the staged file if it still exists.
func (s *Spooled) Cleanup() { _ = os.Remove(s.Path) }

// Spool copies r to a temp file while hashing it and sniffing its type.
func (s *Service) Spool(r io.Reader, filename string) (*Spooled, error) {
	if err := os.MkdirAll(s.tmpDir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(s.tmpDir, "upload-*")
	if err != nil {
		return nil, err
	}
	sp := &Spooled{Path: f.Name(), Filename: cleanFilename(filename)}
	h := sha256.New()
	head := &headBuffer{max: 512}
	n, err := io.Copy(io.MultiWriter(f, h, head), r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		sp.Cleanup()
		return nil, err
	}
	sp.Size = n
	sp.SHA256 = hex.EncodeToString(h.Sum(nil))
	sp.MimeType = DetectMime(head.buf, sp.Filename)
	return sp, nil
}

type headBuffer struct {
	buf []byte
	max int
}

func (h *headBuffer) Write(p []byte) (int, error) {
	if room := h.max - len(h.buf); room > 0 {
		h.buf = append(h.buf, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

// Options are per-file ingest options.
type Options struct {
	Title    string
	FolderID *string
	OwnerID  *string
	Source   string // upload, consume
}

// ErrEmptyFile is returned for zero-byte files.
var ErrEmptyFile = errors.New("file is empty")

// Ingest stores a spooled file and queues it for processing. If a live
// document with the same checksum exists, it is returned with Duplicate set
// and nothing new is created. The spooled file is always consumed.
func (s *Service) Ingest(ctx context.Context, sp *Spooled, opts Options) (*store.Document, error) {
	defer sp.Cleanup()
	if sp.Size == 0 {
		return nil, ErrEmptyFile
	}
	if existing, err := s.store.FindByChecksum(ctx, sp.SHA256); err == nil {
		existing.Duplicate = true
		return existing, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}

	key := storage.OriginalKey(sp.SHA256)
	if _, err := s.storage.Stat(ctx, key); errors.Is(err, storage.ErrNotFound) {
		if err := s.storage.PutFile(ctx, key, sp.Path); err != nil {
			return nil, fmt.Errorf("store original: %w", err)
		}
	} else if err != nil {
		return nil, err
	}

	title := strings.TrimSpace(opts.Title)
	if title == "" {
		title = TitleFromFilename(sp.Filename)
	}
	doc := &store.Document{
		Title:            title,
		OriginalFilename: sp.Filename,
		MimeType:         sp.MimeType,
		Size:             sp.Size,
		Checksum:         sp.SHA256,
		Status:           store.StatusPending,
		FolderID:         opts.FolderID,
		OriginalKey:      key,
		OwnerID:          opts.OwnerID,
	}
	if err := s.store.CreateDocument(ctx, doc); err != nil {
		return nil, err
	}
	job, err := s.queue.Enqueue(ctx, pipeline.JobType, &doc.ID, pipeline.Payload{DocumentID: doc.ID})
	if err != nil {
		return nil, fmt.Errorf("queue processing: %w", err)
	}
	if err := s.store.Audit(ctx, opts.OwnerID, "document.create", "document", doc.ID, map[string]any{
		"filename": doc.OriginalFilename, "source": opts.Source,
	}); err != nil {
		s.log.Warn("audit log", "err", err)
	}
	s.broker.Document("created", doc.ID)
	s.broker.Job(events.JobEvent{JobID: job.ID, DocumentID: doc.ID, Filename: doc.OriginalFilename, Stage: events.StageQueued})
	s.log.Info("document ingested", "document", doc.ID, "file", doc.OriginalFilename, "mime", doc.MimeType, "source", opts.Source)
	return doc, nil
}

// Purge permanently deletes a trashed document and any stored files no
// other document references.
func (s *Service) Purge(ctx context.Context, id string) error {
	doc, err := s.store.PurgeDocument(ctx, id)
	if err != nil {
		return err
	}
	if err := s.store.Search.Remove(ctx, id); err != nil {
		s.log.Warn("remove from index", "document", id, "err", err)
	}
	keys := []string{doc.OriginalKey}
	for _, k := range []*string{doc.ArchiveKey, doc.ThumbnailKey} {
		if k != nil && *k != "" {
			keys = append(keys, *k)
		}
	}
	for _, k := range keys {
		n, err := s.store.CountKeyRefs(ctx, k)
		if err != nil || n > 0 {
			continue
		}
		if err := s.storage.Delete(ctx, k); err != nil {
			s.log.Warn("delete stored file", "key", k, "err", err)
		}
	}
	s.broker.Document("deleted", id)
	return nil
}

// TitleFromFilename derives a readable default title.
func TitleFromFilename(name string) string {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	base = strings.TrimSpace(strings.NewReplacer("_", " ").Replace(base))
	if base == "" {
		return "Untitled"
	}
	return base
}

func cleanFilename(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == "/" {
		return "upload"
	}
	if len(name) > 255 {
		ext := filepath.Ext(name)
		if len(ext) > 32 {
			ext = ""
		}
		name = name[:255-len(ext)] + ext
	}
	return name
}

var extraTypes = map[string]string{
	".md":   "text/markdown",
	".txt":  "text/plain",
	".csv":  "text/csv",
	".tif":  "image/tiff",
	".tiff": "image/tiff",
	".heic": "image/heic",
	".heif": "image/heif",
	".eml":  "message/rfc822",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".odt":  "application/vnd.oasis.opendocument.text",
	".ods":  "application/vnd.oasis.opendocument.spreadsheet",
}

// DetectMime combines content sniffing with the file extension. Sniffing
// wins, except where it is too generic to be useful.
func DetectMime(head []byte, filename string) string {
	sniffed := stripParams(http.DetectContentType(head))
	ext := strings.ToLower(filepath.Ext(filename))
	byExt := extraTypes[ext]
	if byExt == "" && ext != "" {
		byExt = stripParams(mime.TypeByExtension(ext))
	}
	if byExt == "" {
		return sniffed
	}
	switch sniffed {
	case "application/octet-stream", "text/plain", "application/zip", "text/xml", "application/xml":
		return byExt
	}
	return sniffed
}

func stripParams(t string) string {
	if i := strings.IndexByte(t, ';'); i >= 0 {
		t = t[:i]
	}
	return strings.TrimSpace(t)
}
