package ai

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/crate-docs/crate/internal/store"
)

// fakeEmb embeds text as keyword counts, so tests control similarity exactly:
// a text containing only "acme" is identical to the option "Acme"; a text
// containing "acme tax dog" is 0.577 similar to it.
type fakeEmb struct {
	mu    sync.Mutex
	texts []string
}

var fakeKeywords = []string{"acme", "tax", "dog", "bank", "rent"}

func (f *fakeEmb) Name() string { return "fake" }
func (f *fakeEmb) Complete(context.Context, Completion) (string, error) {
	return "", fmt.Errorf("fakeEmb cannot chat")
}
func (f *fakeEmb) Embed(_ context.Context, _ string, texts []string) ([][]float32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]float32, len(texts))
	for i, t := range texts {
		f.texts = append(f.texts, t)
		lower := strings.ToLower(t)
		v := make([]float32, len(fakeKeywords))
		for j, kw := range fakeKeywords {
			if strings.Contains(lower, kw) {
				v[j] = 1
			}
		}
		out[i] = v
	}
	return out, nil
}

func (f *fakeEmb) count(text string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, t := range f.texts {
		if t == text {
			n++
		}
	}
	return n
}

func (f *fakeEmb) reset() {
	f.mu.Lock()
	f.texts = nil
	f.mu.Unlock()
}

type fakeLLM struct {
	reply string
	err   error
	calls int
	last  Completion
}

func (f *fakeLLM) Name() string { return "fake" }
func (f *fakeLLM) Complete(_ context.Context, c Completion) (string, error) {
	f.calls++
	f.last = c
	return f.reply, f.err
}
func (f *fakeLLM) Embed(context.Context, string, []string) ([][]float32, error) {
	return nil, ErrNoEmbeddings
}

type matchEnv struct {
	t   *testing.T
	ctx context.Context
	svc *Service
	st  *store.Store
	emb *fakeEmb
	llm *fakeLLM
	n   int
}

