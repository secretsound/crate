package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/pipeline"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
)

var validStatuses = map[string]bool{"pending": true, "processing": true, "ready": true, "failed": true}

func parseLimit(raw string, def, maxV int) (int, error) {
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 0, badRequest("limit must be a positive integer")
	}
	return min(n, maxV), nil
}

func (s *Server) listDocuments(w http.ResponseWriter, r *http.Request) error {
	f, err := documentFilterFromQuery(r.URL.Query())
	if err != nil {
		return err
	}
	docs, next, total, err := s.store.ListDocuments(r.Context(), f)
	if err != nil {
		return err
	}
	var nextCursor *string
	if next != "" {
		nextCursor = &next
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": docs, "nextCursor": nextCursor, "total": total})
	return nil
}

func (s *Server) uploadDocuments(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadMB<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		return badRequest("expected multipart/form-data with one or more 'file' fields")
	}
	var (
		files    []*ingest.Spooled
		folderID string
		title    string
		spaceID  string
		sens     string
	)
	defer func() {
		for _, f := range files {
			f.Cleanup()
		}
	}()
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return badRequest("invalid multipart body: %v", err)
		}
		switch part.FormName() {
		case "file":
			if part.FileName() == "" {
				part.Close()
				return badRequest("file field is missing a filename")
			}
			sp, err := s.ingest.Spool(part, part.FileName())
			part.Close()
			if err != nil {
				var mbe *http.MaxBytesError
				if errors.As(err, &mbe) {
					return err
				}
				return fmt.Errorf("spool upload: %w", err)
			}
			files = append(files, sp)
		case "folderId", "title", "spaceId", "sensitivity":
			b, err := io.ReadAll(io.LimitReader(part, 4096))
			part.Close()
			if err != nil {
				return badRequest("invalid form field")
			}
			switch part.FormName() {
			case "folderId":
				folderID = strings.TrimSpace(string(b))
			case "spaceId":
				spaceID = strings.TrimSpace(string(b))
			case "sensitivity":
				sens = strings.TrimSpace(string(b))
			default:
				title = strings.TrimSpace(string(b))
			}
		default:
			part.Close()
		}
	}
	if len(files) == 0 {
		return badRequest("no files uploaded; use one or more 'file' fields")
	}
	for _, f := range files {
		if f.Size == 0 {
			return badRequest("file %q is empty", f.Filename)
		}
	}
	opts := ingest.Options{OwnerID: userIDPtr(r.Context()), Source: "upload"}
	if kind, _ := r.Context().Value(authKindKey).(authKind); kind == authBearer {
		opts.Source = "api"
	}
	if spaceID != "" {
		if err := s.checkSpaceWrite(r, spaceID); err != nil {
			return err
		}
		opts.SpaceID = &spaceID
	}
	if sens != "" {
		lvl, ok := access.ParseSensitivity(sens)
		if !ok {
			return badRequest("sensitivity must be normal, sensitive or secret")
		}
		opts.Sensitivity = lvl
	}
	if folderID != "" {
		if _, err := s.store.GetFolder(r.Context(), folderID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return &apiError{http.StatusBadRequest, "invalid_reference", "folder not found"}
			}
			return err
		}
		opts.FolderID = &folderID
	}
	if len(files) == 1 {
		opts.Title = title
	}
	out := make([]*store.Document, 0, len(files))
	for _, f := range files {
		doc, err := s.ingest.Ingest(r.Context(), f, opts)
		if err != nil {
			return err
		}
		out = append(out, doc)
	}
	files = nil
	writeJSON(w, http.StatusCreated, items[*store.Document]{Items: out})
	return nil
}

func (s *Server) loadDocument(r *http.Request) (*store.Document, error) {
	d, err := s.store.GetDocument(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("document")
	}
	return d, err
}

func (s *Server) getDocument(w http.ResponseWriter, r *http.Request) error {
	d, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	s.auditView(r, d)
	writeJSON(w, http.StatusOK, d)
	return nil
}

func validDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

