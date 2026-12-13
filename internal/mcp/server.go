// Package mcp exposes Crate to Model Context Protocol clients at /mcp.
// Callers authenticate with an existing API token. Read tokens can search
// and read; write tokens can also update metadata and upload.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/ai"
	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/search"
	"github.com/crate-docs/crate/internal/store"
)

// Deps are the archive operations the tools call.
type Deps struct {
	Store  *store.Store
	AI     *ai.Service
	Ingest *ingest.Service
	Log    *slog.Logger
}

// Handler is the streamable HTTP MCP endpoint, including bearer-token auth.
func Handler(d Deps) http.Handler {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	server := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "crate", Version: "4"}, nil)
	addTools(server, d)
	stream := mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server { return server }, &mcpsdk.StreamableHTTPOptions{
		Stateless:                  true,
		JSONResponse:               true,
		DisableLocalhostProtection: true,
		MaxRequestBodyBytes:        64 << 20,
		Logger:                     d.Log,
	})
	return mcpauth.RequireBearerToken(d.verify, &mcpauth.RequireBearerTokenOptions{
		Scopes:                 []string{"read"},
		AllowMissingExpiration: true,
	})(d.withViewer(stream))
}

// withViewer scopes every tool call to what the token's user may see.
// MCP clients are AI clients, so sensitive and secret documents stay hidden
// from them whatever the user's role (see access.Viewer.HideSensitive).
func (d Deps) withViewer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := mcpauth.TokenInfoFromContext(r.Context())
		if info == nil || d.Store == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		u, err := d.Store.GetUser(r.Context(), info.UserID)
		if err != nil || u.Disabled || u.FamilyRole == access.RoleGuest {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		v, err := d.Store.LoadViewer(r.Context(), u)
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		v.HideSensitive, v.Source = true, "mcp"
		ctx := access.WithViewer(r.Context(), v)
		ctx = access.WithClient(ctx, access.Client{IP: r.RemoteAddr, UserAgent: r.UserAgent()})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (d Deps) verify(ctx context.Context, token string, _ *http.Request) (*mcpauth.TokenInfo, error) {
	if d.Store == nil || !strings.HasPrefix(token, auth.APITokenPrefix) {
		return nil, fmt.Errorf("%w", mcpauth.ErrInvalidToken)
	}
	user, scope, err := d.Store.AuthenticateToken(ctx, auth.HashToken(token))
	if err != nil || user == nil || user.Disabled {
		return nil, fmt.Errorf("%w", mcpauth.ErrInvalidToken)
	}
	scopes := []string{"read"}
	if scope == "write" {
		scopes = append(scopes, "write")
	}
	return &mcpauth.TokenInfo{UserID: user.ID, Scopes: scopes}, nil
}

func addTools(server *mcpsdk.Server, d Deps) {
	mcpsdk.AddTool(server, &mcpsdk.Tool{Name: "search_documents", Description: "Search the archive. mode is keyword, semantic, or hybrid. Name filters go in the query: entity:Nova, tag:tax, from:acme, type:receipt, folder:Taxes."}, d.searchDocuments)
	mcpsdk.AddTool(server, &mcpsdk.Tool{Name: "get_document", Description: "Return one document's metadata and custom fields."}, d.getDocument)
	mcpsdk.AddTool(server, &mcpsdk.Tool{Name: "get_document_text", Description: "Return the extracted text of a document."}, d.getDocumentText)
	mcpsdk.AddTool(server, &mcpsdk.Tool{Name: "update_metadata", Description: "Update a document's metadata. Folder, correspondent, kind, tag and entity values accept an id or a case-insensitive name. Requires a write token."}, d.updateMetadata)
	mcpsdk.AddTool(server, &mcpsdk.Tool{Name: "list_tags", Description: "List tags."}, d.listTags)
	mcpsdk.AddTool(server, &mcpsdk.Tool{Name: "upload_document", Description: "Upload a document and file it in the same call. Folder, correspondent, kind, tags and entities accept an id or a case-insensitive name. A folder may be a path like /Taxes/2025. A duplicate checksum returns the existing document and does not change its metadata. Requires a write token."}, d.uploadDocument)
	mcpsdk.AddTool(server, &mcpsdk.Tool{Name: "ask_archive", Description: "Ask a question answered only from retrieved archive excerpts."}, d.askArchive)
	mcpsdk.AddTool(server, &mcpsdk.Tool{Name: "list_expiring", Description: "List documents with a due, expiry, renewal, or validity date coming up."}, d.listExpiring)
}

type actor struct {
	UserID string
	Scopes []string
}

func actorFrom(req *mcpsdk.CallToolRequest) (actor, error) {
	if req == nil || req.Extra == nil || req.Extra.TokenInfo == nil || req.Extra.TokenInfo.UserID == "" {
		return actor{}, errors.New("not authenticated")
	}
	return actor{UserID: req.Extra.TokenInfo.UserID, Scopes: req.Extra.TokenInfo.Scopes}, nil
}

func (a actor) write() error {
	if !slices.Contains(a.Scopes, "write") {
		return errors.New("write scope required")
	}
	return nil
}

type searchIn struct {
	Query string `json:"query"`
	Limit int    `json:"limit,omitempty"`
	Mode  string `json:"mode,omitempty"`
}

type searchItem struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Snippet  string  `json:"snippet"`
	FolderID *string `json:"folderId"`
}

type searchOut struct {
	Items []searchItem `json:"items"`
	Total int          `json:"total"`
	Mode  string       `json:"mode"`
}

func (d Deps) searchDocuments(ctx context.Context, req *mcpsdk.CallToolRequest, in searchIn) (*mcpsdk.CallToolResult, searchOut, error) {
	if _, err := actorFrom(req); err != nil {
		return nil, searchOut{}, err
	}
	if in.Limit < 1 {
		in.Limit = 20
	}
	if in.Limit > 50 {
		in.Limit = 50
	}
	mode := in.Mode
	if mode == "" {
		mode = "keyword"
	}
	var (
		hits  []store.SearchHit
		total int
		err   error
	)
	if mode == "keyword" {
		hits, total, err = d.Store.Search.Search(ctx, store.SearchParams{Query: search.Parse(in.Query), Limit: in.Limit})
	} else if d.AI == nil {
		return nil, searchOut{}, errors.New("ai is not configured")
	} else {
		hits, total, err = d.AI.Search(ctx, in.Query, mode, "", "", in.Limit)
	}
	if err != nil {
		return nil, searchOut{}, err
	}
	items := make([]searchItem, 0, len(hits))
	for _, h := range hits {
		if h.Document == nil {
			continue
		}
		items = append(items, searchItem{
			ID: h.Document.ID, Title: h.Document.Title, FolderID: h.Document.FolderID,
			Snippet: stripMark(h.Snippet),
		})
	}
	return nil, searchOut{Items: items, Total: total, Mode: mode}, nil
}

func stripMark(s string) string {
	s = strings.ReplaceAll(s, "<mark>", "")
	s = strings.ReplaceAll(s, "</mark>", "")
	return s
}
