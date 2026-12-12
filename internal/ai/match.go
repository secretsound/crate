package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

// Suggestion sources.
const (
	SourceEmbedding = "embedding"
	SourceLLM       = "llm"
)

// Match actions reported to the UI.
const (
	ActionApplied   = "applied"   // written to the document without asking
	ActionSuggested = "suggested" // pending chip for an existing option
	ActionNew       = "new"       // pending chip proposing an option that does not exist
	ActionBelow     = "below"     // considered, under the suggest threshold (dry run only)
)

// targetSpec describes how one kind of option is matched and applied.
type targetSpec struct {
	name string // store.MatchTag, ...
	// field is the suggestion field prefix, e.g. "tag" -> "tag:<id>".
	field string
	multi bool
	// cap is how many options of a multi-valued target a document may end up
	// with through automatic matching (existing ones count).
	cap       int
	canCreate bool
}

var targetSpecs = []targetSpec{
	{name: store.MatchTag, field: "tag", multi: true, cap: 5, canCreate: true},
	{name: store.MatchEntity, field: "entity", multi: true, cap: 3, canCreate: true},
	{name: store.MatchSender, field: "correspondent", canCreate: true},
	{name: store.MatchKind, field: "documentType", canCreate: true},
	{name: store.MatchFolder, field: "folder"},
}

const maxPendingPerTarget = 5

func specFor(target string) (targetSpec, bool) {
	for _, sp := range targetSpecs {
		if sp.name == target {
			return sp, true
		}
	}
	return targetSpec{}, false
}

// specForField finds the target of a suggestion field like "tag:abc".
func specForField(field string) (targetSpec, bool) {
	prefix, _, ok := strings.Cut(field, ":")
	if !ok {
		return targetSpec{}, false
	}
	for _, sp := range targetSpecs {
		if sp.field == prefix {
			return sp, true
		}
	}
	return targetSpec{}, false
}

func (m MatchTargets) enabled(target string) bool {
	switch target {
	case store.MatchTag:
		return m.Tags
	case store.MatchEntity:
		return m.Entities
	case store.MatchSender:
		return m.Senders
	case store.MatchKind:
		return m.Kinds
	case store.MatchFolder:
		return m.Folders
	}
	return false
}

// Any reports whether at least one target is selected.
func (m MatchTargets) Any() bool {
	for _, sp := range targetSpecs {
		if m.enabled(sp.name) {
			return true
		}
	}
	return false
}

// List returns the selected targets in a stable order.
func (m MatchTargets) List() []string {
	var out []string
	for _, sp := range targetSpecs {
		if m.enabled(sp.name) {
			out = append(out, sp.name)
		}
	}
	return out
}

// optionRef is one existing taxonomy option.
type optionRef struct {
	Target string
	ID     string
	Name   string
	// Text is what gets embedded: the name plus notes when there are any.
	Text string
}

// scoredOption is an option with its match score against one document.
type scoredOption struct {
	optionRef
	Score     float64
	NameScore float64
	VoteScore float64
}

// MatchItem is one decision about one option.
type MatchItem struct {
	Target    string  `json:"target"`
	OptionID  string  `json:"optionId,omitempty"`
	Name      string  `json:"name"`
	Score     float64 `json:"score"`
	NameScore float64 `json:"nameScore,omitempty"`
	VoteScore float64 `json:"voteScore,omitempty"`
	Source    string  `json:"source"`
	Action    string  `json:"action"`
	Field     string  `json:"field,omitempty"`
}

// MatchReport is the outcome of matching one document.
type MatchReport struct {
	DocumentID string      `json:"documentId"`
	Title      string      `json:"title"`
	Items      []MatchItem `json:"items"`
	// Skipped explains why nothing ran (excluded document, AI off, no model).
	Skipped string `json:"skipped,omitempty"`
	// Notes lists non-fatal problems, e.g. the language model being unreachable.
	Notes []string `json:"notes,omitempty"`
	// Thresholds echoes the settings the decision was made with.
	AutoApplyThreshold float64 `json:"autoApplyThreshold"`
	SuggestThreshold   float64 `json:"suggestThreshold"`
	DryRun             bool    `json:"dryRun"`
}