func (s *Server) patchDocument(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	var p patchFields
	if err := decodeJSON(r, &p); err != nil {
		return err
	}
	var (
		patch store.DocumentPatch
		err   error
	)
	if patch.Title, err = p.optString("title"); err != nil {
		return err
	}
	if patch.Title.Set && (patch.Title.Value == nil || strings.TrimSpace(*patch.Title.Value) == "") {
		return badRequest("title cannot be empty")
	}
	if patch.FolderID, err = p.optID("folderId"); err != nil {
		return err
	}
	if err := s.canEditDoc(r, id); err != nil {
		return err
	}
	if err := s.accessPatch(r, p, id, &patch); err != nil {
		return err
	}
	if patch.CorrespondentID, err = p.optID("correspondentId"); err != nil {
		return err
	}
	if patch.DocumentTypeID, err = p.optID("documentTypeId"); err != nil {
		return err
	}
	if patch.Notes, err = p.optString("notes"); err != nil {
		return err
	}
	if patch.DocumentDate, err = p.optString("documentDate"); err != nil {
		return err
	}
	if v := patch.DocumentDate.Value; v != nil {
		if *v == "" {
			patch.DocumentDate.Value = nil
		} else if len(*v) >= 10 && validDate((*v)[:10]) {
			d := (*v)[:10] // accept full RFC3339 timestamps, keep the date
			patch.DocumentDate.Value = &d
		} else {
			return badRequest("documentDate must be YYYY-MM-DD or null")
		}
	}
	if p.has("tagIds") {
		patch.TagIDs.Set = true
		if !p.isNull("tagIds") {
			var tags []string
			if err := json.Unmarshal(p["tagIds"], &tags); err != nil {
				return badRequest("tagIds must be an array of strings")
			}
			patch.TagIDs.Value = &tags
		}
	}
	if p.has("asn") {
		patch.ASN.Set = true
		if !p.isNull("asn") {
			var n float64
			if err := json.Unmarshal(p["asn"], &n); err != nil || n < 0 || n != float64(int64(n)) {
				return badRequest("asn must be a non-negative integer or null")
			}
			v := int64(n)
			patch.ASN.Value = &v
		}
	}
	if patch.Org.ToCorrespondentID, err = p.optID("toCorrespondentId"); err != nil {
		return err
	}
	if patch.Org.NeedsReview, err = p.optBool("needsReview"); err != nil {
		return err
	}
	if patch.Org.Location, err = p.optString("location"); err != nil {
		return err
	}
	if patch.Org.PaperStatus, err = p.optString("paperStatus"); err != nil {
		return err
	}
	if patch.ExcludeFromAI, err = p.optBool("excludeFromAi"); err != nil {
		return err
	}
	for _, key := range []string{"personIds", "entityIds"} { // entityIds wins when both are sent
		if !p.has(key) {
			continue
		}
		patch.Org.PersonIDs = store.Optional[[]string]{Set: true}
		if !p.isNull(key) {
			var ids []string
			if err := json.Unmarshal(p[key], &ids); err != nil {
				return badRequest("%s must be an array of strings", key)
			}
			patch.Org.PersonIDs.Value = &ids
		}
	}
	if p.has("fields") {
		if p.isNull("fields") {
			return badRequest("fields must be an object")
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(p["fields"], &fields); err != nil {
			return badRequest("fields must be an object")
		}
		patch.Org.Fields = fields
	}
	var beforeFieldValues map[string]any
	if p.has("fields") {
		beforeFieldValues, _ = s.store.GetDocumentFieldValues(r.Context(), id)
	}
	before, _ := s.store.GetDocument(r.Context(), id)
	if err := s.store.UpdateDocument(r.Context(), id, patch); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("document")
		}
		return err
	}
	d, err := s.store.GetDocument(r.Context(), id)
	if err != nil {
		return err
	}
	fields := make([]string, 0, len(p))
	for k := range p {
		fields = append(fields, k)
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "document.update", "document", id, map[string]any{"fields": fields})
	s.afterAccessChange(r, before, d)
	s.broker.Document("updated", id)
	if s.ai != nil && patch.ExcludeFromAI.Set && patch.ExcludeFromAI.Value != nil {
		if *patch.ExcludeFromAI.Value {
			_ = s.ai.Forget(r.Context(), id)
		} else if before == nil || before.ExcludeFromAI {
			s.ai.EnqueueProcessed(r.Context(), id)
		}
	}
	s.emitDocumentChanged(r, before, d)
	if p.has("fields") {
		if afterFieldValues, ferr := s.store.GetDocumentFieldValues(r.Context(), id); ferr == nil {
			s.emitFieldChanges(r, id, beforeFieldValues, afterFieldValues)
		}
	}
	writeJSON(w, http.StatusOK, d)
	return nil
}

