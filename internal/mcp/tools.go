package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"path"
	"strings"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/ai"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/store"
)

type idIn struct {
	DocumentID string `json:"documentId"`
}

type docOut struct {
	ID              string         `json:"id"`
	Title           string         `json:"title"`
	Filename        string         `json:"originalFilename"`
	MimeType        string         `json:"mimeType"`
	FolderID        *string        `json:"folderId"`
	CorrespondentID *string        `json:"correspondentId"`
	DocumentTypeID  *string        `json:"documentTypeId"`
	TagIDs          []string       `json:"tagIds"`
	EntityIDs       []string       `json:"entityIds"`
	DocumentDate    *string        `json:"documentDate"`
	Notes           string         `json:"notes"`
	ExcludeFromAI   bool           `json:"excludeFromAi"`
	Fields          map[string]any `json:"fields"`
}

func (d Deps) getDocument(ctx context.Context, req *mcpsdk.CallToolRequest, in idIn) (*mcpsdk.CallToolResult, docOut, error) {
	if _, err := actorFrom(req); err != nil {
		return nil, docOut{}, err
	}
	out, err := d.loadDoc(ctx, in.DocumentID)
	return nil, out, err
}

func (d Deps) loadDoc(ctx context.Context, id string) (docOut, error) {
	doc, err := d.Store.GetDocument(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return docOut{}, errors.New("document not found")
		}
		return docOut{}, err
	}
	fields, err := d.Store.GetDocumentFieldValues(ctx, id)
	if err != nil {
		return docOut{}, err
	}
	if fields == nil {
		fields = map[string]any{}
	}
	return docOut{
		ID: doc.ID, Title: doc.Title, Filename: doc.OriginalFilename, MimeType: doc.MimeType,
		FolderID: doc.FolderID, CorrespondentID: doc.CorrespondentID, DocumentTypeID: doc.DocumentTypeID,
		TagIDs: doc.TagIDs, EntityIDs: doc.EntityIDs, DocumentDate: doc.DocumentDate, Notes: doc.Notes,
		ExcludeFromAI: doc.ExcludeFromAI, Fields: fields,
	}, nil
}

type textOut struct {
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
}

func (d Deps) getDocumentText(ctx context.Context, req *mcpsdk.CallToolRequest, in idIn) (*mcpsdk.CallToolResult, textOut, error) {
	if _, err := actorFrom(req); err != nil {
		return nil, textOut{}, err
	}
	doc, err := d.Store.GetDocument(ctx, in.DocumentID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, textOut{}, errors.New("document not found")
		}
		return nil, textOut{}, err
	}
	if doc.ExcludeFromAI {
		return nil, textOut{}, errors.New("document not found")
	}
	text, err := d.Store.GetDocumentContent(ctx, in.DocumentID)
	if err != nil {
		return nil, textOut{}, err
	}
	const max = 200000
	out := textOut{Text: text}
	if r := []rune(text); len(r) > max {
		out.Text = string(r[:max])
		out.Truncated = true
	}
	return nil, out, nil
}

type updateIn struct {
	DocumentID      string    `json:"documentId"`
	Title           *string   `json:"title,omitempty"`
	DocumentDate    *string   `json:"documentDate,omitempty"`
	CorrespondentID *string   `json:"correspondentId,omitempty"`
	DocumentTypeID  *string   `json:"documentTypeId,omitempty"`
	FolderID        *string   `json:"folderId,omitempty"`
	Notes           *string   `json:"notes,omitempty"`
	TagIDs          *[]string `json:"tagIds,omitempty"`
	EntityIDs       *[]string `json:"entityIds,omitempty"`
}

