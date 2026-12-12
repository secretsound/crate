package store

import (
	"context"
	"time"

	"github.com/crate-docs/crate/internal/access"
)

// Version is one stored revision of a document's file. Version 1 is always
// the original upload; page edits, splits and merges add versions. Files of
// older versions are kept, so every edit can be undone.
type Version struct {
	ID         string    `json:"id"`
	DocumentID string    `json:"documentId"`
	Version    int       `json:"version"`
	MimeType   string    `json:"mimeType"`
	Size       int64     `json:"size"`
	PageCount  *int      `json:"pageCount"`
	Reason     string    `json:"reason"`
	CreatedBy  *string   `json:"createdBy"`
	CreatedAt  time.Time `json:"createdAt"`
	Current    bool      `json:"current"`
	FileKey    string    `json:"-"`
}

const versionCols = `v.id, v.document_id, v.version, v.file_key, v.mime_type, v.size, v.page_count, v.reason, v.created_by, v.created_at`

func scanVersion(row scanner) (*Version, error) {
	var v Version
	var pc *int64
	var ct nullTime
	if err := row.Scan(&v.ID, &v.DocumentID, &v.Version, &v.FileKey, &v.MimeType, &v.Size, &pc, &v.Reason, &v.CreatedBy, &ct); err != nil {
		return nil, mapErr(err)
	}
	if pc != nil {
		n := int(*pc)
		v.PageCount = &n
	}
	v.CreatedAt = ct.Time
	return &v, nil
}

// EnsureOriginalVersion records version 1 (the original upload) if the
// document has no versions yet. It reports whether it created the row,
// which also tells callers this is the document's first processing run.
func (s *Store) EnsureOriginalVersion(ctx context.Context, d *Document) (bool, error) {
	var n int
	if err := s.r.queryRow(ctx, `SELECT COUNT(*) FROM document_versions WHERE document_id = ?`, d.ID).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	_, err := s.r.exec(ctx, `INSERT INTO document_versions (id, document_id, version, file_key, mime_type, size, page_count, reason, created_by, created_at)
		VALUES (?, ?, 1, ?, ?, ?, ?, 'original', ?, ?)`, NewID(), d.ID, d.OriginalKey, d.MimeType, d.Size, d.PageCount, d.OwnerID, s.ts(d.CreatedAt))
	if err != nil {
		if e := mapErr(err); e != nil && isConflict(e) {
			return false, nil
		}
		return false, mapErr(err)
	}
	return true, nil
}

func isConflict(err error) bool {
	for e := err; e != nil; {
		if e == ErrConflict {
			return true
		}
		u, ok := e.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		e = u.Unwrap()
	}
	return false
}

