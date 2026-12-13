// Package sidecar keeps a human-readable copy of every document's metadata
// on disk so the archive is never locked in to Crate's database.
//
// For each live document one file is written:
//
//	<dataDir>/export-mirror/<folder path>/<original filename>.crate.json
//
// Documents without a folder go under "_unfiled". The tree only contains
// these small JSON files (never a copy of the documents), so it costs almost
// no disk space; the original files stay in originals/ named by their
// SHA-256, which every sidecar records. Files are rewritten after a
// debounce whenever a document changes and a full reconcile runs daily; an
// administrator can also rebuild everything on demand.
package sidecar

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/gate"
	"github.com/crate-docs/crate/internal/store"
)

// DirName is the directory under the data dir holding the mirror.
const DirName = "export-mirror"

// Suffix is appended to the original file name.
const Suffix = ".crate.json"

// Version is the sidecar schema version.
const Version = 1

// Sidecar is the JSON document written next to each document.
type Sidecar struct {
	SchemaVersion    int               `json:"crateSidecarVersion"`
	ID               string            `json:"id"`
	Title            string            `json:"title"`
	OriginalFilename string            `json:"originalFilename"`
	MimeType         string            `json:"mimeType"`
	Size             int64             `json:"size"`
	Pages            *int              `json:"pages,omitempty"`
	SHA256           string            `json:"sha256"`
	DocumentDate     *string           `json:"documentDate"`
	CreatedAt        time.Time         `json:"createdAt"`
	UpdatedAt        time.Time         `json:"updatedAt"`
	Folder           string            `json:"folder"`
	Tags             []string          `json:"tags"`
	From             string            `json:"from"`
	To               string            `json:"to"`
	Kind             string            `json:"kind"`
	Entities         []Entity          `json:"entities"`
	ASN              *int64            `json:"asn"`
	Fields           map[string]Field  `json:"customFields"`
	Notes            string            `json:"notes"`
	Source           Source            `json:"source"`
	CurrentVersion   int               `json:"currentVersion"`
	Files            map[string]string `json:"files"`
}

// Entity is a person, pet, vehicle ... the document is about.
type Entity struct {
	Name         string `json:"name"`
	Type         string `json:"type"`
	Relationship string `json:"relationship,omitempty"`
}

// Field is one custom field value.
type Field struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Value any    `json:"value"`
}

// Source says how the document arrived.
type Source struct {
	Type   string `json:"type"`
	Detail string `json:"detail,omitempty"`
}

// Lookups resolve IDs to names; load them once per batch.
type Lookups struct {
	Tags           map[string]string
	Folders        map[string]string
	Correspondents map[string]string
	Kinds          map[string]string
	People         map[string]*store.Person
	Fields         map[string]*store.FieldDefinition // by key
}

