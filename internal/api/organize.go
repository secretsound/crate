package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/configio"
	"github.com/crate-docs/crate/internal/docops"
	"github.com/crate-docs/crate/internal/pdfops"
	"github.com/crate-docs/crate/internal/pipeline"
	"github.com/crate-docs/crate/internal/search"
	"github.com/crate-docs/crate/internal/store"
)

// organizeRoutes registers document-organization endpoints. Static document
// paths (/documents/merge, /documents/collate) are registered by the caller
// before /documents/{id}.
func (s *Server) organizeRoutes(r chi.Router) {
	r.Post("/documents/merge", s.handle(s.mergeDocuments))
	r.Post("/documents/collate", s.handle(s.collateDocuments))

	r.Get("/documents/{id}/pages", s.handle(s.listPages))
	r.Post("/documents/{id}/pages", s.handle(s.arrangePages))
	r.Get("/documents/{id}/pages/{n}/thumbnail", s.handle(s.pageThumbnail))
	r.Post("/documents/{id}/split", s.handle(s.splitDocument))
	r.Post("/documents/{id}/extract", s.handle(s.extractPages))

	r.Get("/documents/{id}/versions", s.handle(s.listVersions))
	r.Get("/documents/{id}/versions/{version}/download", s.handle(s.downloadVersion))
	r.Post("/documents/{id}/versions/{version}/restore", s.handle(s.restoreVersion))

	r.Get("/documents/{id}/relations", s.handle(s.listRelations))
	r.Post("/documents/{id}/relations", s.handle(s.createRelation))
	r.Delete("/documents/{id}/relations/{relId}", s.handle(s.deleteRelation))

	r.Post("/documents/{id}/duplicates/ignore", s.handle(s.ignoreDuplicate))

	r.Get("/fields", s.handle(s.listFields))
	r.Post("/fields", s.handle(s.createField))
	r.Get("/fields/{id}", s.handle(s.getField))
	r.Patch("/fields/{id}", s.handle(s.patchField))
	r.Delete("/fields/{id}", s.handle(s.deleteField))
	r.Get("/document-types/{id}/fields", s.handle(s.getKindFields))
	r.Put("/document-types/{id}/fields", s.handle(s.putKindFields))

	// /people is the deprecated alias of /entities.
	for _, base := range []string{"/entities", "/people"} {
		r.Get(base, s.handle(s.listPeople))
		r.Post(base, s.handle(s.createPerson))
		r.Patch(base+"/{id}", s.handle(s.patchPerson))
		r.Delete(base+"/{id}", s.handle(s.deletePerson))
	}

	r.Get("/saved-views", s.handle(s.listSavedViews))
	r.Post("/saved-views", s.handle(s.createSavedView))
	r.Patch("/saved-views/{id}", s.handle(s.patchSavedView))
	r.Delete("/saved-views/{id}", s.handle(s.deleteSavedView))

	r.Get("/duplicates", s.handle(s.listDuplicates))

	r.Group(func(r chi.Router) {
		r.Use(requireAdmin)
		r.Get("/jobs", s.handle(s.listJobs))
		r.Get("/jobs/types", s.handle(s.jobTypes))
		r.Post("/jobs/recover", s.handle(s.recoverStuckJobs))
		r.Post("/jobs/{id}/retry", s.handle(s.retryJob))
		r.Delete("/jobs/{id}", s.handle(s.deleteJob))
		r.Patch("/jobs/{id}", s.handle(s.patchJob))

		r.Get("/settings/pdf-passwords", s.handle(s.getPDFPasswords))
		r.Put("/settings/pdf-passwords", s.handle(s.putPDFPasswords))
		r.Get("/settings/export", s.handle(s.exportConfig))
		r.Post("/settings/import", s.handle(s.importConfig))
	})
}

