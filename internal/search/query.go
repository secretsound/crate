// Package search parses Crate's user-facing search syntax.
//
// Supported syntax:
//
//	invoice 2025            free-text terms (all must match, prefix-matched)
//	"policy number"         quoted phrase
//	tag:tax tag:"home insurance"
//	entity:Ada              entity name (person:, pet: and similar are aliases)
//	from:acme               correspondent name
//	type:receipt            document type name
//	folder:Taxes            folder name (or /path) including subfolders
//	after:2025-01-01        document date on or after (YYYY, YYYY-MM or YYYY-MM-DD)
//	before:2025-12-31       document date on or before
//	location:"Box 3"        where the paper copy is kept
//	paper:shred             paper status: shred, keep or unknown
package search

import (
	"strings"
	"time"
	"unicode"
)

// Query is a parsed search query.
type Query struct {
	Terms    []string // free-text words
	Phrases  []string // quoted phrases
	Tags     []string
	Entities []string
	From     string
	Type     string
	Folder   string
	After    string // YYYY-MM-DD, inclusive
	Before   string // YYYY-MM-DD, inclusive
	Location string // physical location, e.g. location:"Box 3"
	Paper    string // shred_ok, keep_original or unknown
}

// HasText reports whether the query contains free text to match.
func (q Query) HasText() bool { return len(q.Terms) > 0 || len(q.Phrases) > 0 }

// Parse parses a raw query string. It never fails: unknown or malformed
// filters are treated as plain text.
func Parse(raw string) Query {
	var q Query
	for _, tok := range tokenize(raw) {
		if tok.quoted {
			if p := strings.Join(Words(tok.value), " "); p != "" {
				q.Phrases = append(q.Phrases, p)
			}
			continue
		}
		if tok.key != "" {
			if q.applyFilter(tok.key, tok.value) {
				continue
			}
			q.Terms = append(q.Terms, Words(tok.key+" "+tok.value)...)
			continue
		}
		q.Terms = append(q.Terms, Words(tok.value)...)
	}
	return q
}

func (q *Query) applyFilter(key, value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	switch strings.ToLower(key) {
	case "tag":
		q.Tags = append(q.Tags, value)
	case "entity", "person", "pet", "vehicle", "property":
		q.Entities = append(q.Entities, value)
	case "from", "correspondent":
		q.From = value
	case "type":
		q.Type = value
	case "folder":
		q.Folder = value
	case "location", "loc":
		q.Location = value
	case "paper":
		p := NormalizePaper(value)
		if p == "" {
			return false
		}
		q.Paper = p
	case "after":
		d, ok := normalizeDate(value, false)
		if !ok {
			return false
		}
		q.After = d
	case "before":
		d, ok := normalizeDate(value, true)
		if !ok {
			return false
		}
		q.Before = d
	default:
		return false
	}
	return true
}

// normalizeDate expands YYYY or YYYY-MM to a full date: the first day of the
// period, or the last day when end is true.
func normalizeDate(s string, end bool) (string, bool) {
	layouts := []struct {
		layout string
		add    func(time.Time) time.Time
	}{
		{"2006-01-02", func(t time.Time) time.Time { return t }},
		{"2006-01", func(t time.Time) time.Time { return t.AddDate(0, 1, -1) }},
		{"2006", func(t time.Time) time.Time { return t.AddDate(1, 0, -1) }},
	}
	for _, l := range layouts {
		if len(s) != len(l.layout) {
			continue
		}
		t, err := time.Parse(l.layout, s)
		if err != nil {
			continue
		}
		if end {
			t = l.add(t)
		}
		return t.Format("2006-01-02"), true
	}
	return "", false
}

type token struct {
	key    string
	value  string
	quoted bool
}

// tokenize splits on whitespace, honoring double quotes both for bare
// phrases ("a b") and filter values (tag:"a b").
func tokenize(s string) []token {
	var (
		out []token
		r   = []rune(s)
		i   = 0
	)
	for i < len(r) {
		for i < len(r) && unicode.IsSpace(r[i]) {
			i++
		}
		if i >= len(r) {
			break
		}
		if r[i] == '"' {
			j := i + 1
			for j < len(r) && r[j] != '"' {
				j++
			}
			out = append(out, token{value: string(r[i+1 : min(j, len(r))]), quoted: true})
			i = j + 1
			continue
		}
		start := i
		key := ""
		for i < len(r) && !unicode.IsSpace(r[i]) {
			if r[i] == ':' && key == "" && i > start {
				key = string(r[start:i])
				i++
				if i < len(r) && r[i] == '"' {
					j := i + 1
					for j < len(r) && r[j] != '"' {
						j++
					}
					out = append(out, token{key: key, value: string(r[i+1 : min(j, len(r))])})
					i = j + 1
					key = "\x00"
					break
				}
				start = i
				continue
			}
			i++
		}
		switch key {
		case "\x00":
		case "":
			out = append(out, token{value: string(r[start:i])})
		default:
			out = append(out, token{key: key, value: string(r[start:i])})
		}
	}
	return out
}

// Words splits text into lowercase alphanumeric words. Everything else is a
// separator, which makes the result safe to embed in FTS query syntax.
func Words(s string) []string {
	f := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	return f
}

// NormalizePaper maps user-typed paper statuses (shred, keep, unknown and
// their stored forms) to shred_ok, keep_original or unknown; "" if unknown.
func NormalizePaper(v string) string {
	switch strings.ToLower(strings.NewReplacer("-", "_", " ", "_").Replace(strings.TrimSpace(v))) {
	case "shred", "shred_ok", "shredok", "ok":
		return "shred_ok"
	case "keep", "keep_original", "original", "keeporiginal":
		return "keep_original"
	case "unknown", "unset":
		return "unknown"
	}
	return ""
}
