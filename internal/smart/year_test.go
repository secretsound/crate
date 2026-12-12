package smart

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

func yd(title, sender, kind string, added, date string, spend map[string]float64, tags ...string) *store.YearDoc {
	a, _ := time.Parse("2006-01-02", added)
	d := a
	if date != "" {
		d, _ = time.Parse("2006-01-02", date)
	}
	return &store.YearDoc{ID: title, Title: title, Sender: sender, Kind: kind, Tags: tags, Added: a, Date: d, Spend: spend}
}

func TestBuildYearReview(t *testing.T) {
	eur := func(v float64) map[string]float64 { return map[string]float64{"EUR": v} }
	docs := []*store.YearDoc{
		yd("a", "Chase", "Statement", "2026-03-01", "", nil),
		yd("b", "Chase", "Statement", "2026-03-02", "", nil),
		yd("c", "Chase", "Statement", "2026-03-03", "", nil),
		yd("d", "Utility Co", "Invoice", "2026-03-10", "2026-03-09", eur(80), "Home"),
		yd("e", "Utility Co", "Invoice", "2026-06-10", "2026-06-09", eur(120.5), "Home", "Bills"),
		yd("f", "Shop", "Receipt", "2026-06-11", "2026-06-11", map[string]float64{"USD": 10}),
		// Added last year but dated this year: counts for spend, not for "added".
		yd("g", "Utility Co", "Invoice", "2025-12-30", "2026-01-02", eur(50)),
		// Added this year but dated last year: counts as added, not as spend.
		yd("h", "Utility Co", "Invoice", "2026-01-05", "2025-11-01", eur(999)),
	}
	r := BuildYearReview(2026, docs, 2)
	if r.DocumentsAdded != 7 {
		t.Errorf("added = %d, want 7", r.DocumentsAdded)
	}
	if r.BusiestMonth != 3 || r.ByMonth[2] != 4 {
		t.Errorf("busiest = %d (%v)", r.BusiestMonth, r.ByMonth)
	}
	if r.LongestStreak.Days != 3 || r.LongestStreak.From != "2026-03-01" || r.LongestStreak.To != "2026-03-03" {
		t.Errorf("streak = %+v", r.LongestStreak)
	}
	if r.ActiveDays != 7 {
		t.Errorf("active days = %d, want 7", r.ActiveDays)
	}
	// Chase and Utility Co tie on three; ties sort by name.
	if len(r.TopSenders) < 2 || r.TopSenders[0].Name != "Chase" || r.TopSenders[1].Name != "Utility Co" || r.TopSenders[1].Count != 3 {
		t.Errorf("top senders = %+v", r.TopSenders)
	}
	if r.GapsResolved != 2 {
		t.Errorf("gaps resolved = %d", r.GapsResolved)
	}
	s := r.Spend
	if s == nil || s.Currency != "EUR" {
		t.Fatalf("spend = %+v", s)
	}
	if s.Total != 250.5 || s.Documents != 3 {
		t.Errorf("spend total = %v over %d docs, want 250.5 over 3", s.Total, s.Documents)
	}
	if len(s.Currencies) != 2 {
		t.Errorf("currencies = %+v", s.Currencies)
	}
	if s.ByMonth[0] != 50 || s.ByMonth[2] != 80 || s.ByMonth[5] != 120.5 {
		t.Errorf("by month = %v", s.ByMonth)
	}
	if len(s.BySender) != 1 || s.BySender[0].Amount != 250.5 {
		t.Errorf("by sender = %+v", s.BySender)
	}
	if len(s.ByCategory) != 2 || s.ByCategory[0].Name != "Home" || s.ByCategory[0].Amount != 200.5 {
		t.Errorf("by category = %+v", s.ByCategory)
	}
}

func TestBuildYearReviewEmpty(t *testing.T) {
	r := BuildYearReview(2026, nil, 0)
	if r.DocumentsAdded != 0 || r.BusiestMonth != 0 || r.LongestStreak.Days != 0 || r.Spend != nil {
		t.Fatalf("empty review = %+v", r)
	}
	if r.TopSenders == nil || r.TopKinds == nil {
		t.Fatal("lists must encode as [] not null")
	}
}

func TestLongestStreakPicksLongestRun(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }
	got := longestStreak(map[time.Time]bool{
		day("2026-01-01"): true, day("2026-01-02"): true,
		day("2026-02-10"): true, day("2026-02-11"): true, day("2026-02-12"): true, day("2026-02-13"): true,
		day("2026-05-01"): true,
	})
	if got.Days != 4 || got.From != "2026-02-10" || got.To != "2026-02-13" {
		t.Fatalf("streak = %+v", got)
	}
}

// TestYearDocumentsFromStore runs the real queries: money fields, tags,
// senders and the added/dated scoping.
func TestYearDocumentsFromStore(t *testing.T) {
	ctx := context.Background()
	st := gapStore(t)
	utility, err := st.CreateEntity(ctx, store.Correspondents, "Utility Co")
	if err != nil {
		t.Fatal(err)
	}
	tag, err := st.CreateTag(ctx, "Home", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	field, err := st.CreateFieldDefinition(ctx, &store.FieldDefinition{Name: "Amount", Type: store.FieldMoney, Options: store.FieldOptions{Currency: "EUR"}})
	if err != nil {
		t.Fatal(err)
	}
	doc := addDoc(t, st, "Power bill", utility.ID, "", "2026-04-02")
	if err := st.UpdateDocument(ctx, doc.ID, store.DocumentPatch{TagIDs: store.Optional[[]string]{Set: true, Value: &[]string{tag.ID}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetDocumentFields(ctx, doc.ID, map[string]json.RawMessage{field.Key: json.RawMessage(`{"amount": 64.5, "currency": "EUR"}`)}); err != nil {
		t.Fatal(err)
	}
	addDoc(t, st, "Old letter", "", "", "2019-01-01")

	docs, err := st.YearDocuments(ctx, 2026)
	if err != nil {
		t.Fatal(err)
	}
	// The bill is dated 2026; it was uploaded now, so only one of the two
	// documents is in scope when "now" is not 2026 and the old one is out.
	var bill *store.YearDoc
	for _, d := range docs {
		if d.ID == doc.ID {
			bill = d
		}
		if d.Title == "Old letter" && d.Date.Year() != 2026 && d.Added.Year() != 2026 {
			t.Errorf("document outside the year was returned: %+v", d)
		}
	}
	if bill == nil {
		t.Fatalf("bill missing from %d docs", len(docs))
	}
	if bill.Sender != "Utility Co" || len(bill.Tags) != 1 || bill.Tags[0] != "Home" || bill.Spend["EUR"] != 64.5 {
		t.Fatalf("bill = %+v", bill)
	}
	if bill.Date.Format("2006-01-02") != "2026-04-02" {
		t.Fatalf("date = %v", bill.Date)
	}
	r := BuildYearReview(2026, docs, 0)
	if r.Spend == nil || r.Spend.Total != 64.5 {
		t.Fatalf("spend = %+v", r.Spend)
	}
}