func (s *Server) fileOps() (*docops.Service, error) {
	if s.fileOpsSvc == nil {
		return nil, &apiError{http.StatusServiceUnavailable, "unavailable", "document tools are not available"}
	}
	return s.fileOpsSvc, nil
}

func pathInt(r *http.Request, name string) (int, error) {
	n, err := strconv.Atoi(chi.URLParam(r, name))
	if err != nil || n < 1 {
		return 0, badRequest("%s must be a positive integer", name)
	}
	return n, nil
}

func queryFlag(q url.Values, key string) (set, value bool) {
	switch q.Get(key) {
	case "true", "1":
		return true, true
	case "false", "0":
		return true, false
	default:
		return false, false
	}
}

func firstQuery(q url.Values, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(q.Get(k)); v != "" {
			return v
		}
	}
	return ""
}

// listQuery collects values of repeated or comma-separated parameters.
func listQuery(q url.Values, keys ...string) []string {
	var out []string
	for _, k := range keys {
		for _, raw := range q[k] {
			for _, v := range strings.Split(raw, ",") {
				if v = strings.TrimSpace(v); v != "" && !slices.Contains(out, v) {
					out = append(out, v)
				}
			}
		}
	}
	return out
}

// queryDate reads an optional YYYY-MM-DD parameter.
func queryDate(q url.Values, keys ...string) (string, error) {
	v := firstQuery(q, keys...)
	if v != "" && !validDate(v) {
		return "", badRequest("%s must be YYYY-MM-DD", keys[0])
	}
	return v, nil
}

// documentFilterFromQuery reads document list filters, including custom
// fields. Field conditions are repeated `field=key:op:value` parameters
// (op:value may also be supplied as `field.<key>=op:value`). Relative dates
// (today, +30d, -2w) are accepted for date fields.
func documentFilterFromQuery(q url.Values) (store.DocumentFilter, error) {
	limit, err := parseLimit(q.Get("limit"), 50, 200)
	if err != nil {
		return store.DocumentFilter{}, err
	}
	f := store.DocumentFilter{
		FolderID:        firstQuery(q, "folderId", "folder"),
		Unfiled:         q.Get("unfiled") == "true" || q.Get("unfiled") == "1",
		Inbox:           q.Get("inbox") == "true" || q.Get("inbox") == "1",
		TagID:           firstQuery(q, "tagId", "tag"),
		CorrespondentID: firstQuery(q, "correspondentId", "from"),
		DocumentTypeID:  firstQuery(q, "documentTypeId", "kind"),
		Status:          q.Get("status"),
		SpaceID:         q.Get("spaceId"),
		OwnerID:         q.Get("ownerId"),
		Sensitivity:     q.Get("sensitivity"),
		Sort:            q.Get("sort"),
		Cursor:          q.Get("cursor"),
		Limit:           limit,
	}
	if f.Status != "" && !validStatuses[f.Status] {
		return f, badRequest("status must be one of pending, processing, ready, failed")
	}
	if f.Sort != "" && !store.ValidSorts[f.Sort] && !store.IsFieldSort(f.Sort) {
		return f, badRequest("sort must be createdAt, title, documentDate, field.<key>, each with an optional leading -")
	}
	if set, v := queryFlag(q, "needsReview"); set {
		f.Org.NeedsReview = &v
	}
	if set, v := queryFlag(q, "review"); set && v {
		f.Org.ReviewQueue = true
	}
	f.Org.EntityIDs = listQuery(q, "entity", "entityId", "person", "personId")
	if f.DateFrom, err = queryDate(q, "dateFrom", "after"); err != nil {
		return f, err
	}
	if f.DateTo, err = queryDate(q, "dateTo", "before"); err != nil {
		return f, err
	}
	f.Org.ToEntityID = firstQuery(q, "toEntityId", "to")
	f.Org.Location = firstQuery(q, "location")
	if v := firstQuery(q, "paper", "paperStatus"); v != "" {
		if f.Org.PaperStatus = search.NormalizePaper(v); f.Org.PaperStatus == "" {
			return f, badRequest("paper must be shred_ok, keep_original or unknown")
		}
	}
	if set, v := queryFlag(q, "missingFields"); set && v {
		f.Org.MissingFields = true
	}
	if set, v := queryFlag(q, "hideSuperseded"); set && v {
		f.Org.HideSuperseded = true
	}
	if set, v := queryFlag(q, "duplicates"); set && v {
		f.Org.Duplicates = true
	}
	var fields []store.FieldFilter
	for _, raw := range q["field"] {
		ff, err := parseFieldParam(raw)
		if err != nil {
			return f, err
		}
		fields = append(fields, ff)
	}
	for key, vs := range q {
		name, ok := strings.CutPrefix(key, "field.")
		if !ok || name == "" {
			continue
		}
		for _, raw := range vs {
			op, value, _ := strings.Cut(raw, ":")
			if op == "" {
				op = "eq"
				value = raw
			}
			if !store.ValidFieldOps[op] {
				return f, badRequest("unknown field operator %q", op)
			}
			fields = append(fields, store.FieldFilter{Field: name, Op: op, Value: value})
		}
	}
	f.Org.Fields = fields
	return f, nil
}