// matchingActive reports whether the matching pipeline has a model to work
// with and something to match.
func (c Config) matchingActive() bool {
	return c.Enabled && c.Matching.Targets.Any() &&
		(c.Embedding.Configured() || (c.Language.Configured() && c.Matching.UseLanguageModel))
}

// --- scoring (pure) ---

// calibrate maps a raw cosine similarity between a document and a short
// option name onto 0..1. Real embedding models put a document and a matching
// label around 0.45-0.7 and unrelated ones below 0.3, so 0.30 maps to 0 and
// 0.75 to 1.
func calibrate(cos float64) float64 {
	return clamp01((cos - 0.30) / 0.45)
}

func clamp01(x float64) float64 {
	if x < 0 || math.IsNaN(x) {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}

// Neighbor vote parameters.
const (
	voteK            = 10  // nearest labeled documents considered
	voteMinSim       = 0.5 // closer than this does not count as a neighbor
	voteFullSupport  = 3   // neighbors needed for a vote to count in full
	nameWeight       = 0.35
	voteWeight       = 0.65
	llmMinConfidence = 0.3
)

type neighbor struct {
	Sim    float64
	Labels []string
}

// knnVotes turns the nearest labeled documents into a score per option: the
// similarity-weighted share of neighbors carrying the option, shrunk when
// there are fewer than voteFullSupport neighbors so one lookalike cannot
// decide alone. The second result is how many neighbors were used.
func knnVotes(neighbors []neighbor) (map[string]float64, int) {
	ns := make([]neighbor, 0, len(neighbors))
	for _, n := range neighbors {
		if n.Sim >= voteMinSim && len(n.Labels) > 0 {
			ns = append(ns, n)
		}
	}
	sort.Slice(ns, func(i, j int) bool { return ns[i].Sim > ns[j].Sim })
	if len(ns) > voteK {
		ns = ns[:voteK]
	}
	if len(ns) == 0 {
		return nil, 0
	}
	var total float64
	sums := map[string]float64{}
	for _, n := range ns {
		w := math.Pow(n.Sim, 4)
		total += w
		seen := map[string]bool{}
		for _, id := range n.Labels {
			if !seen[id] {
				seen[id] = true
				sums[id] += w
			}
		}
	}
	support := math.Min(1, float64(len(ns))/voteFullSupport)
	out := make(map[string]float64, len(sums))
	for id, v := range sums {
		out[id] = v / total * support
	}
	return out, len(ns)
}

// combine merges option-name similarity with the neighbor vote. With no
// labeled neighbors the name similarity stands alone. Otherwise a strong name
// match is never lowered by the vote, and a strong vote with a weakly related
// name reaches only the suggestion band (0.65 of the way), not auto-apply.
func combine(nameScore, vote float64, haveVotes bool) float64 {
	if !haveVotes {
		return nameScore
	}
	return math.Max(nameScore, nameWeight*nameScore+voteWeight*vote)
}

type routing struct {
	Auto    []scoredOption
	Suggest []scoredOption
	// Below are the best options under the suggest threshold, for dry runs.
	Below []scoredOption
}

// Unsure is true when nothing was applied or suggested, so the language
// model may be asked.
func (r routing) Unsure() bool { return len(r.Auto)+len(r.Suggest) == 0 }

// route decides, per option, between auto-apply, a pending suggestion and
// nothing. have is how many options the document already carries.
func route(spec targetSpec, opts []scoredOption, m Matching, have int) routing {
	sorted := append([]scoredOption(nil), opts...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Score != sorted[j].Score {
			return sorted[i].Score > sorted[j].Score
		}
		return sorted[i].Name < sorted[j].Name
	})
	var out routing
	for _, o := range sorted {
		if o.Score < m.SuggestThreshold {
			if len(out.Below) < 3 && o.Score > 0 {
				out.Below = append(out.Below, o)
			}
			continue
		}
		if !spec.multi {
			if len(out.Auto)+len(out.Suggest) > 0 {
				continue
			}
			if o.Score >= m.AutoApplyThreshold {
				out.Auto = append(out.Auto, o)
			} else {
				out.Suggest = append(out.Suggest, o)
			}
			continue
		}
		if o.Score >= m.AutoApplyThreshold && have+len(out.Auto) < spec.cap {
			out.Auto = append(out.Auto, o)
			continue
		}
		if len(out.Suggest) < maxPendingPerTarget {
			out.Suggest = append(out.Suggest, o)
		}
	}
	return out
}

