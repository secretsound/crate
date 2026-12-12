package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/ingest/cover"
	"github.com/crate-docs/crate/internal/ingest/credential"
	"github.com/crate-docs/crate/internal/retention"
	"github.com/crate-docs/crate/internal/store"
)

// captureRoutes registers physical locations, archive serial numbers, cover
// sheets, the web clipper endpoint and retention.
func (s *Server) captureRoutes(r chi.Router) {
	r.Get("/locations", s.handle(s.listLocations))
	r.Post("/locations", s.handle(s.createLocation))
	r.Get("/asn/next", s.handle(s.nextASN))
	r.Get("/asn/free", s.handle(s.freeASNs))
	r.Get("/asn/{n}", s.handle(s.resolveASN))

	r.Get("/cover-sheets", s.handle(s.listCoverSheets))
	r.Post("/cover-sheets", s.handle(s.createCoverSheet))
	r.Delete("/cover-sheets/{id}", s.handle(s.deleteCoverSheet))

	r.Post("/clip", s.handle(s.clip))

	r.Group(func(r chi.Router) {
		r.Use(requireAdmin)
		r.Get("/sources/scan-to-folder", s.handle(s.scanToFolder))
		r.Patch("/locations/{id}", s.handle(s.renameLocation))
		r.Delete("/locations/{id}", s.handle(s.deleteLocation))

		r.Get("/retention/policies", s.handle(s.listRetentionPolicies))
		r.Put("/retention/policies/{kindId}", s.handle(s.putRetentionPolicy))
		r.Delete("/retention/policies/{kindId}", s.handle(s.deleteRetentionPolicy))
		r.Get("/retention/presets", s.handle(s.listRetentionPresets))
		r.Post("/retention/presets/{id}/apply", s.handle(s.applyRetentionPreset))
		r.Get("/retention/preview", s.handle(s.retentionPreview))
		r.Get("/retention/settings", s.handle(s.getRetentionSettings))
		r.Put("/retention/settings", s.handle(s.putRetentionSettings))
		r.Post("/retention/run", s.handle(s.runRetention))
		r.Get("/retention/flags", s.handle(s.listRetentionFlags))
		r.Post("/retention/flags/{id}/keep", s.handle(s.keepRetentionFlag))
	})
}

// ---- locations

func (s *Server) listLocations(w http.ResponseWriter, r *http.Request) error {
	list, err := s.store.ListLocations(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[*store.Location]{Items: list})
	return nil
}

func (s *Server) createLocation(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	l, err := s.store.CreateLocation(r.Context(), body.Name)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, l)
	return nil
}

func (s *Server) renameLocation(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	l, err := s.store.RenameLocation(r.Context(), chi.URLParam(r, "id"), body.Name)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, l)
	return nil
}

func (s *Server) deleteLocation(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeleteLocation(r.Context(), chi.URLParam(r, "id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- archive serial numbers

func (s *Server) nextASN(w http.ResponseWriter, r *http.Request) error {
	n, err := s.store.NextFreeASN(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]int64{"asn": n})
	return nil
}

func (s *Server) freeASNs(w http.ResponseWriter, r *http.Request) error {
	from, _ := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
	limit, err := parseLimit(r.URL.Query().Get("limit"), 100, 1000)
	if err != nil {
		return err
	}
	list, err := s.store.FreeASNs(r.Context(), from, limit)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[int64]{Items: list})
	return nil
}

// resolveASN finds the document with an archive serial number, for the
// /asn/<n> links printed on labels.
func (s *Server) resolveASN(w http.ResponseWriter, r *http.Request) error {
	n, err := strconv.ParseInt(chi.URLParam(r, "n"), 10, 64)
	if err != nil || n < 1 {
		return badRequest("the archive serial number must be a positive number")
	}
	d, err := s.store.DocumentByASN(r.Context(), n)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("document with that archive number")
		}
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": d.ID, "title": d.Title, "asn": n})
	return nil
}

// ---- cover sheets

type coverWrite struct {
	Name           string   `json:"name"`
	FolderID       *string  `json:"folderId"`
	DocumentTypeID *string  `json:"documentTypeId"`
	TagIDs         []string `json:"tagIds"`
	EntityIDs      []string `json:"entityIds"`
	Location       string   `json:"location"`
	OneTime        bool     `json:"oneTime"`
	ExpiresInDays  int      `json:"expiresInDays"`
}

