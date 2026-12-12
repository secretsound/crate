package search

import (
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		in   string
		want Query
	}{
		{"", Query{}},
		{"invoice", Query{Terms: []string{"invoice"}}},
		{"  Invoice   2025 ", Query{Terms: []string{"invoice", "2025"}}},
		{`"policy number" home`, Query{Terms: []string{"home"}, Phrases: []string{"policy number"}}},
		{`"unterminated phrase`, Query{Phrases: []string{"unterminated phrase"}}},
		{`tag:tax tag:"home insurance"`, Query{Tags: []string{"tax", "home insurance"}}},
		{"from:acme type:receipt folder:Taxes", Query{From: "acme", Type: "receipt", Folder: "Taxes"}},
		{"after:2025-01-15 before:2025-02", Query{After: "2025-01-15", Before: "2025-02-28"}},
		{"after:2024 before:2024", Query{After: "2024-01-01", Before: "2024-12-31"}},
		{"before:2024-02", Query{Before: "2024-02-29"}},
		{"after:yesterday", Query{Terms: []string{"after", "yesterday"}}},
		{"after:2025-13-01", Query{Terms: []string{"after", "2025", "13", "01"}}},
		{"unknown:value", Query{Terms: []string{"unknown", "value"}}},
		{"tag:", Query{Terms: []string{"tag"}}},
		{"http://example.com", Query{Terms: []string{"http", "example", "com"}}},
		{`AND OR "NOT" NEAR(x)`, Query{Terms: []string{"and", "or", "near", "x"}, Phrases: []string{"not"}}},
		{`co-op café's`, Query{Terms: []string{"co", "op", "café", "s"}}},
		{`"*" '"`, Query{}},
		{`TAG:Tax invoice`, Query{Tags: []string{"Tax"}, Terms: []string{"invoice"}}},
		{`folder:"My Docs/2025" x`, Query{Folder: "My Docs/2025", Terms: []string{"x"}}},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			got := Parse(tc.in)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Parse(%q)\n got  %#v\n want %#v", tc.in, got, tc.want)
			}
		})
	}
}

func TestHasText(t *testing.T) {
	if Parse("tag:x").HasText() {
		t.Fatal("filter-only query reported text")
	}
	if !Parse(`"a b"`).HasText() || !Parse("a").HasText() {
		t.Fatal("text query not detected")
	}
}