// --- options and their cached vectors ---

func normName(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func textHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

func (s *Service) listOptions(ctx context.Context, target string) ([]optionRef, error) {
	var out []optionRef
	switch target {
	case store.MatchTag:
		tags, err := s.st.ListTags(ctx)
		if err != nil {
			return nil, err
		}
		byID := map[string]string{}
		for _, t := range tags {
			byID[t.ID] = t.Name
		}
		for _, t := range tags {
			text := t.Name
			if t.ParentID != nil && byID[*t.ParentID] != "" {
				text = byID[*t.ParentID] + " / " + t.Name
			}
			out = append(out, optionRef{Target: target, ID: t.ID, Name: t.Name, Text: text})
		}
	case store.MatchEntity:
		people, err := s.st.ListPeople(ctx)
		if err != nil {
			return nil, err
		}
		for _, p := range people {
			text := p.Name
			if p.Type != "" && p.Type != "person" {
				text += " (" + p.Type + ")"
			}
			if p.Relationship != "" {
				text += " - " + p.Relationship
			}
			out = append(out, optionRef{Target: target, ID: p.ID, Name: p.Name, Text: text})
		}
	case store.MatchSender, store.MatchKind:
		table := store.Correspondents
		if target == store.MatchKind {
			table = store.DocumentTypes
		}
		ents, err := s.st.ListEntities(ctx, table)
		if err != nil {
			return nil, err
		}
		for _, e := range ents {
			out = append(out, optionRef{Target: target, ID: e.ID, Name: e.Name, Text: e.Name})
		}
	case store.MatchFolder:
		folders, err := s.st.ListFolders(ctx)
		if err != nil {
			return nil, err
		}
		for _, f := range folders {
			name := f.Path
			if name == "" {
				name = f.Name
			}
			out = append(out, optionRef{Target: target, ID: f.ID, Name: name, Text: strings.ReplaceAll(name, "/", " / ")})
		}
	default:
		return nil, fmt.Errorf("unknown match target %q", target)
	}
	return out, nil
}

// optionVectors returns an embedding for every option, computing only those
// that are missing from the cache, whose text changed (a rename), or that
// were made by a different matching model. Cache rows of deleted options are
// pruned.
func (s *Service) optionVectors(ctx context.Context, p Provider, model, identity, target string, opts []optionRef) (map[string][]float32, error) {
	cached, err := s.st.ListOptionEmbeddings(ctx, target)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]float32, len(opts))
	var stale []optionRef
	for _, o := range opts {
		c, ok := cached[o.ID]
		if ok && c.Model == identity && c.TextHash == textHash(o.Text) {
			if v, err := Decode(c.Embedding); err == nil && len(v) > 0 {
				out[o.ID] = v
				continue
			}
		}
		stale = append(stale, o)
	}
	const batch = 16
	for i := 0; i < len(stale); i += batch {
		part := stale[i:min(i+batch, len(stale))]
		texts := make([]string, len(part))
		for j, o := range part {
			texts[j] = o.Text
		}
		vecs, err := p.Embed(ctx, model, texts)
		if err != nil {
			return nil, err
		}
		if len(vecs) != len(part) {
			return nil, fmt.Errorf("embedding model returned %d vectors for %d options", len(vecs), len(part))
		}
		rows := make([]store.OptionEmbedding, 0, len(part))
		for j, o := range part {
			if len(vecs[j]) == 0 {
				continue
			}
			out[o.ID] = vecs[j]
			rows = append(rows, store.OptionEmbedding{
				OptionID: o.ID, Model: identity, TextHash: textHash(o.Text), Dims: len(vecs[j]), Embedding: Encode(vecs[j]),
			})
		}
		if err := s.st.PutOptionEmbeddings(ctx, target, rows); err != nil {
			return nil, err
		}
	}
	ids := make([]string, len(opts))
	for i, o := range opts {
		ids[i] = o.ID
	}
	if err := s.st.PruneOptionEmbeddings(ctx, target, ids); err != nil {
		return nil, err
	}
	return out, nil
}

