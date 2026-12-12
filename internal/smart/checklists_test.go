package smart

import (
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/store"
)

func TestChecklistTemplatesLoad(t *testing.T) {
	templates := ChecklistTemplates()
	want := []string{"moving", "new-baby", "buying-car", "taxes", "death-in-family"}
	if len(templates) != len(want) {
		t.Fatalf("templates = %d", len(templates))
	}
	for i, tpl := range templates {
		if tpl.ID != want[i] {
			t.Errorf("template %d = %s, want %s", i, tpl.ID, want[i])
		}
		if tpl.Name == "" || tpl.Description == "" || len(tpl.Items) < 5 {
			t.Errorf("%s is incomplete: %+v", tpl.ID, tpl)
		}
		seen := map[string]bool{}
		for _, it := range tpl.Items {
			if it.ID == "" || it.Title == "" || it.Description == "" || seen[it.ID] {
				t.Errorf("%s: bad item %+v", tpl.ID, it)
			}
			seen[it.ID] = true
			if it.Rule.Empty() {
				t.Errorf("%s/%s has no matching rule", tpl.ID, it.ID)
			}
		}
		// Every translation covers every item.
		for lang, tr := range tpl.I18n {
			if tr.Name == "" || tr.Description == "" {
				t.Errorf("%s/%s: missing name or description", tpl.ID, lang)
			}
			for _, it := range tpl.Items {
				x, ok := tr.Items[it.ID]
				if !ok || x.Title == "" || x.Description == "" {
					t.Errorf("%s/%s: item %s is not translated", tpl.ID, lang, it.ID)
				}
			}
			if len(tr.Items) != len(tpl.Items) {
				t.Errorf("%s/%s: %d translated items for %d items", tpl.ID, lang, len(tr.Items), len(tpl.Items))
			}
		}
	}
}

func TestTemplateLocalize(t *testing.T) {
	tpl, ok := TemplateByID("moving")
	if !ok {
		t.Fatal("moving missing")
	}
	de := tpl.Localize("de-AT")
	if de.Name != "Umzug" || de.Items[0].Title == tpl.Items[0].Title || de.Items[0].Rule != tpl.Items[0].Rule {
		t.Fatalf("de = %+v", de.Items[0])
	}
	if en := tpl.Localize("fr"); en.Name != tpl.Name {
		t.Error("unknown language must fall back to English")
	}
	if _, ok := TemplateByID("nope"); ok {
		t.Error("unknown template found")
	}
}

func facts(id, title, kind string, tags []string, fields map[string]string) *store.DocFacts {
	if fields == nil {
		fields = map[string]string{}
	}
	return &store.DocFacts{ID: id, Title: title, Filename: strings.ReplaceAll(strings.ToLower(title), " ", "-") + ".pdf", Kind: kind, Tags: tags, Fields: fields}
}

func TestRuleMatches(t *testing.T) {
	lease := facts("1", "Lease agreement 12 Main St", "Contract", []string{"Home"}, map[string]string{"expiry_date": "2027-01-01", "currency": "USD"})
	lease.Entities, lease.EntityIDs = []string{"Alice"}, []string{"p1"}
	cases := []struct {
		name string
		rule store.ChecklistRule
		want bool
	}{
		{"empty never matches", store.ChecklistRule{}, false},
		{"kind", store.ChecklistRule{Kind: "contract"}, true},
		{"kind alternatives", store.ChecklistRule{Kind: "Lease|Contract"}, true},
		{"other kind", store.ChecklistRule{Kind: "Invoice"}, false},
		{"tag", store.ChecklistRule{Tag: "home"}, true},
		{"missing tag", store.ChecklistRule{Tag: "car"}, false},
		{"entity by name", store.ChecklistRule{Entity: "alice"}, true},
		{"entity assigned", store.ChecklistRule{Entity: "$assigned"}, false}, // no assignment given
		{"field present", store.ChecklistRule{Field: "expiry_date"}, true},
		{"field value", store.ChecklistRule{Field: "currency=usd"}, true},
		{"field wrong value", store.ChecklistRule{Field: "currency=EUR"}, false},
		{"field absent", store.ChecklistRule{Field: "policy_number"}, false},
		{"text word", store.ChecklistRule{Text: "lease"}, true},
		{"text phrase", store.ChecklistRule{Text: "lease agreement"}, true},
		{"text is whole words", store.ChecklistRule{Text: "leas"}, false},
		{"text plural", store.ChecklistRule{Text: "agreements"}, false},
		{"all criteria must hold", store.ChecklistRule{Kind: "Contract", Tag: "Car"}, false},
		{"combined", store.ChecklistRule{Kind: "Contract", Tag: "Home", Text: "main"}, true},
	}
	for _, tc := range cases {
		if got := RuleMatches(tc.rule, lease, ""); got != tc.want {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
	if !RuleMatches(store.ChecklistRule{Entity: "$assigned"}, lease, "p1") {
		t.Error("assigned entity should match")
	}
	if RuleMatches(store.ChecklistRule{Entity: "$assigned"}, lease, "p2") {
		t.Error("other entity must not match")
	}
	// Plural in the document title matches a singular rule word.
	donations := facts("2", "Donation receipts 2025", "Receipt", nil, nil)
	if !RuleMatches(store.ChecklistRule{Text: "donation"}, donations, "") {
		t.Error("singular rule should match a plural title")
	}
	// Short words never match inside other words.
	if RuleMatches(store.ChecklistRule{Text: "will"}, facts("3", "William's photos", "", nil, nil), "") {
		t.Error("'will' matched inside 'William'")
	}
}

func TestMatchItem(t *testing.T) {
	all := []*store.DocFacts{
		facts("1", "Car insurance 2025", "Insurance policy", nil, nil),
		facts("2", "Phone bill", "Invoice", nil, nil),
		facts("3", "Home insurance", "Insurance policy", nil, nil),
	}
	got := MatchItem(store.ChecklistRule{Kind: "Insurance policy|Insurance"}, all, "")
	if len(got) != 2 || got[0].ID != "1" || got[1].ID != "3" {
		t.Fatalf("got %+v", got)
	}
}