func (s *Server) needCovers() (*cover.Repo, error) {
	if s.sources == nil || s.sources.Covers == nil {
		return nil, s.sourcesUnavailable()
	}
	return s.sources.Covers, nil
}

func (s *Server) listCoverSheets(w http.ResponseWriter, r *http.Request) error {
	repo, err := s.needCovers()
	if err != nil {
		return err
	}
	list, err := repo.List(r.Context(), s.ownOnly(r))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[*cover.Sheet]{Items: list})
	return nil
}

func (s *Server) createCoverSheet(w http.ResponseWriter, r *http.Request) error {
	repo, err := s.needCovers()
	if err != nil {
		return err
	}
	var body coverWrite
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	// A sheet may only point at folders and kinds its author can see.
	if body.FolderID != nil && *body.FolderID != "" {
		if _, err := s.store.GetFolder(r.Context(), *body.FolderID); err != nil {
			return err
		}
	}
	if body.DocumentTypeID != nil && *body.DocumentTypeID != "" {
		if _, err := s.store.GetEntity(r.Context(), store.DocumentTypes, *body.DocumentTypeID); err != nil {
			return err
		}
	}
	sheet, err := repo.Create(r.Context(), cover.Input{
		Name: body.Name, FolderID: body.FolderID, DocumentTypeID: body.DocumentTypeID, TagIDs: body.TagIDs,
		EntityIDs: body.EntityIDs, Location: body.Location, OneTime: body.OneTime, ExpiresInDays: body.ExpiresInDays,
	}, userIDPtr(r.Context()))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, sheet)
	return nil
}

func (s *Server) deleteCoverSheet(w http.ResponseWriter, r *http.Request) error {
	repo, err := s.needCovers()
	if err != nil {
		return err
	}
	if err := repo.Delete(r.Context(), chi.URLParam(r, "id"), s.ownOnly(r)); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- web clipper

type clipBody struct {
	URL       string   `json:"url"`
	Title     string   `json:"title"`
	Selection string   `json:"selection"`
	HTML      string   `json:"html"`
	FolderID  string   `json:"folderId"`
	TagIDs    []string `json:"tagIds"`
	TagNames  []string `json:"tags"`
	Notes     string   `json:"notes"`
}

// clip stores a page snapshot from the browser extension as a document. The
// pipeline turns the HTML into a PDF (LibreOffice when installed, else the
// page's text) and keeps the snapshot as the original.
func (s *Server) clip(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadMB<<20)
	var body clipBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return err
		}
		if errors.Is(err, io.EOF) {
			return badRequest("request body is required")
		}
		return badRequest("invalid JSON: %v", err)
	}
	ctx := r.Context()
	pageURL, host, err := cleanClipURL(body.URL)
	if err != nil {
		return err
	}
	if strings.TrimSpace(body.HTML) == "" {
		return badRequest("html is required (the page snapshot)")
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = host
	}
	if utf8.RuneCountInString(title) > 200 {
		title = string([]rune(title)[:200])
	}
	opts := ingest.Options{
		Title: title, OwnerID: userIDPtr(ctx), Source: "clip", SourceDetail: host, SourceURL: pageURL,
		TagIDs: []string{},
	}
	if body.FolderID != "" {
		if _, err := s.store.GetFolder(ctx, body.FolderID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return &apiError{http.StatusBadRequest, "invalid_reference", "folder not found"}
			}
			return err
		}
		opts.FolderID = &body.FolderID
	}
	for _, id := range body.TagIDs {
		if _, err := s.store.GetTag(ctx, id); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return &apiError{http.StatusBadRequest, "invalid_reference", "tag not found"}
			}
			return err
		}
		opts.TagIDs = append(opts.TagIDs, id)
	}
	if len(body.TagNames) > 0 {
		ids, err := s.tagIDsByName(r, body.TagNames)
		if err != nil {
			return err
		}
		opts.TagIDs = append(opts.TagIDs, ids...)
	}
	var notes []string
	if sel := strings.TrimSpace(body.Selection); sel != "" {
		if len(sel) > 20000 {
			sel = sel[:20000]
		}
		notes = append(notes, "Selected text:\n"+sel)
	}
	if n := strings.TrimSpace(body.Notes); n != "" {
		notes = append([]string{n}, notes...)
	}
	opts.Notes = strings.Join(notes, "\n\n")

	sp, err := s.ingest.Spool(strings.NewReader(body.HTML), clipFilename(title)+".html")
	if err != nil {
		return err
	}
	defer sp.Cleanup()
	doc, err := s.ingest.Ingest(ctx, sp, opts)
	if err != nil {
		return err
	}
	_ = s.store.Audit(ctx, userIDPtr(ctx), "document.clip", "document", doc.ID, map[string]any{"url": pageURL})
	writeJSON(w, http.StatusCreated, doc)
	return nil
}