func (s *Server) deleteDocument(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	if err := s.canEditDoc(r, id); err != nil {
		return err
	}
	if err := s.store.TrashDocument(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("document")
		}
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "document.trash", "document", id, nil)
	s.broker.Document("deleted", id)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

var validBulkActions = map[string]bool{
	"delete": true, "move": true, "addTags": true, "removeTags": true, "setCorrespondent": true, "setDocumentType": true,
	"addEntities": true, "removeEntities": true, "setEntities": true, "setLocation": true, "setPaperStatus": true,
	"setSensitivity": true, "setSpace": true,
}

func (s *Server) bulkDocuments(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		IDs             []string `json:"ids"`
		Action          string   `json:"action"`
		FolderID        *string  `json:"folderId"`
		TagIDs          []string `json:"tagIds"`
		EntityIDs       []string `json:"entityIds"`
		CorrespondentID *string  `json:"correspondentId"`
		DocumentTypeID  *string  `json:"documentTypeId"`
		Location        *string  `json:"location"`
		PaperStatus     *string  `json:"paperStatus"`
		Sensitivity     string   `json:"sensitivity"`
		SpaceID         *string  `json:"spaceId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if !validBulkActions[body.Action] {
		return badRequest("action must be one of delete, move, addTags, removeTags, setCorrespondent, setDocumentType, addEntities, removeEntities, setEntities, setLocation, setPaperStatus, setSensitivity, setSpace")
	}
	if len(body.IDs) == 0 {
		return badRequest("ids is required")
	}
	if len(body.IDs) > 5000 {
		return badRequest("too many ids (max 5000)")
	}
	emptyToNil := func(p *string) *string {
		if p != nil && *p == "" {
			return nil
		}
		return p
	}
	if err := s.checkBulkAccess(r, body.Action, body.Sensitivity, body.SpaceID); err != nil {
		return err
	}
	befores := s.snapshotDocuments(r.Context(), body.IDs, body.Action)
	n, err := s.store.BulkUpdate(r.Context(), store.BulkAction{
		IDs: body.IDs, Action: body.Action, FolderID: emptyToNil(body.FolderID), TagIDs: body.TagIDs, EntityIDs: body.EntityIDs,
		CorrespondentID: emptyToNil(body.CorrespondentID), DocumentTypeID: emptyToNil(body.DocumentTypeID),
		Location: body.Location, PaperStatus: body.PaperStatus, Sensitivity: body.Sensitivity, SpaceID: body.SpaceID,
	})
	if err != nil {
		return err
	}
	s.afterBulkAccess(r, body.Action, body.Sensitivity, body.SpaceID, body.IDs)
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "document.bulk_"+body.Action, "document", "", map[string]any{"ids": body.IDs, "updated": n})
	evType := "updated"
	if body.Action == "delete" {
		evType = "deleted"
	}
	for _, id := range body.IDs {
		s.broker.Document(evType, id)
	}
	s.emitBulkChanges(r, befores)
	writeJSON(w, http.StatusOK, map[string]int{"updated": n})
	return nil
}

func (s *Server) documentContent(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	d, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	if err := s.requireContentAccess(r, d); err != nil {
		return err
	}
	text, err := s.store.GetDocumentContent(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("document")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text})
	return nil
}

func (s *Server) documentThumbnail(w http.ResponseWriter, r *http.Request) error {
	d, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	if d.ThumbnailKey == nil {
		return notFound("thumbnail")
	}
	ctype := "image/png"
	switch path.Ext(*d.ThumbnailKey) {
	case ".webp":
		ctype = "image/webp"
	case ".jpg", ".jpeg":
		ctype = "image/jpeg"
	}
	if thumbnailLocked(r, d) {
		return s.serveBlurred(w, r, *d.ThumbnailKey)
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	return s.serveObject(w, r, *d.ThumbnailKey, ctype, "", d.UpdatedAt)
}

func (s *Server) documentPreview(w http.ResponseWriter, r *http.Request) error {
	d, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	if err := s.requireContentAccess(r, d); err != nil {
		return err
	}
	s.receiptFor(r, d, "open")
	key, ctype, name := d.OriginalKey, d.MimeType, d.OriginalFilename
	if d.HasArchive {
		key, ctype, name = *d.ArchiveKey, "application/pdf", archiveName(d.OriginalFilename)
	}
	if !safeInline(ctype) {
		// Never let uploaded HTML/SVG run scripts on our origin.
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'")
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	return s.serveObject(w, r, key, ctype, disposition("inline", name), d.UpdatedAt)
}

func (s *Server) documentDownload(w http.ResponseWriter, r *http.Request) error {
	d, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	if err := s.requireContentAccess(r, d); err != nil {
		return err
	}
	s.receiptFor(r, d, "download")
	s.auditDoc(r, "document.download", d, nil)
	key, ctype, name := d.OriginalKey, d.MimeType, d.OriginalFilename
	if r.URL.Query().Get("original") != "true" && d.HasArchive {
		key, ctype, name = *d.ArchiveKey, "application/pdf", archiveName(d.OriginalFilename)
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	return s.serveObject(w, r, key, ctype, disposition("attachment", name), d.UpdatedAt)
}

func safeInline(ctype string) bool {
	return ctype == "application/pdf" || (strings.HasPrefix(ctype, "image/") && ctype != "image/svg+xml")
}

func archiveName(original string) string {
	return strings.TrimSuffix(original, path.Ext(original)) + ".pdf"
}

func disposition(kind, filename string) string {
	if v := mime.FormatMediaType(kind, map[string]string{"filename": filename}); v != "" {
		return v
	}
	return kind
}

// serveObject streams a stored file with Range and conditional request
// support.
func (s *Server) serveObject(w http.ResponseWriter, r *http.Request, key, ctype, disp string, modTime time.Time) error {
	f, info, err := s.storage.Open(r.Context(), key)
	if errors.Is(err, storage.ErrNotFound) {
		return notFound("file")
	}
	if err != nil {
		return err
	}
	defer f.Close()
	w.Header().Set("Content-Type", ctype)
	if disp != "" {
		w.Header().Set("Content-Disposition", disp)
	}
	if info.ModTime.After(modTime) {
		modTime = info.ModTime
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%x-%x"`, modTime.UnixNano(), info.Size))
	http.ServeContent(w, r, "", modTime, f)
	return nil
}

