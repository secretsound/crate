package ai

import (
	"context"
	"encoding/json"
	"errors"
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
		s = s[i : j+1]
	}
	return repairJSON(s)
}

// repairJSON fixes the JSON mistakes smaller models make inside an otherwise
// complete object: a quote copied from the page, a missing comma, a trailing
// comma, or a thousands separator in a number.
func repairJSON(s string) string {
	if json.Valid([]byte(s)) {
		return s
	}
	cur := escapeLooseQuotes(s)
	for n := 0; n < 12; n++ {
		if json.Valid([]byte(cur)) {
			return cur
		}
		next, ok := repairJSONStep(cur)
		if !ok || next == cur {
			break
		}
		cur = next
	}
	if json.Valid([]byte(cur)) {
		return cur
	}
	return s
}

// escapeLooseQuotes turns a double quote inside a string into \", and a raw
// line break inside a string into \n. A quote ends the string only when the
// next non-space character is a JSON delimiter.
func escapeLooseQuotes(s string) string {
	rs := []rune(s)
	var b strings.Builder
	in := false
	esc := false
	for i, c := range rs {
		if !in {
			if c == '"' {
				in = true
			}
			b.WriteRune(c)
			continue
		}
		if esc {
			b.WriteRune(c)
			esc = false
			continue
		}
		if c == '\\' {
			b.WriteRune(c)
			esc = true
			continue
		}
		if c == '"' {
			if quoteEndsString(rs, i+1) {
				in = false
				b.WriteRune(c)
			} else {
				b.WriteString(`\"`)
			}
			continue
		}
		if c == '\n' || c == '\r' {
			b.WriteString(`\n`)
			continue
		}
		b.WriteRune(c)
	}
	return b.String()
}

func quoteEndsString(rs []rune, i int) bool {
	for i < len(rs) {
		switch rs[i] {
		case ' ', '\n', '\r', '\t':
			i++
		case ',', ':', '}', ']':
			return true
		default:
			return false
		}
	}
	return true
}

func repairJSONStep(s string) (string, bool) {
	var v any
	err := json.Unmarshal([]byte(s), &v)
	var syn *json.SyntaxError
	if !errors.As(err, &syn) || syn.Offset < 1 {
		return s, false
	}
	i := int(syn.Offset) - 1
	if i < 0 || i > len(s) {
		return s, false
	}
	msg := syn.Error()
	if i < len(s) && (strings.Contains(msg, "after object key:value pair") || strings.Contains(msg, "after array element")) {
		return s[:i] + "," + s[i:], true
	}
	if strings.Contains(msg, "looking for beginning of value") {
		j := i - 1
		for j >= 0 && isJSONSpace(s[j]) {
			j--
		}
		if j >= 0 && s[j] == ',' {
			return s[:j] + s[j+1:], true
		}
	}
	if strings.Contains(msg, "looking for beginning of object key string") && i < len(s) && isDigit(s[i]) {
		j := i - 1
		for j >= 0 && isJSONSpace(s[j]) {
			j--
		}
		if j > 0 && s[j] == ',' && isDigit(s[j-1]) {
			return s[:j] + s[j+1:], true
		}
	}
	if i < len(s) && s[i] == '$' {
		end := i + 1
		for end < len(s) && (isDigit(s[end]) || s[end] == ',' || s[end] == '.') {
			end++
		}
		return s[:i] + `"` + s[i:end] + `"` + s[end:], true
	}
	return s, false
}

func isJSONSpace(b byte) bool {
	return b == ' ' || b == '\n' || b == '\r' || b == '\t'
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }
