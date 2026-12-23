package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/access"
)

const docCols = `d.id, d.title, d.original_filename, d.mime_type, d.size, d.page_count, d.checksum, d.status, d.error,
	d.folder_id, d.correspondent_id, d.document_type_id, d.asn, d.document_date, d.notes,
	d.original_key, d.archive_key, d.thumbnail_key, d.owner_id, d.created_at, d.updated_at, d.deleted_at,
	d.source, d.source_detail, d.payment_info,
	d.needs_review, d.to_correspondent_id, d.possible_duplicate_of, d.version_key, d.current_version,
	d.exclude_from_ai, d.space_id, d.sensitivity, d.to_entity_id`

type scanner interface{ Scan(...any) error }

func scanDocument(ctx context.Context, row scanner, extra ...any) (*Document, error) {
	var (
		d                Document
		pageCount        *int64
		ct, ut, deletedT nullTime
		paymentInfo      *string
		rawExclude       bool
		sens             string
	)
	dest := []any{&d.ID, &d.Title, &d.OriginalFilename, &d.MimeType, &d.Size, &pageCount, &d.Checksum, &d.Status, &d.Error,
		&d.FolderID, &d.CorrespondentID, &d.DocumentTypeID, &d.ASN, &d.DocumentDate, &d.Notes,
		&d.OriginalKey, &d.ArchiveKey, &d.ThumbnailKey, &d.OwnerID, &ct, &ut, &deletedT,
		&d.Source, &d.SourceDetail, &paymentInfo,
		&d.NeedsReview, &d.ToCorrespondentID, &d.PossibleDuplicateOf, &d.VersionKey, &d.CurrentVersion,
		&rawExclude, &d.SpaceID, &sens, &d.ToEntityID}
	dest = append(dest, extra...)
	if err := row.Scan(dest...); err != nil {
		return nil, mapErr(err)
	}
	if paymentInfo != nil && *paymentInfo != "" {
		d.PaymentInfo = json.RawMessage(*paymentInfo)
	}
	if pageCount != nil {
		n := int(*pageCount)
		d.PageCount = &n
	}
	d.CreatedAt, d.UpdatedAt, d.DeletedAt = ct.Time, ut.Time, deletedT.ptr()
	d.HasArchive = d.ArchiveKey != nil && *d.ArchiveKey != ""
	d.Sensitivity, _ = access.ParseSensitivity(sens)
	d.ExcludeFromAI = rawExclude
	d.TagIDs = []string{}
	d.PersonIDs = []string{}
	d.EntityIDs = d.PersonIDs
	return &d, nil
}

