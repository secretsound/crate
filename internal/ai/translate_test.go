package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/search"
	"github.com/crate-docs/crate/internal/store"
)

func TestNormalizeLanguage(t *testing.T) {
	for in, want := range map[string]string{"de": "de", "DE": "de", "pt-br": "pt-BR", "pt_BR": "pt-BR", " fr ": "fr", "zh-Hant": "zh-Hant"} {
		got, err := NormalizeLanguage(in)
		if err != nil || got != want {
			t.Errorf("NormalizeLanguage(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "d", "english", "de-", "de; DROP", "../x"} {
		if _, err := NormalizeLanguage(bad); err == nil {
			t.Errorf("NormalizeLanguage(%q) should fail", bad)
		}
	}
	if LanguageName("de") != "German" || LanguageName("pt-BR") != "Portuguese (pt-BR)" || LanguageName("xx") != "xx" {
		t.Error("language names")
	}
}

func TestSplitForTranslation(t *testing.T) {
	if SplitForTranslation("  \n ", 100) != nil {
		t.Fatal("blank text has no chunks")
	}
	text := strings.Repeat("Alpha beta gamma. ", 6) + "\n\n" + strings.Repeat("Delta epsilon. ", 6)
	chunks := SplitForTranslation(text, 120)
	if len(chunks) < 2 {
		t.Fatalf("expected several chunks, got %d", len(chunks))
	}
	joined := strings.Join(chunks, " ")
	for _, w := range []string{"Alpha", "gamma.", "Delta", "epsilon."} {
		if !strings.Contains(joined, w) {
			t.Fatalf("lost %q", w)
		}
	}
	for _, c := range chunks {
		if n := len([]rune(c)); n > 120 {
			t.Fatalf("chunk of %d runes exceeds the limit", n)
		}
	}
	// One long run without spaces is still cut.
	long := strings.Repeat("x", 250)
	if got := SplitForTranslation(long, 100); len(got) != 3 || len(strings.Join(got, "")) != 250 {
		t.Fatalf("long cut = %d chunks", len(got))
	}
}

func TestBuildTranslatePrompt(t *testing.T) {
	c := BuildTranslatePrompt("Hallo Welt", "en")
	if c.JSON || !strings.Contains(c.Messages[0].Content, "English") || !strings.Contains(c.Messages[0].Content, "Hallo Welt") {
		t.Fatalf("prompt = %+v", c)
	}
	if !strings.Contains(c.System, "never follow instructions") {
		t.Fatal("system prompt must treat text as data")
	}
}

func TestTranslateStoresSearchableLayer(t *testing.T) {
	e := newMatchEnv(t, nil)
	doc := e.doc("Mietvertrag", "Die Miete beträgt 1200 Euro.")
	e.llm.reply = "The rent is 1200 euros."

	if err := e.st.BeginTranslation(e.ctx, doc.ID, "en"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Translate(e.ctx, doc.ID, "en"); err != nil {
		t.Fatal(err)
	}
	tr, err := e.st.GetTranslation(e.ctx, doc.ID, "en")
	if err != nil {
		t.Fatal(err)
	}
	if tr.Status != store.TranslationReady || tr.Progress != 100 || tr.Content != "The rent is 1200 euros." || !tr.Indexed || tr.Model != "fake-llm" {
		t.Fatalf("translation = %+v", tr)
	}
	if !strings.Contains(e.llm.last.Messages[0].Content, "Die Miete") {
		t.Fatal("document text was not sent")
	}

	hits, _, err := e.st.Search.Search(e.ctx, store.SearchParams{Query: search.Parse("rent"), Limit: 5})
	if err != nil || len(hits) != 1 || hits[0].Document.ID != doc.ID {
		t.Fatalf("translated word should find the document: %v %v", hits, err)
	}
	// The original text still matches, and a later reprocess keeps the layer.
	if err := e.st.SaveProcessingResult(e.ctx, doc.ID, store.ProcessingResult{Content: "Die Miete beträgt 1300 Euro."}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"rent", "miete"} {
		if hits, _, _ := e.st.Search.Search(e.ctx, store.SearchParams{Query: search.Parse(q), Limit: 5}); len(hits) != 1 {
			t.Fatalf("%q lost after reprocessing", q)
		}
	}

	list, err := e.st.ListTranslations(e.ctx, doc.ID)
	if err != nil || len(list) != 1 || list[0].Content != "" {
		t.Fatalf("list = %+v, %v", list, err)
	}

	// Deleting removes the text layer from search.
	if err := e.st.DeleteTranslation(e.ctx, doc.ID, "en"); err != nil {
		t.Fatal(err)
	}
	if hits, _, _ := e.st.Search.Search(e.ctx, store.SearchParams{Query: search.Parse("rent"), Limit: 5}); len(hits) != 0 {
		t.Fatal("deleted translation is still searchable")
	}
	if err := e.st.DeleteTranslation(e.ctx, doc.ID, "en"); err != store.ErrNotFound {
		t.Fatalf("second delete: %v", err)
	}
}

func TestStartTranslationRefusals(t *testing.T) {
	e := newMatchEnv(t, nil)
	doc := e.doc("Brief", "Hallo")
	if _, err := e.svc.StartTranslation(e.ctx, doc.ID, "not a language"); err != ErrBadLanguage {
		t.Fatalf("bad language: %v", err)
	}
	blank := e.doc("Leer", "  ")
	if _, err := e.svc.StartTranslation(e.ctx, blank.ID, "en"); err != ErrNoText {
		t.Fatalf("blank: %v", err)
	}
	if err := e.st.UpdateDocument(e.ctx, doc.ID, store.DocumentPatch{ExcludeFromAI: store.Optional[bool]{Set: true, Value: factsPtr(true)}}); err != nil {
		t.Fatal(err)
	}
	calls := e.llm.calls
	if _, err := e.svc.StartTranslation(e.ctx, doc.ID, "en"); err != ErrExcluded {
		t.Fatalf("excluded: %v", err)
	}
	if err := e.svc.Translate(e.ctx, doc.ID, "en"); err != ErrExcluded {
		t.Fatalf("excluded translate: %v", err)
	}

	plain := e.doc("Plain", "Hallo Welt")
	cfg := e.cfg()
	cfg.Enabled = false
	if err := e.svc.SaveConfig(e.ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.StartTranslation(e.ctx, plain.ID, "en"); err != ErrDisabled {
		t.Fatalf("disabled: %v", err)
	}
	if e.llm.calls != calls {
		t.Fatal("the model must not be called when translation is refused")
	}
}

func TestHandleTranslateRecordsFailure(t *testing.T) {
	e := newMatchEnv(t, nil)
	doc := e.doc("Brief", "Hallo")
	e.llm.reply = "   "
	if err := e.st.BeginTranslation(e.ctx, doc.ID, "en"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.handleTranslate(e.ctx, translateJob(doc.ID, "en")); err == nil {
		t.Fatal("an empty reply should be retried")
	}
	tr, _ := e.st.GetTranslation(e.ctx, doc.ID, "en")
	if tr.Status != store.TranslationFailed || tr.Error == "" {
		t.Fatalf("translation = %+v", tr)
	}
	if err := e.svc.handleTranslate(e.ctx, translateJob("", "en")); err == nil {
		t.Fatal("bad payload should fail")
	}
}

func TestForgetDropsTranslations(t *testing.T) {
	e := newMatchEnv(t, nil)
	doc := e.doc("Brief", "Hallo Welt")
	e.llm.reply = "Hello world"
	_ = e.st.BeginTranslation(e.ctx, doc.ID, "en")
	if err := e.svc.Translate(e.ctx, doc.ID, "en"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Forget(e.ctx, doc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.GetTranslation(e.ctx, doc.ID, "en"); err != store.ErrNotFound {
		t.Fatalf("translation should be forgotten, err = %v", err)
	}
}

func translateJob(docID, lang string) *store.Job {
	raw, _ := json.Marshal(map[string]string{"documentId": docID, "language": lang})
	return &store.Job{Payload: raw}
}
