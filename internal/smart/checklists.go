package smart

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/crate-docs/crate/internal/store"
)

//go:embed checklists/*.json
var checklistFS embed.FS

// TemplateItem is one step of a checklist template.
type TemplateItem struct {
	ID          string              `json:"id"`
	Title       string              `json:"title"`
	Description string              `json:"description"`
	Rule        store.ChecklistRule `json:"rule"`
}

type templateText struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Items       map[string]struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	} `json:"items"`
}

// ChecklistTemplate is a life event checklist shipped with Crate. The base
// text is English; i18n holds translations by language code ("de") that
// replace the name, description and per-item texts.
type ChecklistTemplate struct {
	ID          string                  `json:"id"`
	Name        string                  `json:"name"`
	Description string                  `json:"description"`
	Items       []TemplateItem          `json:"items"`
	I18n        map[string]templateText `json:"i18n,omitempty"`
}

var templateOrder = []string{"moving", "new-baby", "buying-car", "taxes", "death-in-family"}

func loadTemplates() ([]ChecklistTemplate, error) {
	entries, err := checklistFS.ReadDir("checklists")
	if err != nil {
		return nil, err
	}
	byID := map[string]ChecklistTemplate{}
	for _, e := range entries {
		raw, err := checklistFS.ReadFile("checklists/" + e.Name())
		if err != nil {
			return nil, err
		}
		var t ChecklistTemplate
		if err := json.Unmarshal(raw, &t); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		byID[t.ID] = t
	}
	out := make([]ChecklistTemplate, 0, len(byID))
	for _, id := range templateOrder {
		if t, ok := byID[id]; ok {
			out = append(out, t)
			delete(byID, id)
		}
	}
	rest := make([]string, 0, len(byID))
	for id := range byID {
		rest = append(rest, id)
	}
	sort.Strings(rest)
	for _, id := range rest {
		out = append(out, byID[id])
	}
	return out, nil
}

// ChecklistTemplates returns the shipped templates in their display order.
func ChecklistTemplates() []ChecklistTemplate {
	t, err := loadTemplates()
	if err != nil {
		// The templates are embedded and checked by tests.
		panic(err)
	}
	return t
}

// TemplateByID finds a template.
func TemplateByID(id string) (ChecklistTemplate, bool) {
	for _, t := range ChecklistTemplates() {
		if t.ID == id {
			return t, true
		}
	}
	return ChecklistTemplate{}, false
}

// Localize returns the template with texts in lang ("de", "de-AT", ...) when
// a translation exists, otherwise unchanged.
func (t ChecklistTemplate) Localize(lang string) ChecklistTemplate {
	lang = strings.ToLower(strings.TrimSpace(lang))
	tr, ok := t.I18n[lang]
	if !ok {
		if i := strings.IndexAny(lang, "-_"); i > 0 {
			tr, ok = t.I18n[lang[:i]]
		}
	}
	if !ok {
		return t
	}
	out := t
	out.I18n = nil
	if tr.Name != "" {
		out.Name = tr.Name
	}
	if tr.Description != "" {
		out.Description = tr.Description
	}
	out.Items = make([]TemplateItem, len(t.Items))
	for i, it := range t.Items {
		if x, ok := tr.Items[it.ID]; ok {
			if x.Title != "" {
				it.Title = x.Title
			}
			if x.Description != "" {
				it.Description = x.Description
			}
		}
		out.Items[i] = it
	}
	return out
}

// ---- matching

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// containsPhrase reports whether the words of phrase appear in order,
// allowing a trailing plural "s" on each word.
func containsPhrase(text []string, phrase []string) bool {
	if len(phrase) == 0 {
		return false
	}
	for i := 0; i+len(phrase) <= len(text); i++ {
		ok := true
		for j, w := range phrase {
			if tw := text[i+j]; tw != w && tw != w+"s" {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func alternatives(s string) []string {
	var out []string
	for _, a := range strings.Split(s, "|") {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	return out
}

func anyEqual(alts []string, values []string) bool {
	for _, a := range alts {
		for _, v := range values {
			if strings.EqualFold(a, strings.TrimSpace(v)) {
				return true
			}
		}
	}
	return false
}

// RuleMatches reports whether a document satisfies every criterion of the
// rule. assignedEntityID is the entity of the checklist (may be empty). An
// empty rule matches nothing.
func RuleMatches(r store.ChecklistRule, d *store.DocFacts, assignedEntityID string) bool {
	if r.Empty() {
		return false
	}
	if r.Kind != "" && !anyEqual(alternatives(r.Kind), []string{d.Kind}) {
		return false
	}
	if r.Tag != "" && !anyEqual(alternatives(r.Tag), d.Tags) {
		return false
	}
	if r.Entity != "" {
		ok := false
		for _, a := range alternatives(r.Entity) {
			if a == "$assigned" {
				if assignedEntityID != "" {
					for _, id := range d.EntityIDs {
						if id == assignedEntityID {
							ok = true
						}
					}
				}
			} else if anyEqual([]string{a}, d.Entities) {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	if r.Field != "" {
		ok := false
		for _, a := range alternatives(r.Field) {
			key, want, hasWant := strings.Cut(a, "=")
			val, present := d.Fields[strings.ToLower(strings.TrimSpace(key))]
			if present && (!hasWant || strings.EqualFold(strings.TrimSpace(val), strings.TrimSpace(want))) {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	if r.Text != "" {
		text := words(d.Title + " " + d.Filename)
		ok := false
		for _, a := range alternatives(r.Text) {
			if containsPhrase(text, words(a)) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// MatchItem returns the IDs of the documents (in facts order) that satisfy
// the item's rule.
func MatchItem(rule store.ChecklistRule, facts []*store.DocFacts, assignedEntityID string) []*store.DocFacts {
	var out []*store.DocFacts
	for _, d := range facts {
		if RuleMatches(rule, d, assignedEntityID) {
			out = append(out, d)
		}
	}
	return out
}
