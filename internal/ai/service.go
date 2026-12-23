// Package ai is Crate's provider layer: metadata suggestions, embeddings,
// semantic search, and archive chat. Everything is off until a provider is
// enabled in settings.
//
// Embeddings are stored as little-endian float32 blobs. The default SQLite
// driver (ncruces, no CGO) ships FTS5 but not sqlite-vec, so that build ranks
// blobs in this process. If vec_distance_cosine is present it is used instead.
// Postgres uses pgvector when the extension can be created, and the same blob
// ranking otherwise. Loading every blob to rank is the limitation of the
// fallback; it is fine for a home archive and slow once the chunk count is
// very large.
package ai

import (
	"context"
	"errors"
	"html"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/gate"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/search"
	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/store"
)

// Job types handled by Service.
const (
	JobSuggest   = "ai_suggest"
	JobEmbed     = "ai_embed"
	JobNeighbors = "ai_neighbors"
	JobMatch     = "ai_match"
)

// Enqueuer queues background jobs.
type Enqueuer interface {
	Enqueue(ctx context.Context, typ string, documentID *string, payload any) (*store.Job, error)
}

// Service runs AI work.
type Service struct {
	st     *store.Store
	box    *secrets.Box
	http   *http.Client
	log    *slog.Logger
	queue  Enqueuer
	broker *events.Broker
	means  meansCache
	// lowRes disables automatic AI jobs (CRATE_LOW_RESOURCE).
	lowRes bool
	// roleSlots serializes a role's calls when that role's switch is on.
	roleSlots map[string]*gate.Gate

	// Test seams: when set they replace the configured providers.
	testEmb      Provider
	testEmbModel string
	testLLM      Provider
}

