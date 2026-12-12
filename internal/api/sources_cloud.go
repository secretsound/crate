package api

import (
	"errors"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/ingest/cloud"
	"github.com/crate-docs/crate/internal/store"
)

func (s *Server) cloudRoutes(r chi.Router) {
	r.Get("/sources/cloud/providers", s.handle(s.cloudProviders))
	r.Get("/sources/cloud", s.handle(s.listCloudSources))
	r.Post("/sources/cloud", s.handle(s.createCloudSource))
	r.Get("/sources/cloud/{id}", s.handle(s.getCloudSource))
	r.Patch("/sources/cloud/{id}", s.handle(s.patchCloudSource))
	r.Delete("/sources/cloud/{id}", s.handle(s.deleteCloudSource))
	r.Post("/sources/cloud/{id}/oauth/start", s.handle(s.startCloudOAuth))
	r.Post("/sources/cloud/{id}/oauth/complete", s.handle(s.completeCloudOAuth))
	r.Post("/sources/cloud/{id}/token", s.handle(s.setCloudToken))
	r.Post("/sources/cloud/{id}/browse", s.handle(s.browseCloud))
	r.Post("/sources/cloud/{id}/run", s.handle(s.runCloudSource))
	r.Post("/sources/takeout", s.handle(s.uploadTakeout))
	r.Get("/sources/remotes", s.handle(s.listRemotes))
}

type cloudWrite struct {
	Name     string            `json:"name"`
	Provider string            `json:"provider"`
	Enabled  bool              `json:"enabled"`
	Secrets  map[string]string `json:"secrets"`
	cloud.Config
}

func (s *Server) needCloud() error {
	if s.sources == nil || s.sources.Cloud == nil {
		return s.sourcesUnavailable()
	}
	return nil
}

func (s *Server) cloudProviders(w http.ResponseWriter, r *http.Request) error {
	if err := s.needCloud(); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[*cloud.Provider]{Items: cloud.Providers()})
	return nil
}

func (s *Server) listCloudSources(w http.ResponseWriter, r *http.Request) error {
	if err := s.needCloud(); err != nil {
		return err
	}
	list, err := s.sources.Cloud.Repo.List(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[*cloud.Source]{Items: list})
	return nil
}

func (s *Server) getCloudSource(w http.ResponseWriter, r *http.Request) error {
	src, err := s.loadCloud(r)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, src)
	return nil
}

func (s *Server) createCloudSource(w http.ResponseWriter, r *http.Request) error {
	if err := s.needCloud(); err != nil {
		return err
	}
	src, secrets, err := s.readCloud(r, nil)
	if err != nil {
		return err
	}
	id := userFrom(r.Context()).ID
	src.OwnerID = &id
	if err := s.sources.Cloud.Repo.Save(r.Context(), src, secrets); err != nil {
		return err
	}
	src, err = s.sources.Cloud.Repo.Get(r.Context(), src.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, src)
	return nil
}

func (s *Server) patchCloudSource(w http.ResponseWriter, r *http.Request) error {
	cur, err := s.loadCloud(r)
	if err != nil {
		return err
	}
	src, secrets, err := s.readCloud(r, cur)
	if err != nil {
		return err
	}
	if err := s.sources.Cloud.Repo.Save(r.Context(), src, secrets); err != nil {
		return err
	}
	src, err = s.sources.Cloud.Repo.Get(r.Context(), src.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, src)
	return nil
}

func (s *Server) deleteCloudSource(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.loadCloud(r); err != nil {
		return err
	}
	if err := s.sources.Cloud.Repo.Delete(r.Context(), chi.URLParam(r, "id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) startCloudOAuth(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.loadCloud(r); err != nil {
		return err
	}
	var body cloud.StartRequest
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	body.SourceID = chi.URLParam(r, "id")
	res, err := s.sources.Cloud.StartOAuth(r.Context(), body)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("cloud source")
		}
		return badRequest("%s", err.Error())
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

func (s *Server) completeCloudOAuth(w http.ResponseWriter, r *http.Request) error {
	if err := s.needCloud(); err != nil {
		return err
	}
	var body struct {
		URL string `json:"url"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	q, err := cloud.ParseCallback(body.URL)
	if err != nil {
		return badRequest("%s", err.Error())
	}
	src, err := s.sources.Cloud.CompleteOAuth(r.Context(), q)
	if err != nil {
		return badRequest("%s", err.Error())
	}
	writeJSON(w, http.StatusOK, src)
	return nil
}

func (s *Server) setCloudToken(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.loadCloud(r); err != nil {
		return err
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	src, err := s.sources.Cloud.SetToken(r.Context(), chi.URLParam(r, "id"), body.Token)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("cloud source")
		}
		return badRequest("%s", err.Error())
	}
	writeJSON(w, http.StatusOK, src)
	return nil
}

func (s *Server) browseCloud(w http.ResponseWriter, r *http.Request) error {
	src, err := s.loadCloud(r)
	if err != nil {
		return err
	}
	var body struct {
		Path string `json:"path"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			return err
		}
	}
	entries, err := s.sources.Cloud.Browse(r.Context(), src, body.Path)
	if err != nil {
		if errors.Is(err, cloud.ErrNotConnected) {
			return &apiError{http.StatusConflict, "not_connected", err.Error()}
		}
		return badRequest("%s", err.Error())
	}
	if entries == nil {
		entries = []cloud.BrowseEntry{}
	}
	writeJSON(w, http.StatusOK, items[cloud.BrowseEntry]{Items: entries})
	return nil
}

