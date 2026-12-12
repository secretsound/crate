package smart

import (
	"context"
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/store"
)

func TestPacksAreWellFormed(t *testing.T) {
	list, err := Packs()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].ID != "us" || list[1].ID != "uk" || list[2].ID != "de" {
		t.Fatalf("packs = %v", list)
	}
	ctx := context.Background()
	for _, p := range list {
		t.Run(p.ID, func(t *testing.T) {
			// Applying to an empty archive must create everything without warnings,
			// which proves every kind field template points at a field the pack defines.
			st := gapStore(t)
			pv, err := PreviewPack(ctx, st, &p)
			if err != nil {
				t.Fatal(err)
			}
			if pv.Existing != 0 || len(pv.Kinds) < 15 || len(pv.Folders) < 8 || len(pv.Fields) < 6 || len(pv.Tags) < 3 {
				t.Fatalf("preview = %+v", pv)
			}
			res, err := ApplyPack(ctx, st, &p, "")
			if err != nil {
				t.Fatal(err)
			}
			for name, r := range res {
				if len(r.Warnings) > 0 {
					t.Errorf("%s warnings: %v", name, r.Warnings)
				}
			}
			if res["kinds"].Created != len(pv.Kinds) || res["fields"].Created != len(pv.Fields) || res["tags"].Created != len(pv.Tags) {
				t.Errorf("results = %+v for %+v", res, pv)
			}
			kinds, _ := st.ListEntities(ctx, store.DocumentTypes)
			if len(kinds) != len(pv.Kinds) {
				t.Errorf("kinds = %d, want %d", len(kinds), len(pv.Kinds))
			}
			// Every pack date field is recognised by the calendar rules.
			fields, _ := st.ListFieldDefinitions(ctx)
			for _, f := range fields {
				if f.Type == store.FieldDate && f.Key != "due_date" && DateKind(f.Key, f.Name) != "expiry" {
					t.Errorf("date field %s is not classified as an expiry", f.Key)
				}
			}
			if got := AppliedPacks(ctx, st); len(got) != 1 || got[0] != p.ID {
				t.Errorf("applied = %v", got)
			}
		})
	}
}

// Applying never renames, recolors, re-templates or removes what exists.
func TestApplyPackIsAdditive(t *testing.T) {
	ctx := context.Background()
	st := gapStore(t)
	p, err := GetPack("us")
	if err != nil {
		t.Fatal(err)
	}

	// The user already has their own "bank statement" kind with its own field,
	// an "Amount" field of another type, a tag with their color and a folder.
	kind, err := st.CreateEntity(ctx, store.DocumentTypes, "bank statement")
	if err != nil {
		t.Fatal(err)
	}
	own, err := st.CreateFieldDefinition(ctx, &store.FieldDefinition{Key: "branch", Name: "Branch", Type: store.FieldText})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetKindFields(ctx, kind.ID, []store.KindField{{FieldID: own.ID, Required: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateFieldDefinition(ctx, &store.FieldDefinition{Key: "amount", Name: "Total", Type: store.FieldNumber}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTag(ctx, "needs action", "#123456", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateFolder(ctx, "Banking", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateFolder(ctx, "Taxes", nil); err != nil {
		t.Fatal(err)
	}

	pv, err := PreviewPack(ctx, st, p)
	if err != nil {
		t.Fatal(err)
	}
	exists := func(items []PackItem, name string) bool {
		for _, i := range items {
			if strings.EqualFold(i.Name, name) {
				return i.Exists
			}
		}
		t.Fatalf("%s not in preview", name)
		return false
	}
	if !exists(pv.Kinds, "Bank Statement") || !exists(pv.Tags, "Needs action") || !exists(pv.Folders, "Banking") || !exists(pv.Fields, "Amount") {
		t.Fatalf("preview should flag existing items: %+v", pv)
	}
	if exists(pv.Kinds, "Pay Stub") {
		t.Fatal("Pay Stub is new")
	}

	if _, err := ApplyPack(ctx, st, p, ""); err != nil {
		t.Fatal(err)
	}
	// Applying twice changes nothing more.
	res, err := ApplyPack(ctx, st, p, "")
	if err != nil {
		t.Fatal(err)
	}
	for name, r := range res {
		t.Errorf("second apply touched %s: %+v", name, r)
	}

	if tags, _ := st.ListTags(ctx); func() bool {
		for _, tg := range tags {
			if strings.EqualFold(tg.Name, "needs action") {
				return tg.Color != "#123456" || tg.Name != "needs action"
			}
		}
		return true
	}() {
		t.Error("existing tag was changed")
	}
	f, err := st.GetFieldDefinition(ctx, "amount")
	if err != nil || f.Type != store.FieldNumber || f.Name != "Total" {
		t.Errorf("existing field was changed: %+v %v", f, err)
	}
	kf, err := st.ListAllKindFields(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := kf[kind.ID]; len(got) != 1 || got[0].FieldID != own.ID {
		t.Errorf("existing kind's template was changed: %+v", got)
	}
	kinds, _ := st.ListEntities(ctx, store.DocumentTypes)
	if len(kinds) != len(pv.Kinds) {
		t.Errorf("kinds = %d, want %d (no duplicate bank statement)", len(kinds), len(pv.Kinds))
	}
	// The user's own folders are reused as parents, not duplicated.
	folders, _ := st.ListFolders(ctx)
	paths := map[string]int{}
	for _, f := range folders {
		paths[f.Path]++
	}
	if paths["/Banking"] != 1 || paths["/Taxes"] != 1 || paths["/Taxes/Federal"] != 1 || paths["/Taxes/State"] != 1 {
		t.Errorf("folders = %v", paths)
	}
}