// AddVersion records a new file revision and makes it current. The caller
// is expected to reprocess the document afterwards.
func (s *Store) AddVersion(ctx context.Context, d *Document, fileKey, mimeType string, size int64, pageCount *int, reason string, userID *string) (*Version, error) {
	if _, err := s.EnsureOriginalVersion(ctx, d); err != nil {
		return nil, err
	}
	var v *Version
	err := s.tx(ctx, func(r runner) error {
		var next int
		if err := r.queryRow(ctx, `SELECT COALESCE(MAX(version), 0) + 1 FROM document_versions WHERE document_id = ?`, d.ID).Scan(&next); err != nil {
			return err
		}
		id := NewID()
		if _, err := r.exec(ctx, `INSERT INTO document_versions (id, document_id, version, file_key, mime_type, size, page_count, reason, created_by, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, d.ID, next, fileKey, mimeType, size, pageCount, reason, userID, tsFor(r.d, now())); err != nil {
			return mapErr(err)
		}
		// Keep the text of the version being replaced for "Compare with previous".
		if _, err := r.exec(ctx, `INSERT INTO document_version_texts (document_id, version, content)
			SELECT id, current_version, content FROM documents WHERE id = ? ON CONFLICT (document_id, version) DO NOTHING`, d.ID); err != nil {
			return err
		}
		var vk *string
		if fileKey != d.OriginalKey {
			vk = &fileKey
		}
		if _, err := r.exec(ctx, `UPDATE documents SET version_key = ?, current_version = ?, page_count = ?, updated_at = ? WHERE id = ?`,
			vk, next, pageCount, tsFor(r.d, now()), d.ID); err != nil {
			return err
		}
		var err error
		v, err = scanVersion(r.queryRow(ctx, `SELECT `+versionCols+` FROM document_versions v WHERE v.id = ?`, id))
		return err
	})
	return v, err
}

// ListVersions returns all versions of a document, newest first.
func (s *Store) ListVersions(ctx context.Context, docID string) ([]*Version, error) {
	var cur int
	if err := s.r.queryRow(ctx, `SELECT current_version FROM documents WHERE id = ?`, docID).Scan(&cur); err != nil {
		return nil, mapErr(err)
	}
	rows, err := s.r.query(ctx, `SELECT `+versionCols+` FROM document_versions v WHERE v.document_id = ? ORDER BY v.version DESC`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Version{}
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		v.Current = v.Version == cur
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) GetVersion(ctx context.Context, docID string, version int) (*Version, error) {
	return scanVersion(s.r.queryRow(ctx, `SELECT `+versionCols+` FROM document_versions v WHERE v.document_id = ? AND v.version = ?`, docID, version))
}

// DocumentFileKeys returns storage keys owned by a document beyond the
// original/archive/thumbnail: version files and page thumbnails.
func (s *Store) DocumentFileKeys(ctx context.Context, docID string) ([]string, error) {
	rows, err := s.r.query(ctx, `SELECT file_key FROM document_versions WHERE document_id = ?
		UNION SELECT thumbnail_key FROM pages WHERE document_id = ? AND thumbnail_key IS NOT NULL`, docID, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// --- pages ---

// Page is one page of a document's current version.
type Page struct {
	Number       int      `json:"number"`
	Width        *float64 `json:"width"`
	Height       *float64 `json:"height"`
	Rotation     int      `json:"rotation"`
	Blank        bool     `json:"blank"`
	TextLength   int      `json:"textLength"`
	HasThumbnail bool     `json:"hasThumbnail"`
	Content      string   `json:"content,omitempty"`
	ThumbnailKey *string  `json:"-"`
}

// ReplacePages stores the page list of a document, replacing any previous.
func (s *Store) ReplacePages(ctx context.Context, docID string, pages []Page) error {
	return s.tx(ctx, func(r runner) error {
		if _, err := r.exec(ctx, `DELETE FROM pages WHERE document_id = ?`, docID); err != nil {
			return err
		}
		for _, p := range pages {
			if _, err := r.exec(ctx, `INSERT INTO pages (document_id, page_number, content, width, height, rotation, thumbnail_key, blank)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, docID, p.Number, p.Content, p.Width, p.Height, p.Rotation, p.ThumbnailKey, p.Blank); err != nil {
				return mapErr(err)
			}
		}
		return nil
	})
}