func (s *Server) runCloudSource(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.loadCloud(r); err != nil {
		return err
	}
	run, err := s.sources.Cloud.RunSource(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, cloud.ErrRunning) {
		return busy(err)
	}
	if errors.Is(err, cloud.ErrNotConnected) {
		return &apiError{http.StatusConflict, "not_connected", err.Error()}
	}
	if run == nil {
		return err
	}
	writeJSON(w, http.StatusOK, run)
	return nil
}

func (s *Server) listRemotes(w http.ResponseWriter, r *http.Request) error {
	if err := s.needCloud(); err != nil {
		return err
	}
	list, err := s.sources.Cloud.Remotes(r.Context())
	if err != nil {
		return err
	}
	if list == nil {
		list = []cloud.Remote{}
	}
	writeJSON(w, http.StatusOK, items[cloud.Remote]{Items: list})
	return nil
}

func (s *Server) uploadTakeout(w http.ResponseWriter, r *http.Request) error {
	if err := s.needCloud(); err != nil {
		return err
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadMB<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return err
		}
		return badRequest("expected a multipart upload with a file field")
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		return badRequest("file is required")
	}
	defer f.Close()
	tmp, err := os.CreateTemp(s.ingest.TmpDir(), "takeout-*")
	if err != nil {
		return err
	}
	if _, err := io.Copy(tmp, f); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	opts := cloud.TakeoutOptions{OwnerID: userIDPtr(r.Context())}
	if r.FormValue("mapFolders") == "true" || r.FormValue("mapFolders") == "1" {
		opts.MapFolders = true
	}
	if id := strings.TrimSpace(r.FormValue("targetFolderId")); id != "" {
		opts.TargetFolderID = &id
	}
	if tags := r.Form["tagIds"]; len(tags) > 0 {
		opts.TagIDs = tags
	} else if raw := strings.TrimSpace(r.FormValue("tagIds")); raw != "" {
		opts.TagIDs = strings.Split(raw, ",")
	}
	run := s.sources.Cloud.StartTakeout(r.Context(), tmp.Name(), hdr.Filename, opts)
	writeJSON(w, http.StatusAccepted, run)
	return nil
}

func (s *Server) loadCloud(r *http.Request) (*cloud.Source, error) {
	if err := s.needCloud(); err != nil {
		return nil, err
	}
	src, err := s.sources.Cloud.Repo.Get(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("cloud source")
	}
	return src, err
}

func (s *Server) readCloud(r *http.Request, cur *cloud.Source) (*cloud.Source, map[string]string, error) {
	var body cloudWrite
	if err := decodeJSON(r, &body); err != nil {
		return nil, nil, err
	}
	src := &cloud.Source{}
	if cur != nil {
		*src = *cur
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		return nil, nil, badRequest("name is required")
	}
	provider := strings.TrimSpace(body.Provider)
	if cur != nil && provider != "" && provider != cur.Provider {
		return nil, nil, badRequest("a source's provider cannot be changed")
	}
	if cur == nil {
		if cloud.FindProvider(provider) == nil {
			return nil, nil, badRequest("unknown provider")
		}
		src.Provider = provider
	}
	p := cloud.FindProvider(src.Provider)
	src.Name = name
	src.Enabled = body.Enabled
	src.Config = body.Config
	if provider == "local" || src.Provider == "local" {
		if strings.Trim(src.RemotePath, "/") == "" {
			return nil, nil, badRequest("choose a folder on the server")
		}
	}
	if err := src.Normalize(p); err != nil {
		return nil, nil, badRequest("%s", err.Error())
	}
	return src, body.Secrets, nil
}