// prepareDocumentFilter resolves entity filters. Each value is an id or a
// case-insensitive name. An unknown name is an error, so a typo does not
// look like an empty archive.
func (s *Server) prepareDocumentFilter(ctx context.Context, f store.DocumentFilter) (store.DocumentFilter, error) {
	if len(f.Org.EntityIDs) == 0 {
		return f, nil
	}
	ids := make([]string, 0, len(f.Org.EntityIDs))
	seen := map[string]struct{}{}
	for _, raw := range f.Org.EntityIDs {
		id, err := s.store.ResolvePersonID(ctx, raw)
		if err != nil {
			return f, explainStore(err)
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	f.Org.EntityIDs = ids
	return f, nil
}

func parseFieldParam(raw string) (store.FieldFilter, error) {
	parts := strings.SplitN(raw, ":", 3)
	if len(parts) < 2 || strings.TrimSpace(parts[0]) == "" || parts[1] == "" {
		return store.FieldFilter{}, badRequest("field filters look like due_date:lte:+30d")
	}
	if !store.ValidFieldOps[parts[1]] {
		return store.FieldFilter{}, badRequest("unknown field operator %q", parts[1])
	}
	ff := store.FieldFilter{Field: parts[0], Op: parts[1]}
	if len(parts) == 3 {
		ff.Value = parts[2]
	}
	return ff, nil
}

// --- pages and versions ---

func (s *Server) listPages(w http.ResponseWriter, r *http.Request) error {
	d, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	pages, err := s.store.ListPages(r.Context(), d.ID, r.URL.Query().Get("text") == "true")
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[store.Page]{Items: pages})
	return nil
}

func (s *Server) pageThumbnail(w http.ResponseWriter, r *http.Request) error {
	d, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	n, err := pathInt(r, "n")
	if err != nil {
		return err
	}
	p, err := s.store.GetPage(r.Context(), d.ID, n)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("page")
	}
	if err != nil {
		return err
	}
	if p.ThumbnailKey == nil {
		return notFound("page thumbnail")
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	return s.serveObject(w, r, *p.ThumbnailKey, "image/png", "", d.UpdatedAt)
}

func (s *Server) arrangePages(w http.ResponseWriter, r *http.Request) error {
	ops, err := s.fileOps()
	if err != nil {
		return err
	}
	var body struct {
		Pages   []pdfops.PageEdit `json:"pages"`
		SplitAt []int             `json:"splitAt"`
		Reason  string            `json:"reason"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	docs, err := ops.Arrange(r.Context(), chi.URLParam(r, "id"), body.Pages, body.SplitAt, userIDPtr(r.Context()))
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "document.pages", "document", chi.URLParam(r, "id"), map[string]any{"pages": len(body.Pages), "splitAt": body.SplitAt})
	for _, d := range docs {
		s.broker.Document("updated", d.ID)
	}
	writeJSON(w, http.StatusOK, items[*store.Document]{Items: docs})
	return nil
}

func (s *Server) splitDocument(w http.ResponseWriter, r *http.Request) error {
	ops, err := s.fileOps()
	if err != nil {
		return err
	}
	var body struct {
		Starts []int `json:"starts"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	docs, err := ops.Split(r.Context(), chi.URLParam(r, "id"), body.Starts, userIDPtr(r.Context()))
	if err != nil {
		return err
	}
	for _, d := range docs {
		s.broker.Document("updated", d.ID)
	}
	writeJSON(w, http.StatusOK, items[*store.Document]{Items: docs})
	return nil
}

func (s *Server) extractPages(w http.ResponseWriter, r *http.Request) error {
	ops, err := s.fileOps()
	if err != nil {
		return err
	}
	var body struct {
		Pages  []int  `json:"pages"`
		Remove bool   `json:"remove"`
		Title  string `json:"title"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	doc, err := ops.Extract(r.Context(), chi.URLParam(r, "id"), body.Pages, body.Remove, body.Title, userIDPtr(r.Context()))
	if err != nil {
		return err
	}
	s.broker.Document("created", doc.ID)
	if body.Remove {
		s.broker.Document("updated", chi.URLParam(r, "id"))
	}
	writeJSON(w, http.StatusCreated, doc)
	return nil
}

func (s *Server) mergeDocuments(w http.ResponseWriter, r *http.Request) error {
	ops, err := s.fileOps()
	if err != nil {
		return err
	}
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	doc, err := ops.Merge(r.Context(), body.IDs, userIDPtr(r.Context()))
	if err != nil {
		return err
	}
	s.broker.Document("updated", doc.ID)
	writeJSON(w, http.StatusOK, doc)
	return nil
}

func (s *Server) collateDocuments(w http.ResponseWriter, r *http.Request) error {
	ops, err := s.fileOps()
	if err != nil {
		return err
	}
	var body struct {
		FrontID string `json:"frontId"`
		BackID  string `json:"backId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	doc, err := ops.Collate(r.Context(), body.FrontID, body.BackID, userIDPtr(r.Context()))
	if err != nil {
		return err
	}
	s.broker.Document("updated", doc.ID)
	writeJSON(w, http.StatusOK, doc)
	return nil
}

func (s *Server) listVersions(w http.ResponseWriter, r *http.Request) error {
	d, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	vs, err := s.store.ListVersions(r.Context(), d.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[*store.Version]{Items: vs})
	return nil
}

func (s *Server) downloadVersion(w http.ResponseWriter, r *http.Request) error {
	d, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	n, err := pathInt(r, "version")
	if err != nil {
		return err
	}
	v, err := s.store.GetVersion(r.Context(), d.ID, n)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("version")
	}
	if err != nil {
		return err
	}
	name := d.OriginalFilename
	if v.Version != 1 {
		name = strings.TrimSuffix(name, ".pdf") + "-v" + strconv.Itoa(v.Version) + ".pdf"
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	return s.serveObject(w, r, v.FileKey, v.MimeType, disposition("attachment", name), v.CreatedAt)
}

func (s *Server) restoreVersion(w http.ResponseWriter, r *http.Request) error {
	ops, err := s.fileOps()
	if err != nil {
		return err
	}
	n, err := pathInt(r, "version")
	if err != nil {
		return err
	}
	doc, err := ops.Restore(r.Context(), chi.URLParam(r, "id"), n, userIDPtr(r.Context()))
	if errors.Is(err, store.ErrNotFound) {
		return notFound("version")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, doc)
	return nil
}

// --- fields ---

func (s *Server) listFields(w http.ResponseWriter, r *http.Request) error {
	fs, err := s.store.ListFieldDefinitions(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[*store.FieldDefinition]{Items: fs})
	return nil
}

func (s *Server) getField(w http.ResponseWriter, r *http.Request) error {
	f, err := s.store.GetFieldDefinition(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		return notFound("field")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, f)
	return nil
}

func (s *Server) createField(w http.ResponseWriter, r *http.Request) error {
	var body store.FieldDefinition
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	body.ID = ""
	f, err := s.store.CreateFieldDefinition(r.Context(), &body)
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "field.create", "field", f.ID, map[string]string{"key": f.Key})
	writeJSON(w, http.StatusCreated, f)
	return nil
}

func (s *Server) patchField(w http.ResponseWriter, r *http.Request) error {
	var p patchFields
	if err := decodeJSON(r, &p); err != nil {
		return err
	}
	var patch store.FieldDefinitionPatch
	if p.has("name") {
		name, err := p.optString("name")
		if err != nil || name.Value == nil {
			return badRequest("name must be a string")
		}
		patch.Name = name.Value
	}
	if p.has("key") {
		key, err := p.optString("key")
		if err != nil || key.Value == nil {
			return badRequest("key must be a string")
		}
		patch.Key = key.Value
	}
	if p.has("type") {
		t, err := p.optString("type")
		if err != nil || t.Value == nil {
			return badRequest("type must be a string")
		}
		ft := store.FieldType(*t.Value)
		patch.Type = &ft
	}
	if p.has("description") {
		d, err := p.optString("description")
		if err != nil {
			return err
		}
		desc := ""
		if d.Value != nil {
			desc = *d.Value
		}
		patch.Description = &desc
	}
	if p.has("options") {
		var opts store.FieldOptions
		if err := json.Unmarshal(p["options"], &opts); err != nil {
			return badRequest("options must be an object")
		}
		patch.Options = &opts
	}
	f, err := s.store.UpdateFieldDefinition(r.Context(), chi.URLParam(r, "id"), patch)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("field")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, f)
	return nil
}

func (s *Server) deleteField(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeleteFieldDefinition(r.Context(), chi.URLParam(r, "id")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("field")
		}
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) getKindFields(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.store.GetEntity(r.Context(), store.DocumentTypes, chi.URLParam(r, "id")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("document type")
		}
		return err
	}
	list, err := s.store.GetKindFields(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[store.KindField]{Items: list})
	return nil
}