func newMatchEnv(t *testing.T, tune func(*Config)) *matchEnv {
	t.Helper()
	svc := newSvc(t)
	e := &matchEnv{t: t, ctx: context.Background(), svc: svc, st: svc.st, emb: &fakeEmb{}, llm: &fakeLLM{reply: "{}"}}
	svc.testEmb, svc.testEmbModel, svc.testLLM = e.emb, "fake-1", e.llm
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.Embedding = Role{Provider: "ollama", Model: "fake-1"}
	cfg.Language = Role{Provider: "ollama", Model: "fake-llm"}
	if tune != nil {
		tune(&cfg)
	}
	if err := svc.SaveConfig(e.ctx, cfg); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *matchEnv) cfg() Config {
	cfg, err := e.svc.LoadConfig(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return cfg
}

func (e *matchEnv) doc(title, text string) *store.Document {
	e.t.Helper()
	e.n++
	key := fmt.Sprintf("k-%d", e.n)
	d := &store.Document{Title: title, OriginalFilename: title + ".pdf", MimeType: "application/pdf", Checksum: key, Status: store.StatusReady, OriginalKey: key}
	if err := e.st.CreateDocument(e.ctx, d); err != nil {
		e.t.Fatal(err)
	}
	if err := e.st.SaveProcessingResult(e.ctx, d.ID, store.ProcessingResult{Content: text}); err != nil {
		e.t.Fatal(err)
	}
	got, err := e.st.GetDocument(e.ctx, d.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

func (e *matchEnv) tag(name string) string {
	e.t.Helper()
	tg, err := e.st.CreateTag(e.ctx, name, "", nil)
	if err != nil {
		e.t.Fatal(err)
	}
	return tg.ID
}

func (e *matchEnv) sender(name string) string {
	e.t.Helper()
	en, err := e.st.CreateEntity(e.ctx, store.Correspondents, name)
	if err != nil {
		e.t.Fatal(err)
	}
	return en.ID
}

func (e *matchEnv) setTags(docID string, ids ...string) {
	e.t.Helper()
	if err := e.st.UpdateDocument(e.ctx, docID, store.DocumentPatch{TagIDs: optSlice(ids)}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *matchEnv) run(d *store.Document) MatchReport {
	e.t.Helper()
	fresh, err := e.st.GetDocument(e.ctx, d.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	rep, err := e.svc.matchDocument(e.ctx, fresh, e.cfg(), false)
	if err != nil {
		e.t.Fatalf("match: %v", err)
	}
	return rep
}

func (e *matchEnv) reload(id string) *store.Document {
	d, err := e.st.GetDocument(e.ctx, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return d
}

func (e *matchEnv) suggestions(docID, status string) []store.Suggestion {
	e.t.Helper()
	s, err := e.st.ListSuggestions(e.ctx, docID, status)
	if err != nil {
		e.t.Fatal(err)
	}
	return s
}

func (e *matchEnv) tagNames() []string {
	tags, _ := e.st.ListTags(e.ctx)
	var out []string
	for _, tg := range tags {
		out = append(out, tg.Name)
	}
	return out
}

func find(items []MatchItem, target, name string) *MatchItem {
	for i := range items {
		if items[i].Target == target && items[i].Name == name {
			return &items[i]
		}
	}
	return nil
}

// --- pure scoring and routing ---

func TestRouteSplitsAtThresholds(t *testing.T) {
	spec, _ := specFor(store.MatchTag)
	m := DefaultMatching()
	opt := func(name string, score float64) scoredOption {
		return scoredOption{optionRef: optionRef{ID: name, Name: name}, Score: score}
	}
	r := route(spec, []scoredOption{opt("at-auto", 0.82), opt("just-under", 0.8199), opt("at-suggest", 0.60), opt("under", 0.5999), opt("low", 0.1)}, m, 0)
	names := func(os []scoredOption) string {
		var s []string
		for _, o := range os {
			s = append(s, o.Name)
		}
		return strings.Join(s, ",")
	}
	if names(r.Auto) != "at-auto" {
		t.Errorf("auto = %s", names(r.Auto))
	}
	if names(r.Suggest) != "just-under,at-suggest" {
		t.Errorf("suggest = %s", names(r.Suggest))
	}
	if r.Unsure() {
		t.Error("not unsure")
	}
	if !route(spec, []scoredOption{opt("under", 0.5999)}, m, 0).Unsure() {
		t.Error("below the suggest threshold is unsure")
	}
	if !route(spec, nil, m, 0).Unsure() {
		t.Error("no options is unsure")
	}
}

func TestRouteSingleValuedTargetsTakeOneOption(t *testing.T) {
	spec, _ := specFor(store.MatchSender)
	opts := []scoredOption{
		{optionRef: optionRef{ID: "a", Name: "A"}, Score: 0.95},
		{optionRef: optionRef{ID: "b", Name: "B"}, Score: 0.90},
		{optionRef: optionRef{ID: "c", Name: "C"}, Score: 0.70},
	}
	r := route(spec, opts, DefaultMatching(), 0)
	if len(r.Auto) != 1 || r.Auto[0].ID != "a" || len(r.Suggest) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestRouteCapDowngradesExtraAutoAppliesToSuggestions(t *testing.T) {
	spec, _ := specFor(store.MatchTag)
	var opts []scoredOption
	for i := 0; i < 7; i++ {
		opts = append(opts, scoredOption{optionRef: optionRef{ID: fmt.Sprint(i), Name: fmt.Sprint(i)}, Score: 0.99 - float64(i)/100})
	}
	r := route(spec, opts, DefaultMatching(), 2) // already has 2 of max 5
	if len(r.Auto) != 3 || len(r.Suggest) != 4 {
		t.Fatalf("auto %d suggest %d", len(r.Auto), len(r.Suggest))
	}
}

func TestKNNVotesWeighAndShrink(t *testing.T) {
	votes, used := knnVotes([]neighbor{
		{Sim: 0.95, Labels: []string{"a"}}, {Sim: 0.9, Labels: []string{"a"}}, {Sim: 0.9, Labels: []string{"a", "b"}},
		{Sim: 0.3, Labels: []string{"z"}}, // too far to count
	})
	if used != 3 || votes["z"] != 0 {
		t.Fatalf("used %d votes %v", used, votes)
	}
	if votes["a"] < 0.99 || votes["b"] <= 0 || votes["b"] >= 0.5 {
		t.Fatalf("votes %v", votes)
	}
	// One lookalike alone is shrunk to a third.
	one, _ := knnVotes([]neighbor{{Sim: 0.99, Labels: []string{"a"}}})
	if one["a"] > 0.34 || one["a"] < 0.3 {
		t.Fatalf("single neighbor vote %v", one)
	}
	if v, n := knnVotes(nil); v != nil || n != 0 {
		t.Fatal("no neighbors")
	}
	if combine(0.9, 0, true) != 0.9 {
		t.Fatal("a strong name match is never lowered by votes")
	}
	if got := combine(0, 1, true); got >= DefaultAutoApply || got < DefaultSuggest {
		t.Fatalf("votes alone should land in the suggestion band, got %v", got)
	}
}

// --- the pipeline ---

func TestMatchRoutesAutoSuggestAndLLM(t *testing.T) {
	e := newMatchEnv(t, func(c *Config) { c.Matching.Targets = MatchTargets{Tags: true} })
	acme := e.tag("Acme")
	e.tag("Taxes")
	e.llm.reply = `{}`

	// Identical to the "Acme" option: scores 1, applied without asking.
	d1 := e.doc("Invoice", "acme")
	rep := e.run(d1)
	it := find(rep.Items, store.MatchTag, "Acme")
	if it == nil || it.Action != ActionApplied || it.Source != SourceEmbedding || it.Score < 0.99 {
		t.Fatalf("items = %+v", rep.Items)
	}
	if got := e.reload(d1.ID).TagIDs; len(got) != 1 || got[0] != acme {
		t.Fatalf("tags = %v", got)
	}
	applied := e.suggestions(d1.ID, "applied")
	if len(applied) != 1 || !applied[0].Auto || applied[0].Source != SourceEmbedding || applied[0].Target != store.MatchTag || applied[0].Confidence == nil || *applied[0].Confidence < 0.99 {
		t.Fatalf("applied log = %+v", applied)
	}
	if e.llm.calls != 0 {
		t.Fatalf("a confident match must not call the language model (%d calls)", e.llm.calls)
	}

	// cos = 0.577 -> 0.616: between the thresholds, so a pending chip only.
	d2 := e.doc("Mixed", "acme tax dog")
	rep = e.run(d2)
	it = find(rep.Items, store.MatchTag, "Acme")
	if it == nil || it.Action != ActionSuggested || it.Score < 0.6 || it.Score >= 0.82 {
		t.Fatalf("items = %+v", rep.Items)
	}
	if len(e.reload(d2.ID).TagIDs) != 0 {
		t.Fatal("a mid score must not be applied")
	}
	pend := e.suggestions(d2.ID, "pending")
	if len(pend) == 0 || pend[0].Source != SourceEmbedding || pend[0].IsNew || pend[0].Auto {
		t.Fatalf("pending = %+v", pend)
	}
	if e.llm.calls != 0 {
		t.Fatalf("a suggestion needs no language model (%d calls)", e.llm.calls)
	}
}

func TestMatchFallsBackToLanguageModelWhenUnsure(t *testing.T) {
	e := newMatchEnv(t, nil)
	e.tag("Acme")
	taxes := e.tag("Taxes")
	e.llm.reply = `{"tag":{"picks":[{"name":"Taxes","confidence":0.7}],"new":[{"name":"Pets","confidence":0.8}]},
		"sender":{"new":[{"name":"Happy Paws","confidence":0.9}]}}`

	d := e.doc("Vet bill", "dog food and a vet visit") // only "dog": similar to no option
	rep := e.run(d)
	if e.llm.calls != 1 {
		t.Fatalf("llm calls = %d", e.llm.calls)
	}
	if !strings.Contains(e.llm.last.Messages[0].Content, "Acme") || !strings.Contains(e.llm.last.Messages[0].Content, "dog food") {
		t.Fatalf("prompt lacks excerpt or candidates: %s", e.llm.last.Messages[0].Content)
	}
	pick := find(rep.Items, store.MatchTag, "Taxes")
	if pick == nil || pick.Action != ActionSuggested || pick.Source != SourceLLM || pick.Score != 0.7 || pick.OptionID != taxes {
		t.Fatalf("pick = %+v (%+v)", pick, rep.Items)
	}
	nw := find(rep.Items, store.MatchTag, "Pets")
	if nw == nil || nw.Action != ActionNew || nw.OptionID != "" {
		t.Fatalf("new = %+v", nw)
	}
	pending := e.suggestions(d.ID, "pending")
	var gotNew, gotPick, gotSender bool
	for _, s := range pending {
		switch {
		case s.Label == "Pets" && s.IsNew && s.Source == SourceLLM:
			gotNew = true
		case s.Label == "Taxes" && !s.IsNew && s.Source == SourceLLM:
			gotPick = true
		case s.Label == "Happy Paws" && s.IsNew && s.Target == store.MatchSender:
			gotSender = true
		}
	}
	if !gotNew || !gotPick || !gotSender {
		t.Fatalf("pending = %+v", pending)
	}
	if len(e.reload(d.ID).TagIDs) != 0 {
		t.Fatal("language model picks are suggestions, never applied")
	}
}

func TestNeverAutoCreatesNewOptions(t *testing.T) {
	e := newMatchEnv(t, nil)
	e.tag("Acme")
	e.llm.reply = `{"tag":{"new":[{"name":"Pets","confidence":0.99}]},"sender":{"new":[{"name":"Happy Paws","confidence":0.99}]},
		"entity":{"new":[{"name":"Rex","type":"pet","confidence":0.99}]}}`
	d := e.doc("Vet bill", "dog")
	e.run(d)
	for _, name := range e.tagNames() {
		if name == "Pets" {
			t.Fatal("a proposed tag was created without being accepted")
		}
	}
	if ents, _ := e.st.ListEntities(e.ctx, store.Correspondents); len(ents) != 0 {
		t.Fatalf("senders = %v", ents)
	}
	if people, _ := e.st.ListPeople(e.ctx); len(people) != 0 {
		t.Fatalf("people = %v", people)
	}

	// The automation path (apply everything) skips "New" proposals too.
	res, err := e.svc.Apply(e.ctx, d.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Applied) != 0 {
		t.Fatalf("implicit apply created options: %+v", res)
	}
	if len(e.tagNames()) != 1 {
		t.Fatalf("tags = %v", e.tagNames())
	}

	tagSpec, _ := specFor(store.MatchTag)
	senderSpec, _ := specFor(store.MatchSender)
	// Accepting one by name is the user's decision: it is created and attached.
	res, err = e.svc.Apply(e.ctx, d.ID, []string{newOptionField(tagSpec, "Pets"), newOptionField(senderSpec, "Happy Paws")})
	if err != nil || len(res.Errors) != 0 {
		t.Fatalf("accept: %v %+v", err, res)
	}
	got := e.reload(d.ID)
	if len(got.TagIDs) != 1 || got.CorrespondentID == nil {
		t.Fatalf("doc = tags %v sender %v", got.TagIDs, got.CorrespondentID)
	}
	if len(e.tagNames()) != 2 {
		t.Fatalf("tags = %v", e.tagNames())
	}
}

func TestAllowCreateNewOffDropsProposals(t *testing.T) {
	e := newMatchEnv(t, func(c *Config) { c.Matching.AllowCreateNew = false })
	e.tag("Acme")
	e.llm.reply = `{"tag":{"new":[{"name":"Pets","confidence":0.9}]}}`
	d := e.doc("Vet bill", "dog")
	rep := e.run(d)
	if find(rep.Items, store.MatchTag, "Pets") != nil {
		t.Fatalf("proposal kept: %+v", rep.Items)
	}
	if !strings.Contains(e.llm.last.Messages[0].Content, "existing options only") {
		t.Fatalf("prompt should forbid new options: %s", e.llm.last.Messages[0].Content)
	}
}

func TestUseLanguageModelOffNeverCallsIt(t *testing.T) {
	e := newMatchEnv(t, func(c *Config) { c.Matching.UseLanguageModel = false })
	e.tag("Acme")
	e.llm.reply = `{"tag":{"new":[{"name":"Pets","confidence":0.9}]}}`
	rep := e.run(e.doc("Vet bill", "dog"))
	if e.llm.calls != 0 || len(rep.Items) != 0 {
		t.Fatalf("calls %d items %+v", e.llm.calls, rep.Items)
	}
}

func TestLLMNamesAreCheckedAgainstWhatExists(t *testing.T) {
	e := newMatchEnv(t, nil)
	e.tag("Acme")
	have := e.tag("Taxes")
	// "acme" (different case) is a pick, not a new tag; "Taxes" is already on the document.
	e.llm.reply = `{"tag":{"picks":[],"new":[{"name":"  acme ","confidence":0.8},{"name":"Taxes","confidence":0.9},{"name":"low","confidence":0.1}]}}`
	d := e.doc("Vet bill", "dog")
	e.setTags(d.ID, have)
	rep := e.run(d)
	if it := find(rep.Items, store.MatchTag, "Acme"); it == nil || it.Action != ActionSuggested || it.OptionID == "" {
		t.Fatalf("items = %+v", rep.Items)
	}
	for _, it := range rep.Items {
		if it.Name == "Taxes" || it.Name == "low" {
			t.Fatalf("unexpected %+v", it)
		}
	}
}

func TestLLMFailureStillKeepsEmbeddingMatches(t *testing.T) {
	e := newMatchEnv(t, nil)
	acme := e.tag("Acme")
	e.sender("Zed")
	e.llm.err = fmt.Errorf("boom")
	d := e.doc("Invoice", "acme") // the tag is confident; the sender has no signal -> LLM -> error
	fresh := e.reload(d.ID)
	rep, err := e.svc.matchDocument(e.ctx, fresh, e.cfg(), false)
	if err == nil {
		t.Fatal("the llm error should be returned so the job retries")
	}
	if got := e.reload(d.ID).TagIDs; len(got) != 1 || got[0] != acme {
		t.Fatalf("embedding result lost: %v", got)
	}
	if len(rep.Notes) == 0 {
		t.Fatal("expected a note")
	}
}

func TestMatchRespectsPerKindCap(t *testing.T) {
	e := newMatchEnv(t, nil)
	for i := 1; i <= 6; i++ {
		e.tag(fmt.Sprintf("Acme %d", i))
	}
	d := e.doc("Invoice", "acme")
	e.run(d)
	if n := len(e.reload(d.ID).TagIDs); n != 5 {
		t.Fatalf("auto-applied %d tags, want the cap of 5", n)
	}
	if n := len(e.suggestions(d.ID, "pending")); n != 1 {
		t.Fatalf("the sixth should wait as a suggestion, pending=%d", n)
	}
}

func TestKNNVoteSuggestsFromLabeledNeighbors(t *testing.T) {
	e := newMatchEnv(t, nil)
	household := e.tag("Household") // the name says nothing about "bank"
	for i := 0; i < 3; i++ {
		d := e.doc(fmt.Sprintf("Statement %d", i), "bank statement")
		e.setTags(d.ID, household)
		e.run(d) // embeds it
	}
	e.svc.means.clear()
	d := e.doc("Statement new", "bank statement for march")
	rep := e.run(d)
	it := find(rep.Items, store.MatchTag, "Household")
	if it == nil || it.Action != ActionSuggested || it.VoteScore < 0.9 || it.NameScore != 0 {
		t.Fatalf("items = %+v", rep.Items)
	}
	if len(e.reload(d.ID).TagIDs) != 0 {
		t.Fatal("neighbors alone must not auto-apply")
	}
}

func TestDismissedSuggestionsAreNotRepeated(t *testing.T) {
	e := newMatchEnv(t, nil)
	e.tag("Acme")
	d := e.doc("Mixed", "acme tax dog")
	e.run(d)
	pend := e.suggestions(d.ID, "pending")
	if len(pend) != 1 {
		t.Fatalf("pending = %+v", pend)
	}
	if err := e.st.DismissSuggestions(e.ctx, d.ID, []string{pend[0].Field}); err != nil {
		t.Fatal(err)
	}
	e.run(d)
	if n := len(e.suggestions(d.ID, "pending")); n != 0 {
		t.Fatalf("dismissed suggestion came back (%d)", n)
	}
}

func TestSingleValuedTargetKeepsExistingValue(t *testing.T) {
	e := newMatchEnv(t, nil)
	acme := e.sender("Acme")
	other := e.sender("Other")
	d := e.doc("Invoice", "acme")
	if err := e.st.UpdateDocument(e.ctx, d.ID, store.DocumentPatch{CorrespondentID: opt(other)}); err != nil {
		t.Fatal(err)
	}
	e.run(d)
	if got := e.reload(d.ID).CorrespondentID; got == nil || *got != other {
		t.Fatalf("sender changed to %v (acme=%s)", got, acme)
	}
	d2 := e.doc("Invoice 2", "acme")
	e.run(d2)
	if got := e.reload(d2.ID).CorrespondentID; got == nil || *got != acme {
		t.Fatalf("sender = %v", got)
	}
}

func TestOnlySelectedTargetsAreMatched(t *testing.T) {
	e := newMatchEnv(t, func(c *Config) { c.Matching.Targets = MatchTargets{Senders: true} })
	e.tag("Acme")
	e.sender("Acme")
	d := e.doc("Invoice", "acme")
	e.run(d)
	got := e.reload(d.ID)
	if len(got.TagIDs) != 0 || got.CorrespondentID == nil {
		t.Fatalf("tags %v sender %v", got.TagIDs, got.CorrespondentID)
	}
}

func TestFolderTargetAppliesOnlyWhenEnabled(t *testing.T) {
	e := newMatchEnv(t, func(c *Config) { c.Matching.Targets.Folders = true })
	f, err := e.st.CreateFolder(e.ctx, "Acme", nil)
	if err != nil {
		t.Fatal(err)
	}
	d := e.doc("Invoice", "acme")
	e.run(d)
	if got := e.reload(d.ID).FolderID; got == nil || *got != f.ID {
		t.Fatalf("folder = %v", got)
	}
}

func TestExcludedAndOffDocumentsAreSkipped(t *testing.T) {
	e := newMatchEnv(t, nil)
	e.tag("Acme")
	d := e.doc("Secret", "acme")
	v := true
	if err := e.st.UpdateDocument(e.ctx, d.ID, store.DocumentPatch{ExcludeFromAI: store.Optional[bool]{Set: true, Value: &v}}); err != nil {
		t.Fatal(err)
	}
	rep := e.run(d)
	if rep.Skipped == "" || len(e.reload(d.ID).TagIDs) != 0 {
		t.Fatalf("rep = %+v", rep)
	}
	off := e.cfg()
	off.Enabled = false
	rep, err := e.svc.matchDocument(e.ctx, e.reload(d.ID), off, false)
	if err != nil || rep.Skipped == "" {
		t.Fatalf("off: %+v %v", rep, err)
	}
}

func TestPreviewChangesNothing(t *testing.T) {
	e := newMatchEnv(t, nil)
	e.tag("Acme")
	d := e.doc("Invoice", "acme")
	rep, err := e.svc.PreviewMatch(e.ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.DryRun || find(rep.Items, store.MatchTag, "Acme") == nil || find(rep.Items, store.MatchTag, "Acme").Action != ActionApplied {
		t.Fatalf("rep = %+v", rep)
	}
	if len(e.reload(d.ID).TagIDs) != 0 || len(e.suggestions(d.ID, "applied")) != 0 || len(e.suggestions(d.ID, "pending")) != 0 {
		t.Fatal("a dry run wrote something")
	}
}

func TestPreviewListsNearMissesForTuning(t *testing.T) {
	e := newMatchEnv(t, func(c *Config) { c.Matching.UseLanguageModel = false })
	e.tag("Acme")
	d := e.doc("Mixed", "acme tax dog bank rent") // cos 0.447 -> 0.33: below 0.6
	rep, err := e.svc.PreviewMatch(e.ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	it := find(rep.Items, store.MatchTag, "Acme")
	if it == nil || it.Action != ActionBelow {
		t.Fatalf("items = %+v", rep.Items)
	}
}

// --- option embedding cache ---

func TestOptionEmbeddingsAreCachedAndInvalidated(t *testing.T) {
	e := newMatchEnv(t, func(c *Config) { c.Matching.UseLanguageModel = false })
	acme := e.tag("Acme")
	e.tag("Taxes")
	d := e.doc("Invoice", "acme")
	e.run(d)
	if e.emb.count("Acme") != 1 || e.emb.count("Taxes") != 1 {
		t.Fatalf("first run embeds each option once: %v", e.emb.texts)
	}

	// Unchanged options come from the cache.
	e.emb.reset()
	e.run(e.doc("Another", "acme"))
	if e.emb.count("Acme") != 0 || e.emb.count("Taxes") != 0 {
		t.Fatalf("options were re-embedded: %v", e.emb.texts)
	}

	// Renaming one option re-embeds only that one.
	newName := "Acme Corp"
	if _, err := e.st.UpdateTag(e.ctx, acme, &newName, nil, store.Optional[string]{}); err != nil {
		t.Fatal(err)
	}
	e.emb.reset()
	e.run(e.doc("Third", "acme"))
	if e.emb.count("Acme Corp") != 1 || e.emb.count("Taxes") != 0 {
		t.Fatalf("rename should re-embed only the renamed tag: %v", e.emb.texts)
	}

	// A different matching model re-embeds everything (and clears the cache on save).
	cfg := e.cfg()
	cfg.Embedding.Model = "fake-2"
	if err := e.svc.SaveConfig(e.ctx, cfg); err != nil {
		t.Fatal(err)
	}
	e.svc.testEmbModel = "fake-2"
	e.emb.reset()
	e.run(e.doc("Fourth", "acme"))
	if e.emb.count("Acme Corp") != 1 || e.emb.count("Taxes") != 1 {
		t.Fatalf("model change should re-embed all options: %v", e.emb.texts)
	}
}

func TestOptionCachePrunesDeletedOptions(t *testing.T) {
	e := newMatchEnv(t, func(c *Config) { c.Matching.UseLanguageModel = false })
	gone := e.tag("Gone")
	e.tag("Acme")
	e.run(e.doc("Invoice", "acme"))
	rows, _ := e.st.ListOptionEmbeddings(e.ctx, store.MatchTag)
	if len(rows) != 2 {
		t.Fatalf("cache rows = %d", len(rows))
	}
	if err := e.st.DeleteTag(e.ctx, gone); err != nil {
		t.Fatal(err)
	}
	e.run(e.doc("Invoice 2", "acme"))
	rows, _ = e.st.ListOptionEmbeddings(e.ctx, store.MatchTag)
	if len(rows) != 1 {
		t.Fatalf("cache rows after delete = %d", len(rows))
	}
}

// --- rerun and activity ---

type recordingQueue struct{ ids []string }

func (q *recordingQueue) Enqueue(_ context.Context, typ string, docID *string, _ any) (*store.Job, error) {
	if typ == JobMatch && docID != nil {
		q.ids = append(q.ids, *docID)
	}
	return &store.Job{}, nil
}

func TestRerunScopes(t *testing.T) {
	// "Unlabeled" means missing something the selected targets could fill.
	e := newMatchEnv(t, func(c *Config) { c.Matching.Targets = MatchTargets{Tags: true} })
	q := &recordingQueue{}
	e.svc.queue = q
	tag := e.tag("Acme")
	labeled := e.doc("Labeled", "acme")
	e.setTags(labeled.ID, tag)
	bare := e.doc("Bare", "acme")
	excluded := e.doc("Excluded", "acme")
	v := true
	if err := e.st.UpdateDocument(e.ctx, excluded.ID, store.DocumentPatch{ExcludeFromAI: store.Optional[bool]{Set: true, Value: &v}}); err != nil {
		t.Fatal(err)
	}

	n, err := e.svc.RerunMatching(e.ctx, RerunAll)
	if err != nil || n != 2 {
		t.Fatalf("all: n=%d err=%v ids=%v", n, err, q.ids)
	}
	q.ids = nil
	n, err = e.svc.RerunMatching(e.ctx, RerunUnlabeled)
	if err != nil || n != 1 || q.ids[0] != bare.ID {
		t.Fatalf("unlabeled: n=%d err=%v ids=%v", n, err, q.ids)
	}
	if _, err := e.svc.RerunMatching(e.ctx, "nonsense"); err == nil {
		t.Fatal("bad scope must fail")
	}
}

func TestActivityCountsOutcomes(t *testing.T) {
	e := newMatchEnv(t, nil)
	e.tag("Acme")
	e.run(e.doc("A", "acme"))           // auto-applied
	mixed := e.doc("B", "acme tax dog") // suggested
	e.run(mixed)
	e.llm.reply = `{"tag":{"new":[{"name":"Pets","confidence":0.8}]}}`
	e.run(e.doc("C", "dog")) // new
	a, err := e.svc.MatchActivity(e.ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if a.AutoApplied != 1 || a.Suggested < 1 || a.New != 1 {
		t.Fatalf("activity = %+v", a)
	}
	pend := e.suggestions(mixed.ID, "pending")
	if _, err := e.svc.Apply(e.ctx, mixed.ID, []string{pend[0].Field}); err != nil {
		t.Fatal(err)
	}
	a, _ = e.svc.MatchActivity(e.ctx, 7)
	if a.Accepted != 1 {
		t.Fatalf("accepted = %+v", a)
	}
}
