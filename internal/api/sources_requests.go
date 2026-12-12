package api

import (
	"errors"
	"image/png"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"

	"github.com/crate-docs/crate/internal/ingest/filerequest"
	"github.com/crate-docs/crate/internal/store"
)

func (s *Server) fileRequestRoutes(r chi.Router) {
	r.Get("/file-requests", s.handle(s.listFileRequests))
	r.Post("/file-requests", s.handle(s.createFileRequest))
	r.Get("/file-requests/{id}", s.handle(s.getFileRequest))
	r.Patch("/file-requests/{id}", s.handle(s.patchFileRequest))
	r.Delete("/file-requests/{id}", s.handle(s.deleteFileRequest))
	r.Get("/file-requests/{id}/uploads", s.handle(s.listFileRequestUploads))
	r.Get("/file-requests/{id}/qr", s.handle(s.fileRequestQR))
}

type requestView struct {
	*filerequest.Request
	URL string `json:"url"`
}

type requestWrite struct {
	Title     string   `json:"title"`
	Message   string   `json:"message"`
	FolderID  *string  `json:"folderId"`
	TagIDs    []string `json:"tagIds"`
	ExpiresAt *string  `json:"expiresAt"`
	MaxFiles  int      `json:"maxFiles"`
	MaxFileMB int      `json:"maxFileMb"`
	Enabled   bool     `json:"enabled"`
	Password  *string  `json:"password"`
}

func (s *Server) needRequests() error {
	if s.sources == nil || s.sources.Requests == nil {
		return s.sourcesUnavailable()
	}
	return nil
}

func (s *Server) listFileRequests(w http.ResponseWriter, r *http.Request) error {
	if err := s.needRequests(); err != nil {
		return err
	}
	list, err := s.sources.Requests.Repo.List(r.Context())
	if err != nil {
		return err
	}
	out := make([]requestView, 0, len(list))
	for _, req := range list {
		out = append(out, s.requestView(r, req))
	}
	writeJSON(w, http.StatusOK, items[requestView]{Items: out})
	return nil
}

func (s *Server) getFileRequest(w http.ResponseWriter, r *http.Request) error {
	req, err := s.loadFileRequest(r)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, s.requestView(r, req))
	return nil
}

func (s *Server) createFileRequest(w http.ResponseWriter, r *http.Request) error {
	if err := s.needRequests(); err != nil {
		return err
	}
	req, pw, err := s.readFileRequest(r, nil)
	if err != nil {
		return err
	}
	id := userFrom(r.Context()).ID
	req.OwnerID = &id
	if err := s.sources.Requests.Repo.Save(r.Context(), req, pw); err != nil {
		return requestInput(err)
	}
	req, err = s.sources.Requests.Repo.Get(r.Context(), req.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, s.requestView(r, req))
	return nil
}

func (s *Server) patchFileRequest(w http.ResponseWriter, r *http.Request) error {
	cur, err := s.loadFileRequest(r)
	if err != nil {
		return err
	}
	req, pw, err := s.readFileRequest(r, cur)
	if err != nil {
		return err
	}
	if err := s.sources.Requests.Repo.Save(r.Context(), req, pw); err != nil {
		return requestInput(err)
	}
	req, err = s.sources.Requests.Repo.Get(r.Context(), req.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, s.requestView(r, req))
	return nil
}

func (s *Server) deleteFileRequest(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.loadFileRequest(r); err != nil {
		return err
	}
	if err := s.sources.Requests.Repo.Delete(r.Context(), chi.URLParam(r, "id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) listFileRequestUploads(w http.ResponseWriter, r *http.Request) error {
	req, err := s.loadFileRequest(r)
	if err != nil {
		return err
	}
	list, err := s.sources.Requests.Repo.ListUploads(r.Context(), req.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[*filerequest.Upload]{Items: list})
	return nil
}

func (s *Server) fileRequestQR(w http.ResponseWriter, r *http.Request) error {
	req, err := s.loadFileRequest(r)
	if err != nil {
		return err
	}
	matrix, err := qrcode.NewQRCodeWriter().Encode(s.requestURL(r, req.Token), gozxing.BarcodeFormat_QR_CODE, 360, 360, map[gozxing.EncodeHintType]any{
		gozxing.EncodeHintType_MARGIN: 1,
	})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	return png.Encode(w, matrix)
}

func (s *Server) publicFileRequest(w http.ResponseWriter, r *http.Request) error {
	if err := s.needRequests(); err != nil {
		return err
	}
	pub, err := s.sources.Requests.Public(r.Context(), chi.URLParam(r, "token"), clientIP(r))
	if err != nil {
		return fileRequestErr(err)
	}
	writeJSON(w, http.StatusOK, pub)
	return nil
}

func (s *Server) publicFileUpload(w http.ResponseWriter, r *http.Request) error {
	if err := s.needRequests(); err != nil {
		return err
	}
	in, cleanup, err := s.readPublicUpload(w, r)
	if cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		return err
	}
	doc, err := s.sources.Requests.Accept(r.Context(), chi.URLParam(r, "token"), in)
	if err != nil {
		return fileRequestErr(err)
	}
	writeJSON(w, http.StatusCreated, doc)
	return nil
}

func (s *Server) readPublicUpload(w http.ResponseWriter, r *http.Request) (filerequest.UploadInput, func(), error) {
	in := filerequest.UploadInput{Remote: clientIP(r)}
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/") {
		r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadMB<<20)
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				return in, nil, err
			}
			return in, nil, badRequest("expected a file upload")
		}
		f, hdr, err := r.FormFile("file")
		if err != nil {
			return in, nil, badRequest("file is required")
		}
		in.Body = f
		in.Filename = uploadName(hdr)
		in.Size = hdr.Size
		in.Password = r.FormValue("password")
		in.UploaderName = r.FormValue("name")
		in.Note = r.FormValue("note")
		return in, func() { f.Close() }, nil
	}
	in.Filename = r.URL.Query().Get("filename")
	if in.Filename == "" {
		in.Filename = "upload.bin"
	}
	in.Password = r.URL.Query().Get("password")
	in.UploaderName = r.URL.Query().Get("name")
	in.Note = r.URL.Query().Get("note")
	in.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadMB<<20)
	return in, nil, nil
}