func (s *Server) putKindFields(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	if _, err := s.store.GetEntity(r.Context(), store.DocumentTypes, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("document type")
		}
		return err
	}
	var body struct {
		Fields []struct {
			FieldID  string `json:"fieldId"`
			Field    string `json:"field"`
			Required bool   `json:"required"`
			Position int    `json:"position"`
		} `json:"fields"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	list := make([]store.KindField, 0, len(body.Fields))
	for i, it := range body.Fields {
		key := it.FieldID
		if key == "" {
			key = it.Field
		}
		f, err := s.store.GetFieldDefinition(r.Context(), key)
		if errors.Is(err, store.ErrNotFound) {
			return badRequest("unknown field %q", key)
		}
		if err != nil {
			return err
		}
		pos := it.Position
		if pos == 0 {
			pos = i
		}
		list = append(list, store.KindField{FieldID: f.ID, Required: it.Required, Position: pos})
	}
	if err := s.store.SetKindFields(r.Context(), id, list); err != nil {
		return err
	}
	out, err := s.store.GetKindFields(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[store.KindField]{Items: out})
	return nil
}

// --- entities ---

func (s *Server) listPeople(w http.ResponseWriter, r *http.Request) error {
	ps, err := s.store.ListPeople(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[*store.Person]{Items: ps})
	return nil
}

func (s *Server) createPerson(w http.ResponseWriter, r *http.Request) error {
	var body store.Person
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	body.ID = ""
	p, err := s.store.CreatePerson(r.Context(), &body)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, p)
	return nil
}

func (s *Server) patchPerson(w http.ResponseWriter, r *http.Request) error {
	var p patchFields
	if err := decodeJSON(r, &p); err != nil {
		return err
	}
	var patch store.PersonPatch
	for key, dst := range map[string]**string{"name": &patch.Name, "type": &patch.Type, "color": &patch.Color} {
		if p.has(key) {
			o, err := p.optString(key)
			if err != nil || o.Value == nil {
				return badRequest("%s must be a string", key)
			}
			*dst = o.Value
		}
	}
	if p.has("relationship") {
		o, err := p.optString("relationship")
		if err != nil {
			return err
		}
		v := ""
		if o.Value != nil {
			v = *o.Value
		}
		patch.Relationship = &v
	}
	person, err := s.store.UpdatePerson(r.Context(), chi.URLParam(r, "id"), patch)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("entity")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, person)
	return nil
}

func (s *Server) deletePerson(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeletePerson(r.Context(), chi.URLParam(r, "id")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("entity")
		}
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- relations and duplicates ---

func (s *Server) listRelations(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.loadDocument(r); err != nil {
		return err
	}
	list, err := s.store.ListRelations(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[store.Relation]{Items: list})
	return nil
}

func (s *Server) createRelation(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.loadDocument(r); err != nil {
		return err
	}
	var body struct {
		DocumentID string `json:"documentId"`
		Type       string `json:"type"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if _, err := s.store.GetDocument(r.Context(), body.DocumentID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return badRequest("documentId does not exist")
		}
		return err
	}
	id, err := s.store.CreateRelation(r.Context(), chi.URLParam(r, "id"), body.DocumentID, body.Type, userIDPtr(r.Context()))
	if err != nil {
		return err
	}
	s.broker.Document("updated", chi.URLParam(r, "id"))
	s.broker.Document("updated", body.DocumentID)
	list, err := s.store.ListRelations(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		return err
	}
	for _, rel := range list {
		if rel.ID == id {
			writeJSON(w, http.StatusCreated, rel)
			return nil
		}
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
	return nil
}

