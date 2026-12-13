package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/store"
)

// uploadField reports form fields accepted by POST /documents besides file.
func uploadField(name string) bool {
	switch name {
	case "title", "documentDate", "notes", "location", "spaceId", "sensitivity",
		"folderId", "folder",
		"correspondentId", "correspondent",
		"documentTypeId", "documentType", "kind",
		"tagIds", "tagId", "tags", "tag",
		"entityIds", "entityId", "entities", "entity":
		return true
	default:
		return false
	}
}

func formFirst(fields map[string][]string, keys ...string) string {
	for _, k := range keys {
		for _, raw := range fields[k] {
			if v := strings.TrimSpace(raw); v != "" {
				return v
			}
		}
	}
	return ""
}

func formList(fields map[string][]string, keys ...string) []string {
	var out []string
	for _, k := range keys {
		for _, raw := range fields[k] {
			for _, v := range strings.Split(raw, ",") {
				if v = strings.TrimSpace(v); v != "" && !contains(out, v) {
					out = append(out, v)
				}
			}
		}
	}
	return out
}

func contains(ss []string, v string) bool {
	for _, s := range ss {
		if s == v {
			return true
		}
	}
	return false
}

// applyUploadFields resolves filing metadata (ids or names) onto opts.
// A title is applied only when single is true, matching a one-file upload.
func (s *Server) applyUploadFields(r *http.Request, opts *ingest.Options, fields map[string][]string, single bool) error {
	if single {
		opts.Title = formFirst(fields, "title")
	}
	if date := formFirst(fields, "documentDate"); date != "" {
		if len(date) >= 10 {
			date = date[:10]
		}
		if !validDate(date) {
			return badRequest("documentDate must be YYYY-MM-DD")
		}
		opts.DocumentDate = date
	}
	opts.Notes = formFirst(fields, "notes")
	opts.Location = formFirst(fields, "location")
	if spaceID := formFirst(fields, "spaceId"); spaceID != "" {
		if err := s.checkSpaceWrite(r, spaceID); err != nil {
			return err
		}
		opts.SpaceID = &spaceID
	}
	if sens := formFirst(fields, "sensitivity"); sens != "" {
		lvl, ok := access.ParseSensitivity(sens)
		if !ok {
			return badRequest("sensitivity must be normal, sensitive or secret")
		}
		opts.Sensitivity = lvl
	}
	filing, err := s.store.ResolveFiling(r.Context(), store.FilingRefs{
		Folder:        formFirst(fields, "folderId", "folder"),
		Correspondent: formFirst(fields, "correspondentId", "correspondent"),
		DocumentType:  formFirst(fields, "documentTypeId", "documentType", "kind"),
		Tags:          formList(fields, "tagIds", "tagId", "tags", "tag"),
		Entities:      formList(fields, "entityIds", "entityId", "entities", "entity"),
	})
	if err != nil {
		return explainStore(err)
	}
	opts.FolderID = filing.FolderID
	opts.CorrespondentID = filing.CorrespondentID
	opts.DocumentTypeID = filing.DocumentTypeID
	opts.TagIDs = filing.TagIDs
	opts.EntityIDs = filing.EntityIDs
	return nil
}

// resolvePatchRefs accepts ids or case-insensitive names on a document patch.
func (s *Server) resolvePatchRefs(ctx context.Context, p *store.DocumentPatch) error {
	one := func(opt *store.Optional[string], resolve func(context.Context, string) (string, error)) error {
		if !opt.Set || opt.Value == nil || strings.TrimSpace(*opt.Value) == "" {
			return nil
		}
		id, err := resolve(ctx, *opt.Value)
		if err != nil {
			return explainStore(err)
		}
		opt.Value = &id
		return nil
	}
	if err := one(&p.FolderID, s.store.ResolveFolderID); err != nil {
		return err
	}
	if err := one(&p.CorrespondentID, func(ctx context.Context, ref string) (string, error) {
		got, err := s.store.ResolveFiling(ctx, store.FilingRefs{Correspondent: ref})
		if err != nil || got.CorrespondentID == nil {
			return "", err
		}
		return *got.CorrespondentID, nil
	}); err != nil {
		return err
	}
	if err := one(&p.DocumentTypeID, func(ctx context.Context, ref string) (string, error) {
		got, err := s.store.ResolveFiling(ctx, store.FilingRefs{DocumentType: ref})
		if err != nil || got.DocumentTypeID == nil {
			return "", err
		}
		return *got.DocumentTypeID, nil
	}); err != nil {
		return err
	}
	if p.TagIDs.Set && p.TagIDs.Value != nil && len(*p.TagIDs.Value) > 0 {
		got, err := s.store.ResolveFiling(ctx, store.FilingRefs{Tags: *p.TagIDs.Value})
		if err != nil {
			return explainStore(err)
		}
		p.TagIDs.Value = &got.TagIDs
	}
	if p.Org.PersonIDs.Set && p.Org.PersonIDs.Value != nil && len(*p.Org.PersonIDs.Value) > 0 {
		got, err := s.store.ResolveFiling(ctx, store.FilingRefs{Entities: *p.Org.PersonIDs.Value})
		if err != nil {
			return explainStore(err)
		}
		p.Org.PersonIDs.Value = &got.EntityIDs
	}
	return nil
}

// explainStore turns a name-resolution failure into a 400 the caller can act on.
func explainStore(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalidInput) {
		msg := err.Error()
		if i := strings.Index(msg, ": "); i >= 0 {
			msg = msg[i+2:]
		}
		code := "invalid_reference"
		if errors.Is(err, store.ErrInvalidInput) {
			code = "bad_request"
		}
		return &apiError{http.StatusBadRequest, code, msg}
	}
	return err
}