// New returns a service. box encrypts provider API keys.
func New(st *store.Store, box *secrets.Box, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	s := &Service{
		st: st, box: box, log: log,
		roleSlots: newRoleSlots(),
		http: &http.Client{
			Timeout: 90 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	setApplier(s.Apply)
	return s
}

// Register adds job handlers. Call before the queue runs.
func (s *Service) Register(q *jobs.Queue) {
	q.Register(JobSuggest, s.handleSuggest)
	q.Register(JobEmbed, s.handleEmbed)
	q.Register(JobNeighbors, s.handleNeighbors)
	q.Register(JobMatch, s.handleMatch)
	q.Register(JobSummarize, s.handleSummarize)
	q.Register(JobTranslate, s.handleTranslate)
	s.queue = q
}

// Bind subscribes to document-processed events so ingest enqueues AI work.
func (s *Service) Bind(b *events.Broker) {
	s.broker = b
	if b != nil {
		b.OnDomain(s.onDomain)
	}
}

func (s *Service) onDomain(ev events.DomainEvent) {
	if ev.Type != events.DocumentProcessed || ev.DocumentID == "" {
		return
	}
	s.EnqueueProcessed(context.Background(), ev.DocumentID)
}

// SetLowResource turns off the automatic AI jobs that follow processing
// (neighbors, suggestions, embeddings, matching). Jobs an admin starts by
// hand still run.
func (s *Service) SetLowResource(v bool) { s.lowRes = v }

// EnqueueProcessed queues neighbor ranking and, when AI is on and the
// document is not excluded, suggestion and embedding jobs.
func (s *Service) EnqueueProcessed(ctx context.Context, docID string) {
	if s.lowRes {
		return
	}
	s.enqueue(ctx, JobNeighbors, docID)
	cfg, err := s.LoadConfig(ctx)
	if err != nil || !cfg.Enabled {
		return
	}
	doc, err := s.st.GetDocument(ctx, docID)
	if err != nil || doc.DeletedAt != nil || s.st.ExcludedFromAI(ctx, doc) {
		return
	}
	s.enqueue(ctx, JobSuggest, docID)
	if cfg.Embedding.Configured() {
		// The embed job queues matching when it finishes.
		s.enqueue(ctx, JobEmbed, docID)
	} else if cfg.matchingActive() {
		s.enqueue(ctx, JobMatch, docID)
	} else {
		s.EnqueueSummary(ctx, docID)
	}
}

// EnqueueSuggest queues a suggestion job.
func (s *Service) EnqueueSuggest(ctx context.Context, docID string) (*store.Job, error) {
	return s.enqueueJob(ctx, JobSuggest, docID)
}

// Forget drops stored AI data for a document.
func (s *Service) Forget(ctx context.Context, docID string) error {
	_ = s.st.DeleteDocumentSummary(ctx, docID)
	_ = s.st.DeleteTranslation(ctx, docID, "")
	return s.st.ClearAIData(ctx, docID)
}

func (s *Service) enqueue(ctx context.Context, typ, docID string) {
	if _, err := s.enqueueJob(ctx, typ, docID); err != nil {
		s.log.Warn("enqueue ai job", "type", typ, "document", docID, "err", err)
	}
}

func (s *Service) enqueueJob(ctx context.Context, typ, docID string) (*store.Job, error) {
	if s.queue == nil {
		return nil, errors.New("job queue is not configured")
	}
	return s.queue.Enqueue(ctx, typ, &docID, map[string]string{"documentId": docID})
}

// Test checks every configured model, used when no role is named.
func (s *Service) Test(ctx context.Context) ([]TestResult, error) {
	cfg, err := s.LoadConfig(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, ErrDisabled
	}
	var out []TestResult
	for _, role := range []string{RoleLanguage, RoleEmbedding} {
		r := cfg.Language
		if role == RoleEmbedding {
			r = cfg.Embedding
		}
		if !r.Configured() {
			continue
		}
		res, err := s.TestRole(ctx, role, nil)
		if err != nil {
			return out, err
		}
		out = append(out, res)
	}
	if len(out) == 0 {
		return nil, ErrNoLanguage
	}
	return out, nil
}

// Search runs keyword, semantic, or hybrid search.
func (s *Service) Search(ctx context.Context, raw, mode, folderID, tagID string, limit int) ([]store.SearchHit, int, error) {
	if limit < 1 {
		limit = 50
	}
	switch mode {
	case "", "keyword":
		return s.st.Search.Search(ctx, store.SearchParams{Query: search.Parse(raw), FolderID: folderID, TagID: tagID, Limit: limit})
	case "semantic":
		if strings.TrimSpace(raw) == "" {
			return nil, 0, errors.New("query is required for semantic search")
		}
		hits, err := s.semanticHits(ctx, raw, folderID, tagID, limit)
		if err != nil {
			return nil, 0, err
		}
		return hits, len(hits), nil
	case "hybrid":
		kwLimit := limit * 4
		if kwLimit > 100 {
			kwLimit = 100
		}
		keyword, _, err := s.st.Search.Search(ctx, store.SearchParams{Query: search.Parse(raw), FolderID: folderID, TagID: tagID, Limit: kwLimit})
		if err != nil {
			return nil, 0, err
		}
		var vector []store.SearchHit
		if strings.TrimSpace(raw) != "" {
			vector, err = s.semanticHits(ctx, raw, folderID, tagID, kwLimit)
			if err != nil && !errors.Is(err, ErrDisabled) && !errors.Is(err, ErrNoEmbeddings) {
				s.log.Debug("hybrid semantic leg skipped", "err", err)
			}
			if err != nil {
				vector = nil
			}
		}
		ids := MergeHybrid(hitIDs(keyword), hitIDs(vector), limit)
		return mergeHits(ids, keyword, vector), len(ids), nil
	default:
		return nil, 0, errors.New("mode must be keyword, semantic, or hybrid")
	}
}

func hitIDs(hits []store.SearchHit) []string {
	ids := make([]string, 0, len(hits))
	for _, h := range hits {
		if h.Document != nil {
			ids = append(ids, h.Document.ID)
		}
	}
	return ids
}

func mergeHits(ids []string, lists ...[]store.SearchHit) []store.SearchHit {
	byID := map[string]store.SearchHit{}
	for _, list := range lists {
		for _, h := range list {
			if h.Document == nil {
				continue
			}
			cur, ok := byID[h.Document.ID]
			if !ok {
				byID[h.Document.ID] = h
				continue
			}
			// Keyword hits are listed first and keep their highlighted snippet.
			// The vector hit contributes the passage that the score refers to.
			if cur.Score == 0 && h.Score > 0 {
				cur.Score = h.Score
			}
			if cur.Page == nil && h.Page != nil {
				cur.Page = h.Page
			}
			if cur.Excerpt == "" && h.Excerpt != "" {
				cur.Excerpt = h.Excerpt
			}
			byID[h.Document.ID] = cur
		}
	}
	out := make([]store.SearchHit, 0, len(ids))
	for _, id := range ids {
		if h, ok := byID[id]; ok {
			out = append(out, h)
		}
	}
	return out
}

func (s *Service) semanticHits(ctx context.Context, raw, folderID, tagID string, limit int) ([]store.SearchHit, error) {
	p, model, err := s.embedder(ctx)
	if err != nil {
		return nil, err
	}
	vecs, err := p.Embed(ctx, model, []string{raw})
	if err != nil {
		return nil, err
	}
	if len(vecs) == 0 || len(vecs[0]) == 0 {
		return nil, errors.New("embedding model returned an empty vector")
	}
	chunks, err := s.similarChunks(ctx, vecs[0], limit*4)
	if err != nil {
		return nil, err
	}
	best := map[string]store.ChunkHit{}
	for _, c := range chunks {
		cur, ok := best[c.DocumentID]
		if !ok || c.Score > cur.Score {
			best[c.DocumentID] = c
		}
	}
	type pair struct {
		id    string
		score float64
	}
	pairs := make([]pair, 0, len(best))
	for id, c := range best {
		pairs = append(pairs, pair{id, c.Score})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].score != pairs[j].score {
			return pairs[i].score > pairs[j].score
		}
		return pairs[i].id < pairs[j].id
	})
	ids := make([]string, len(pairs))
	for i, p := range pairs {
		ids[i] = p.id
	}
	docs, err := s.st.GetDocumentsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := map[string]*store.Document{}
	for _, d := range docs {
		byID[d.ID] = d
	}
	var folderSet map[string]bool
	if folderID != "" {
		folderSet, err = s.folderIDs(ctx, folderID)
		if err != nil {
			return nil, err
		}
	}
	hits := []store.SearchHit{}
	for _, id := range ids {
		d := byID[id]
		if d == nil || d.DeletedAt != nil || s.st.ExcludedFromAI(ctx, d) {
			continue
		}
		if folderSet != nil && (d.FolderID == nil || !folderSet[*d.FolderID]) {
			continue
		}
		if tagID != "" && !contains(d.TagIDs, tagID) {
			continue
		}
		chunk := best[id]
		excerpt := clip(chunk.Content, 800)
		snip := html.EscapeString(clip(excerpt, 240))
		hits = append(hits, store.SearchHit{
			Document: d, Snippet: snip, Excerpt: excerpt, Score: chunk.Score, Page: chunk.Page,
		})
		if len(hits) >= limit {
			break
		}
	}
	return hits, nil
}

