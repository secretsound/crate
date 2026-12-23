package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/search"
)

// Suggestion is one proposed metadata value that has not been applied.
type Suggestion struct {
	ID         string          `json:"id"`
	DocumentID string          `json:"documentId"`
	Field      string          `json:"field"`
	Value      json.RawMessage `json:"value"`
	Label      string          `json:"label"`
	Confidence *float64        `json:"confidence,omitempty"`
	Status     string          `json:"status"`
	// Source is "embedding" (matched by the embedding model), "llm" (the
	// language model) or "user". Target is the kind of option for matching
	// suggestions (tag, entity, sender, kind, folder) and empty otherwise.
	Source string `json:"source"`
	Target string `json:"target,omitempty"`
	// IsNew marks a proposed option that does not exist yet.
	IsNew bool `json:"isNew,omitempty"`
	// Auto is set when a matching suggestion was applied without asking.
	Auto bool `json:"auto,omitempty"`
}

// ReplacePendingSuggestions deletes pending metadata suggestions (title,
// date, custom fields; not matching suggestions) for a document and inserts
// the new ones. Applied and dismissed rows are kept.
func (s *Store) ReplacePendingSuggestions(ctx context.Context, docID string, items []Suggestion) error {
	return s.replaceSuggestions(ctx, docID, `target = ''`, items)
}

// ReplaceMatchSuggestions replaces the pending matching suggestions (tags,
// entities, senders, kinds, folders) of a document. Items may be pending or
// applied; an applied item replaces the earlier applied row of the same field
// so re-running matching does not pile up log entries.
func (s *Store) ReplaceMatchSuggestions(ctx context.Context, docID string, items []Suggestion) error {
	return s.replaceSuggestions(ctx, docID, `target <> ''`, items)
}