// ListPages returns a document's pages; withText includes page text.
func (s *Store) ListPages(ctx context.Context, docID string, withText bool) ([]Page, error) {
	rows, err := s.r.query(ctx, `SELECT page_number, content, width, height, rotation, thumbnail_key, blank FROM pages
		WHERE document_id = ? ORDER BY page_number`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Page{}
	for rows.Next() {
		var p Page
		if err := rows.Scan(&p.Number, &p.Content, &p.Width, &p.Height, &p.Rotation, &p.ThumbnailKey, &p.Blank); err != nil {
			return nil, err
		}
		p.TextLength = len(p.Content)
		p.HasThumbnail = p.ThumbnailKey != nil
		if !withText {
			p.Content = ""
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetPage returns one page.
func (s *Store) GetPage(ctx context.Context, docID string, n int) (*Page, error) {
	var p Page
	err := s.r.queryRow(ctx, `SELECT page_number, content, width, height, rotation, thumbnail_key, blank FROM pages
		WHERE document_id = ? AND page_number = ?`, docID, n).Scan(&p.Number, &p.Content, &p.Width, &p.Height, &p.Rotation, &p.ThumbnailKey, &p.Blank)
	if err != nil {
		return nil, mapErr(err)
	}
	p.TextLength = len(p.Content)
	p.HasThumbnail = p.ThumbnailKey != nil
	return &p, nil
}

// --- duplicate detection ---

// Fingerprint holds similarity hashes of a document.
type Fingerprint struct {
	DocumentID string
	DHash      *uint64
	SimHash    *uint64
	TextLen    int
}

func u64ptr(p *int64) *uint64 {
	if p == nil {
		return nil
	}
	v := uint64(*p)
	return &v
}

func i64ptr(p *uint64) *int64 {
	if p == nil {
		return nil
	}
	v := int64(*p)
	return &v
}

// SaveFingerprint stores a document's similarity hashes.
func (s *Store) SaveFingerprint(ctx context.Context, f Fingerprint) error {
	_, err := s.r.exec(ctx, `INSERT INTO document_fingerprints (document_id, dhash, simhash, text_len, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (document_id) DO UPDATE SET dhash = EXCLUDED.dhash, simhash = EXCLUDED.simhash, text_len = EXCLUDED.text_len,
			updated_at = EXCLUDED.updated_at`, f.DocumentID, i64ptr(f.DHash), i64ptr(f.SimHash), f.TextLen, s.ts(now()))
	return mapErr(err)
}

// ListFingerprints returns fingerprints of live documents except exclude.
func (s *Store) ListFingerprints(ctx context.Context, exclude string) ([]Fingerprint, error) {
	vis := access.FromContext(ctx).DocView("d")
	rows, err := s.r.query(ctx, `SELECT f.document_id, f.dhash, f.simhash, f.text_len FROM document_fingerprints f
		JOIN documents d ON d.id = f.document_id WHERE d.deleted_at IS NULL AND `+vis.SQL+` AND f.document_id <> ?
		AND NOT EXISTS (SELECT 1 FROM duplicate_ignores i WHERE (i.document_id = ? AND i.other_id = f.document_id)
			OR (i.other_id = ? AND i.document_id = f.document_id))`, append(vis.Args, exclude, exclude, exclude)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Fingerprint
	for rows.Next() {
		var f Fingerprint
		var dh, sh *int64
		if err := rows.Scan(&f.DocumentID, &dh, &sh, &f.TextLen); err != nil {
			return nil, err
		}
		f.DHash, f.SimHash = u64ptr(dh), u64ptr(sh)
		out = append(out, f)
	}
	return out, rows.Err()
}

// SetPossibleDuplicate flags (or clears, with nil) a document as a likely
// duplicate of another.
func (s *Store) SetPossibleDuplicate(ctx context.Context, docID string, of *string) error {
	_, err := s.r.exec(ctx, `UPDATE documents SET possible_duplicate_of = ? WHERE id = ?`, of, docID)
	return err
}

// IgnoreDuplicate records that two documents are not duplicates, clearing
// the flag on both and preventing it from coming back on reprocessing.
func (s *Store) IgnoreDuplicate(ctx context.Context, a, b string) error {
	return s.tx(ctx, func(r runner) error {
		if _, err := r.exec(ctx, `INSERT INTO duplicate_ignores (document_id, other_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, a, b); err != nil {
			return mapErr(err)
		}
		_, err := r.exec(ctx, `UPDATE documents SET possible_duplicate_of = NULL WHERE (id = ? AND possible_duplicate_of = ?) OR (id = ? AND possible_duplicate_of = ?)`, a, b, b, a)
		return err
	})
}

// --- processing log ---

// LogEntry is one line of a document's processing history.
type LogEntry struct {
	ID        string    `json:"id"`
	JobID     *string   `json:"jobId"`
	Level     string    `json:"level"`
	Stage     string    `json:"stage"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"createdAt"`
}

// LogProcessing appends to a document's processing log. Errors are ignored
// by callers; the log is informational.
func (s *Store) LogProcessing(ctx context.Context, docID string, jobID *string, level, stage, msg string) error {
	if len(msg) > 2000 {
		msg = msg[:2000] + "…"
	}
	_, err := s.r.exec(ctx, `INSERT INTO processing_log (id, document_id, job_id, level, stage, message, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		NewID(), docID, jobID, level, stage, msg, s.ts(now()))
	return err
}

// ListProcessingLog returns the newest entries of a document's log, oldest
// first.
func (s *Store) ListProcessingLog(ctx context.Context, docID string, limit int) ([]LogEntry, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.r.query(ctx, `SELECT id, job_id, level, stage, message, created_at FROM (
		SELECT * FROM processing_log WHERE document_id = ? ORDER BY created_at DESC, id DESC LIMIT ?) x ORDER BY created_at, id`, docID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LogEntry{}
	for rows.Next() {
		var e LogEntry
		var ct nullTime
		if err := rows.Scan(&e.ID, &e.JobID, &e.Level, &e.Stage, &e.Message, &ct); err != nil {
			return nil, err
		}
		e.CreatedAt = ct.Time
		out = append(out, e)
	}
	return out, rows.Err()
}

// PurgeProcessingLog deletes a document's log (on permanent deletion).
func (s *Store) PurgeProcessingLog(ctx context.Context, docID string) error {
	_, err := s.r.exec(ctx, `DELETE FROM processing_log WHERE document_id = ?`, docID)
	return err
}