// LoadLookups reads all reference data.
func LoadLookups(ctx context.Context, st *store.Store) (*Lookups, error) {
	l := &Lookups{
		Tags: map[string]string{}, Folders: map[string]string{}, Correspondents: map[string]string{},
		Kinds: map[string]string{}, People: map[string]*store.Person{}, Fields: map[string]*store.FieldDefinition{},
	}
	tags, err := st.ListTags(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[string]*store.Tag{}
	for _, t := range tags {
		byID[t.ID] = t
	}
	for _, t := range tags {
		name, seen := t.Name, 0
		for p := t.ParentID; p != nil && seen < 16; seen++ {
			parent, ok := byID[*p]
			if !ok {
				break
			}
			name = parent.Name + "/" + name
			p = parent.ParentID
		}
		l.Tags[t.ID] = name
	}
	folders, err := st.ListFolders(ctx)
	if err != nil {
		return nil, err
	}
	for _, f := range folders {
		l.Folders[f.ID] = strings.TrimPrefix(f.Path, "/")
	}
	for table, dst := range map[string]map[string]string{store.Correspondents: l.Correspondents, store.DocumentTypes: l.Kinds} {
		ents, err := st.ListEntities(ctx, table)
		if err != nil {
			return nil, err
		}
		for _, e := range ents {
			dst[e.ID] = e.Name
		}
	}
	people, err := st.ListPeople(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range people {
		l.People[p.ID] = p
	}
	defs, err := st.ListFieldDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range defs {
		l.Fields[d.Key] = d
	}
	return l, nil
}

// Build assembles the sidecar content for d.
func Build(d *store.Document, fields map[string]any, l *Lookups) Sidecar {
	sc := Sidecar{
		SchemaVersion: Version, ID: d.ID, Title: d.Title, OriginalFilename: d.OriginalFilename, MimeType: d.MimeType,
		Size: d.Size, Pages: d.PageCount, SHA256: d.Checksum, DocumentDate: d.DocumentDate,
		CreatedAt: d.CreatedAt.UTC(), UpdatedAt: d.UpdatedAt.UTC(), ASN: d.ASN, Notes: d.Notes,
		Source: Source{Type: d.Source, Detail: d.SourceDetail}, CurrentVersion: d.CurrentVersion,
		Tags: []string{}, Entities: []Entity{}, Fields: map[string]Field{},
		Files: map[string]string{"original": d.OriginalKey},
	}
	if d.HasArchive && d.ArchiveKey != nil {
		sc.Files["archive"] = *d.ArchiveKey
	}
	if d.FolderID != nil {
		sc.Folder = l.Folders[*d.FolderID]
	}
	for _, id := range d.TagIDs {
		if n, ok := l.Tags[id]; ok {
			sc.Tags = append(sc.Tags, n)
		}
	}
	slices.Sort(sc.Tags)
	if d.CorrespondentID != nil {
		sc.From = l.Correspondents[*d.CorrespondentID]
	}
	if d.ToEntityID != nil {
		if p := l.People[*d.ToEntityID]; p != nil {
			sc.To = p.Name
		}
	} else if d.ToCorrespondentID != nil {
		sc.To = l.Correspondents[*d.ToCorrespondentID]
	}
	if d.DocumentTypeID != nil {
		sc.Kind = l.Kinds[*d.DocumentTypeID]
	}
	seen := map[string]bool{}
	for _, id := range append(slices.Clone(d.PersonIDs), d.EntityIDs...) {
		p, ok := l.People[id]
		if !ok || seen[id] {
			continue
		}
		seen[id] = true
		sc.Entities = append(sc.Entities, Entity{Name: p.Name, Type: p.Type, Relationship: p.Relationship})
	}
	slices.SortFunc(sc.Entities, func(a, b Entity) int { return strings.Compare(a.Name, b.Name) })
	for key, v := range fields {
		def := l.Fields[key]
		f := Field{Name: key, Type: "text", Value: v}
		if def != nil {
			f.Name, f.Type = def.Name, string(def.Type)
		}
		sc.Fields[key] = f
	}
	return sc
}

// Marshal renders the canonical file content (stable for unchanged metadata).
func Marshal(sc Sidecar) ([]byte, error) {
	b, err := json.MarshalIndent(sc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// Dir and File name rules ----------------------------------------------------

// SafeSegment makes s usable as one path element on any common filesystem.
func SafeSegment(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 0x20 || r == 0x7f:
		case strings.ContainsRune(`/\:*?"<>|`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	out = strings.TrimRight(out, ". ")
	if strings.HasPrefix(out, ".") {
		out = "_" + out[1:]
	}
	for len(out) > 120 {
		_, n := utf8.DecodeLastRuneInString(out)
		out = out[:len(out)-n]
	}
	if out == "" {
		out = "_"
	}
	return out
}

// RelPath returns the path of the sidecar relative to the mirror root.
// withID adds a short document ID to disambiguate same-named files.
func RelPath(folder, filename, docID string, withID bool) string {
	var segs []string
	if folder == "" {
		segs = []string{"_unfiled"}
	} else {
		for _, p := range strings.Split(folder, "/") {
			if p != "" {
				segs = append(segs, SafeSegment(p))
			}
		}
	}
	name := SafeSegment(path.Base(strings.ReplaceAll(filename, "\\", "/")))
	if withID {
		id := docID
		if len(id) > 8 {
			id = id[len(id)-8:]
		}
		name += "." + id
	}
	return path.Join(append(segs, name+Suffix)...)
}

// Service -------------------------------------------------------------------

// Options configure a Service.
type Options struct {
	Store   *store.Store
	DataDir string
	Enabled func() bool
	Gate    *gate.Gate
	Log     *slog.Logger
	// Debounce is how long a document must be quiet before it is rewritten.
	Debounce time.Duration
}

// Service writes and maintains the mirror.
type Service struct {
	o    Options
	root string

	mu      sync.Mutex
	pending map[string]time.Time
	wake    chan struct{}
	opMu    sync.Mutex // serializes writers (batch, rebuild)
}

// New creates a Service. Nothing is written until Run or Rebuild.
func New(o Options) *Service {
	if o.Debounce <= 0 {
		o.Debounce = 3 * time.Second
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Enabled == nil {
		o.Enabled = func() bool { return true }
	}
	return &Service{o: o, root: filepath.Join(o.DataDir, DirName), pending: map[string]time.Time{}, wake: make(chan struct{}, 1)}
}

// Root returns the mirror directory.
func (s *Service) Root() string { return s.root }

// OnDomain is the events hook: it schedules affected documents.
func (s *Service) OnDomain(ev events.DomainEvent) {
	switch ev.Type {
	case events.DocumentAdded, events.DocumentProcessed, events.DocumentUpdated, events.FieldChanged, events.ProcessingFailed:
		if ev.DocumentID != "" {
			s.Touch(ev.DocumentID)
		}
	}
}

// Touch schedules a document for (re)writing after the debounce.
func (s *Service) Touch(id string) {
	if !s.o.Enabled() {
		return
	}
	s.mu.Lock()
	s.pending[id] = time.Now()
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run processes debounced changes and reconciles daily until ctx ends.
func (s *Service) Run(ctx context.Context) {
	reconcile := time.NewTimer(2 * time.Minute)
	defer reconcile.Stop()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-tick.C:
		case <-reconcile.C:
			if s.o.Enabled() {
				if _, err := s.Rebuild(ctx); err != nil && ctx.Err() == nil {
					s.o.Log.Warn("sidecars: reconcile failed", "err", err)
				}
			}
			reconcile.Reset(24 * time.Hour)
			continue
		}
		s.flush(ctx)
	}
}

func (s *Service) flush(ctx context.Context) {
	s.mu.Lock()
	var due []string
	for id, t := range s.pending {
		if time.Since(t) >= s.o.Debounce {
			due = append(due, id)
			delete(s.pending, id)
		}
	}
	s.mu.Unlock()
	if len(due) == 0 || !s.o.Enabled() {
		return
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	l, err := LoadLookups(ctx, s.o.Store)
	if err != nil {
		s.o.Log.Warn("sidecars: load lookups", "err", err)
		return
	}
	for _, id := range due {
		if _, err := s.syncDoc(ctx, id, l); err != nil {
			s.o.Log.Warn("sidecars: write failed", "document", id, "err", err)
		}
	}
}

// Result summarizes a rebuild.
type Result struct {
	Written   int `json:"written"`
	Unchanged int `json:"unchanged"`
	Removed   int `json:"removed"`
	Failed    int `json:"failed"`
}

// Rebuild brings the whole mirror in line with the database: it writes
// missing or outdated sidecars and removes ones of deleted or trashed
// documents (and of moved or renamed ones).
func (s *Service) Rebuild(ctx context.Context) (Result, error) {
	var res Result
	if s.o.Gate != nil {
		if err := s.o.Gate.Acquire(ctx); err != nil {
			return res, err
		}
		defer s.o.Gate.Release()
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()

	l, err := LoadLookups(ctx, s.o.Store)
	if err != nil {
		return res, err
	}
	rows, err := s.o.Store.Query(ctx, `SELECT id FROM documents WHERE deleted_at IS NULL ORDER BY created_at`)
	if err != nil {
		return res, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return res, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}
	live := make(map[string]bool, len(ids))
	for _, id := range ids {
		live[id] = true
	}

	// Drop sidecars of documents that are gone.
	tracked, err := s.tracked(ctx)
	if err != nil {
		return res, err
	}
	for id, rel := range tracked {
		if live[id] {
			continue
		}
		if err := s.remove(ctx, id, rel); err != nil {
			s.o.Log.Warn("sidecars: remove", "document", id, "err", err)
			res.Failed++
			continue
		}
		res.Removed++
	}

	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		changed, err := s.syncDoc(ctx, id, l)
		switch {
		case err != nil:
			s.o.Log.Warn("sidecars: write failed", "document", id, "err", err)
			res.Failed++
		case changed:
			res.Written++
		default:
			res.Unchanged++
		}
	}
	s.writeReadme()
	s.o.Log.Info("sidecars rebuilt", "written", res.Written, "unchanged", res.Unchanged, "removed", res.Removed, "failed", res.Failed)
	return res, nil
}

func (s *Service) tracked(ctx context.Context) (map[string]string, error) {
	rows, err := s.o.Store.Query(ctx, `SELECT document_id, path FROM sidecar_files`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, p string
		if err := rows.Scan(&id, &p); err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, rows.Err()
}

// syncDoc writes (or removes) the sidecar of one document; it reports whether
// anything on disk changed.
func (s *Service) syncDoc(ctx context.Context, id string, l *Lookups) (bool, error) {
	var oldPath, oldHash string
	err := s.o.Store.QueryRow(ctx, `SELECT path, hash FROM sidecar_files WHERE document_id = ?`, id).Scan(&oldPath, &oldHash)
	hadRecord := err == nil
	if err != nil && store.MapErr(err) != store.ErrNotFound {
		return false, err
	}

	d, err := s.o.Store.GetDocument(ctx, id)
	// Trashed documents and those marked sensitive or secret are not mirrored:
	// the mirror is plain text on disk.
	if errors.Is(err, store.ErrNotFound) || (err == nil && (d.DeletedAt != nil || d.Sensitivity.Protected())) {
		if hadRecord {
			return true, s.remove(ctx, id, oldPath)
		}
		return false, nil
	}
	if err != nil {
		return false, err
	}
	fields, err := s.o.Store.GetDocumentFieldValues(ctx, id)
	if err != nil {
		return false, err
	}
	sc := Build(d, fields, l)
	body, err := Marshal(sc)
	if err != nil {
		return false, err
	}
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])

	rel := RelPath(sc.Folder, d.OriginalFilename, d.ID, false)
	var other string
	if err := s.o.Store.QueryRow(ctx, `SELECT document_id FROM sidecar_files WHERE path = ? AND document_id <> ?`, rel, id).Scan(&other); err == nil {
		rel = RelPath(sc.Folder, d.OriginalFilename, d.ID, true)
	}

	abs := filepath.Join(s.root, filepath.FromSlash(rel))
	if hadRecord && oldPath == rel && oldHash == hash {
		if _, err := os.Stat(abs); err == nil {
			return false, nil
		}
	}
	if err := writeAtomic(abs, body); err != nil {
		return false, err
	}
	if hadRecord && oldPath != rel {
		_ = os.Remove(filepath.Join(s.root, filepath.FromSlash(oldPath)))
		s.pruneDirs(filepath.Dir(filepath.Join(s.root, filepath.FromSlash(oldPath))))
	}
	_, err = s.o.Store.Exec(ctx, `INSERT INTO sidecar_files (document_id, path, hash, written_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (document_id) DO UPDATE SET path = EXCLUDED.path, hash = EXCLUDED.hash, written_at = EXCLUDED.written_at`,
		id, rel, hash, s.o.Store.TS(time.Now()))
	return true, err
}

func (s *Service) remove(ctx context.Context, id, rel string) error {
	abs := filepath.Join(s.root, filepath.FromSlash(rel))
	if err := os.Remove(abs); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	s.pruneDirs(filepath.Dir(abs))
	_, err := s.o.Store.Exec(ctx, `DELETE FROM sidecar_files WHERE document_id = ?`, id)
	return err
}

// pruneDirs removes empty directories up to (not including) the root.
func (s *Service) pruneDirs(dir string) {
	for dir != s.root && strings.HasPrefix(dir, s.root) {
		if err := os.Remove(dir); err != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}

func writeAtomic(abs string, body []byte) error {
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(abs), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), abs)
}

const readme = `Crate metadata mirror
=====================

Every document in Crate has a small JSON file here, named after the original
file with ".crate.json" added, inside the document's folder:

    <folder>/<original filename>.crate.json

Documents without a folder are in "_unfiled". The JSON holds the title, dates,
tags, From/To, kind, entities, custom fields, ASN, notes, source and the
SHA-256 of the original file. The original itself is stored by that hash in
originals/<first two hex digits>/<sha256>, so the archive can be rebuilt
without Crate. Documents marked sensitive or secret, and trashed
documents, are not mirrored. These files are written by Crate and regenerated from its
database; edit documents in Crate, not here.
`

func (s *Service) writeReadme() {
	_ = writeAtomic(filepath.Join(s.root, "README.txt"), []byte(readme))
}

// Stats counts the sidecar files on disk.
func (s *Service) Stats(ctx context.Context) (files int, last *time.Time) {
	var n int
	var t store.NullTime
	if err := s.o.Store.QueryRow(ctx, `SELECT COUNT(*), MAX(written_at) FROM sidecar_files`).Scan(&n, &t); err != nil {
		return 0, nil
	}
	return n, t.Ptr()
}

// String implements fmt.Stringer for logs.
func (r Result) String() string {
	return fmt.Sprintf("%d written, %d unchanged, %d removed, %d failed", r.Written, r.Unchanged, r.Removed, r.Failed)
}