func contains(ss []string, v string) bool {
	for _, s := range ss {
		if s == v {
			return true
		}
	}
	return false
}

func (s *Service) folderIDs(ctx context.Context, folderID string) (map[string]bool, error) {
	return s.st.FolderIDs(ctx, folderID)
}

func (s *Service) similarChunks(ctx context.Context, vec []float32, limit int) ([]store.ChunkHit, error) {
	if limit < 1 {
		limit = 8
	}
	backend := s.st.VectorBackend(ctx)
	if backend != "blob" {
		hits, err := s.st.SearchSimilarChunks(ctx, backend, Encode(vec), Literal(vec), len(vec), limit)
		if err == nil {
			return hits, nil
		}
		s.log.Debug("vector index query failed; ranking blobs", "backend", backend, "err", err)
	}
	return s.rankBlobs(ctx, vec, limit)
}

func (s *Service) rankBlobs(ctx context.Context, vec []float32, limit int) ([]store.ChunkHit, error) {
	rows, err := s.st.AllChunks(ctx)
	if err != nil {
		return nil, err
	}
	type scored struct {
		row   store.ChunkRow
		score float64
	}
	var best []scored
	for _, row := range rows {
		if row.Dims != len(vec) {
			continue
		}
		emb, err := Decode(row.Embedding)
		if err != nil {
			continue
		}
		score := Cosine(vec, emb)
		if score <= 0 {
			continue
		}
		best = append(best, scored{row, score})
	}
	for i := 1; i < len(best); i++ {
		for j := i; j > 0 && best[j].score > best[j-1].score; j-- {
			best[j], best[j-1] = best[j-1], best[j]
		}
	}
	if len(best) > limit {
		best = best[:limit]
	}
	out := make([]store.ChunkHit, len(best))
	for i, b := range best {
		out[i] = store.ChunkHit{ID: b.row.ID, DocumentID: b.row.DocumentID, Page: b.row.Page, Content: b.row.Content, Score: b.score}
	}
	return out, nil
}
