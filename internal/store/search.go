package store

import (
	"context"
	"html"
	"strings"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/search"
)

// Highlight markers used inside the database; they are turned into <mark>
// tags after HTML-escaping the snippet.
const (
	markStart = "\u27e6"
	markEnd   = "\u27e7"
)

// Searcher abstracts full-text indexing and querying per dialect.
type Searcher interface {
	Index(ctx context.Context, docID, title, content string) error
	Remove(ctx context.Context, docID string) error
	Search(ctx context.Context, p SearchParams) ([]SearchHit, int, error)
}

type SearchParams struct {
	Query    search.Query
	FolderID string // includes subfolders
	TagID    string
	SpaceID  string // only documents in this space (the space switcher)
	Limit    int
}

type SearchHit struct {
	Document *Document `json:"document"`
	Snippet  string    `json:"snippet"`
	// Score is the cosine similarity of the best matching passage for a
	// semantic or hybrid hit. Keyword hits leave it at 0.
	Score float64 `json:"score,omitempty"`
	// Page is the 1-based page of that passage.
	Page *int `json:"page,omitempty"`
	// Excerpt is the raw passage Score refers to. Snippet stays the short
	// HTML excerpt rendered in the web UI.
	Excerpt string `json:"excerpt,omitempty"`
}

func cleanIndexText(s string) string {
	return strings.NewReplacer(markStart, "[", markEnd, "]", "\x00", "").Replace(s)
}

// renderSnippet HTML-escapes a raw snippet and converts markers to <mark>.
func renderSnippet(s string) string {
	s = html.EscapeString(strings.Join(strings.Fields(s), " "))
	return strings.NewReplacer(markStart, "<mark>", markEnd, "</mark>").Replace(s)
}

// docDateExpr is a document's YYYY-MM-DD date: the document date, else the
// UTC upload day.
func (s *Store) docDateExpr() string {
	if s.Dialect == Postgres {
		return "COALESCE(d.document_date, to_char(d.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD'))"
	}
	return "COALESCE(d.document_date, substr(d.created_at, 1, 10))"
}

// filters builds the non-text conditions shared by both dialects.
func (s *Store) searchFilters(ctx context.Context, p SearchParams) *where {
	w := &where{}
	w.add("d.deleted_at IS NULL")
	// Secret documents never surface in search for anyone but their owner.
	w.addCond(access.FromContext(ctx).DocSearch("d"))
	q := p.Query
	if p.FolderID != "" {
		w.add(`d.folder_id IN (SELECT c.id FROM folders c JOIN folders f ON c.id_path LIKE f.id_path || '%' WHERE f.id = ?)`, p.FolderID)
	}
	if p.SpaceID != "" {
		w.add("d.space_id = ?", p.SpaceID)
	}
	if p.TagID != "" {
		w.add("EXISTS (SELECT 1 FROM document_tags dt WHERE dt.document_id = d.id AND dt.tag_id = ?)", p.TagID)
	}
	for _, t := range q.Tags {
		w.add(`EXISTS (SELECT 1 FROM document_tags dt JOIN tags t ON t.id = dt.tag_id
			WHERE dt.document_id = d.id AND lower(t.name) = lower(?))`, t)
	}
	for _, e := range q.Entities {
		w.add(`(EXISTS (SELECT 1 FROM document_people dp JOIN people p ON p.id = dp.person_id
			WHERE dp.document_id = d.id AND lower(p.name) = lower(?))
			OR EXISTS (SELECT 1 FROM people p WHERE p.id = d.to_entity_id AND lower(p.name) = lower(?)))`, e, e)
	}
	if q.From != "" {
		w.add("d.correspondent_id IN (SELECT id FROM correspondents WHERE lower(name) = lower(?))", q.From)
	}
	if q.Type != "" {
		w.add("d.document_type_id IN (SELECT id FROM document_types WHERE lower(name) = lower(?))", q.Type)
	}
	if q.Folder != "" {
		path := q.Folder
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		w.add(`d.folder_id IN (SELECT c.id FROM folders c JOIN folders f ON c.id_path LIKE f.id_path || '%'
			WHERE lower(f.name) = lower(?) OR lower(f.path) = lower(?))`, q.Folder, path)
	}
	s.applyCaptureFilter(w, OrgFilter{Location: q.Location, PaperStatus: q.Paper})
	dateExpr := s.docDateExpr()
	if q.After != "" {
		w.add(dateExpr+" >= ?", q.After)
	}
	if q.Before != "" {
		w.add(dateExpr+" <= ?", q.Before)
	}
	return w
}