func (s *Server) deleteRelation(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeleteRelation(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "relId")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("relation")
		}
		return err
	}
	s.broker.Document("updated", chi.URLParam(r, "id"))
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) listDuplicates(w http.ResponseWriter, r *http.Request) error {
	f, err := documentFilterFromQuery(r.URL.Query())
	if err != nil {
		return err
	}
	if f, err = s.prepareDocumentFilter(r.Context(), f); err != nil {
		return err
	}
	f.Org.Duplicates = true
	docs, next, total, err := s.store.ListDocuments(r.Context(), f)
	if err != nil {
		return err
	}
	ids := []string{}
	for _, d := range docs {
		if d.PossibleDuplicateOf != nil {
			ids = append(ids, *d.PossibleDuplicateOf)
		}
	}
	others, err := s.store.GetDocumentsByIDs(r.Context(), ids)
	if err != nil {
		return err
	}
	byID := map[string]*store.Document{}
	for _, d := range others {
		byID[d.ID] = d
	}
	type pair struct {
		Document *store.Document `json:"document"`
		Of       *store.Document `json:"of"`
	}
	itemsOut := make([]pair, 0, len(docs))
	for _, d := range docs {
		var of *store.Document
		if d.PossibleDuplicateOf != nil {
			of = byID[*d.PossibleDuplicateOf]
		}
		itemsOut = append(itemsOut, pair{Document: d, Of: of})
	}
	var nextCursor *string
	if next != "" {
		nextCursor = &next
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": itemsOut, "nextCursor": nextCursor, "total": total})
	return nil
}

func (s *Server) ignoreDuplicate(w http.ResponseWriter, r *http.Request) error {
	d, err := s.loadDocument(r)
	if err != nil {
		return err
	}
	var body struct {
		OtherID string `json:"otherId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	other := body.OtherID
	if other == "" && d.PossibleDuplicateOf != nil {
		other = *d.PossibleDuplicateOf
	}
	if other == "" {
		return badRequest("otherId is required")
	}
	if err := s.store.IgnoreDuplicate(r.Context(), d.ID, other); err != nil {
		return err
	}
	s.broker.Document("updated", d.ID)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- saved views ---

func (s *Server) listSavedViews(w http.ResponseWriter, r *http.Request) error {
	uid := ""
	if u := userFrom(r.Context()); u != nil {
		uid = u.ID
	}
	views, err := s.store.ListSavedViews(r.Context(), uid)
	if err != nil {
		return err
	}
	if r.URL.Query().Get("counts") == "true" || r.URL.Query().Get("counts") == "1" {
		for _, v := range views {
			n, err := s.savedViewCount(r, v.Query)
			if err != nil {
				continue
			}
			v.Count = &n
		}
	}
	writeJSON(w, http.StatusOK, items[*store.SavedView]{Items: views})
	return nil
}

func (s *Server) savedViewCount(r *http.Request, query string) (int, error) {
	vals, err := url.ParseQuery(strings.TrimPrefix(query, "?"))
	if err != nil {
		return 0, err
	}
	f, err := documentFilterFromQuery(vals)
	if err != nil {
		return 0, err
	}
	if f, err = s.prepareDocumentFilter(r.Context(), f); err != nil {
		return 0, err
	}
	f.Limit = 1
	f.Cursor = ""
	_, _, total, err := s.store.ListDocuments(r.Context(), f)
	return total, err
}

func (s *Server) createSavedView(w http.ResponseWriter, r *http.Request) error {
	var body store.SavedView
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	body.ID = ""
	body.OwnerID = userIDPtr(r.Context())
	v, err := s.store.CreateSavedView(r.Context(), &body)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, v)
	return nil
}

func (s *Server) patchSavedView(w http.ResponseWriter, r *http.Request) error {
	var p patchFields
	if err := decodeJSON(r, &p); err != nil {
		return err
	}
	var patch store.SavedViewPatch
	if p.has("name") {
		o, err := p.optString("name")
		if err != nil || o.Value == nil {
			return badRequest("name must be a string")
		}
		patch.Name = o.Value
	}
	if p.has("query") {
		o, err := p.optString("query")
		if err != nil || o.Value == nil {
			return badRequest("query must be a string")
		}
		patch.Query = o.Value
	}
	if p.has("view") {
		o, err := p.optString("view")
		if err != nil || o.Value == nil {
			return badRequest("view must be a string")
		}
		patch.View = o.Value
	}
	if p.has("icon") {
		o, err := p.optString("icon")
		if err != nil || o.Value == nil {
			return badRequest("icon must be a string")
		}
		patch.Icon = o.Value
	}
	if p.has("showInSidebar") {
		o, err := p.optBool("showInSidebar")
		if err != nil || o.Value == nil {
			return err
		}
		patch.ShowInSidebar = o.Value
	}
	if p.has("pinToDashboard") {
		o, err := p.optBool("pinToDashboard")
		if err != nil || o.Value == nil {
			return err
		}
		patch.PinToDashboard = o.Value
	}
	if p.has("position") {
		var n int
		if err := json.Unmarshal(p["position"], &n); err != nil {
			return badRequest("position must be an integer")
		}
		patch.Position = &n
	}
	uid := ""
	if u := userFrom(r.Context()); u != nil {
		uid = u.ID
	}
	v, err := s.store.UpdateSavedView(r.Context(), chi.URLParam(r, "id"), uid, patch)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("saved view")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, v)
	return nil
}

func (s *Server) deleteSavedView(w http.ResponseWriter, r *http.Request) error {
	uid := ""
	if u := userFrom(r.Context()); u != nil {
		uid = u.ID
	}
	if err := s.store.DeleteSavedView(r.Context(), chi.URLParam(r, "id"), uid); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("saved view")
		}
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- jobs ---

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	limit, err := parseLimit(q.Get("limit"), 100, 500)
	if err != nil {
		return err
	}
	offset := 0
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return badRequest("offset must be a non-negative integer")
		}
		offset = n
	}
	status := q.Get("status")
	if status != "" && status != "pending" && status != "running" && status != "done" && status != "failed" {
		return badRequest("status must be one of pending, running, done, failed")
	}
	jobs, total, err := s.store.ListJobs(r.Context(), store.JobFilter{
		Status: status, Type: q.Get("type"), DocumentID: q.Get("documentId"), Limit: limit, Offset: offset,
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": jobs, "total": total})
	return nil
}

func (s *Server) jobTypes(w http.ResponseWriter, r *http.Request) error {
	types, err := s.store.JobTypes(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[string]{Items: types})
	return nil
}

func (s *Server) recoverStuckJobs(w http.ResponseWriter, r *http.Request) error {
	n, err := pipeline.RecoverStuck(r.Context(), s.store, s.queue, s.log)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]int{"requeued": n})
	return nil
}

func (s *Server) retryJob(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	if err := s.store.RetryJobNow(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("job")
		}
		return err
	}
	j, err := s.store.GetJob(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, j)
	return nil
}

func (s *Server) deleteJob(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeleteJob(r.Context(), chi.URLParam(r, "id")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("job")
		}
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) patchJob(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Priority *int `json:"priority"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if body.Priority == nil {
		return badRequest("priority is required")
	}
	id := chi.URLParam(r, "id")
	if err := s.store.SetJobPriority(r.Context(), id, *body.Priority); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("job")
		}
		return err
	}
	j, err := s.store.GetJob(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, j)
	return nil
}

