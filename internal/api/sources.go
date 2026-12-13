package api

import (
	"encoding/json"
	"html"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/ingest/barcode"
	"github.com/crate-docs/crate/internal/ingest/cloud"
	"github.com/crate-docs/crate/internal/ingest/cover"
	"github.com/crate-docs/crate/internal/ingest/credential"
	"github.com/crate-docs/crate/internal/ingest/email"
	"github.com/crate-docs/crate/internal/ingest/filerequest"
	"github.com/crate-docs/crate/internal/ingest/folder"
	"github.com/crate-docs/crate/internal/ingest/ftp"
	"github.com/crate-docs/crate/internal/ingest/runs"
	"github.com/crate-docs/crate/internal/ingest/scanner"
	"github.com/crate-docs/crate/internal/ingest/telegram"
	"github.com/crate-docs/crate/internal/ingest/webdav"
	"github.com/crate-docs/crate/internal/retention"
)

// Sources are the optional ingestion collaborators. Nil answers 503.
type Sources struct {
	Email    *email.Manager
	Cloud    *cloud.Manager
	Requests *filerequest.Service
	Runs     *runs.Tracker
	FTP      *ftp.Server
	Barcode  *barcode.Processor
	WebDAV   *webdav.Handler
	Folders  *folder.Manager
	// Capture: network scanners, Telegram bot, cover sheets and retention.
	Scanner   *scanner.Service
	Telegram  *telegram.Service
	Covers    *cover.Repo
	Retention *retention.Service
}

func (s *Server) mountPublicSources(r chi.Router) {
	r.Get("/file-requests/public/{token}", s.handle(s.publicFileRequest))
	r.Post("/file-requests/public/{token}", s.handle(s.publicFileUpload))
	r.Get("/sources/oauth/callback", s.oauthCallback)
}

func (s *Server) mountSourceRoutes(r chi.Router) {
	r.Get("/sources/status", s.handle(s.sourcesStatus))
	r.Group(func(r chi.Router) {
		r.Use(requireAdmin)
		r.Patch("/sources/settings", s.handle(s.patchSourceSettings))
		s.emailRoutes(r)
		s.cloudRoutes(r)
		s.folderRoutes(r)
		s.fileRequestRoutes(r)
		s.scannerAdminRoutes(r)
		s.telegramRoutes(r)
	})
	s.scannerRoutes(r)
}

func (s *Server) sourcesUnavailable() error {
	return &apiError{http.StatusServiceUnavailable, "unavailable", "ingestion sources are not available"}
}

func (s *Server) sourcesStatus(w http.ResponseWriter, r *http.Request) error {
	if s.sources == nil {
		return s.sourcesUnavailable()
	}
	ctx := r.Context()
	out := map[string]any{
		"oauthCallbackPath": s.cfg.BasePath + cloud.CallbackPath,
	}
	emailCounts := map[string]int{"accounts": 0, "enabled": 0}
	if s.sources.Email != nil {
		list, err := s.sources.Email.Repo.ListAccounts(ctx)
		if err != nil {
			return err
		}
		emailCounts["accounts"] = len(list)
		for _, a := range list {
			if a.Enabled {
				emailCounts["enabled"]++
			}
		}
	}
	out["email"] = emailCounts
	cloudCounts := map[string]int{"sources": 0, "connected": 0}
	if s.sources.Cloud != nil {
		list, err := s.sources.Cloud.Repo.List(ctx)
		if err != nil {
			return err
		}
		cloudCounts["sources"] = len(list)
		for _, src := range list {
			if src.Connected {
				cloudCounts["connected"]++
			}
		}
	}
	out["cloud"] = cloudCounts
	sc, err := credential.LoadScanner(ctx, s.store)
	if err != nil {
		return err
	}
	out["webdav"] = map[string]any{
		"path": s.cfg.BasePath + "/dav/inbox", "scannerReady": sc.HasPassword, "username": sc.Username,
	}
	ftpCfg, err := credential.LoadFTP(ctx, s.store)
	if err != nil {
		return err
	}
	listening := s.sources.FTP != nil && s.sources.FTP.Listening()
	out["ftp"] = map[string]any{
		"enabled": ftpCfg.Enabled, "port": ftpCfg.Port, "publicHost": ftpCfg.PublicHost,
		"listening": listening, "username": ftpCfg.Username, "hasPassword": ftpCfg.HasPassword,
	}
	active := 0
	if s.sources.Requests != nil {
		list, err := s.sources.Requests.Repo.List(ctx)
		if err != nil {
			return err
		}
		now := time.Now()
		for _, req := range list {
			if req.Enabled && (req.ExpiresAt == nil || req.ExpiresAt.After(now)) && (req.MaxFiles == 0 || req.UploadCount < req.MaxFiles) {
				active++
			}
		}
	}
	out["fileRequests"] = map[string]int{"active": active}
	if s.sources.Folders != nil {
		list, err := s.sources.Folders.List(ctx)
		if err != nil {
			return err
		}
		enabledN := 0
		for _, src := range list {
			if src.Enabled {
				enabledN++
			}
		}
		out["folders"] = map[string]int{"sources": len(list), "enabled": enabledN}
	}
	enabled := true
	if s.sources.Barcode != nil {
		enabled = s.sources.Barcode.Enabled(ctx)
	}
	raster := s.sources.Barcode != nil && s.sources.Barcode.Available()
	out["barcodes"] = map[string]any{"enabled": enabled, "rasterAvailable": raster}
	var recent []*runs.Run
	if s.sources.Runs != nil {
		recent, err = s.sources.Runs.Recent(ctx, 8)
		if err != nil {
			return err
		}
	}
	if recent == nil {
		recent = []*runs.Run{}
	}
	out["runs"] = recent
	writeJSON(w, http.StatusOK, out)
	return nil
}

