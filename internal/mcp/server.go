// Package mcp exposes Crate to Model Context Protocol clients at /mcp.
// Callers authenticate with an existing API token. Read tokens can search
// and read; write tokens can also update metadata and upload.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"math"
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
	mcpsdk.AddTool(server, &mcpsdk.Tool{Name: "search_documents", Description: "Search the archive. mode is keyword, semantic, or hybrid. Semantic hits, and hybrid hits that matched an embedding, include score (cosine similarity of the best passage, where 1 is the same meaning) and page (the 1-based page of that passage). Keyword hits have no score. Passages under about 0.2 are weak, the same cutoff Ask uses; set minScore to drop embedding hits below a floor. Keyword hits are kept, because they have no score. Each hit includes the matching passage, document date, folder path, correspondent, kind, tags, entities, and custom fields keyed by field key. Use the custom fields for amounts and dates. A cited passage can quote a label next to the wrong amount when the page was read column by column. Name filters go in the query: entity:Nova, tag:tax, from:acme, type:receipt, folder:Taxes."}, d.searchDocuments)
	mcpsdk.AddTool(server, &mcpsdk.Tool{Name: "get_document", Description: "Return one document's metadata and custom fields."}, d.getDocument)
	mcpsdk.AddTool(server, &mcpsdk.Tool{Name: "get_document_text", Description: "Return the extracted text of a document."}, d.getDocumentText)
	mcpsdk.AddTool(server, &mcpsdk.Tool{Name: "update_metadata", Description: "Update a document's metadata. Folder, correspondent, kind, tag and entity values accept an id or a case-insensitive name. Requires a write token."}, d.updateMetadata)
	mcpsdk.AddTool(server, &mcpsdk.Tool{Name: "list_tags", Description: "List tags."}, d.listTags)
	mcpsdk.AddTool(server, &mcpsdk.Tool{Name: "upload_document", Description: "Upload a document and file it in the same call. It is created already reviewed and does not appear in the inbox. Folder, correspondent, kind, tags and entities accept an id or a case-insensitive name. A folder may be a path like /Taxes/2025. A duplicate checksum returns the existing document and does not change its metadata. Requires a write token."}, d.uploadDocument)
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
	Query    string   `json:"query" jsonschema:"search text. Name filters go in the query, such as entity:Nova, tag:tax, from:acme, type:receipt, folder:Taxes"`
	Limit    int      `json:"limit,omitempty" jsonschema:"maximum hits to return, from 1 to 50. Default 20"`
	Mode     string   `json:"mode,omitempty" jsonschema:"keyword, semantic, or hybrid. Default keyword"`
	MinScore *float64 `json:"minScore,omitempty" jsonschema:"drop semantic and hybrid embedding hits whose cosine score is below this value, from 0 to 1. Keyword hits are kept"`
}

