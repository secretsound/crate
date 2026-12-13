// Package ingest accepts new files (uploads, consume folder), stores the
// original content-addressed, creates the document and queues processing.
package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/crate-docs/crate/internal/access"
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

	mu        sync.Mutex
	expanders map[string]Expander
	preStage  PreStage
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
	Title string
	// DocumentDate is YYYY-MM-DD when the caller already knows it.
	DocumentDate string
	FolderID     *string
	OwnerID      *string
	// Source is upload, consume, email, cloud, webdav, ftp, filerequest or api.
	Source string
	// SourceDetail names the account, rule, sender or request.
	SourceDetail    string
	TagIDs          []string
	CorrespondentID *string
	DocumentTypeID  *string
	Notes           string
	PaymentInfo     json.RawMessage
	// EntityIDs are the entities the document is about.
	EntityIDs []string
	// Location is where the paper copy is kept; SourceURL is the web page a
	// clipped document came from.
	Location  string
	SourceURL string
	// SpaceID puts the document in a space; empty uses the caller's default
	// space (see store.defaultAccess). Sensitivity "" uses the Kind default.
	SpaceID     *string
	Sensitivity access.Sensitivity
	// SkipExpand stores containers such as .eml files as-is.
	SkipExpand bool
	// SkipPreStage queues the pipeline directly, bypassing the pre-stage
	// (barcode detection) for files that were already split.
	SkipPreStage bool
}

// Expander turns a container file (e.g. an .eml) into one or more
// documents. It must consume sp and returns the primary document.
type Expander func(ctx context.Context, sp *Spooled, opts Options) (*store.Document, error)

// RegisterExpander handles files of the given MIME type with fn instead of
// storing them as-is.
func (s *Service) RegisterExpander(mimeType string, fn Expander) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.expanders == nil {
		s.expanders = map[string]Expander{}
	}
	s.expanders[mimeType] = fn
}

// PreStage decides whether a new document should first run through another
// job (e.g. barcode splitting) before the processing pipeline. That job is
// responsible for calling QueueProcessing afterwards.
type PreStage func(doc *store.Document) (jobType string, payload any, ok bool)

// SetPreStage installs fn as the pre-stage.
func (s *Service) SetPreStage(fn PreStage) {
	s.mu.Lock()
	s.preStage = fn
	s.mu.Unlock()
}

// Store returns the underlying store.
func (s *Service) Store() *store.Store { return s.store }