func (d Deps) updateMetadata(ctx context.Context, req *mcpsdk.CallToolRequest, in updateIn) (*mcpsdk.CallToolResult, docOut, error) {
	who, err := actorFrom(req)
	if err != nil {
		return nil, docOut{}, err
	}
	if err := who.write(); err != nil {
		return nil, docOut{}, err
	}
	if strings.TrimSpace(in.DocumentID) == "" {
		return nil, docOut{}, errors.New("documentId is required")
	}
	var patch store.DocumentPatch
	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			return nil, docOut{}, errors.New("title cannot be empty")
		}
		patch.Title = store.Optional[string]{Set: true, Value: &title}
	}
	if in.DocumentDate != nil {
		date := strings.TrimSpace(*in.DocumentDate)
		if date == "" {
			patch.DocumentDate = store.Optional[string]{Set: true}
		} else {
			if len(date) >= 10 {
				date = date[:10]
			}
			if _, err := time.Parse("2006-01-02", date); err != nil {
				return nil, docOut{}, errors.New("documentDate must be YYYY-MM-DD")
			}
			patch.DocumentDate = store.Optional[string]{Set: true, Value: &date}
		}
	}
	if in.CorrespondentID != nil {
		id, err := d.resolvePatchID(ctx, *in.CorrespondentID, func(ctx context.Context, ref string) (string, error) {
			got, err := d.Store.ResolveFiling(ctx, store.FilingRefs{Correspondent: ref})
			if err != nil || got.CorrespondentID == nil {
				return "", err
			}
			return *got.CorrespondentID, nil
		})
		if err != nil {
			return nil, docOut{}, err
		}
		patch.CorrespondentID = id
	}
	if in.DocumentTypeID != nil {
		id, err := d.resolvePatchID(ctx, *in.DocumentTypeID, func(ctx context.Context, ref string) (string, error) {
			got, err := d.Store.ResolveFiling(ctx, store.FilingRefs{DocumentType: ref})
			if err != nil || got.DocumentTypeID == nil {
				return "", err
			}
			return *got.DocumentTypeID, nil
		})
		if err != nil {
			return nil, docOut{}, err
		}
		patch.DocumentTypeID = id
	}
	if in.FolderID != nil {
		id, err := d.resolvePatchID(ctx, *in.FolderID, d.Store.ResolveFolderID)
		if err != nil {
			return nil, docOut{}, err
		}
		patch.FolderID = id
	}
	if in.Notes != nil {
		patch.Notes = store.Optional[string]{Set: true, Value: in.Notes}
	}
	if in.TagIDs != nil {
		tags, err := d.resolveList(ctx, *in.TagIDs, d.Store.ResolveTagID)
		if err != nil {
			return nil, docOut{}, err
		}
		patch.TagIDs = store.Optional[[]string]{Set: true, Value: &tags}
	}
	if in.EntityIDs != nil {
		entities, err := d.resolveList(ctx, *in.EntityIDs, d.Store.ResolvePersonID)
		if err != nil {
			return nil, docOut{}, err
		}
		patch.Org.PersonIDs = store.Optional[[]string]{Set: true, Value: &entities}
	}
	if err := d.Store.UpdateDocument(ctx, in.DocumentID, patch); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, docOut{}, errors.New("document not found")
		}
		return nil, docOut{}, err
	}
	out, err := d.loadDoc(ctx, in.DocumentID)
	return nil, out, err
}

type tagsOut struct {
	Items []tagItem `json:"items"`
}

type tagItem struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

func (d Deps) listTags(ctx context.Context, req *mcpsdk.CallToolRequest, _ struct{}) (*mcpsdk.CallToolResult, tagsOut, error) {
	if _, err := actorFrom(req); err != nil {
		return nil, tagsOut{}, err
	}
	tags, err := d.Store.ListTags(ctx)
	if err != nil {
		return nil, tagsOut{}, err
	}
	items := make([]tagItem, 0, len(tags))
	for _, t := range tags {
		items = append(items, tagItem{ID: t.ID, Name: t.Name, Color: t.Color})
	}
	return nil, tagsOut{Items: items}, nil
}

type uploadIn struct {
	Filename      string   `json:"filename"`
	ContentBase64 string   `json:"contentBase64"`
	Title         string   `json:"title,omitempty" jsonschema:"title to store; defaults to the filename"`
	DocumentDate  string   `json:"documentDate,omitempty" jsonschema:"YYYY-MM-DD"`
	Notes         string   `json:"notes,omitempty"`
	Location      string   `json:"location,omitempty" jsonschema:"where the paper copy is kept, for example Box 3"`
	Folder        string   `json:"folder,omitempty" jsonschema:"folder id, name, or path such as /Taxes/2025"`
	Tags          []string `json:"tags,omitempty" jsonschema:"tag ids or names"`
	Entities      []string `json:"entities,omitempty" jsonschema:"entity ids or names (people, pets, vehicles, properties)"`
	Correspondent string   `json:"correspondent,omitempty" jsonschema:"sender id or name"`
	DocumentType  string   `json:"documentType,omitempty" jsonschema:"kind id or name"`
	SpaceID       string   `json:"spaceId,omitempty"`
	Sensitivity   string   `json:"sensitivity,omitempty" jsonschema:"normal, sensitive or secret"`
}

type uploadOut struct {
	docOut
	Duplicate bool `json:"duplicate,omitempty"`
}