func uploadName(hdr *multipart.FileHeader) string {
	name := hdr.Filename
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "upload.bin"
	}
	return name
}

func (s *Server) loadFileRequest(r *http.Request) (*filerequest.Request, error) {
	if err := s.needRequests(); err != nil {
		return nil, err
	}
	req, err := s.sources.Requests.Repo.Get(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("file request")
	}
	return req, err
}

func (s *Server) readFileRequest(r *http.Request, cur *filerequest.Request) (*filerequest.Request, *string, error) {
	var body requestWrite
	if err := decodeJSON(r, &body); err != nil {
		return nil, nil, err
	}
	req := &filerequest.Request{}
	if cur != nil {
		*req = *cur
	}
	req.Title = body.Title
	req.Message = body.Message
	req.FolderID = body.FolderID
	req.TagIDs = body.TagIDs
	req.MaxFiles = body.MaxFiles
	req.MaxFileMB = body.MaxFileMB
	req.Enabled = body.Enabled
	req.ExpiresAt = nil
	if body.ExpiresAt != nil && strings.TrimSpace(*body.ExpiresAt) != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(*body.ExpiresAt))
		if err != nil {
			return nil, nil, badRequest("expiresAt must be an RFC3339 timestamp")
		}
		req.ExpiresAt = &t
	}
	if body.MaxFileMB > int(s.cfg.MaxUploadMB) && s.cfg.MaxUploadMB > 0 {
		return nil, nil, badRequest("maxFileMb cannot exceed the server upload limit of %d", s.cfg.MaxUploadMB)
	}
	return req, body.Password, nil
}

func (s *Server) requestView(r *http.Request, req *filerequest.Request) requestView {
	return requestView{Request: req, URL: s.requestURL(r, req.Token)}
}

func (s *Server) requestURL(r *http.Request, token string) string {
	return requestScheme(r) + "://" + publicHost(r) + s.cfg.BasePath + "/u/" + token
}

func publicHost(r *http.Request) string {
	if h := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); h != "" {
		if i := strings.IndexByte(h, ','); i >= 0 {
			h = strings.TrimSpace(h[:i])
		}
		return h
	}
	return r.Host
}

func requestScheme(r *http.Request) string {
	if isHTTPS(r) {
		return "https"
	}
	return "http"
}

func fileRequestErr(err error) error {
	switch {
	case errors.Is(err, filerequest.ErrPassword):
		return &apiError{http.StatusForbidden, "password", err.Error()}
	case errors.Is(err, filerequest.ErrExpired):
		return &apiError{http.StatusGone, "expired", err.Error()}
	case errors.Is(err, filerequest.ErrClosed):
		return &apiError{http.StatusForbidden, "closed", err.Error()}
	case errors.Is(err, filerequest.ErrFull):
		return &apiError{http.StatusConflict, "full", err.Error()}
	case errors.Is(err, filerequest.ErrTooLarge):
		return &apiError{http.StatusRequestEntityTooLarge, "too_large", err.Error()}
	case errors.Is(err, filerequest.ErrRate):
		return &apiError{http.StatusTooManyRequests, "rate_limited", err.Error()}
	default:
		return err
	}
}

func requestInput(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrConflict) || errors.Is(err, store.ErrInvalidRef) {
		return err
	}
	msg := err.Error()
	if strings.Contains(msg, "SQL") || strings.Contains(msg, "constraint") {
		return err
	}
	return badRequest("%s", msg)
}