// --- document vectors ---

// meansCache keeps per-document mean vectors for a short while so a bulk
// re-run does not reload every chunk for every document.
type meansCache struct {
	mu   sync.Mutex
	at   time.Time
	data map[string][]float32
}

const meansTTL = 45 * time.Second

func (c *meansCache) get(load func() (map[string][]float32, error)) (map[string][]float32, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.data != nil && time.Since(c.at) < meansTTL {
		return c.data, nil
	}
	d, err := load()
	if err != nil {
		return nil, err
	}
	c.data, c.at = d, time.Now()
	return d, nil
}

func (c *meansCache) clear() {
	c.mu.Lock()
	c.data = nil
	c.mu.Unlock()
}

func (s *Service) docMeans(ctx context.Context) (map[string][]float32, error) {
	return s.means.get(func() (map[string][]float32, error) {
		chunks, err := s.st.AllChunks(ctx)
		if err != nil {
			return nil, err
		}
		return meanVectors(chunks), nil
	})
}

func (s *Service) docVector(ctx context.Context, docID string) ([]float32, error) {
	chunks, err := s.st.DocumentChunks(ctx, docID)
	if err != nil {
		return nil, err
	}
	return meanVectors(chunks)[docID], nil
}

// --- the pipeline ---

// matchRun carries what one document's matching needs.
type matchRun struct {
	s        *Service
	doc      *store.Document
	cfg      Config
	text     string
	emb      Provider
	embModel string
	embID    string
	lang     Provider
	docVec   []float32
	dismiss  map[string]bool
}

// PreviewMatch shows what matching would do to a document at the current
// settings without changing anything. The language model is consulted when
// the thresholds call for it.
func (s *Service) PreviewMatch(ctx context.Context, docID string) (MatchReport, error) {
	doc, err := s.st.GetDocument(ctx, docID)
	if err != nil {
		return MatchReport{}, err
	}
	cfg, err := s.LoadConfig(ctx)
	if err != nil {
		return MatchReport{}, err
	}
	rep, err := s.matchDocument(ctx, doc, cfg, true)
	return rep, err
}

// matchDocument runs the pipeline. When dry is false it applies the
// automatic matches and replaces the pending suggestions. The report is valid
// even when an error is returned (the error is a retryable provider failure
// that happened after the embedding-based matches were stored).
func (s *Service) matchDocument(ctx context.Context, doc *store.Document, cfg Config, dry bool) (MatchReport, error) {
	m := cfg.Matching
	rep := MatchReport{
		DocumentID: doc.ID, Title: doc.Title, Items: []MatchItem{},
		AutoApplyThreshold: m.AutoApplyThreshold, SuggestThreshold: m.SuggestThreshold, DryRun: dry,
	}
	switch {
	case !cfg.Enabled:
		rep.Skipped = "AI is off"
		return rep, nil
	case doc.ExcludeFromAI:
		rep.Skipped = "this document is excluded from AI"
		return rep, nil
	case doc.DeletedAt != nil:
		rep.Skipped = "this document is in the trash"
		return rep, nil
	case !m.Targets.Any():
		rep.Skipped = "no matching targets are selected"
		return rep, nil
	}
	run := &matchRun{s: s, doc: doc, cfg: cfg}
	if p, model, err := s.embedder(ctx); err == nil {
		run.emb, run.embModel = p, model
		run.embID = embeddingIdentity(cfg)
		if s.testEmb != nil {
			run.embID = "test|" + model
		}
	} else if !errors.Is(err, ErrNoEmbeddings) && !errors.Is(err, ErrCloudRefused) {
		return rep, err
	}
	if m.UseLanguageModel {
		if p, _, err := s.chatter(ctx); err == nil {
			run.lang = p
		} else if !errors.Is(err, ErrNoLanguage) && !errors.Is(err, ErrCloudRefused) {
			return rep, err
		}
	}
	if run.emb == nil && run.lang == nil {
		rep.Skipped = "no matching model is configured (and the language model fallback is off or missing)"
		return rep, nil
	}
	text, err := s.st.GetDocumentContent(ctx, doc.ID)
	if err != nil {
		return rep, err
	}
	run.text = text
	if run.emb != nil {
		vec, err := s.docVector(ctx, doc.ID)
		if err != nil {
			return rep, err
		}
		if len(vec) == 0 && strings.TrimSpace(text) != "" {
			// Not embedded yet: do it now so matching does not depend on job order.
			if err := s.runEmbed(ctx, doc); err != nil {
				return rep, err
			}
			if vec, err = s.docVector(ctx, doc.ID); err != nil {
				return rep, err
			}
		}
		run.docVec = vec
	}
	if strings.TrimSpace(text) == "" {
		rep.Skipped = "this document has no text"
		return rep, nil
	}
	dismissed, err := s.st.ListSuggestions(ctx, doc.ID, "dismissed")
	if err != nil {
		return rep, err
	}
	run.dismiss = map[string]bool{}
	for _, d := range dismissed {
		run.dismiss[d.Field] = true
	}
	return run.execute(ctx, rep, dry)
}