type sourceSettings struct {
	ScannerUsername *string `json:"scannerUsername"`
	ScannerPassword *string `json:"scannerPassword"`
	FTPEnabled      *bool   `json:"ftpEnabled"`
	FTPPort         *int    `json:"ftpPort"`
	FTPPublicHost   *string `json:"ftpPublicHost"`
	BarcodesEnabled *bool   `json:"barcodesEnabled"`
}

func (s *Server) patchSourceSettings(w http.ResponseWriter, r *http.Request) error {
	if s.sources == nil {
		return s.sourcesUnavailable()
	}
	var body sourceSettings
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	ctx := r.Context()
	if body.ScannerUsername != nil || body.ScannerPassword != nil {
		user := ""
		if body.ScannerUsername != nil {
			user = *body.ScannerUsername
		}
		if _, err := credential.SetScanner(ctx, s.store, user, body.ScannerPassword); err != nil {
			if credential.IsInput(err) {
				return badRequest("%s", err.Error())
			}
			return err
		}
	}
	if body.FTPEnabled != nil || body.FTPPort != nil || body.FTPPublicHost != nil {
		cur, err := credential.LoadFTP(ctx, s.store)
		if err != nil {
			return err
		}
		if body.FTPEnabled != nil {
			cur.Enabled = *body.FTPEnabled
		}
		if body.FTPPort != nil {
			cur.Port = *body.FTPPort
		}
		if body.FTPPublicHost != nil {
			cur.PublicHost = *body.FTPPublicHost
		}
		if _, err := credential.SetFTP(ctx, s.store, cur.Enabled, cur.Port, cur.PublicHost); err != nil {
			if credential.IsInput(err) {
				return badRequest("%s", err.Error())
			}
			return err
		}
		if s.sources.FTP != nil {
			if err := s.sources.FTP.Reload(ctx); err != nil {
				return err
			}
		}
	}
	if body.BarcodesEnabled != nil {
		raw, err := json.Marshal(*body.BarcodesEnabled)
		if err != nil {
			return err
		}
		if err := s.store.PatchSettings(ctx, map[string]json.RawMessage{credential.KeyBarcodes: raw}); err != nil {
			return err
		}
	}
	return s.sourcesStatus(w, r)
}

func (s *Server) oauthCallback(w http.ResponseWriter, r *http.Request) {
	ok := false
	msg := "Crate could not finish signing in."
	if s.sources != nil && s.sources.Cloud != nil {
		if _, err := s.sources.Cloud.CompleteOAuth(r.Context(), r.URL.Query()); err != nil {
			msg = err.Error()
		} else {
			ok = true
			msg = "Connected. You can close this window."
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	status := "true"
	if !ok {
		status = "false"
	}
	_, _ = w.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Crate</title>
<style>body{font-family:system-ui,sans-serif;margin:0;min-height:100vh;display:grid;place-items:center;background:#f4f1ea;color:#1c1917}main{max-width:28rem;padding:2rem;text-align:center}button{margin-top:1rem}</style></head><body><main><p>` + html.EscapeString(msg) + `</p>
<button type="button" onclick="window.close()">Close</button></main>
<script>if(window.opener){window.opener.postMessage({type:"crate-oauth",ok:` + status + `}, "*")}</script></body></html>`))
}

func (s *Server) webdavHandler() http.Handler {
	h := s.sources.WebDAV
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ := r.BasicAuth()
		bearer := ""
		if v := r.Header.Get("Authorization"); strings.HasPrefix(v, "Bearer ") {
			bearer = strings.TrimSpace(strings.TrimPrefix(v, "Bearer "))
		}
		u, err := credential.Authenticate(r.Context(), s.store, user, pass, bearer)
		if err != nil || u == nil {
			w.Header().Set("WWW-Authenticate", `Basic realm="Crate"`)
			writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		id := u.ID
		h.ServeHTTP(w, r.WithContext(webdav.WithOwner(r.Context(), &id)))
	})
}

func busy(err error) error {
	return &apiError{http.StatusConflict, "busy", err.Error()}
}
