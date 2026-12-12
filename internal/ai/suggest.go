package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

type suggestJSON struct {
	Title         *string        `json:"title"`
	DocumentDate  *string        `json:"documentDate"`
	Correspondent *string        `json:"correspondent"`
	DocumentType  *string        `json:"documentType"`
	Tags          []string       `json:"tags"`
	Fields        map[string]any `json:"fields"`
}

func (s *Service) runSuggest(ctx context.Context, doc *store.Document) error {
	text, err := s.st.GetDocumentContent(ctx, doc.ID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" {
		return s.st.ReplacePendingSuggestions(ctx, doc.ID, nil)
	}
	p, cfg, err := s.chatter(ctx)
	if err != nil {
		return err
	}
	senders, kinds, tags, fields := s.catalog(ctx)
	kindName, schema := s.kindSchema(ctx, doc)
	raw, err := p.Complete(ctx, BuildSuggestPrompt(doc.OriginalFilename, text, senders, kinds, tags, fields, extractionHint(kindName, schema)))
	if err != nil {
		return err
	}
	parsed, err := parseSuggestions(raw, s.fieldKeys(ctx))
	if err != nil {
		return err
	}
	return s.st.ReplacePendingSuggestions(ctx, doc.ID, dropMatched(parsed, cfg))
}

// dropMatched removes sender, kind and tag suggestions when the matching
// pipeline owns those fields, so the same chip does not appear twice.
func dropMatched(in []store.Suggestion, cfg Config) []store.Suggestion {
	if !cfg.matchingActive() {
		return in
	}
	owned := map[string]bool{}
	if cfg.Matching.Targets.Senders {
		owned["correspondent"] = true
	}
	if cfg.Matching.Targets.Kinds {
		owned["documentType"] = true
	}
	if cfg.Matching.Targets.Tags {
		owned["tags"] = true
	}
	out := in[:0:0]
	for _, sg := range in {
		if !owned[sg.Field] {
			out = append(out, sg)
		}
	}
	return out
}

func (s *Service) catalog(ctx context.Context) (senders, kinds, tags, fields []string) {
	if ents, err := s.st.ListEntities(ctx, store.Correspondents); err == nil {
		for _, e := range ents {
			senders = append(senders, e.Name)
			if len(senders) >= 200 {
				break
			}
		}
	}
	if ents, err := s.st.ListEntities(ctx, store.DocumentTypes); err == nil {
		for _, e := range ents {
			kinds = append(kinds, e.Name)
			if len(kinds) >= 200 {
				break
			}
		}
	}
	if list, err := s.st.ListTags(ctx); err == nil {
		for _, t := range list {
			tags = append(tags, t.Name)
			if len(tags) >= 200 {
				break
			}
		}
	}
	if defs, err := s.st.ListFieldDefinitions(ctx); err == nil {
		for _, f := range defs {
			fields = append(fields, fmt.Sprintf("%s (%s): %s", f.Key, f.Type, f.Name))
		}
	}
	return senders, kinds, tags, fields
}

func (s *Service) fieldKeys(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	defs, err := s.st.ListFieldDefinitions(ctx)
	if err != nil {
		return out
	}
	for _, f := range defs {
		out[strings.ToLower(f.Key)] = true
	}
	return out
}

func parseSuggestions(raw string, fieldKeys map[string]bool) ([]store.Suggestion, error) {
	body := extractJSON(raw)
	var parsed suggestJSON
	if err := json.Unmarshal([]byte(body), &parsed); err != nil {
		return nil, fmt.Errorf("suggestion JSON: %w", err)
	}
	var out []store.Suggestion
	add := func(field, label string, value any) {
		if value == nil {
			return
		}
		b, err := json.Marshal(value)
		if err != nil || string(b) == "null" || string(b) == `""` {
			return
		}
		out = append(out, store.Suggestion{Field: field, Value: b, Label: label})
	}
	if parsed.Title != nil {
		title := strings.TrimSpace(*parsed.Title)
		if title != "" && len(title) <= 300 {
			add("title", title, title)
		}
	}
	if parsed.DocumentDate != nil {
		d := strings.TrimSpace(*parsed.DocumentDate)
		if _, err := time.Parse("2006-01-02", d); err == nil {
			add("documentDate", d, d)
		}
	}
	if parsed.Correspondent != nil {
		name := strings.TrimSpace(*parsed.Correspondent)
		if name != "" && len(name) <= 255 {
			add("correspondent", name, name)
		}
	}
	if parsed.DocumentType != nil {
		name := strings.TrimSpace(*parsed.DocumentType)
		if name != "" && len(name) <= 255 {
			add("documentType", name, name)
		}
	}
	var tags []string
	seen := map[string]bool{}
	for _, t := range parsed.Tags {
		t = strings.TrimSpace(t)
		if t == "" || len(t) > 255 || seen[strings.ToLower(t)] {
			continue
		}
		seen[strings.ToLower(t)] = true
		tags = append(tags, t)
		if len(tags) == 12 {
			break
		}
	}
	if len(tags) > 0 {
		add("tags", strings.Join(tags, ", "), tags)
	}
	for key, val := range parsed.Fields {
		key = strings.TrimSpace(key)
		if key == "" || !fieldKeys[strings.ToLower(key)] {
			continue
		}
		label := fmt.Sprint(val)
		add("field:"+key, label, val)
	}
	return out, nil
}

func extractJSON(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	s = strings.TrimSpace(s)
	i := strings.IndexByte(s, '{')
	j := strings.LastIndexByte(s, '}')
	if i >= 0 && j > i {
		return s[i : j+1]
	}
	return s
}
