package pipeline

import (
	"testing"

	"github.com/crate-docs/crate/internal/store"
)

func TestMCPUploadSkipsReview(t *testing.T) {
	cases := []struct {
		name string
		doc  *store.Document
		skip bool
	}{
		{name: "mcp", doc: &store.Document{Source: "api", SourceDetail: "mcp"}, skip: true},
		{name: "mcp zip", doc: &store.Document{Source: "api", SourceDetail: "mcp taxes.zip"}, skip: true},
		{name: "mcp split", doc: &store.Document{Source: "api", SourceDetail: "mcp · split 1/2"}, skip: true},
		{name: "mcp cover", doc: &store.Document{Source: "api", SourceDetail: "mcp · cover sheet Taxes"}, skip: true},
		{name: "upload", doc: &store.Document{Source: "upload"}, skip: false},
		{name: "api token", doc: &store.Document{Source: "api"}, skip: false},
		{name: "email", doc: &store.Document{Source: "email", SourceDetail: "Home · a@b.test"}, skip: false},
		{name: "consume", doc: &store.Document{Source: "consume"}, skip: false},
		{name: "scanner", doc: &store.Document{Source: "scanner", SourceDetail: "Hallway"}, skip: false},
		{name: "camera share", doc: &store.Document{Source: "upload", SourceDetail: "share"}, skip: false},
		{name: "nil", doc: nil, skip: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := mcpUpload(tc.doc); got != tc.skip {
				t.Fatalf("mcpUpload() = %v, want %v", got, tc.skip)
			}
		})
	}
}