type searchItem struct {
	ID            string         `json:"id"`
	Title         string         `json:"title"`
	Snippet       string         `json:"snippet" jsonschema:"the passage that matched"`
	Page          *int           `json:"page,omitempty" jsonschema:"1-based page of that passage. Set for embedding hits"`
	Score         *float64       `json:"score,omitempty" jsonschema:"cosine similarity of that passage, from 0 to 1. Absent for keyword hits"`
	DocumentDate  *string        `json:"documentDate,omitempty"`
	FolderID      *string        `json:"folderId,omitempty"`
	Folder        string         `json:"folder,omitempty" jsonschema:"folder path"`
	Correspondent string         `json:"correspondent,omitempty"`
	DocumentType  string         `json:"documentType,omitempty" jsonschema:"kind name"`
	Tags          []string       `json:"tags,omitempty"`
	Entities      []string       `json:"entities,omitempty"`
	Fields        map[string]any `json:"fields,omitempty" jsonschema:"custom field values keyed by field key, such as due_date"`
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
	if in.MinScore != nil && (*in.MinScore < 0 || *in.MinScore > 1) {
		return nil, searchOut{}, errors.New("minScore must be between 0 and 1")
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
	if in.MinScore != nil && mode != "keyword" {
		hits = dropBelow(hits, *in.MinScore)
		total = len(hits)
	}
	items, err := d.presentSearch(ctx, hits)
	if err != nil {
		return nil, searchOut{}, err
	}
	return nil, searchOut{Items: items, Total: total, Mode: mode}, nil
}

// dropBelow removes embedding hits under floor. Hits with no score, which is
// every keyword hit, stay.
func dropBelow(hits []store.SearchHit, floor float64) []store.SearchHit {
	out := make([]store.SearchHit, 0, len(hits))
	for _, h := range hits {
		if h.Score > 0 && h.Score < floor {
			continue
		}
		out = append(out, h)
	}
	return out
}

type searchLabels struct {
	folder map[string]string
	corr   map[string]string
	kind   map[string]string
	tag    map[string]string
	person map[string]string
}

func (d Deps) presentSearch(ctx context.Context, hits []store.SearchHit) ([]searchItem, error) {
	items := make([]searchItem, 0, len(hits))
	if len(hits) == 0 || d.Store == nil {
		return items, nil
	}
	labels, err := d.searchLabels(ctx)
	if err != nil {
		return nil, err
	}
	for _, h := range hits {
		doc := h.Document
		if doc == nil {
			continue
		}
		item := searchItem{
			ID: doc.ID, Title: doc.Title, Snippet: passage(h),
			Page: h.Page, DocumentDate: doc.DocumentDate, FolderID: doc.FolderID,
		}
		if h.Score > 0 {
			score := math.Round(h.Score*10000) / 10000
			item.Score = &score
		}
		if doc.FolderID != nil {
			item.Folder = labels.folder[*doc.FolderID]
		}
		if doc.CorrespondentID != nil {
			item.Correspondent = labels.corr[*doc.CorrespondentID]
		}
		if doc.DocumentTypeID != nil {
			item.DocumentType = labels.kind[*doc.DocumentTypeID]
		}
		for _, id := range doc.TagIDs {
			if name := labels.tag[id]; name != "" {
				item.Tags = append(item.Tags, name)
			}
		}
		for _, id := range doc.EntityIDs {
			if name := labels.person[id]; name != "" {
				item.Entities = append(item.Entities, name)
			}
		}
		fields, err := d.Store.GetDocumentFieldValues(ctx, doc.ID)
		if err != nil {
			return nil, err
		}
		if len(fields) > 0 {
			item.Fields = fields
		}
		items = append(items, item)
	}
	return items, nil
}

func passage(h store.SearchHit) string {
	if strings.TrimSpace(h.Excerpt) != "" {
		return strings.TrimSpace(h.Excerpt)
	}
	return html.UnescapeString(stripMark(h.Snippet))
}

func (d Deps) searchLabels(ctx context.Context) (searchLabels, error) {
	labels := searchLabels{
		folder: map[string]string{}, corr: map[string]string{}, kind: map[string]string{},
		tag: map[string]string{}, person: map[string]string{},
	}
	folders, err := d.Store.ListFolders(ctx)
	if err != nil {
		return labels, err
	}
	for _, f := range folders {
		if f.Path != "" {
			labels.folder[f.ID] = f.Path
		} else {
			labels.folder[f.ID] = f.Name
		}
	}
	corrs, err := d.Store.ListEntities(ctx, store.Correspondents)
	if err != nil {
		return labels, err
	}
	for _, e := range corrs {
		labels.corr[e.ID] = e.Name
	}
	kinds, err := d.Store.ListEntities(ctx, store.DocumentTypes)
	if err != nil {
		return labels, err
	}
	for _, e := range kinds {
		labels.kind[e.ID] = e.Name
	}
	tags, err := d.Store.ListTags(ctx)
	if err != nil {
		return labels, err
	}
	for _, t := range tags {
		labels.tag[t.ID] = t.Name
	}
	people, err := d.Store.ListPeople(ctx)
	if err != nil {
		return labels, err
	}
	for _, p := range people {
		labels.person[p.ID] = p.Name
	}
	return labels, nil
}

func stripMark(s string) string {
	s = strings.ReplaceAll(s, "<mark>", "")
	s = strings.ReplaceAll(s, "</mark>", "")
	return s
}