func (d Deps) uploadDocument(ctx context.Context, req *mcpsdk.CallToolRequest, in uploadIn) (*mcpsdk.CallToolResult, uploadOut, error) {
	who, err := actorFrom(req)
	if err != nil {
		return nil, uploadOut{}, err
	}
	if err := who.write(); err != nil {
		return nil, uploadOut{}, err
	}
	if d.Ingest == nil {
		return nil, uploadOut{}, errors.New("upload is not available")
	}
	name := path.Base(strings.TrimSpace(in.Filename))
	if name == "" || name == "." || name == "/" {
		return nil, uploadOut{}, errors.New("filename is required")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(in.ContentBase64))
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(strings.TrimSpace(in.ContentBase64))
	}
	if err != nil {
		return nil, uploadOut{}, errors.New("contentBase64 is not valid base64")
	}
	if len(raw) == 0 {
		return nil, uploadOut{}, errors.New("file is empty")
	}
	if len(raw) > 32<<20 {
		return nil, uploadOut{}, errors.New("file exceeds 32MB")
	}
	date := strings.TrimSpace(in.DocumentDate)
	if date != "" {
		if len(date) >= 10 {
			date = date[:10]
		}
		if _, err := time.Parse("2006-01-02", date); err != nil {
			return nil, uploadOut{}, errors.New("documentDate must be YYYY-MM-DD")
		}
	}
	var sens access.Sensitivity
	if strings.TrimSpace(in.Sensitivity) != "" {
		lvl, ok := access.ParseSensitivity(in.Sensitivity)
		if !ok {
			return nil, uploadOut{}, errors.New("sensitivity must be normal, sensitive or secret")
		}
		sens = lvl
	}
	var spaceID *string
	if id := strings.TrimSpace(in.SpaceID); id != "" {
		if _, err := d.Store.GetSpace(ctx, id); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil, uploadOut{}, errors.New("unknown space")
			}
			return nil, uploadOut{}, err
		}
		spaceID = &id
	}
	filing, err := d.Store.ResolveFiling(ctx, store.FilingRefs{
		Folder: in.Folder, Correspondent: in.Correspondent, DocumentType: in.DocumentType,
		Tags: in.Tags, Entities: in.Entities,
	})
	if err != nil {
		return nil, uploadOut{}, explainMCP(err)
	}
	// Source detail "mcp" is how processing tells this filing from a human
	// upload, including after a ZIP unpack or barcode split adds a suffix.
	// Those documents stay out of the inbox (needsReview stays false).
	doc, err := d.Ingest.IngestReader(ctx, bytes.NewReader(raw), name, ingest.Options{
		Title: in.Title, DocumentDate: date, Notes: in.Notes, Location: in.Location,
		FolderID: filing.FolderID, CorrespondentID: filing.CorrespondentID, DocumentTypeID: filing.DocumentTypeID,
		TagIDs: filing.TagIDs, EntityIDs: filing.EntityIDs,
		SpaceID: spaceID, Sensitivity: sens,
		OwnerID: &who.UserID, Source: "api", SourceDetail: "mcp",
	})
	if err != nil {
		return nil, uploadOut{}, err
	}
	out, err := d.loadDoc(ctx, doc.ID)
	if err != nil {
		return nil, uploadOut{}, err
	}
	return nil, uploadOut{docOut: out, Duplicate: doc.Duplicate}, nil
}

func (d Deps) resolvePatchID(ctx context.Context, ref string, resolve func(context.Context, string) (string, error)) (store.Optional[string], error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return store.Optional[string]{Set: true}, nil
	}
	id, err := resolve(ctx, ref)
	if err != nil {
		return store.Optional[string]{}, explainMCP(err)
	}
	return store.Optional[string]{Set: true, Value: &id}, nil
}

func (d Deps) resolveList(ctx context.Context, refs []string, resolve func(context.Context, string) (string, error)) ([]string, error) {
	out := []string{}
	seen := map[string]struct{}{}
	for _, ref := range refs {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			continue
		}
		id, err := resolve(ctx, ref)
		if err != nil {
			return nil, explainMCP(err)
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}

func explainMCP(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalidInput) {
		msg := err.Error()
		if i := strings.Index(msg, ": "); i >= 0 {
			msg = msg[i+2:]
		}
		return errors.New(msg)
	}
	return err
}

type askIn struct {
	Message        string `json:"message"`
	ConversationID string `json:"conversationId,omitempty"`
}

func (d Deps) askArchive(ctx context.Context, req *mcpsdk.CallToolRequest, in askIn) (*mcpsdk.CallToolResult, ai.ChatResult, error) {
	who, err := actorFrom(req)
	if err != nil {
		return nil, ai.ChatResult{}, err
	}
	if d.AI == nil {
		return nil, ai.ChatResult{}, errors.New("ai is not configured")
	}
	res, err := d.AI.Chat(ctx, who.UserID, strings.TrimSpace(in.ConversationID), in.Message)
	if err != nil {
		return nil, ai.ChatResult{}, err
	}
	return nil, res, nil
}

type expiringIn struct {
	WithinDays int `json:"withinDays,omitempty"`
	Limit      int `json:"limit,omitempty"`
}

type expiringOut struct {
	Items []store.ExpiringField `json:"items"`
}

func (d Deps) listExpiring(ctx context.Context, req *mcpsdk.CallToolRequest, in expiringIn) (*mcpsdk.CallToolResult, expiringOut, error) {
	if _, err := actorFrom(req); err != nil {
		return nil, expiringOut{}, err
	}
	days := in.WithinDays
	if days < 1 {
		days = 90
	}
	if days > 3650 {
		days = 3650
	}
	if in.Limit < 1 {
		in.Limit = 50
	}
	if in.Limit > 200 {
		in.Limit = 200
	}
	today := time.Now().UTC()
	items, err := d.Store.ListExpiring(ctx, today.Format("2006-01-02"), today.AddDate(0, 0, days).Format("2006-01-02"), in.Limit)
	if err != nil {
		return nil, expiringOut{}, err
	}
	if items == nil {
		items = []store.ExpiringField{}
	}
	return nil, expiringOut{Items: items}, nil
}