// tagIDsByName resolves tag names, creating missing tags.
func (s *Server) tagIDsByName(r *http.Request, names []string) ([]string, error) {
	existing, err := s.store.ListTags(r.Context())
	if err != nil {
		return nil, err
	}
	byName := map[string]string{}
	for _, t := range existing {
		byName[strings.ToLower(t.Name)] = t.ID
	}
	var out []string
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		id, ok := byName[strings.ToLower(n)]
		if !ok {
			t, err := s.store.CreateTag(r.Context(), n, "", nil)
			if err != nil {
				return nil, err
			}
			id = t.ID
			byName[strings.ToLower(n)] = id
		}
		out = append(out, id)
	}
	return out, nil
}

// cleanClipURL accepts http(s) page addresses only, drops credentials and
// the fragment, and returns the address plus its host.
func cleanClipURL(raw string) (string, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", badRequest("url is required")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", "", badRequest("url must be an http or https address")
	}
	u.User, u.Fragment = nil, ""
	out := u.String()
	if len(out) > 2048 {
		return "", "", badRequest("url is too long")
	}
	return out, u.Hostname(), nil
}

// clipFilename turns a page title into a safe file name stem.
func clipFilename(title string) string {
	var b strings.Builder
	for _, r := range title {
		switch {
		case r == ' ' || r == '-' || r == '_':
			b.WriteByte('-')
		case r > 127 || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			if r > 127 && !(r >= 0xC0) {
				continue
			}
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), "-")
	if len([]rune(out)) > 60 {
		out = string([]rune(out)[:60])
	}
	if out == "" {
		return "page"
	}
	return out
}

// ---- scan to folder details

// scanToFolder describes how legacy scanners can reach Crate: the consume
// folder (also the optional SMB share), FTP and WebDAV.
func (s *Server) scanToFolder(w http.ResponseWriter, r *http.Request) error {
	if s.sources == nil {
		return s.sourcesUnavailable()
	}
	ctx := r.Context()
	out := map[string]any{
		"consume": map[string]any{"enabled": s.cfg.ConsumeEnabled, "dir": s.cfg.ConsumeDir, "subdirsAsFolders": s.cfg.ConsumeSubdirsAsFolders},
		// The Samba sidecar is a separate container (docker/compose.smb.yaml);
		// these are its defaults so the page can show matching settings.
		"smb": map[string]any{"share": "crate", "port": 445, "composeFile": "docker/compose.smb.yaml"},
	}
	sc, err := credential.LoadScanner(ctx, s.store)
	if err != nil {
		return err
	}
	out["webdav"] = map[string]any{"path": s.cfg.BasePath + "/dav/inbox", "scannerReady": sc.HasPassword, "username": sc.Username}
	ftpCfg, err := credential.LoadFTP(ctx, s.store)
	if err != nil {
		return err
	}
	out["ftp"] = map[string]any{
		"enabled": ftpCfg.Enabled, "port": ftpCfg.Port, "publicHost": ftpCfg.PublicHost,
		"listening": s.sources.FTP != nil && s.sources.FTP.Listening(), "username": ftpCfg.Username, "hasPassword": ftpCfg.HasPassword,
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// ---- retention

func (s *Server) needRetention() (*retention.Service, error) {
	if s.sources == nil || s.sources.Retention == nil {
		return nil, s.sourcesUnavailable()
	}
	return s.sources.Retention, nil
}

func (s *Server) listRetentionPolicies(w http.ResponseWriter, r *http.Request) error {
	list, err := s.store.ListRetentionPolicies(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[*store.RetentionPolicy]{Items: list})
	return nil
}

func (s *Server) putRetentionPolicy(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		KeepYears    int    `json:"keepYears"`
		Basis        string `json:"basis"`
		Action       string `json:"action"`
		PaperDefault string `json:"paperDefault"`
		Note         string `json:"note"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	p, err := s.store.PutRetentionPolicy(r.Context(), store.RetentionPolicy{
		DocumentTypeID: chi.URLParam(r, "kindId"), KeepYears: body.KeepYears, Basis: body.Basis, Action: body.Action,
		PaperDefault: body.PaperDefault, Note: body.Note,
	})
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "retention.policy", "document_type", p.DocumentTypeID,
		map[string]any{"keepYears": p.KeepYears, "action": p.Action, "paperDefault": p.PaperDefault})
	writeJSON(w, http.StatusOK, p)
	return nil
}

func (s *Server) deleteRetentionPolicy(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeleteRetentionPolicy(r.Context(), chi.URLParam(r, "kindId")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) listRetentionPresets(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, http.StatusOK, items[retention.Preset]{Items: retention.Presets()})
	return nil
}

func (s *Server) applyRetentionPreset(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needRetention()
	if err != nil {
		return err
	}
	var body struct {
		Overwrite bool `json:"overwrite"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			return err
		}
	}
	res, err := svc.ApplyPreset(r.Context(), chi.URLParam(r, "id"), body.Overwrite)
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "retention.preset", "retention", chi.URLParam(r, "id"), res)
	writeJSON(w, http.StatusOK, res)
	return nil
}

