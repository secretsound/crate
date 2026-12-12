package smart

import (
	"context"
	"testing"

	"github.com/crate-docs/crate/internal/store"
)

// TestChecklistAutoLinkLifecycle creates a checklist from a template and
// checks that existing documents tick items, and that manual ticks and
// attachments work against a real database.
func TestChecklistAutoLinkLifecycle(t *testing.T) {
	ctx := context.Background()
	st := gapStore(t)

	insurance, err := st.CreateEntity(ctx, store.DocumentTypes, "Insurance policy")
	if err != nil {
		t.Fatal(err)
	}
	addDoc(t, st, "Home policy 2026", "", insurance.ID, "2026-01-05")
	other := addDoc(t, st, "Holiday photos", "", "", "2026-02-01")

	tpl, ok := TemplateByID("moving")
	if !ok {
		t.Fatal("moving template missing")
	}
	var seed []store.ChecklistItemInput
	for _, it := range tpl.Items {
		seed = append(seed, store.ChecklistItemInput{Title: it.Title, Description: it.Description, Rule: it.Rule})
	}
	cl, err := st.CreateChecklist(ctx, store.ChecklistInput{Name: tpl.Name, TemplateID: tpl.ID}, seed)
	if err != nil {
		t.Fatal(err)
	}
	items, err := st.ListChecklistItems(ctx, cl.ID)
	if err != nil || len(items) != len(tpl.Items) {
		t.Fatalf("items = %d, %v", len(items), err)
	}

	facts, err := st.ChecklistFacts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	linked := map[string]int{}
	for _, it := range items {
		linked[it.Title] = len(MatchItem(it.Rule, facts, ""))
	}
	if linked["Home or contents insurance"] != 1 {
		t.Fatalf("insurance item should link the policy: %v", linked)
	}
	total := 0
	for _, n := range linked {
		total += n
	}
	if total != 1 {
		t.Fatalf("only the policy should link anywhere, got %v", linked)
	}

	// Manual tick and untick.
	yes := true
	if err := st.UpdateChecklistItem(ctx, cl.ID, items[0].ID, store.ChecklistItemPatch{Done: store.Optional[bool]{Set: true, Value: &yes}}); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetChecklistItem(ctx, cl.ID, items[0].ID)
	if !got.Done || got.DoneAt == nil {
		t.Fatalf("tick not stored: %+v", got)
	}

	// Attach and detach.
	if err := st.AttachChecklistDocument(ctx, cl.ID, items[1].ID, other.ID); err != nil {
		t.Fatal(err)
	}
	att, err := st.ChecklistAttachments(ctx, cl.ID)
	if err != nil || len(att) != 1 || att[0].DocumentID != other.ID || att[0].Title != "Holiday photos" {
		t.Fatalf("attachments = %+v, %v", att, err)
	}
	if err := st.DetachChecklistDocument(ctx, cl.ID, items[1].ID, other.ID); err != nil {
		t.Fatal(err)
	}
	if att, _ = st.ChecklistAttachments(ctx, cl.ID); len(att) != 0 {
		t.Fatalf("detach left %+v", att)
	}

	// Added steps and removal.
	added, err := st.AddChecklistItem(ctx, cl.ID, store.ChecklistItemInput{Title: "Cancel old gym"})
	if err != nil || added.Position != len(tpl.Items) {
		t.Fatalf("added = %+v, %v", added, err)
	}
	if err := st.DeleteChecklistItem(ctx, cl.ID, added.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := st.CreateChecklist(ctx, store.ChecklistInput{Name: "  "}, nil); err == nil {
		t.Fatal("blank name should be rejected")
	}
	if err := st.DeleteChecklist(ctx, cl.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetChecklist(ctx, cl.ID); err == nil {
		t.Fatal("deleted checklist still found")
	}
}