// QueueProcessing enqueues the processing pipeline for a document.
func (s *Service) QueueProcessing(ctx context.Context, doc *store.Document) error {
	job, err := s.queue.Enqueue(ctx, pipeline.JobType, &doc.ID, pipeline.Payload{DocumentID: doc.ID})
	if err != nil {
		return fmt.Errorf("queue processing: %w", err)
	}
	s.broker.Job(events.JobEvent{JobID: job.ID, DocumentID: doc.ID, Filename: doc.OriginalFilename, Stage: events.StageQueued})
	return nil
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
	if !opts.SkipExpand {
		s.mu.Lock()
		expand := s.expanders[sp.MimeType]
		s.mu.Unlock()
		if expand != nil {
			return expand(ctx, sp, opts)
		}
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
	source := opts.Source
	if source == "" {
		source = "upload"
	}
	s.applySourceDefaults(ctx, &opts)
	doc := &store.Document{
		Title:            title,
		OriginalFilename: sp.Filename,
		MimeType:         sp.MimeType,
		Size:             sp.Size,
		Checksum:         sp.SHA256,
		Status:           store.StatusPending,
		FolderID:         opts.FolderID,
		CorrespondentID:  opts.CorrespondentID,
		DocumentTypeID:   opts.DocumentTypeID,
		Notes:            opts.Notes,
		OriginalKey:      key,
		OwnerID:          opts.OwnerID,
		Source:           source,
		SourceDetail:     opts.SourceDetail,
		PaymentInfo:      opts.PaymentInfo,
		Location:         opts.Location,
		SourceURL:        opts.SourceURL,
		SpaceID:          opts.SpaceID,
		Sensitivity:      opts.Sensitivity,
	}
	if d := strings.TrimSpace(opts.DocumentDate); d != "" {
		doc.DocumentDate = &d
	}
	err := s.store.CreateDocument(ctx, doc)
	if errors.Is(err, store.ErrInvalidRef) && (doc.FolderID != nil || doc.CorrespondentID != nil || doc.DocumentTypeID != nil) {
		// A source may point at a folder or correspondent that was deleted
		// since; keep the document rather than failing the import.
		s.log.Warn("ingest target no longer exists; importing unfiled", "file", sp.Filename, "source", source)
		doc.ID, doc.FolderID, doc.CorrespondentID, doc.DocumentTypeID = "", nil, nil, nil
		err = s.store.CreateDocument(ctx, doc)
	}
	if err != nil {
		return nil, err
	}
	if len(opts.TagIDs) > 0 {
		tags := opts.TagIDs
		if err := s.store.UpdateDocument(ctx, doc.ID, store.DocumentPatch{TagIDs: store.Optional[[]string]{Set: true, Value: &tags}}); err != nil {
			s.log.Warn("could not assign tags on ingest", "document", doc.ID, "err", err)
		} else {
			doc.TagIDs = append([]string(nil), tags...)
		}
	}
	if len(opts.EntityIDs) > 0 {
		ents := opts.EntityIDs
		if err := s.store.UpdateDocument(ctx, doc.ID, store.DocumentPatch{Org: store.OrgPatch{PersonIDs: store.Optional[[]string]{Set: true, Value: &ents}}}); err != nil {
			s.log.Warn("could not assign entities on ingest", "document", doc.ID, "err", err)
		} else {
			doc.EntityIDs = append([]string(nil), ents...)
			doc.PersonIDs = doc.EntityIDs
		}
	}
	if s.autoASN(ctx) {
		if n, err := s.store.AssignNextASN(ctx, doc.ID); err != nil {
			s.log.Warn("could not assign archive serial number", "document", doc.ID, "err", err)
		} else {
			doc.ASN = &n
		}
	}
	s.mu.Lock()
	pre := s.preStage
	s.mu.Unlock()
	queued := false
	if pre != nil && !opts.SkipPreStage {
		if jt, pl, ok := pre(doc); ok {
			if _, err := s.queue.Enqueue(ctx, jt, &doc.ID, pl); err != nil {
				return nil, fmt.Errorf("queue %s: %w", jt, err)
			}
			s.broker.Job(events.JobEvent{DocumentID: doc.ID, Filename: doc.OriginalFilename, Stage: events.StageQueued})
			queued = true
		}
	}
	if !queued {
		if err := s.QueueProcessing(ctx, doc); err != nil {
			return nil, err
		}
	}
	if err := s.store.Audit(ctx, opts.OwnerID, "document.create", "document", doc.ID, map[string]any{
		"filename": doc.OriginalFilename, "source": source, "sourceDetail": opts.SourceDetail,
	}); err != nil {
		s.log.Warn("audit log", "err", err)
	}
	s.broker.Document("created", doc.ID)
	s.broker.Emit(events.DomainEvent{
		Type: events.DocumentAdded, DocumentID: doc.ID, Source: source, ActorID: opts.OwnerID,
		Data: map[string]any{"sourceDetail": opts.SourceDetail, "filename": doc.OriginalFilename, "mimeType": doc.MimeType},
	})
	s.log.Info("document ingested", "document", doc.ID, "file", doc.OriginalFilename, "mime", doc.MimeType, "source", source)
	return doc, nil
}

// IngestReader spools r and ingests it.
func (s *Service) IngestReader(ctx context.Context, r io.Reader, filename string, opts Options) (*store.Document, error) {
	sp, err := s.Spool(r, filename)
	if err != nil {
		return nil, err
	}
	return s.Ingest(ctx, sp, opts)
}

// TmpDir is where files are staged.
func (s *Service) TmpDir() string { return s.tmpDir }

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
	".odp":  "application/vnd.oasis.opendocument.presentation",
	".doc":  "application/msword",
	".xls":  "application/vnd.ms-excel",
	".ppt":  "application/vnd.ms-powerpoint",
	".rtf":  "application/rtf",
	".html": "text/html",
	".htm":  "text/html",
	".m4a":  "audio/mp4",
	".mp3":  "audio/mpeg",
	".wav":  "audio/wav",
	".ogg":  "audio/ogg",
	".oga":  "audio/ogg",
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
	case "video/mp4", "audio/mpeg", "audio/wave", "audio/aiff", "application/ogg", "video/webm":
		// Voice memo containers are sniffed as video or under another name.
		if strings.HasPrefix(byExt, "audio/") {
			return byExt
		}
	}
	return sniffed
}

func stripParams(t string) string {
	if i := strings.IndexByte(t, ';'); i >= 0 {
		t = t[:i]
	}
	return strings.TrimSpace(t)
}

// SettingAutoASN is the setting that gives every new document the next free
// archive serial number.
const SettingAutoASN = "autoAssignAsn"

func (s *Service) autoASN(ctx context.Context) bool {
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		return false
	}
	var on bool
	if raw, ok := settings[SettingAutoASN]; ok {
		_ = json.Unmarshal(raw, &on)
	}
	return on
}

// SettingSourceDefaults maps a source ("consume", "webdav", "ftp", ...) to
// the owner and space its documents get when the source does not name its
// own: {"consume": {"ownerId": "...", "spaceId": "..."}}.
const SettingSourceDefaults = "sourceDefaults"

// SourceDefault is one entry of SettingSourceDefaults.
type SourceDefault struct {
	OwnerID string `json:"ownerId,omitempty"`
	SpaceID string `json:"spaceId,omitempty"`
}

// applySourceDefaults fills the owner and space of documents that arrive
// without a signed-in user (consume folder, FTP, WebDAV, scanners, ...).
// Requests with a Viewer in the context (uploads, API) already carry theirs.
func (s *Service) applySourceDefaults(ctx context.Context, opts *Options) {
	if access.FromContext(ctx) != nil || (opts.OwnerID != nil && opts.SpaceID != nil) {
		return
	}
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		return
	}
	raw, ok := settings[SettingSourceDefaults]
	if !ok {
		return
	}
	var m map[string]SourceDefault
	if json.Unmarshal(raw, &m) != nil {
		return
	}
	d, ok := m[opts.Source]
	if !ok {
		return
	}
	if opts.OwnerID == nil && d.OwnerID != "" {
		id := d.OwnerID
		opts.OwnerID = &id
	}
	if opts.SpaceID == nil && d.SpaceID != "" {
		id := d.SpaceID
		opts.SpaceID = &id
	}
}