// labelsOf returns the option ids the document already carries.
func labelsOf(doc *store.Document, target string) []string {
	switch target {
	case store.MatchTag:
		return doc.TagIDs
	case store.MatchEntity:
		return doc.PersonIDs
	case store.MatchSender:
		if doc.CorrespondentID != nil {
			return []string{*doc.CorrespondentID}
		}
	case store.MatchKind:
		if doc.DocumentTypeID != nil {
			return []string{*doc.DocumentTypeID}
		}
	case store.MatchFolder:
		if doc.FolderID != nil {
			return []string{*doc.FolderID}
		}
	}
	return nil
}

type targetState struct {
	spec    targetSpec
	options []optionRef
	have    map[string]bool
	scored  []scoredOption
	routing routing
	skip    bool
}

func (r *matchRun) execute(ctx context.Context, rep MatchReport, dry bool) (MatchReport, error) {
	s, m := r.s, r.cfg.Matching
	var states []*targetState
	var means map[string][]float32
	for _, spec := range targetSpecs {
		if !m.Targets.enabled(spec.name) {
			continue
		}
		st := &targetState{spec: spec, have: map[string]bool{}}
		for _, id := range labelsOf(r.doc, spec.name) {
			st.have[id] = true
		}
		// A document that already has a sender, kind or folder keeps it.
		if !spec.multi && len(st.have) > 0 {
			st.skip = true
		}
		if !st.skip {
			opts, err := s.listOptions(ctx, spec.name)
			if err != nil {
				return rep, err
			}
			st.options = opts
		}
		states = append(states, st)
	}

	for _, st := range states {
		if st.skip || len(st.options) == 0 {
			continue
		}
		if r.emb != nil && len(r.docVec) > 0 {
			if means == nil {
				var err error
				if means, err = s.docMeans(ctx); err != nil {
					return rep, err
				}
			}
			scored, err := r.scoreTarget(ctx, st, means)
			if err != nil {
				return rep, err
			}
			st.scored = scored
		} else {
			// No vectors: candidates for the language model are ordered by
			// how much of the option's name the text contains.
			for _, o := range st.options {
				st.scored = append(st.scored, scoredOption{optionRef: o, Score: 0, NameScore: lexical(o.Name, r.text)})
			}
		}
		avail := make([]scoredOption, 0, len(st.scored))
		for _, o := range st.scored {
			if st.have[o.ID] || r.dismiss[optionField(st.spec, o.ID)] {
				continue
			}
			avail = append(avail, o)
		}
		st.routing = route(st.spec, avail, m, len(st.have))
		st.scored = avail
	}

	var items []store.Suggestion
	applied := 0
	doc := r.doc
	for _, st := range states {
		if st.skip {
			continue
		}
		for _, o := range st.routing.Auto {
			sug := optionSuggestion(st.spec, o, SourceEmbedding)
			sug.Status, sug.Auto = "applied", true
			item := toItem(st.spec, o, SourceEmbedding, ActionApplied)
			if !dry {
				if err := s.applyOne(ctx, doc, sug); err != nil {
					s.log.Warn("auto-apply match", "document", doc.ID, "field", sug.Field, "err", err)
					sug.Status, sug.Auto = "pending", false
					item.Action = ActionSuggested
				} else {
					applied++
					if updated, err := s.st.GetDocument(ctx, doc.ID); err == nil {
						doc = updated
					}
				}
			}
			items = append(items, sug)
			rep.Items = append(rep.Items, item)
		}
		for _, o := range st.routing.Suggest {
			items = append(items, optionSuggestion(st.spec, o, SourceEmbedding))
			rep.Items = append(rep.Items, toItem(st.spec, o, SourceEmbedding, ActionSuggested))
		}
		if dry {
			for _, o := range st.routing.Below {
				rep.Items = append(rep.Items, toItem(st.spec, o, SourceEmbedding, ActionBelow))
			}
		}
	}

	// Language model fallback for targets the embeddings could not decide.
	var llmErr error
	if r.lang != nil {
		var unsure []*targetState
		for _, st := range states {
			if st.skip || !st.routing.Unsure() {
				continue
			}
			if len(st.options) == 0 && !(m.AllowCreateNew && st.spec.canCreate) {
				continue
			}
			unsure = append(unsure, st)
		}
		if len(unsure) > 0 {
			picks, err := r.askLanguageModel(ctx, unsure)
			if err != nil {
				llmErr = err
				rep.Notes = append(rep.Notes, "language model: "+err.Error())
			}
			for _, pk := range picks {
				sug := pk.suggestion()
				items = append(items, sug)
				rep.Items = append(rep.Items, pk.item())
			}
		}
	}

	if !dry {
		if err := s.st.ReplaceMatchSuggestions(ctx, doc.ID, items); err != nil {
			return rep, err
		}
		if applied > 0 && s.broker != nil {
			s.broker.Document("updated", doc.ID)
		}
	}
	sort.SliceStable(rep.Items, func(i, j int) bool {
		a, b := rep.Items[i], rep.Items[j]
		if a.Target != b.Target {
			return targetRank(a.Target) < targetRank(b.Target)
		}
		return a.Score > b.Score
	})
	return rep, llmErr
}