// CreateDocument inserts d, filling ID and timestamps when unset.
func (s *Store) CreateDocument(ctx context.Context, d *Document) error {
	if d.ID == "" {
		d.ID = NewID()
	}
	t := now()
	d.CreatedAt, d.UpdatedAt = t, t
	if d.Status == "" {
		d.Status = StatusPending
	}
	if d.TagIDs == nil {
		d.TagIDs = []string{}
	}
	if d.Source == "" {
		d.Source = "upload"
	}
	var paymentInfo *string
	if len(d.PaymentInfo) > 0 {
		p := string(d.PaymentInfo)
		paymentInfo = &p
	}
	if err := s.defaultAccess(ctx, d); err != nil {
		return err
	}
	if d.Sensitivity.Protected() {
		d.ExcludeFromAI = true
	}
	_, err := s.r.exec(ctx, `INSERT INTO documents (id, title, original_filename, mime_type, size, page_count, checksum, status, error,
			folder_id, correspondent_id, document_type_id, asn, document_date, notes, content, original_key, archive_key, thumbnail_key,
			owner_id, created_at, updated_at, source, source_detail, payment_info, source_url, location, paper_status, space_id, sensitivity, exclude_from_ai)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.Title, d.OriginalFilename, d.MimeType, d.Size, d.PageCount, d.Checksum, string(d.Status), d.Error,
		d.FolderID, d.CorrespondentID, d.DocumentTypeID, d.ASN, d.DocumentDate, d.Notes, d.OriginalKey, d.ArchiveKey, d.ThumbnailKey,
		d.OwnerID, s.ts(t), s.ts(t), d.Source, d.SourceDetail, paymentInfo, d.SourceURL, d.Location, d.PaperStatus, d.SpaceID, string(d.Sensitivity), d.ExcludeFromAI)
	if err == nil && d.Location != "" {
		_ = s.EnsureLocation(ctx, d.Location)
	}
	return mapErr(err)
}

// GetDocument returns a document (including trashed ones) with its tag IDs.
func (s *Store) GetDocument(ctx context.Context, id string) (*Document, error) {
	vis := access.FromContext(ctx).DocView("d")
	d, err := scanDocument(ctx, s.r.queryRow(ctx, `SELECT `+docCols+` FROM documents d WHERE d.id = ? AND `+vis.SQL, append([]any{id}, vis.Args...)...))
	if err != nil {
		return nil, err
	}
	if err := s.loadTags(ctx, []*Document{d}); err != nil {
		return nil, err
	}
	return d, nil
}

// FindByChecksum returns a live (non-trashed) document with the checksum.
func (s *Store) FindByChecksum(ctx context.Context, checksum string) (*Document, error) {
	vis := access.FromContext(ctx).DocView("d")
	d, err := scanDocument(ctx, s.r.queryRow(ctx, `SELECT `+docCols+` FROM documents d
		WHERE d.checksum = ? AND d.deleted_at IS NULL AND `+vis.SQL+` ORDER BY d.created_at LIMIT 1`, append([]any{checksum}, vis.Args...)...))
	if err != nil {
		return nil, err
	}
	if err := s.loadTags(ctx, []*Document{d}); err != nil {
		return nil, err
	}
	return d, nil
}

// GetDocumentContent returns the extracted text of a document.
func (s *Store) GetDocumentContent(ctx context.Context, id string) (string, error) {
	var c string
	vis := access.FromContext(ctx).DocView("d")
	err := s.r.queryRow(ctx, `SELECT d.content FROM documents d WHERE d.id = ? AND `+vis.SQL, append([]any{id}, vis.Args...)...).Scan(&c)
	return c, mapErr(err)
}

func (s *Store) loadTags(ctx context.Context, docs []*Document) error {
	if len(docs) == 0 {
		return nil
	}
	byID := make(map[string]*Document, len(docs))
	ids := make([]any, 0, len(docs))
	for _, d := range docs {
		byID[d.ID] = d
		ids = append(ids, d.ID)
	}
	rows, err := s.r.query(ctx, `SELECT dt.document_id, dt.tag_id FROM document_tags dt
		JOIN tags t ON t.id = dt.tag_id
		WHERE dt.document_id IN (`+placeholders(len(ids))+`) ORDER BY lower(t.name)`, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var docID, tagID string
		if err := rows.Scan(&docID, &tagID); err != nil {
			return err
		}
		if d := byID[docID]; d != nil {
			d.TagIDs = append(d.TagIDs, tagID)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	return s.loadOrganize(ctx, docs)
}

// DocumentFilter selects documents for listing.
type DocumentFilter struct {
	FolderID        string
	Unfiled         bool
	Inbox           bool // no folder and no tags; matches Stats.Inbox
	TagID           string
	CorrespondentID string
	DocumentTypeID  string
	Status          string
	SpaceID         string // only documents in this space (the space switcher)
	OwnerID         string // only documents owned by this user
	Sensitivity     string // normal, sensitive or secret
	DateFrom        string // YYYY-MM-DD, inclusive; document date, else upload day (UTC)
	DateTo          string // YYYY-MM-DD, inclusive
	Sort            string // createdAt, -createdAt, title, -title, documentDate, -documentDate, [-]field.<key>
	Cursor          string
	Limit           int
	Org             OrgFilter
}

// ValidSorts lists accepted DocumentFilter.Sort values.
var ValidSorts = map[string]bool{
	"createdAt": true, "-createdAt": true, "title": true, "-title": true, "documentDate": true, "-documentDate": true,
}

type cursor struct {
	K  any    `json:"k"`
	T  bool   `json:"t,omitempty"` // K is an RFC3339 timestamp
	ID string `json:"id"`
}

func encodeCursor(c cursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) (cursor, error) {
	var c cursor
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return c, fmt.Errorf("%w: bad cursor", ErrInvalidInput)
	}
	if err := json.Unmarshal(b, &c); err != nil || c.ID == "" {
		return c, fmt.Errorf("%w: bad cursor", ErrInvalidInput)
	}
	return c, nil
}

// where accumulates SQL conditions and their arguments.
type where struct {
	conds []string
	args  []any
}

func (w *where) add(cond string, args ...any) {
	w.conds = append(w.conds, cond)
	w.args = append(w.args, args...)
}

// addCond adds an access condition unless it is the unrestricted system one.
func (w *where) addCond(c access.Cond) {
	if c.SQL != access.True.SQL {
		w.add(c.SQL, c.Args...)
	}
}

func (w *where) sql() string {
	if len(w.conds) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(w.conds, " AND ")
}

// ListDocuments returns a page of live documents, the cursor for the next
// page (empty when done) and the total number of matches.
func (s *Store) ListDocuments(ctx context.Context, f DocumentFilter) ([]*Document, string, int, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Limit > 200 {
		f.Limit = 200
	}
	if f.Sort == "" {
		f.Sort = "-createdAt"
	}
	if !ValidSorts[f.Sort] && !IsFieldSort(f.Sort) {
		return nil, "", 0, fmt.Errorf("%w: unknown sort %q", ErrInvalidInput, f.Sort)
	}

	var w where
	w.add("d.deleted_at IS NULL")
	w.addCond(access.FromContext(ctx).DocView("d"))
	switch {
	case f.FolderID != "":
		w.add("d.folder_id = ?", f.FolderID)
	case f.Unfiled, f.Inbox:
		w.add("d.folder_id IS NULL")
	}
	if f.Inbox {
		w.add("NOT EXISTS (SELECT 1 FROM document_tags dt WHERE dt.document_id = d.id)")
	}
	if f.TagID != "" {
		w.add("EXISTS (SELECT 1 FROM document_tags dt WHERE dt.document_id = d.id AND dt.tag_id = ?)", f.TagID)
	}
	if f.CorrespondentID != "" {
		w.add("d.correspondent_id = ?", f.CorrespondentID)
	}
	if f.DocumentTypeID != "" {
		w.add("d.document_type_id = ?", f.DocumentTypeID)
	}
	if f.Status != "" {
		w.add("d.status = ?", f.Status)
	}
	if f.SpaceID != "" {
		w.add("d.space_id = ?", f.SpaceID)
	}
	if f.OwnerID != "" {
		w.add("d.owner_id = ?", f.OwnerID)
	}
	if f.Sensitivity != "" {
		w.add("d.sensitivity = ?", f.Sensitivity)
	}
	if f.DateFrom != "" {
		w.add(s.docDateExpr()+" >= ?", f.DateFrom)
	}
	if f.DateTo != "" {
		w.add(s.docDateExpr()+" <= ?", f.DateTo)
	}
	if err := s.applyOrgFilter(ctx, &w, f.Org); err != nil {
		return nil, "", 0, err
	}

	var total int
	if err := s.r.queryRow(ctx, `SELECT COUNT(*) FROM documents d`+w.sql(), w.args...).Scan(&total); err != nil {
		return nil, "", 0, err
	}

	desc := strings.HasPrefix(f.Sort, "-")
	var keyExpr string
	switch strings.TrimPrefix(f.Sort, "-") {
	case "createdAt":
		keyExpr = "d.created_at"
	case "title":
		keyExpr = "lower(d.title)"
	case "documentDate":
		keyExpr = "COALESCE(d.document_date, '')"
	default:
		var ferr error
		if keyExpr, ferr = s.fieldSortExpr(ctx, strings.TrimPrefix(f.Sort, "-")); ferr != nil {
			return nil, "", 0, ferr
		}
	}
	op, dir := ">", "ASC"
	if desc {
		op, dir = "<", "DESC"
	}
	if f.Cursor != "" {
		c, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, "", 0, err
		}
		var k any = c.K
		if c.T {
			ks, _ := c.K.(string)
			t, err := time.Parse(time.RFC3339Nano, ks)
			if err != nil {
				return nil, "", 0, fmt.Errorf("%w: bad cursor", ErrInvalidInput)
			}
			k = s.ts(t)
		}
		w.add(fmt.Sprintf("(%[1]s %[2]s ? OR (%[1]s = ? AND d.id %[2]s ?))", keyExpr, op), k, k, c.ID)
	}

	q := `SELECT ` + docCols + `, ` + keyExpr + ` FROM documents d` + w.sql() +
		fmt.Sprintf(" ORDER BY %s %s, d.id %s LIMIT ?", keyExpr, dir, dir)
	args := append(w.args, f.Limit+1)
	rows, err := s.r.query(ctx, q, args...)
	if err != nil {
		return nil, "", 0, err
	}
	defer rows.Close()
	var (
		docs []*Document
		keys []any
	)
	for rows.Next() {
		var key any
		d, err := scanDocument(ctx, rows, &key)
		if err != nil {
			return nil, "", 0, err
		}
		docs = append(docs, d)
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		return nil, "", 0, err
	}
	var next string
	if len(docs) > f.Limit {
		docs = docs[:f.Limit]
		last := docs[len(docs)-1]
		c := cursor{ID: last.ID}
		if keyExpr == "d.created_at" {
			c.K, c.T = last.CreatedAt.Format(time.RFC3339Nano), true
		} else {
			switch k := keys[f.Limit-1].(type) {
			case []byte:
				c.K = string(k)
			default:
				c.K = k
			}
		}
		next = encodeCursor(c)
	}
	if err := s.loadTags(ctx, docs); err != nil {
		return nil, "", 0, err
	}
	if docs == nil {
		docs = []*Document{}
	}
	return docs, next, total, nil
}

// ListTrash returns all trashed documents, most recently deleted first.
func (s *Store) ListTrash(ctx context.Context) ([]*Document, error) {
	vis := access.FromContext(ctx).DocView("d")
	rows, err := s.r.query(ctx, `SELECT `+docCols+` FROM documents d WHERE d.deleted_at IS NOT NULL AND `+vis.SQL+` ORDER BY d.deleted_at DESC, d.id`, vis.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	docs := []*Document{}
	for rows.Next() {
		d, err := scanDocument(ctx, rows)
		if err != nil {
			return nil, err
		}
		docs = append(docs, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return docs, s.loadTags(ctx, docs)
}

// Optional represents a PATCH field: Set reports presence; a nil Value clears.
type Optional[T any] struct {
	Set   bool
	Value *T
}

// DocumentPatch is a partial document update.
type DocumentPatch struct {
	Title           Optional[string]
	FolderID        Optional[string]
	CorrespondentID Optional[string]
	DocumentTypeID  Optional[string]
	TagIDs          Optional[[]string]
	DocumentDate    Optional[string]
	ASN             Optional[int64]
	Notes           Optional[string]
	ExcludeFromAI   Optional[bool]
	SpaceID         Optional[string]
	Sensitivity     Optional[string]
	OwnerID         Optional[string]
	Org             OrgPatch
}

// UpdateDocument applies p to a document.
func (s *Store) UpdateDocument(ctx context.Context, id string, p DocumentPatch) error {
	return s.tx(ctx, func(r runner) error {
		sets := []string{"updated_at = ?"}
		args := []any{tsFor(r.d, now())}
		col := func(name string, set bool, v any) {
			if set {
				sets = append(sets, name+" = ?")
				args = append(args, v)
			}
		}
		if p.Title.Set {
			if p.Title.Value == nil || strings.TrimSpace(*p.Title.Value) == "" {
				return fmt.Errorf("%w: title cannot be empty", ErrInvalidInput)
			}
			col("title", true, strings.TrimSpace(*p.Title.Value))
		}
		col("folder_id", p.FolderID.Set, p.FolderID.Value)
		col("correspondent_id", p.CorrespondentID.Set, p.CorrespondentID.Value)
		col("document_type_id", p.DocumentTypeID.Set, p.DocumentTypeID.Value)
		col("document_date", p.DocumentDate.Set, p.DocumentDate.Value)
		col("asn", p.ASN.Set, p.ASN.Value)
		if p.ExcludeFromAI.Set {
			v := false
			if p.ExcludeFromAI.Value != nil {
				v = *p.ExcludeFromAI.Value
			}
			col("exclude_from_ai", true, v)
		}
		if p.Notes.Set {
			notes := ""
			if p.Notes.Value != nil {
				notes = *p.Notes.Value
			}
			col("notes", true, notes)
		}
		if p.SpaceID.Set && p.SpaceID.Value != nil {
			col("space_id", true, *p.SpaceID.Value)
		}
		if p.OwnerID.Set {
			col("owner_id", true, p.OwnerID.Value)
		}
		if p.Sensitivity.Set {
			lvl, ok := access.ParseSensitivity(deref(p.Sensitivity.Value))
			if !ok {
				return fmt.Errorf("%w: sensitivity must be normal, sensitive or secret", ErrInvalidInput)
			}
			col("sensitivity", true, string(lvl))
			if lvl.Protected() && !p.ExcludeFromAI.Set {
				// Raising a normal document to sensitive or secret starts excluded.
				sets = append(sets, "exclude_from_ai = CASE WHEN sensitivity = 'normal' THEN ? ELSE exclude_from_ai END")
				args = append(args, true)
			}
		}
		if p.DocumentTypeID.Set && p.DocumentTypeID.Value != nil && !p.Sensitivity.Set {
			// A Kind with a default sensitivity raises (never lowers) the document's level.
			if lvl := kindDefault(ctx, r, *p.DocumentTypeID.Value); lvl != access.Normal {
				sets = append(sets, "sensitivity = CASE WHEN sensitivity = 'normal' THEN ? ELSE sensitivity END")
				args = append(args, string(lvl))
				if !p.ExcludeFromAI.Set {
					sets = append(sets, "exclude_from_ai = CASE WHEN sensitivity = 'normal' THEN ? ELSE exclude_from_ai END")
					args = append(args, true)
				}
			}
		}
		edit := access.FromContext(ctx).DocEdit("documents")
		args = append(args, id)
		args = append(args, edit.Args...)
		if err := affected(r.exec(ctx, `UPDATE documents SET `+strings.Join(sets, ", ")+` WHERE id = ? AND `+edit.SQL, args...)); err != nil {
			return err
		}
		if p.TagIDs.Set {
			var tags []string
			if p.TagIDs.Value != nil {
				tags = *p.TagIDs.Value
			}
			if err := setDocumentTags(ctx, r, id, tags); err != nil {
				return err
			}
		}
		if err := applyOrgPatch(ctx, r, id, p.Org); err != nil {
			return err
		}
		if p.Title.Set {
			return reindexTitle(ctx, r, id)
		}
		return nil
	})
}

func setDocumentTags(ctx context.Context, r runner, docID string, tagIDs []string) error {
	if _, err := r.exec(ctx, `DELETE FROM document_tags WHERE document_id = ?`, docID); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, t := range tagIDs {
		if seen[t] {
			continue
		}
		seen[t] = true
		if _, err := r.exec(ctx, `INSERT INTO document_tags (document_id, tag_id) VALUES (?, ?)`, docID, t); err != nil {
			return mapErr(err)
		}
	}
	return nil
}

// reindexTitle keeps the FTS title in sync after a rename.
func reindexTitle(ctx context.Context, r runner, id string) error {
	if r.d == Postgres {
		_, err := r.exec(ctx, `UPDATE document_search SET title = (SELECT title FROM documents WHERE id = ?) WHERE document_id = ?`, id, id)
		return err
	}
	var title, content string
	if err := r.queryRow(ctx, `SELECT title, content FROM documents WHERE id = ?`, id).Scan(&title, &content); err != nil {
		return mapErr(err)
	}
	var n int
	if err := r.queryRow(ctx, `SELECT COUNT(*) FROM documents_fts WHERE document_id = ?`, id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	if _, err := r.exec(ctx, `DELETE FROM documents_fts WHERE document_id = ?`, id); err != nil {
		return err
	}
	_, err := r.exec(ctx, `INSERT INTO documents_fts (document_id, title, content) VALUES (?, ?, ?)`, id, title, content+indexedTranslationText(ctx, r, id))
	return err
}

// BulkAction is applied to many documents at once.
type BulkAction struct {
	IDs             []string
	Action          string
	FolderID        *string
	TagIDs          []string
	EntityIDs       []string // addEntities, removeEntities, setEntities
	CorrespondentID *string
	DocumentTypeID  *string
	Location        *string // setLocation ("" or nil clears)
	PaperStatus     *string // setPaperStatus
	Sensitivity     string  // setSensitivity
	SpaceID         *string // setSpace
	ExcludeFromAI   *bool   // setExcludeFromAi
}

// BulkUpdate applies a bulk action to live documents and returns how many
// documents were affected.
func (s *Store) BulkUpdate(ctx context.Context, b BulkAction) (int, error) {
	if len(b.IDs) == 0 {
		return 0, nil
	}
	var updated int
	err := s.tx(ctx, func(r runner) error {
		t := tsFor(r.d, now())
		in := placeholders(len(b.IDs))
		ids := toAny(b.IDs)
		edit := access.FromContext(ctx).DocEdit("documents")
		run := func(q string, args ...any) error {
			res, err := r.exec(ctx, q, append(append(args, edit.Args...), ids...)...)
			if err != nil {
				return mapErr(err)
			}
			n, _ := res.RowsAffected()
			updated = int(n)
			return nil
		}
		live := ` WHERE deleted_at IS NULL AND ` + edit.SQL + ` AND id IN (` + in + `)`
		switch b.Action {
		case "delete":
			return run(`UPDATE documents SET deleted_at = ?, updated_at = ?`+live, t, t)
		case "move":
			return run(`UPDATE documents SET folder_id = ?, updated_at = ?`+live, b.FolderID, t)
		case "setSensitivity":
			lvl, ok := access.ParseSensitivity(b.Sensitivity)
			if !ok {
				return fmt.Errorf("%w: sensitivity must be normal, sensitive or secret", ErrInvalidInput)
			}
			if lvl.Protected() {
				return run(`UPDATE documents SET sensitivity = ?, exclude_from_ai = CASE WHEN sensitivity = 'normal' THEN ? ELSE exclude_from_ai END, updated_at = ?`+live, string(lvl), true, t)
			}
			return run(`UPDATE documents SET sensitivity = ?, updated_at = ?`+live, string(lvl), t)
		case "setExcludeFromAi":
			if b.ExcludeFromAI == nil {
				return fmt.Errorf("%w: excludeFromAi required", ErrInvalidInput)
			}
			return run(`UPDATE documents SET exclude_from_ai = ?, updated_at = ?`+live, *b.ExcludeFromAI, t)
		case "setSpace":
			if b.SpaceID == nil || *b.SpaceID == "" {
				return fmt.Errorf("%w: spaceId required", ErrInvalidInput)
			}
			return run(`UPDATE documents SET space_id = ?, updated_at = ?`+live, *b.SpaceID, t)
		case "setCorrespondent":
			return run(`UPDATE documents SET correspondent_id = ?, updated_at = ?`+live, b.CorrespondentID, t)
		case "setDocumentType":
			return run(`UPDATE documents SET document_type_id = ?, updated_at = ?`+live, b.DocumentTypeID, t)
		case "setLocation", "setPaperStatus":
			return bulkCapture(ctx, s, r, b, t, &updated)
		case "addTags", "removeTags":
			if len(b.TagIDs) == 0 {
				return fmt.Errorf("%w: tagIds required", ErrInvalidInput)
			}
			liveIDs, err := filterLive(ctx, r, b.IDs)
			if err != nil {
				return err
			}
			for _, docID := range liveIDs {
				for _, tagID := range b.TagIDs {
					var err error
					if b.Action == "addTags" {
						var exists int
						if err = r.queryRow(ctx, `SELECT COUNT(*) FROM document_tags WHERE document_id = ? AND tag_id = ?`, docID, tagID).Scan(&exists); err == nil && exists == 0 {
							_, err = r.exec(ctx, `INSERT INTO document_tags (document_id, tag_id) VALUES (?, ?)`, docID, tagID)
						}
					} else {
						_, err = r.exec(ctx, `DELETE FROM document_tags WHERE document_id = ? AND tag_id = ?`, docID, tagID)
					}
					if err != nil {
						return mapErr(err)
					}
				}
				if _, err := r.exec(ctx, `UPDATE documents SET updated_at = ? WHERE id = ?`, t, docID); err != nil {
					return err
				}
			}
			updated = len(liveIDs)
			return nil
		case "addEntities", "removeEntities", "setEntities":
			if len(b.EntityIDs) == 0 && b.Action != "setEntities" {
				return fmt.Errorf("%w: entityIds required", ErrInvalidInput)
			}
			liveIDs, err := filterLive(ctx, r, b.IDs)
			if err != nil {
				return err
			}
			for _, docID := range liveIDs {
				if b.Action == "setEntities" {
					if err := setDocumentPeople(ctx, r, docID, b.EntityIDs); err != nil {
						return err
					}
				}
				for _, eid := range b.EntityIDs {
					var err error
					switch b.Action {
					case "addEntities":
						var exists int
						if err = r.queryRow(ctx, `SELECT COUNT(*) FROM document_people WHERE document_id = ? AND person_id = ?`, docID, eid).Scan(&exists); err == nil && exists == 0 {
							_, err = r.exec(ctx, `INSERT INTO document_people (document_id, person_id) VALUES (?, ?)`, docID, eid)
						}
					case "removeEntities":
						_, err = r.exec(ctx, `DELETE FROM document_people WHERE document_id = ? AND person_id = ?`, docID, eid)
					}
					if err != nil {
						return mapErr(err)
					}
				}
				if _, err := r.exec(ctx, `UPDATE documents SET updated_at = ? WHERE id = ?`, t, docID); err != nil {
					return err
				}
			}
			updated = len(liveIDs)
			return nil
		}
		return fmt.Errorf("%w: unknown action %q", ErrInvalidInput, b.Action)
	})
	return updated, err
}

func filterLive(ctx context.Context, r runner, ids []string) ([]string, error) {
	edit := access.FromContext(ctx).DocEdit("documents")
	rows, err := r.query(ctx, `SELECT id FROM documents WHERE deleted_at IS NULL AND `+edit.SQL+` AND id IN (`+placeholders(len(ids))+`)`, append(edit.Args, toAny(ids)...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// TrashDocument soft-deletes a live document.
func (s *Store) TrashDocument(ctx context.Context, id string) error {
	t := s.ts(now())
	edit := access.FromContext(ctx).DocEdit("documents")
	return affected(s.r.exec(ctx, `UPDATE documents SET deleted_at = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL AND `+edit.SQL, append([]any{t, t, id}, edit.Args...)...))
}

// RestoreDocument brings a trashed document back.
func (s *Store) RestoreDocument(ctx context.Context, id string) error {
	edit := access.FromContext(ctx).DocEdit("documents")
	return affected(s.r.exec(ctx, `UPDATE documents SET deleted_at = NULL, updated_at = ? WHERE id = ? AND deleted_at IS NOT NULL AND `+edit.SQL, append([]any{s.ts(now()), id}, edit.Args...)...))
}

// PurgeDocument permanently deletes a trashed document row and its index
// entry. It returns the deleted document so callers can clean up files.
func (s *Store) PurgeDocument(ctx context.Context, id string) (*Document, error) {
	var d *Document
	err := s.tx(ctx, func(r runner) error {
		var err error
		edit := access.FromContext(ctx).DocEdit("d")
		d, err = scanDocument(ctx, r.queryRow(ctx, `SELECT `+docCols+` FROM documents d WHERE d.id = ? AND d.deleted_at IS NOT NULL AND `+edit.SQL, append([]any{id}, edit.Args...)...))
		if err != nil {
			return err
		}
		if r.d == SQLite {
			if _, err := r.exec(ctx, `DELETE FROM documents_fts WHERE document_id = ?`, id); err != nil {
				return err
			}
		}
		if _, err := r.exec(ctx, `DELETE FROM jobs WHERE document_id = ?`, id); err != nil {
			return err
		}
		_, err = r.exec(ctx, `DELETE FROM documents WHERE id = ?`, id)
		return err
	})
	return d, err
}

// TrashedBefore returns IDs of documents trashed before t.
func (s *Store) TrashedBefore(ctx context.Context, t time.Time) ([]string, error) {
	rows, err := s.r.query(ctx, `SELECT id FROM documents WHERE deleted_at IS NOT NULL AND deleted_at < ?`, s.ts(t))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// CountKeyRefs counts documents (live or trashed) referencing a storage key.
func (s *Store) CountKeyRefs(ctx context.Context, key string) (int, error) {
	var n int
	err := s.r.queryRow(ctx, `SELECT (SELECT COUNT(*) FROM documents WHERE original_key = ? OR archive_key = ? OR thumbnail_key = ?)
		+ (SELECT COUNT(*) FROM document_versions WHERE file_key = ?)`, key, key, key, key).Scan(&n)
	return n, err
}

// SetDocumentStatus updates processing status and error message.
func (s *Store) SetDocumentStatus(ctx context.Context, id string, status DocumentStatus, errMsg *string) error {
	_, err := s.r.exec(ctx, `UPDATE documents SET status = ?, error = ?, updated_at = ? WHERE id = ?`, string(status), errMsg, s.ts(now()), id)
	return err
}

// ProcessingResult carries pipeline outputs.
type ProcessingResult struct {
	Content      string
	PageCount    *int
	ArchiveKey   *string
	ThumbnailKey *string
	MimeType     string
}

// SaveProcessingResult stores pipeline outputs, indexes the text and marks
// the document ready.
func (s *Store) SaveProcessingResult(ctx context.Context, id string, res ProcessingResult) error {
	if err := s.tx(ctx, func(r runner) error {
		q := `UPDATE documents SET content = ?, page_count = ?, archive_key = ?, thumbnail_key = ?, status = ?, error = NULL, updated_at = ?`
		args := []any{res.Content, res.PageCount, res.ArchiveKey, res.ThumbnailKey, string(StatusReady), tsFor(r.d, now())}
		if res.MimeType != "" {
			q += `, mime_type = ?`
			args = append(args, res.MimeType)
		}
		args = append(args, id)
		return affected(r.exec(ctx, q+` WHERE id = ?`, args...))
	}); err != nil {
		return err
	}
	d, err := s.GetDocument(ctx, id)
	if err != nil {
		return err
	}
	return s.Search.Index(ctx, id, d.Title, res.Content+indexedTranslationText(ctx, s.r, id))
}