func (s *Server) restoreDocument(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	if err := s.store.RestoreDocument(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("trashed document")
		}
		return err
	}
	d, err := s.store.GetDocument(r.Context(), id)
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "document.restore", "document", id, nil)
	s.broker.Document("updated", id)
	writeJSON(w, http.StatusOK, d)
	return nil
}

func (s *Server) reprocessDocument(w http.ResponseWriter, r *http.Request) error {
	d, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	if err := s.canEditDoc(r, d.ID); err != nil {
		return err
	}
	if err := s.store.SetDocumentStatus(r.Context(), d.ID, store.StatusPending, nil); err != nil {
		return err
	}
	if _, err := s.queue.Enqueue(r.Context(), pipeline.JobType, &d.ID, pipeline.Payload{DocumentID: d.ID}); err != nil {
		return err
	}
	d.Status, d.Error = store.StatusPending, nil
	s.broker.Document("updated", d.ID)
	writeJSON(w, http.StatusAccepted, d)
	return nil
}

func (s *Server) listTrash(w http.ResponseWriter, r *http.Request) error {
	docs, err := s.store.ListTrash(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[*store.Document]{Items: docs})
	return nil
}

func (s *Server) purgeDocument(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	if err := s.ingest.Purge(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("trashed document")
		}
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "document.purge", "document", id, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) emptyTrash(w http.ResponseWriter, r *http.Request) error {
	docs, err := s.store.ListTrash(r.Context())
	if err != nil {
		return err
	}
	for _, d := range docs {
		if err := s.ingest.Purge(r.Context(), d.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "trash.empty", "document", "", map[string]int{"count": len(docs)})
	w.WriteHeader(http.StatusNoContent)
	return nil
}
