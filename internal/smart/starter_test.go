package smart

import (
	"context"
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/store"
)

func TestHomeStarterNamesAreUnique(t *testing.T) {
	set, err := HomeStarter()
	if err != nil {
		t.Fatal(err)
	}
	if set.ID != "home" {
		t.Fatalf("id %q", set.ID)
	}
	if len(set.Kinds) != 18 || len(set.Tags) != 13 {
		t.Fatalf("kinds %d tags %d", len(set.Kinds), len(set.Tags))
	}
	seen := map[string]bool{}
	for _, k := range set.Kinds {
		key := strings.ToLower(k.Name)
		if seen[key] {
			t.Fatalf("duplicate kind %q", k.Name)
		}
		seen[key] = true
		if !store.ValidPaper(k.Paper) {
			t.Errorf("%s paper %q", k.Name, k.Paper)
		}
	}
	seen = map[string]bool{}
	for _, tag := range set.Tags {
		key := strings.ToLower(tag.Name)
		if seen[key] {
			t.Fatalf("duplicate tag %q", tag.Name)
		}
		seen[key] = true
	}
	want := map[string]struct{ sens, paper string }{
		"receipt":           {paper: store.PaperShredOK},
		"id document":       {sens: string(access.Sensitive), paper: store.PaperKeepOriginal},
		"medical record":    {sens: string(access.Sensitive), paper: store.PaperUnknown},
		"mortgage / loan":   {paper: store.PaperKeepOriginal},
		"bill":              {paper: store.PaperUnknown},
		"photo of document": {paper: store.PaperUnknown},
	}
	for _, k := range set.Kinds {
		if w, ok := want[strings.ToLower(k.Name)]; ok {
			if k.Paper != w.paper || k.Sensitivity != w.sens {
				t.Errorf("%s sens %q paper %q, want sens %q paper %q", k.Name, k.Sensitivity, k.Paper, w.sens, w.paper)
			}
		}
	}
	// Country packs stay the three shipped files.
	packs, err := Packs()
	if err != nil {
		t.Fatal(err)
	}
	if len(packs) != 3 || packs[0].ID != "us" || packs[1].ID != "uk" || packs[2].ID != "de" {
		t.Fatalf("packs changed: %v", packs)
	}
}

func TestApplyStarterIsIdempotentAndDoesNotOverwrite(t *testing.T) {
	ctx := context.Background()
	st := gapStore(t)

	kind, err := st.CreateEntity(ctx, store.DocumentTypes, "id document")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetKindSensitivity(ctx, kind.ID, access.Normal); err != nil {
		t.Fatal(err)
	}
	receipt, err := st.CreateEntity(ctx, store.DocumentTypes, "Receipt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutRetentionPolicy(ctx, store.RetentionPolicy{
		DocumentTypeID: receipt.ID, KeepYears: 9, Basis: store.RetentionBasisAdded,
		Action: store.RetentionTrash, PaperDefault: store.PaperKeepOriginal, Note: "mine",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTag(ctx, "Important", "#111111", nil); err != nil {
		t.Fatal(err)
	}

	rep, err := ApplyStarter(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if rep.KindsAdded != 16 || rep.TagsAdded != 12 || rep.Present != 3 {
		t.Fatalf("report %+v", rep)
	}
	again, err := ApplyStarter(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if again.Added != 0 || again.KindsAdded != 0 || again.TagsAdded != 0 || again.Present != len(again.Kinds)+len(again.Tags) {
		t.Fatalf("second apply %+v", again)
	}

	got, err := st.GetEntity(ctx, store.DocumentTypes, kind.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "id document" || got.DefaultSensitivity != string(access.Normal) {
		t.Fatalf("customized kind was changed: %+v", got)
	}
	pol, err := st.GetRetentionPolicy(ctx, receipt.ID)
	if err != nil {
		t.Fatal(err)
	}
	if pol.KeepYears != 9 || pol.PaperDefault != store.PaperKeepOriginal || pol.Note != "mine" || pol.Action != store.RetentionTrash {
		t.Fatalf("customized policy was changed: %+v", pol)
	}
	tags, err := st.ListTags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var important *store.Tag
	for _, tag := range tags {
		if strings.EqualFold(tag.Name, "important") {
			important = tag
		}
	}
	if important == nil || important.Color != "#111111" || important.Name != "Important" {
		t.Fatalf("customized tag was changed: %+v", important)
	}

	kinds, err := st.ListEntities(ctx, store.DocumentTypes)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*store.NamedEntity{}
	for _, k := range kinds {
		key := strings.ToLower(k.Name)
		if _, dup := byName[key]; dup {
			t.Fatalf("duplicate kind %q", k.Name)
		}
		byName[key] = k
	}
	if len(byName) != 18 {
		t.Fatalf("kinds = %d", len(byName))
	}
	idDoc := byName["id document"]
	if idDoc.DefaultSensitivity != string(access.Normal) {
		t.Fatal("sensitivity overwritten")
	}
	medical := byName["medical record"]
	if medical.DefaultSensitivity != string(access.Sensitive) {
		t.Fatalf("medical sensitivity %q", medical.DefaultSensitivity)
	}
	billPol, err := st.GetRetentionPolicy(ctx, byName["bill"].ID)
	if err != nil || billPol.PaperDefault != store.PaperUnknown || billPol.KeepYears != 0 {
		t.Fatalf("bill paper %+v %v", billPol, err)
	}
	recPol, err := st.GetRetentionPolicy(ctx, receipt.ID)
	if err != nil || recPol.PaperDefault != store.PaperKeepOriginal {
		t.Fatal("receipt policy overwritten")
	}
}