func (s *Server) retentionPreview(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needRetention()
	if err != nil {
		return err
	}
	p, err := svc.Preview(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, p)
	return nil
}

func (s *Server) getRetentionSettings(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needRetention()
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": svc.Enabled(r.Context()), "lastRun": svc.LastRun(r.Context()), "lowResource": s.cfg.LowResource,
		"disclaimer": retention.Disclaimer,
	})
	return nil
}

func (s *Server) putRetentionSettings(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needRetention()
	if err != nil {
		return err
	}
	var body struct {
		Enabled bool `json:"enabled"`
		Confirm bool `json:"confirm"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if err := svc.SetEnabled(r.Context(), body.Enabled, body.Confirm); err != nil {
		if errors.Is(err, retention.ErrConfirm) {
			return &apiError{http.StatusBadRequest, "confirmation_required", "review the preview and confirm to turn retention on"}
		}
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "retention.enabled", "retention", "", map[string]any{"enabled": body.Enabled})
	writeJSON(w, http.StatusOK, map[string]any{"enabled": svc.Enabled(r.Context()), "lastRun": svc.LastRun(r.Context())})
	return nil
}

func (s *Server) runRetention(w http.ResponseWriter, r *http.Request) error {
	svc, err := s.needRetention()
	if err != nil {
		return err
	}
	res, err := svc.Run(r.Context())
	if err != nil {
		if errors.Is(err, retention.ErrNotEnabled) {
			return &apiError{http.StatusConflict, "not_enabled", "turn retention on before running it"}
		}
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

func (s *Server) listRetentionFlags(w http.ResponseWriter, r *http.Request) error {
	list, err := s.store.ListRetentionFlags(r.Context(), 200)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[store.RetentionFlag]{Items: list})
	return nil
}

// keepRetentionFlag records the decision to keep a flagged document: the
// flag stays (so the daily job does not flag it again) but is no longer
// listed for review.
func (s *Server) keepRetentionFlag(w http.ResponseWriter, r *http.Request) error {
	// Only flags on documents the admin can see (a Personal space stays private).
	if _, err := s.store.GetDocument(r.Context(), chi.URLParam(r, "id")); err != nil {
		return err
	}
	if err := s.store.KeepRetentionFlag(r.Context(), chi.URLParam(r, "id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ownOnly is the user ID that limits a list or change to the caller's own
// items, or "" for administrators, who may manage everyone's.
func (s *Server) ownOnly(r *http.Request) string {
	u := userFrom(r.Context())
	if u == nil || u.Role == store.RoleAdmin {
		return ""
	}
	return u.ID
}