func targetRank(t string) int {
	for i, sp := range targetSpecs {
		if sp.name == t {
			return i
		}
	}
	return len(targetSpecs)
}

// scoreTarget scores every option of a target against the document.
func (r *matchRun) scoreTarget(ctx context.Context, st *targetState, means map[string][]float32) ([]scoredOption, error) {
	s := r.s
	vecs, err := s.optionVectors(ctx, r.emb, r.embModel, r.embID, st.spec.name, st.options)
	if err != nil {
		return nil, err
	}
	labels, err := s.st.LabelsByDocument(ctx, st.spec.name)
	if err != nil {
		return nil, err
	}
	var neighbors []neighbor
	for id, ls := range labels {
		if id == r.doc.ID {
			continue
		}
		mv, ok := means[id]
		if !ok || len(mv) != len(r.docVec) {
			continue
		}
		neighbors = append(neighbors, neighbor{Sim: Cosine(r.docVec, mv), Labels: ls})
	}
	votes, used := knnVotes(neighbors)
	out := make([]scoredOption, 0, len(st.options))
	for _, o := range st.options {
		so := scoredOption{optionRef: o}
		if v, ok := vecs[o.ID]; ok && len(v) == len(r.docVec) {
			so.NameScore = calibrate(Cosine(r.docVec, v))
		}
		so.VoteScore = votes[o.ID]
		so.Score = combine(so.NameScore, so.VoteScore, used > 0)
		out = append(out, so)
	}
	return out, nil
}

