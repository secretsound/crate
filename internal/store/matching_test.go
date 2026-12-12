package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestMatchingStore(t *testing.T) {
	forEachStore(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		d := mustDoc(t, s, "Invoice", nil)
		if err := s.SaveProcessingResult(ctx, d.ID, ProcessingResult{Content: "acme"}); err != nil {
			t.Fatal(err)
		}
		tag, err := s.CreateTag(ctx, "Acme", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		conf := 0.9
		val := func(name string) json.RawMessage { b, _ := json.Marshal(map[string]string{"name": name}); return b }
		items := []Suggestion{
			{Field: "tag:" + tag.ID, Value: val("Acme"), Label: "Acme", Confidence: &conf, Status: "applied", Source: "embedding", Target: MatchTag, Auto: true},
			{Field: "tag:new:pets", Value: val("Pets"), Label: "Pets", Confidence: &conf, Status: "pending", Source: "llm", Target: MatchTag, IsNew: true},
			{Field: "tag:other", Value: val("Other"), Label: "Other", Confidence: &conf, Status: "pending", Source: "embedding", Target: MatchTag},
		}
		if err := s.ReplaceMatchSuggestions(ctx, d.ID, items); err != nil {
			t.Fatal(err)
		}
		// A metadata suggestion lives next to them and is not touched by matching.
		if err := s.ReplacePendingSuggestions(ctx, d.ID, []Suggestion{{Field: "title", Value: val("x"), Label: "x"}}); err != nil {
			t.Fatal(err)
		}
		// Re-running replaces pending rows and the earlier applied log of the same field.
		if err := s.ReplaceMatchSuggestions(ctx, d.ID, items); err != nil {
			t.Fatal(err)
		}
		pending, _ := s.ListSuggestions(ctx, d.ID, "pending")
		if len(pending) != 3 { // title + 2 pending matches
			t.Fatalf("pending = %+v", pending)
		}
		applied, _ := s.ListSuggestions(ctx, d.ID, "applied")
		if len(applied) != 1 || !applied[0].Auto || applied[0].Source != "embedding" || applied[0].Target != MatchTag {
			t.Fatalf("applied = %+v", applied)
		}
		var sawNew bool
		for _, p := range pending {
			if p.IsNew && p.Source == "llm" {
				sawNew = true
			}
		}
		if !sawNew {
			t.Fatal("is_new/source did not round-trip")
		}
		// Replacing metadata suggestions leaves matching rows alone.
		if err := s.ReplacePendingSuggestions(ctx, d.ID, nil); err != nil {
			t.Fatal(err)
		}
		pending, _ = s.ListSuggestions(ctx, d.ID, "pending")
		if len(pending) != 2 {
			t.Fatalf("matching rows were dropped: %+v", pending)
		}
		if err := s.DismissSuggestions(ctx, d.ID, []string{"tag:other"}); err != nil {
			t.Fatal(err)
		}
		if err := s.MarkSuggestionApplied(ctx, d.ID, "tag:new:pets"); err != nil {
			t.Fatal(err)
		}

		act, err := s.MatchActivity(ctx, time.Now().Add(-time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if act.AutoApplied != 1 || act.New != 1 || act.Suggested != 1 || act.Accepted != 1 || act.Dismissed != 1 {
			t.Fatalf("activity = %+v", act)
		}
		old, _ := s.MatchActivity(ctx, time.Now().Add(time.Hour))
		if old != (SuggestionActivity{}) {
			t.Fatalf("future window should be empty: %+v", old)
		}

		// Option embedding cache.
		rows := []OptionEmbedding{{OptionID: tag.ID, Model: "m1", TextHash: "h", Dims: 2, Embedding: []byte{1, 2, 3, 4, 5, 6, 7, 8}}}
		if err := s.PutOptionEmbeddings(ctx, MatchTag, rows); err != nil {
			t.Fatal(err)
		}
		rows[0].Model = "m2"
		if err := s.PutOptionEmbeddings(ctx, MatchTag, rows); err != nil { // replaces
			t.Fatal(err)
		}
		got, err := s.ListOptionEmbeddings(ctx, MatchTag)
		if err != nil || len(got) != 1 || got[tag.ID].Model != "m2" || len(got[tag.ID].Embedding) != 8 {
			t.Fatalf("cache = %+v err=%v", got, err)
		}
		if err := s.PruneOptionEmbeddings(ctx, MatchTag, nil); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.ListOptionEmbeddings(ctx, MatchTag); len(got) != 0 {
			t.Fatalf("prune left %+v", got)
		}
		_ = s.PutOptionEmbeddings(ctx, MatchTag, rows)
		if err := s.ClearOptionEmbeddings(ctx); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.ListOptionEmbeddings(ctx, MatchTag); len(got) != 0 {
			t.Fatal("clear left rows")
		}

		// Matchable documents and labels.
		ids, err := s.ListMatchableDocuments(ctx, true, []string{MatchTag})
		if err != nil || len(ids) != 1 {
			t.Fatalf("unlabeled = %v err=%v", ids, err)
		}
		if err := s.UpdateDocument(ctx, d.ID, DocumentPatch{TagIDs: Optional[[]string]{Set: true, Value: &[]string{tag.ID}}}); err != nil {
			t.Fatal(err)
		}
		if ids, _ = s.ListMatchableDocuments(ctx, true, []string{MatchTag}); len(ids) != 0 {
			t.Fatalf("labeled doc listed as unlabeled: %v", ids)
		}
		if ids, _ = s.ListMatchableDocuments(ctx, false, []string{MatchTag}); len(ids) != 1 {
			t.Fatalf("all = %v", ids)
		}
		labels, err := s.LabelsByDocument(ctx, MatchTag)
		if err != nil || len(labels[d.ID]) != 1 || labels[d.ID][0] != tag.ID {
			t.Fatalf("labels = %v err=%v", labels, err)
		}
	})
}