// searchWithoutText lists filtered documents, newest first.
func (s *Store) searchWithoutText(ctx context.Context, p SearchParams) ([]SearchHit, int, error) {
	w := s.searchFilters(ctx, p)
	var total int
	if err := s.r.queryRow(ctx, `SELECT COUNT(*) FROM documents d`+w.sql(), w.args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.r.query(ctx, `SELECT `+docCols+`, substr(d.content, 1, 200) FROM documents d`+w.sql()+
		` ORDER BY d.created_at DESC, d.id DESC LIMIT ?`, append(w.args, p.Limit)...)
	if err != nil {
		return nil, 0, err
	}
	return s.collectHits(ctx, rows, total)
}

type rowsIter interface {
	Next() bool
	Scan(...any) error
	Err() error
	Close() error
}

func (s *Store) collectHits(ctx context.Context, rows rowsIter, total int) ([]SearchHit, int, error) {
	defer rows.Close()
	hits := []SearchHit{}
	var docs []*Document
	for rows.Next() {
		var snip string
		d, err := scanDocument(ctx, rows, &snip)
		if err != nil {
			return nil, 0, err
		}
		docs = append(docs, d)
		hits = append(hits, SearchHit{Document: d, Snippet: renderSnippet(snip)})
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return hits, total, s.loadTags(ctx, docs)
}

// --- SQLite FTS5 ---

type sqliteSearcher struct{ s *Store }

func (x *sqliteSearcher) Index(ctx context.Context, docID, title, content string) error {
	return x.s.tx(ctx, func(r runner) error {
		if _, err := r.exec(ctx, `DELETE FROM documents_fts WHERE document_id = ?`, docID); err != nil {
			return err
		}
		_, err := r.exec(ctx, `INSERT INTO documents_fts (document_id, title, content) VALUES (?, ?, ?)`,
			docID, cleanIndexText(title), cleanIndexText(content))
		return err
	})
}

func (x *sqliteSearcher) Remove(ctx context.Context, docID string) error {
	_, err := x.s.r.exec(ctx, `DELETE FROM documents_fts WHERE document_id = ?`, docID)
	return err
}

// ftsMatch builds an FTS5 MATCH expression from a parsed query. Words are
// prefix-matched; phrases are matched exactly. Inputs come from
// search.Words, so they contain only letters and digits.
func ftsMatch(q search.Query) string {
	var parts []string
	for _, t := range q.Terms {
		parts = append(parts, `"`+t+`"*`)
	}
	for _, p := range q.Phrases {
		parts = append(parts, `"`+p+`"`)
	}
	return strings.Join(parts, " ")
}

func (x *sqliteSearcher) Search(ctx context.Context, p SearchParams) ([]SearchHit, int, error) {
	s := x.s
	if !p.Query.HasText() {
		return s.searchWithoutText(ctx, p)
	}
	match := ftsMatch(p.Query)
	w := s.searchFilters(ctx, p)
	w.conds = append([]string{"documents_fts MATCH ?"}, w.conds...)
	w.args = append([]any{match}, w.args...)
	from := ` FROM documents_fts JOIN documents d ON d.id = documents_fts.document_id`

	var total int
	if err := s.r.queryRow(ctx, `SELECT COUNT(*)`+from+w.sql(), w.args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	snip := func(col string) string {
		return `snippet(documents_fts, ` + col + `, '` + markStart + `', '` + markEnd + `', '…', 24)`
	}
	// Prefer a content excerpt; fall back to the title for text-less docs.
	q := `SELECT ` + docCols + `, COALESCE(NULLIF(` + snip("2") + `, ''), ` + snip("1") + `)` + from + w.sql() +
		` ORDER BY bm25(documents_fts, 0.0, 10.0, 1.0), d.created_at DESC LIMIT ?`
	rows, err := s.r.query(ctx, q, append(w.args, p.Limit)...)
	if err != nil {
		return nil, 0, err
	}
	return s.collectHits(ctx, rows, total)
}

// --- Postgres tsvector ---

type pgSearcher struct{ s *Store }

// pgMaxIndexBytes keeps generated tsvectors under Postgres' 1MB limit.
const pgMaxIndexBytes = 512 * 1024

func (x *pgSearcher) Index(ctx context.Context, docID, title, content string) error {
	content = cleanIndexText(content)
	if len(content) > pgMaxIndexBytes {
		content = strings.ToValidUTF8(content[:pgMaxIndexBytes], "")
	}
	_, err := x.s.r.exec(ctx, `INSERT INTO document_search (document_id, title, content) VALUES (?, ?, ?)
		ON CONFLICT (document_id) DO UPDATE SET title = EXCLUDED.title, content = EXCLUDED.content`,
		docID, cleanIndexText(title), content)
	return err
}

func (x *pgSearcher) Remove(ctx context.Context, docID string) error {
	_, err := x.s.r.exec(ctx, `DELETE FROM document_search WHERE document_id = ?`, docID)
	return err
}

// tsQuery builds a to_tsquery expression. Inputs come from search.Words, so
// they contain only letters and digits.
func tsQuery(q search.Query) string {
	var parts []string
	for _, t := range q.Terms {
		parts = append(parts, t+":*")
	}
	for _, p := range q.Phrases {
		parts = append(parts, "("+strings.Join(strings.Fields(p), " <-> ")+")")
	}
	return strings.Join(parts, " & ")
}

func (x *pgSearcher) Search(ctx context.Context, p SearchParams) ([]SearchHit, int, error) {
	s := x.s
	if !p.Query.HasText() {
		return s.searchWithoutText(ctx, p)
	}
	w := s.searchFilters(ctx, p)
	w.conds = append([]string{"ds.tsv @@ qq.q"}, w.conds...)
	from := ` FROM documents d JOIN document_search ds ON ds.document_id = d.id
		CROSS JOIN (SELECT to_tsquery('english', ?) AS q) qq`
	args := append([]any{tsQuery(p.Query)}, w.args...)

	var total int
	if err := s.r.queryRow(ctx, `SELECT COUNT(*)`+from+w.sql(), args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	opts := `StartSel=` + markStart + `, StopSel=` + markEnd + `, MaxWords=30, MinWords=12, MaxFragments=2, FragmentDelimiter=" … "`
	q := `SELECT ` + docCols + `, ts_headline('english', CASE WHEN ds.content = '' THEN ds.title ELSE ds.content END, top.q, ?)
		FROM (SELECT d.id AS id, qq.q AS q, ts_rank(ds.tsv, qq.q) AS rank, d.created_at AS created_at` + from + w.sql() + `
		      ORDER BY rank DESC, d.created_at DESC LIMIT ?) top
		JOIN documents d ON d.id = top.id
		JOIN document_search ds ON ds.document_id = d.id
		ORDER BY top.rank DESC, top.created_at DESC`
	allArgs := append([]any{opts}, args...)
	allArgs = append(allArgs, p.Limit)
	rows, err := s.r.query(ctx, q, allArgs...)
	if err != nil {
		return nil, 0, err
	}
	return s.collectHits(ctx, rows, total)
}