func (s *Store) replaceSuggestions(ctx context.Context, docID, scope string, items []Suggestion) error {
	return s.tx(ctx, func(r runner) error {
		if _, err := r.exec(ctx, `DELETE FROM document_suggestions WHERE document_id = ? AND status = 'pending' AND `+scope, docID); err != nil {
			return err
		}
		t := tsFor(r.d, now())
		for _, it := range items {
			if it.Field == "" || len(it.Value) == 0 || string(it.Value) == "null" {
				continue
			}
			if it.ID == "" {
				it.ID = NewID()
			}
			status := it.Status
			if status == "" {
				status = "pending"
			}
			source := it.Source
			if source == "" {
				source = "llm"
			}
			if status == "applied" {
				if _, err := r.exec(ctx, `DELETE FROM document_suggestions WHERE document_id = ? AND field = ? AND status = 'applied'`, docID, it.Field); err != nil {
					return err
				}
			}
			if _, err := r.exec(ctx, `INSERT INTO document_suggestions
				(id, document_id, field, proposed, label, confidence, status, source, target, is_new, auto, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				it.ID, docID, it.Field, string(it.Value), it.Label, it.Confidence, status, source, it.Target, it.IsNew, it.Auto, t, t); err != nil {
				return err
			}
		}
		return nil
	})
}

// ListSuggestions returns suggestions for a document. status empty means pending.
func (s *Store) ListSuggestions(ctx context.Context, docID, status string) ([]Suggestion, error) {
	if status == "" {
		status = "pending"
	}
	rows, err := s.r.query(ctx, `SELECT id, document_id, field, proposed, label, confidence, status, source, target, is_new, auto
		FROM document_suggestions WHERE document_id = ? AND status = ? ORDER BY created_at, field`, docID, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Suggestion{}
	for rows.Next() {
		it, err := scanSuggestion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func scanSuggestion(row scanner) (Suggestion, error) {
	var (
		it  Suggestion
		raw string
		c   sql.NullFloat64
	)
	if err := row.Scan(&it.ID, &it.DocumentID, &it.Field, &raw, &it.Label, &c, &it.Status, &it.Source, &it.Target, &it.IsNew, &it.Auto); err != nil {
		return Suggestion{}, err
	}
	it.Value = json.RawMessage(raw)
	if c.Valid {
		v := c.Float64
		it.Confidence = &v
	}
	return it, nil
}

// DismissSuggestions marks pending suggestions for the given fields as dismissed.
func (s *Store) DismissSuggestions(ctx context.Context, docID string, fields []string) error {
	if len(fields) == 0 {
		return nil
	}
	return s.tx(ctx, func(r runner) error {
		t := tsFor(r.d, now())
		for _, f := range fields {
			if _, err := r.exec(ctx, `UPDATE document_suggestions SET status = 'dismissed', updated_at = ?
				WHERE document_id = ? AND field = ? AND status = 'pending'`, t, docID, f); err != nil {
				return err
			}
		}
		return nil
	})
}

// MarkSuggestionApplied marks one pending suggestion applied.
func (s *Store) MarkSuggestionApplied(ctx context.Context, docID, field string) error {
	_, err := s.r.exec(ctx, `UPDATE document_suggestions SET status = 'applied', updated_at = ?
		WHERE document_id = ? AND field = ? AND status = 'pending'`, s.ts(now()), docID, field)
	return err
}

// --- embeddings ---

// ChunkRow is one stored embedding.
type ChunkRow struct {
	ID         string
	DocumentID string
	Page       *int
	Index      int
	Content    string
	Embedding  []byte
	Literal    string
	Dims       int
	Model      string
}

// ChunkHit is a ranked chunk.
type ChunkHit struct {
	ID         string  `json:"id"`
	DocumentID string  `json:"documentId"`
	Page       *int    `json:"page"`
	Content    string  `json:"content"`
	Score      float64 `json:"score"`
}

// ReplaceChunks replaces every embedding chunk of a document.
func (s *Store) ReplaceChunks(ctx context.Context, docID string, rows []ChunkRow) error {
	return s.tx(ctx, func(r runner) error {
		if _, err := r.exec(ctx, `DELETE FROM document_chunks WHERE document_id = ?`, docID); err != nil {
			return err
		}
		t := tsFor(r.d, now())
		for i, row := range rows {
			if row.ID == "" {
				row.ID = NewID()
			}
			if _, err := r.exec(ctx, `INSERT INTO document_chunks
				(id, document_id, page_number, chunk_index, content, embedding, embedding_lit, dims, model, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				row.ID, docID, row.Page, i, row.Content, row.Embedding, row.Literal, row.Dims, row.Model, t); err != nil {
				return err
			}
		}
		return nil
	})
}

// AllChunks returns embeddings of live documents that background AI may read.
// Sensitive documents stay out, so neighbors and matching never see them.
// The default SQLite build ranks these in process because sqlite-vec is absent.
func (s *Store) AllChunks(ctx context.Context) ([]ChunkRow, error) {
	return s.loadChunks(ctx, false)
}

// AskChunks returns embeddings the acting user's own Ask may read, including
// sensitive documents that user opted into.
func (s *Store) AskChunks(ctx context.Context) ([]ChunkRow, error) {
	return s.loadChunks(ctx, true)
}

func (s *Store) loadChunks(ctx context.Context, ask bool) ([]ChunkRow, error) {
	vis := access.FromContext(ctx).DocSearch("d")
	filter, args := chunkFilter(ctx, "d", ask)
	rows, err := s.r.query(ctx, `SELECT c.id, c.document_id, c.page_number, c.chunk_index, c.content, c.embedding, c.dims, c.model
		FROM document_chunks c JOIN documents d ON d.id = c.document_id
		WHERE d.deleted_at IS NULL AND `+filter+` AND `+vis.SQL, append(args, vis.Args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChunkRow
	for rows.Next() {
		row, err := scanChunk(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func scanChunk(row scanner, withLit bool) (ChunkRow, error) {
	var (
		c    ChunkRow
		page sql.NullInt64
	)
	var err error
	if withLit {
		err = row.Scan(&c.ID, &c.DocumentID, &page, &c.Index, &c.Content, &c.Embedding, &c.Literal, &c.Dims, &c.Model)
	} else {
		err = row.Scan(&c.ID, &c.DocumentID, &page, &c.Index, &c.Content, &c.Embedding, &c.Dims, &c.Model)
	}
	if err != nil {
		return ChunkRow{}, err
	}
	if page.Valid {
		n := int(page.Int64)
		c.Page = &n
	}
	return c, nil
}

// SearchSimilarChunks ranks chunks with sqlite-vec or pgvector. It returns
// an error when that backend cannot answer, so the caller can rank blobs.
func (s *Store) SearchSimilarChunks(ctx context.Context, backend string, query []byte, literal string, dims, limit int) ([]ChunkHit, error) {
	if limit < 1 {
		limit = 8
	}
	switch backend {
	case "sqlite-vec":
		return s.searchSQLiteVec(ctx, query, dims, limit)
	case "pgvector":
		return s.searchPGVector(ctx, literal, dims, limit)
	default:
		return nil, errVectorSQL
	}
}

var errVectorSQL = errString("vector sql unavailable")

type errString string

func (e errString) Error() string { return string(e) }

func (s *Store) searchSQLiteVec(ctx context.Context, query []byte, dims, limit int) ([]ChunkHit, error) {
	// vec_distance_cosine is cosine distance (1 - similarity) over float32 blobs.
	vis := access.FromContext(ctx).DocSearch("d")
	filter, fArgs := chunkFilter(ctx, "d", true)
	args := append([]any{query}, fArgs...)
	args = append(args, vis.Args...)
	args = append(args, dims, limit)
	rows, err := s.r.query(ctx, `SELECT c.id, c.document_id, c.page_number, c.content,
		1 - vec_distance_cosine(c.embedding, ?) AS score
		FROM document_chunks c JOIN documents d ON d.id = c.document_id
		WHERE d.deleted_at IS NULL AND `+filter+` AND `+vis.SQL+` AND c.dims = ?
		ORDER BY score DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	return collectChunkHits(rows)
}

func (s *Store) searchPGVector(ctx context.Context, literal string, dims, limit int) ([]ChunkHit, error) {
	vis := access.FromContext(ctx).DocSearch("d")
	filter, fArgs := chunkFilter(ctx, "d", true)
	args := append([]any{literal}, fArgs...)
	args = append(args, vis.Args...)
	args = append(args, dims, literal, limit)
	rows, err := s.r.query(ctx, `SELECT c.id, c.document_id, c.page_number, c.content,
		1 - (c.embedding_lit::vector <=> ?::vector) AS score
		FROM document_chunks c JOIN documents d ON d.id = c.document_id
		WHERE d.deleted_at IS NULL AND `+filter+` AND `+vis.SQL+` AND c.dims = ? AND c.embedding_lit <> ''
		ORDER BY c.embedding_lit::vector <=> ?::vector
		LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	return collectChunkHits(rows)
}

func collectChunkHits(rows *sql.Rows) ([]ChunkHit, error) {
	defer rows.Close()
	out := []ChunkHit{}
	for rows.Next() {
		var (
			h    ChunkHit
			page sql.NullInt64
		)
		if err := rows.Scan(&h.ID, &h.DocumentID, &page, &h.Content, &h.Score); err != nil {
			return nil, err
		}
		if page.Valid {
			n := int(page.Int64)
			h.Page = &n
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// VectorBackend reports how vectors are queried: "sqlite-vec", "pgvector", or
// "blob". The default ncruces SQLite build includes FTS5 but not sqlite-vec,
// so it returns "blob" and embeddings are ranked in Go.
func (s *Store) VectorBackend(_ context.Context) string {
	s.vecOnce.Do(func() { s.vecMode = detectVector(s) })
	if s.vecMode == "" {
		return "blob"
	}
	return s.vecMode
}

func detectVector(s *Store) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if s.Dialect == SQLite {
		var n int
		err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM pragma_function_list WHERE name = 'vec_distance_cosine'`).Scan(&n)
		if err == nil && n > 0 {
			return "sqlite-vec"
		}
		return "blob"
	}
	var installed bool
	if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'vector')`).Scan(&installed); err == nil && installed {
		return "pgvector"
	}
	if _, err := s.DB.ExecContext(ctx, `CREATE EXTENSION IF NOT EXISTS vector`); err == nil {
		if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'vector')`).Scan(&installed); err == nil && installed {
			return "pgvector"
		}
	}
	return "blob"
}

// ClearAIData removes suggestions, embeddings, and neighbor rows for a document.
func (s *Store) ClearAIData(ctx context.Context, docID string) error {
	return s.tx(ctx, func(r runner) error {
		for _, q := range []string{
			`DELETE FROM document_chunks WHERE document_id = ?`,
			`DELETE FROM document_suggestions WHERE document_id = ?`,
			`DELETE FROM document_neighbors WHERE doc_id = ? OR other_id = ?`,
		} {
			args := []any{docID}
			if strings.Count(q, "?") == 2 {
				args = []any{docID, docID}
			}
			if _, err := r.exec(ctx, q, args...); err != nil {
				return err
			}
		}
		return nil
	})
}

// chunkFilter is the AI read predicate. ask includes the acting user's
// opted-in sensitive documents. Otherwise only normal, non-excluded documents.
func chunkFilter(ctx context.Context, alias string, ask bool) (string, []any) {
	if !ask {
		return alias + ".exclude_from_ai = FALSE AND " + alias + ".sensitivity = 'normal'", nil
	}
	c := access.AICorpus(access.FromContext(ctx), alias)
	return c.SQL, c.Args
}

// ListEmbeddableDocuments returns live documents that AI may read.
// Sensitive documents are included only when some adult who can see them opted in.
func (s *Store) ListEmbeddableDocuments(ctx context.Context) ([]string, error) {
	rows, err := s.r.query(ctx, `SELECT id FROM documents WHERE deleted_at IS NULL AND exclude_from_ai = FALSE AND sensitivity = 'normal' AND status = 'ready'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	extra, err := s.sensitiveIDsForEmbed(ctx)
	if err != nil {
		return nil, err
	}
	return append(ids, extra...), nil
}

// --- neighbors and graph ---

// NeighborEdge is one directed similarity edge.
type NeighborEdge struct {
	OtherID string
	Score   float64
	Reason  string
}

// SimilarDocument is a neighbor prepared for the API.
type SimilarDocument struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	FolderID *string `json:"folderId"`
	Score    float64 `json:"score"`
	Reason   string  `json:"reason"`
}

// GraphNode is a document in the similarity graph.
type GraphNode struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	FolderID *string `json:"folderId"`
}

// GraphEdge is an undirected similarity edge.
type GraphEdge struct {
	Source string  `json:"source"`
	Target string  `json:"target"`
	Score  float64 `json:"score"`
}

// Graph is the payload for GET /api/v1/graph.
type Graph struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

// GraphQuery selects the documents that form a graph.
type GraphQuery struct {
	DocumentID string
	FolderID   string
	Query      string
	Limit      int
}

// ReplaceNeighbors replaces the outgoing neighbor list of one document.
func (s *Store) ReplaceNeighbors(ctx context.Context, docID string, edges []NeighborEdge) error {
	return s.tx(ctx, func(r runner) error {
		if _, err := r.exec(ctx, `DELETE FROM document_neighbors WHERE doc_id = ?`, docID); err != nil {
			return err
		}
		t := tsFor(r.d, now())
		seen := map[string]bool{}
		for _, e := range edges {
			if e.OtherID == "" || e.OtherID == docID || seen[e.OtherID] || e.Score <= 0 {
				continue
			}
			seen[e.OtherID] = true
			if _, err := r.exec(ctx, `INSERT INTO document_neighbors (doc_id, other_id, score, reason, updated_at) VALUES (?, ?, ?, ?, ?)`,
				docID, e.OtherID, e.Score, e.Reason, t); err != nil {
				return mapErr(err)
			}
		}
		return nil
	})
}

// SimilarDocuments returns the stored neighbors of a document, best first.
func (s *Store) SimilarDocuments(ctx context.Context, docID string, limit int) ([]SimilarDocument, error) {
	if limit < 1 {
		limit = 8
	}
	vis := access.FromContext(ctx).DocSearch("d")
	rows, err := s.r.query(ctx, `SELECT d.id, d.title, d.folder_id, n.score, n.reason
		FROM document_neighbors n JOIN documents d ON d.id = n.other_id
		WHERE n.doc_id = ? AND d.deleted_at IS NULL AND `+vis.SQL+`
		ORDER BY n.score DESC, d.id LIMIT ?`, append(append([]any{docID}, vis.Args...), limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SimilarDocument{}
	for rows.Next() {
		var d SimilarDocument
		if err := rows.Scan(&d.ID, &d.Title, &d.FolderID, &d.Score, &d.Reason); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Graph builds a node and edge set for the similarity view.
func (s *Store) Graph(ctx context.Context, q GraphQuery) (Graph, error) {
	if q.Limit < 1 {
		q.Limit = 80
	}
	if q.Limit > 200 {
		q.Limit = 200
	}
	g := Graph{Nodes: []GraphNode{}, Edges: []GraphEdge{}}
	var nodes []GraphNode
	var err error
	switch {
	case q.DocumentID != "":
		nodes, err = s.neighborhood(ctx, q)
	case strings.TrimSpace(q.Query) != "":
		nodes, err = s.searchNodes(ctx, q.Query, q.FolderID, q.Limit)
	case q.FolderID != "":
		nodes, err = s.folderNodes(ctx, q.FolderID, q.Limit)
	default:
		nodes, err = s.recentNodes(ctx, q.Limit)
	}
	if err != nil {
		return g, err
	}
	if nodes == nil {
		nodes = []GraphNode{}
	}
	g.Nodes = nodes
	edges, err := s.edgesAmong(ctx, nodes)
	if err != nil {
		return g, err
	}
	g.Edges = edges
	return g, nil
}

func (s *Store) neighborhood(ctx context.Context, q GraphQuery) ([]GraphNode, error) {
	self, err := s.nodeByID(ctx, q.DocumentID)
	if err != nil {
		return nil, err
	}
	sims, err := s.SimilarDocuments(ctx, q.DocumentID, q.Limit)
	if err != nil {
		return nil, err
	}
	nodes := []GraphNode{self}
	var folderSet map[string]bool
	if q.FolderID != "" {
		folderSet, err = s.folderSet(ctx, q.FolderID)
		if err != nil {
			return nil, err
		}
	}
	var textSet map[string]bool
	if strings.TrimSpace(q.Query) != "" {
		found, err := s.searchNodes(ctx, q.Query, q.FolderID, 200)
		if err != nil {
			return nil, err
		}
		textSet = map[string]bool{}
		for _, n := range found {
			textSet[n.ID] = true
		}
	}
	for _, sim := range sims {
		if len(nodes) >= q.Limit {
			break
		}
		if folderSet != nil && (sim.FolderID == nil || !folderSet[*sim.FolderID]) {
			continue
		}
		if textSet != nil && !textSet[sim.ID] {
			continue
		}
		nodes = append(nodes, GraphNode{ID: sim.ID, Title: sim.Title, FolderID: sim.FolderID})
	}
	return nodes, nil
}

func (s *Store) nodeByID(ctx context.Context, id string) (GraphNode, error) {
	var n GraphNode
	vis := access.FromContext(ctx).DocSearch("d")
	err := s.r.queryRow(ctx, `SELECT d.id, d.title, d.folder_id FROM documents d WHERE d.id = ? AND d.deleted_at IS NULL AND `+vis.SQL, append([]any{id}, vis.Args...)...).Scan(&n.ID, &n.Title, &n.FolderID)
	return n, mapErr(err)
}

func (s *Store) searchNodes(ctx context.Context, raw, folderID string, limit int) ([]GraphNode, error) {
	hits, _, err := s.Search.Search(ctx, SearchParams{Query: search.Parse(raw), FolderID: folderID, Limit: limit})
	if err != nil {
		return nil, err
	}
	nodes := make([]GraphNode, 0, len(hits))
	for _, h := range hits {
		if h.Document == nil || h.Document.DeletedAt != nil {
			continue
		}
		nodes = append(nodes, GraphNode{ID: h.Document.ID, Title: h.Document.Title, FolderID: h.Document.FolderID})
	}
	return nodes, nil
}

func (s *Store) folderNodes(ctx context.Context, folderID string, limit int) ([]GraphNode, error) {
	vis := access.FromContext(ctx).DocSearch("d")
	rows, err := s.r.query(ctx, `SELECT d.id, d.title, d.folder_id FROM documents d
		WHERE d.deleted_at IS NULL AND `+vis.SQL+` AND d.folder_id IN (
			SELECT c.id FROM folders c JOIN folders f ON c.id_path LIKE f.id_path || '%' WHERE f.id = ?)
		ORDER BY d.updated_at DESC LIMIT ?`, append(vis.Args, folderID, limit)...)
	if err != nil {
		return nil, err
	}
	return scanNodes(rows)
}

func (s *Store) recentNodes(ctx context.Context, limit int) ([]GraphNode, error) {
	vis := access.FromContext(ctx).DocSearch("d")
	rows, err := s.r.query(ctx, `SELECT d.id, d.title, d.folder_id FROM documents d WHERE d.deleted_at IS NULL AND `+vis.SQL+` ORDER BY d.updated_at DESC LIMIT ?`, append(vis.Args, limit)...)
	if err != nil {
		return nil, err
	}
	return scanNodes(rows)
}

func scanNodes(rows *sql.Rows) ([]GraphNode, error) {
	defer rows.Close()
	out := []GraphNode{}
	for rows.Next() {
		var n GraphNode
		if err := rows.Scan(&n.ID, &n.Title, &n.FolderID); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// FolderIDs returns the folder and its descendants.
func (s *Store) FolderIDs(ctx context.Context, folderID string) (map[string]bool, error) {
	return s.folderSet(ctx, folderID)
}

func (s *Store) folderSet(ctx context.Context, folderID string) (map[string]bool, error) {
	rows, err := s.r.query(ctx, `SELECT c.id FROM folders c JOIN folders f ON c.id_path LIKE f.id_path || '%' WHERE f.id = ?`, folderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (s *Store) edgesAmong(ctx context.Context, nodes []GraphNode) ([]GraphEdge, error) {
	if len(nodes) == 0 {
		return []GraphEdge{}, nil
	}
	ids := make([]any, len(nodes))
	set := map[string]bool{}
	for i, n := range nodes {
		ids[i] = n.ID
		set[n.ID] = true
	}
	ph := placeholders(len(ids))
	rows, err := s.r.query(ctx, `SELECT doc_id, other_id, score FROM document_neighbors
		WHERE doc_id IN (`+ph+`) AND other_id IN (`+ph+`)`, append(append([]any{}, ids...), ids...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type pair struct{ a, b string }
	best := map[pair]float64{}
	for rows.Next() {
		var src, dst string
		var score float64
		if err := rows.Scan(&src, &dst, &score); err != nil {
			return nil, err
		}
		if !set[src] || !set[dst] || src == dst {
			continue
		}
		a, b := src, dst
		if b < a {
			a, b = b, a
		}
		if score > best[pair{a, b}] {
			best[pair{a, b}] = score
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]GraphEdge, 0, len(best))
	for p, score := range best {
		out = append(out, GraphEdge{Source: p.a, Target: p.b, Score: score})
	}
	return out, nil
}

// --- chat ---

// ChatMessage is one stored turn.
type ChatMessage struct {
	ID        string          `json:"id"`
	Role      string          `json:"role"`
	Content   string          `json:"content"`
	Citations json.RawMessage `json:"citations,omitempty"`
	CreatedAt time.Time       `json:"createdAt"`
}

// ChatConversation is a stored thread.
type ChatConversation struct {
	ID       string        `json:"id"`
	Title    string        `json:"title"`
	Messages []ChatMessage `json:"messages"`
}

// CreateConversation inserts an empty thread owned by userID.
func (s *Store) CreateConversation(ctx context.Context, userID, title string) (string, error) {
	id := NewID()
	t := s.ts(now())
	_, err := s.r.exec(ctx, `INSERT INTO chat_conversations (id, user_id, title, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		id, userID, title, t, t)
	return id, mapErr(err)
}

// ConversationOwner returns the user id of a conversation.
func (s *Store) ConversationOwner(ctx context.Context, id string) (string, error) {
	var userID string
	err := s.r.queryRow(ctx, `SELECT user_id FROM chat_conversations WHERE id = ?`, id).Scan(&userID)
	return userID, mapErr(err)
}

// AddChatMessage appends a turn and bumps the conversation.
func (s *Store) AddChatMessage(ctx context.Context, conversationID, role, content string, citations []byte) error {
	if len(citations) == 0 {
		citations = []byte("[]")
	}
	t := now()
	return s.tx(ctx, func(r runner) error {
		if _, err := r.exec(ctx, `INSERT INTO chat_messages (id, conversation_id, role, content, citations, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			NewID(), conversationID, role, content, string(citations), tsFor(r.d, t)); err != nil {
			return err
		}
		_, err := r.exec(ctx, `UPDATE chat_conversations SET updated_at = ? WHERE id = ?`, tsFor(r.d, t), conversationID)
		return err
	})
}

// SetConversationTitle sets the title when it is still empty.
func (s *Store) SetConversationTitle(ctx context.Context, id, title string) error {
	_, err := s.r.exec(ctx, `UPDATE chat_conversations SET title = ? WHERE id = ? AND title = ''`, title, id)
	return err
}

// RecentChatMessages returns the oldest-to-newest last n messages.
func (s *Store) RecentChatMessages(ctx context.Context, conversationID string, n int) ([]ChatMessage, error) {
	if n < 1 {
		n = 8
	}
	rows, err := s.r.query(ctx, `SELECT id, role, content, citations, created_at FROM chat_messages
		WHERE conversation_id = ? ORDER BY created_at DESC LIMIT ?`, conversationID, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var rev []ChatMessage
	for rows.Next() {
		var (
			m   ChatMessage
			cit string
			ct  nullTime
		)
		if err := rows.Scan(&m.ID, &m.Role, &m.Content, &cit, &ct); err != nil {
			return nil, err
		}
		m.CreatedAt = ct.Time
		if cit != "" && cit != "[]" {
			m.Citations = json.RawMessage(cit)
		}
		rev = append(rev, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev, nil
}

// GetConversation returns a thread if userID owns it.
func (s *Store) GetConversation(ctx context.Context, id, userID string) (*ChatConversation, error) {
	var c ChatConversation
	err := s.r.queryRow(ctx, `SELECT id, title FROM chat_conversations WHERE id = ? AND user_id = ?`, id, userID).Scan(&c.ID, &c.Title)
	if err != nil {
		return nil, mapErr(err)
	}
	msgs, err := s.RecentChatMessages(ctx, id, 50)
	if err != nil {
		return nil, err
	}
	if msgs == nil {
		msgs = []ChatMessage{}
	}
	c.Messages = msgs
	return &c, nil
}

// --- fingerprints and taxonomy helpers used by AI ---

// AIFingerprint is the text SimHash of a document AI is allowed to read.
type AIFingerprint struct {
	DocumentID string
	SimHash    *uint64
	TextLen    int
}

// ListAIFingerprints returns fingerprints of live, non-excluded documents except self.
func (s *Store) ListAIFingerprints(ctx context.Context, exclude string) ([]AIFingerprint, error) {
	vis := access.FromContext(ctx).DocView("d")
	rows, err := s.r.query(ctx, `SELECT f.document_id, f.simhash, f.text_len FROM document_fingerprints f
		JOIN documents d ON d.id = f.document_id
		WHERE d.deleted_at IS NULL AND d.exclude_from_ai = FALSE AND d.sensitivity = 'normal' AND `+vis.SQL+` AND f.document_id <> ?`, append(vis.Args, exclude)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AIFingerprint
	for rows.Next() {
		var (
			f  AIFingerprint
			sh *int64
		)
		if err := rows.Scan(&f.DocumentID, &sh, &f.TextLen); err != nil {
			return nil, err
		}
		f.SimHash = u64ptr(sh)
		out = append(out, f)
	}
	return out, rows.Err()
}

// AIFingerprintOf returns one document's SimHash.
func (s *Store) AIFingerprintOf(ctx context.Context, id string) (AIFingerprint, bool, error) {
	var (
		f  AIFingerprint
		sh *int64
	)
	err := s.r.queryRow(ctx, `SELECT document_id, simhash, text_len FROM document_fingerprints WHERE document_id = ?`, id).
		Scan(&f.DocumentID, &sh, &f.TextLen)
	if err != nil {
		if mapErr(err) == ErrNotFound {
			return AIFingerprint{}, false, nil
		}
		return AIFingerprint{}, false, err
	}
	f.SimHash = u64ptr(sh)
	return f, true, nil
}

// TextSamples returns a prefix of each document's extracted text.
func (s *Store) TextSamples(ctx context.Context, ids []string, max int) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	if max < 1 {
		max = 4000
	}
	vis := access.FromContext(ctx).DocView("documents")
	args := make([]any, 0, len(ids)+1)
	args = append(args, max)
	args = append(args, vis.Args...)
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.r.query(ctx, `SELECT id, substr(content, 1, ?) FROM documents WHERE deleted_at IS NULL AND exclude_from_ai = FALSE AND sensitivity = 'normal' AND `+vis.SQL+` AND id IN (`+placeholders(len(ids))+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, text string
		if err := rows.Scan(&id, &text); err != nil {
			return nil, err
		}
		out[id] = text
	}
	return out, rows.Err()
}

// RecentTextSamples returns text prefixes of the newest eligible documents.
func (s *Store) RecentTextSamples(ctx context.Context, exclude string, limit, max int) (map[string]string, error) {
	if limit < 1 {
		limit = 200
	}
	if max < 1 {
		max = 4000
	}
	vis := access.FromContext(ctx).DocView("documents")
	rows, err := s.r.query(ctx, `SELECT id, substr(content, 1, ?) FROM documents
		WHERE deleted_at IS NULL AND exclude_from_ai = FALSE AND sensitivity = 'normal' AND `+vis.SQL+` AND id <> ?
		ORDER BY updated_at DESC LIMIT ?`, append(append([]any{max}, vis.Args...), exclude, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, text string
		if err := rows.Scan(&id, &text); err != nil {
			return nil, err
		}
		out[id] = text
	}
	return out, rows.Err()
}

// EntityByName finds a correspondent or document type by case-insensitive name.
func (s *Store) EntityByName(ctx context.Context, table, name string) (*NamedEntity, error) {
	checkEntityTable(table)
	q, args := taxSel(ctx, s.entitySelect(table))
	return scanEntity(s.r.queryRow(ctx, q+` WHERE lower(e.name) = lower(?)`, append(args, name)...))
}

// TagIDByName finds a tag id by case-insensitive name.
func (s *Store) TagIDByName(ctx context.Context, name string) (string, error) {
	var id string
	err := s.r.queryRow(ctx, `SELECT id FROM tags WHERE lower(name) = lower(?)`, name).Scan(&id)
	return id, mapErr(err)
}

// ExpiringField is a custom date that looks like a due or expiry date.
type ExpiringField struct {
	DocumentID string `json:"documentId"`
	Title      string `json:"title"`
	Field      string `json:"field"`
	FieldName  string `json:"fieldName"`
	Date       string `json:"date"`
}

// ListExpiring returns date fields whose key or name suggests an expiry,
// due date, renewal, or validity, falling on or before until (YYYY-MM-DD)
// and on or after today.
func (s *Store) ListExpiring(ctx context.Context, today, until string, limit int) ([]ExpiringField, error) {
	if limit < 1 {
		limit = 50
	}
	vis := access.FromContext(ctx).DocView("d")
	rows, err := s.r.query(ctx, `SELECT d.id, d.title, f.key, f.name, fv.value_date
		FROM document_field_values fv
		JOIN field_definitions f ON f.id = fv.field_id
		JOIN documents d ON d.id = fv.document_id
		WHERE d.deleted_at IS NULL AND `+vis.SQL+` AND f.type = 'date' AND fv.value_date IS NOT NULL
		  AND fv.value_date >= ? AND fv.value_date <= ?
		  AND (
		    lower(f.key) LIKE '%expir%' OR lower(f.key) LIKE '%due%' OR lower(f.key) LIKE '%renew%' OR lower(f.key) LIKE '%valid%'
		    OR lower(f.name) LIKE '%expir%' OR lower(f.name) LIKE '%due%' OR lower(f.name) LIKE '%renew%' OR lower(f.name) LIKE '%valid%'
		  )
		ORDER BY fv.value_date, d.title LIMIT ?`, append(append(vis.Args, today, until), limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExpiringField{}
	for rows.Next() {
		var e ExpiringField
		if err := rows.Scan(&e.DocumentID, &e.Title, &e.Field, &e.FieldName, &e.Date); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