// --- passwords and settings-as-code ---

func (s *Server) getPDFPasswords(w http.ResponseWriter, r *http.Request) error {
	ops, err := s.fileOps()
	if err != nil {
		return err
	}
	list := ops.Passwords(r.Context())
	if list == nil {
		list = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"passwords": list})
	return nil
}

func (s *Server) putPDFPasswords(w http.ResponseWriter, r *http.Request) error {
	ops, err := s.fileOps()
	if err != nil {
		return err
	}
	var body struct {
		Passwords []string `json:"passwords"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if body.Passwords == nil {
		body.Passwords = []string{}
	}
	if err := ops.SetPasswords(r.Context(), body.Passwords); err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "settings.pdf_passwords", "settings", "", map[string]int{"count": len(body.Passwords)})
	return s.getPDFPasswords(w, r)
}

func selectedSections(q url.Values) []string {
	var out []string
	if raw := q.Get("sections"); raw != "" {
		for _, p := range strings.Split(raw, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	out = append(out, q["section"]...)
	return out
}

func (s *Server) exportConfig(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	if u := userFrom(ctx); u != nil {
		ctx = configio.WithUser(ctx, u.ID)
	}
	doc, err := configio.New(s.store).Export(ctx, selectedSections(r.URL.Query()))
	if err != nil {
		return err
	}
	w.Header().Set("Content-Disposition", disposition("attachment", "crate-config.json"))
	writeJSON(w, http.StatusOK, doc)
	return nil
}

func (s *Server) importConfig(w http.ResponseWriter, r *http.Request) error {
	var doc configio.Document
	if err := decodeJSON(r, &doc); err != nil {
		return err
	}
	uid := ""
	if u := userFrom(r.Context()); u != nil {
		uid = u.ID
	}
	res, err := configio.New(s.store).Import(r.Context(), &doc, selectedSections(r.URL.Query()), &configio.ImportContext{UserID: uid})
	if err != nil {
		if errors.Is(err, configio.ErrFormat) {
			return badRequest("%s", err.Error())
		}
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "settings.import", "settings", "", nil)
	writeJSON(w, http.StatusOK, map[string]any{"results": res})
	return nil
}