// lexical is how much of an option's name appears in the text: 1 for the whole
// name, otherwise the share of its words. It only orders candidates when there
// are no embeddings.
func lexical(name, text string) float64 {
	text = strings.ToLower(text)
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return 0
	}
	if strings.Contains(text, n) {
		return 1
	}
	words := strings.Fields(n)
	hit := 0
	for _, w := range words {
		if len(w) > 2 && strings.Contains(text, w) {
			hit++
		}
	}
	return float64(hit) / float64(len(words)) * 0.5
}

// --- suggestion rows ---

func optionField(spec targetSpec, id string) string { return spec.field + ":" + id }

func newOptionField(spec targetSpec, name string) string {
	return spec.field + ":new:" + normName(name)
}

// matchValue is the JSON stored in a matching suggestion.
type matchValue struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
	New  bool   `json:"new,omitempty"`
	// Type is the entity type for a new entity.
	Type string `json:"type,omitempty"`
}

func optionSuggestion(spec targetSpec, o scoredOption, source string) store.Suggestion {
	val, _ := json.Marshal(matchValue{ID: o.ID, Name: o.Name})
	score := o.Score
	return store.Suggestion{
		Field: optionField(spec, o.ID), Value: val, Label: o.Name, Confidence: &score,
		Status: "pending", Source: source, Target: spec.name,
	}
}

func toItem(spec targetSpec, o scoredOption, source, action string) MatchItem {
	return MatchItem{
		Target: spec.name, OptionID: o.ID, Name: o.Name, Score: round3(o.Score),
		NameScore: round3(o.NameScore), VoteScore: round3(o.VoteScore),
		Source: source, Action: action, Field: optionField(spec, o.ID),
	}
}

func round3(x float64) float64 { return math.Round(x*1000) / 1000 }

// --- jobs and admin actions ---

func (s *Service) handleMatch(ctx context.Context, job *store.Job) error {
	id, err := docID(job)
	if err != nil {
		return err
	}
	doc, err := s.eligible(ctx, id)
	if err != nil || doc == nil {
		return err
	}
	cfg, err := s.LoadConfig(ctx)
	if err != nil {
		return err
	}
	if !cfg.Matching.Targets.Any() {
		s.EnqueueSummary(ctx, doc.ID)
		return nil
	}
	if _, err := s.matchDocument(ctx, doc, cfg, false); err != nil {
		if errors.Is(err, ErrDisabled) || errors.Is(err, ErrCloudRefused) {
			return nil
		}
		return classify(err)
	}
	// The Kind is known now, so the summary can use its extraction schema.
	s.EnqueueSummary(ctx, doc.ID)
	return nil
}

// Rerun scopes.
const (
	RerunAll       = "all"
	RerunUnlabeled = "unlabeled"
)

// RerunMatching queues matching for every eligible document ("all") or only
// those missing a label for a selected target ("unlabeled"). It returns how
// many jobs were queued.
func (s *Service) RerunMatching(ctx context.Context, scope string) (int, error) {
	if scope != RerunAll && scope != RerunUnlabeled {
		return 0, fmt.Errorf("scope must be %s or %s", RerunAll, RerunUnlabeled)
	}
	cfg, err := s.LoadConfig(ctx)
	if err != nil {
		return 0, err
	}
	if !cfg.Enabled {
		return 0, ErrDisabled
	}
	if !cfg.Embedding.Configured() && !(cfg.Language.Configured() && cfg.Matching.UseLanguageModel) {
		return 0, ErrNoLanguage
	}
	if !cfg.Matching.Targets.Any() {
		return 0, errors.New("select at least one matching target first")
	}
	ids, err := s.st.ListMatchableDocuments(ctx, scope == RerunUnlabeled, cfg.Matching.Targets.List())
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		if _, err := s.enqueueJob(ctx, JobMatch, id); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// Activity summarizes recent matching.
type Activity struct {
	Days int `json:"days"`
	store.SuggestionActivity
}

// MatchActivity counts matching outcomes of the last days.
func (s *Service) MatchActivity(ctx context.Context, days int) (Activity, error) {
	if days < 1 {
		days = 7
	}
	a, err := s.st.MatchActivity(ctx, time.Now().Add(-time.Duration(days)*24*time.Hour))
	return Activity{Days: days, SuggestionActivity: a}, err
}
