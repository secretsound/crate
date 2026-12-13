// Package api implements Crate's REST API (/api/v1), the SSE event stream
// and serving of the embedded web app.
package api

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/crate-docs/crate/internal/ai"
	"github.com/crate-docs/crate/internal/automation"
	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/docops"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/jobs"
	"github.com/crate-docs/crate/internal/notify"
	"github.com/crate-docs/crate/internal/pipeline"
	"github.com/crate-docs/crate/internal/sso"
	"github.com/crate-docs/crate/internal/storage"
	"github.com/crate-docs/crate/internal/store"
)

// Deps are the server's collaborators.
type Deps struct {
	Config  config.Config
	Store   *store.Store
	Storage storage.Storage
	Broker  *events.Broker
	Queue   *jobs.Queue
	Ingest  *ingest.Service
	Tools   pipeline.Tools
	Log     *slog.Logger
	Version string
	// Web is the built SPA (contents of web/dist). May be empty.
	Web fs.FS

	// Automation and Notify are optional; their endpoints answer 503 when nil.
	Automation *automation.Engine
	Notify     *notify.Service

	// FileOps runs page edits, versions and saved PDF passwords. Nil answers 503.
	FileOps *docops.Service

	// Sources serves email, cloud, WebDAV, FTP and file-request ingestion.
	// Nil answers 503 on those routes.
	Sources *Sources

	// AI serves suggestions, embeddings, and chat. Nil answers 503 on those routes.
	// Graph and similar endpoints read the store and do not need AI.
	AI *ai.Service
	// MCP is the streamable HTTP handler mounted at /mcp.
	MCP http.Handler

	// Reliability serves backups, integrity checks, logs, metrics and the
	// reverse proxy handling. Nil answers 503 on those routes.
	Reliability *Reliability

	// SSO serves OpenID Connect sign-in and its settings. Nil disables it.
	SSO *sso.Manager
}

// Server holds handler state.
type Server struct {
	cfg       config.Config
	store     *store.Store
	storage   storage.Storage
	broker    *events.Broker
	queue     *jobs.Queue
	ingest    *ingest.Service
	tools     pipeline.Tools
	log       *slog.Logger
	version   string
	limiter   *loginLimiter
	spa       *spaHandler
	heartbeat time.Duration

	automation *automation.Engine
	notify     *notify.Service
	fileOpsSvc *docops.Service
	sources    *Sources
	ai         *ai.Service
	mcp        http.Handler
	rel        *Reliability
	sso        *sso.Manager
}

func New(d Deps) *Server {
	return &Server{
		cfg:       d.Config,
		store:     d.Store,
		storage:   d.Storage,
		broker:    d.Broker,
		queue:     d.Queue,
		ingest:    d.Ingest,
		tools:     d.Tools,
		log:       d.Log,
		version:   d.Version,
		limiter:   newLoginLimiter(),
		spa:       newSPAHandler(d.Web, d.Config.BasePath),
		heartbeat: 20 * time.Second,

		automation: d.Automation,
		notify:     d.Notify,
		fileOpsSvc: d.FileOps,
		sources:    d.Sources,
		ai:         d.AI,
		mcp:        d.MCP,
		rel:        d.Reliability,
		sso:        d.SSO,
	}
}

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	root := chi.NewRouter()
	if s.rel != nil && s.rel.Proxy != nil {
		// First: forwarded headers from untrusted peers are removed before anything reads them.
		root.Use(s.rel.Proxy.Middleware)
	}
	root.Use(s.logRequests, securityHeaders)
	root.Get("/healthz", s.healthz)

	app := chi.NewRouter()
	app.Get("/healthz", s.healthz)
	app.Route("/api/v1", s.apiRoutes)
	app.Handle("/api/*", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "unknown API endpoint")
	}))
	if s.sources != nil && s.sources.WebDAV != nil {
		app.Mount("/dav/inbox", s.webdavHandler())
	}
	if s.mcp != nil {
		app.Mount("/mcp", s.mcp)
	}
	s.mountCalendarFeed(app)
	s.mountMetrics(app)
	app.Handle("/*", s.spa)

	if s.cfg.BasePath == "" {
		root.Mount("/", app)
	} else {
		root.Mount(s.cfg.BasePath, app)
		root.Get("/", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, s.cfg.BasePath+"/", http.StatusFound)
		})
	}
	return root
}

func (s *Server) apiRoutes(r chi.Router) {
	r.Use(middleware.Compress(5, "application/json"))
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "unknown API endpoint")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	})

	// Public endpoints.
	r.Get("/setup/status", s.handle(s.setupStatus))
	r.Post("/setup", s.handle(s.setup))
	s.reliabilityPublicRoutes(r)
	r.Post("/auth/login", s.handle(s.login))
	s.mountPublicSources(r)
	r.Group(func(r chi.Router) {
		r.Use(publicClient)
		s.mountPublicShares(r)
		s.mountPublicGuests(r)
		s.mountPublicPasskeys(r)
		s.mountPublicSSO(r)
	})

	// Authenticated endpoints.
	r.Group(func(r chi.Router) {
		r.Use(s.authenticate)

		r.Post("/auth/logout", s.handle(s.logout))
		r.Get("/auth/me", s.handle(s.me))
		r.Patch("/auth/me", s.handle(s.patchMe))
		r.Post("/auth/password", s.handle(s.changePassword))
		r.Get("/auth/tokens", s.handle(s.listTokens))
		r.Post("/auth/tokens", s.handle(s.createToken))
		r.Delete("/auth/tokens/{id}", s.handle(s.deleteToken))

		r.Get("/documents", s.handle(s.listDocuments))
		r.Post("/documents", s.handle(s.uploadDocuments))
		r.Post("/documents/bulk", s.handle(s.bulkDocuments))
		s.organizeRoutes(r)
		r.Get("/documents/{id}", s.handle(s.getDocument))
		r.Patch("/documents/{id}", s.handle(s.patchDocument))
		r.Delete("/documents/{id}", s.handle(s.deleteDocument))
		r.Get("/documents/{id}/content", s.handle(s.documentContent))
		r.Get("/documents/{id}/thumbnail", s.handle(s.documentThumbnail))
		r.Get("/documents/{id}/preview", s.handle(s.documentPreview))
		r.Get("/documents/{id}/download", s.handle(s.documentDownload))
		r.Post("/documents/{id}/restore", s.handle(s.restoreDocument))
		r.Post("/documents/{id}/reprocess", s.handle(s.reprocessDocument))
		r.Get("/documents/{id}/similar", s.handle(s.similarDocuments))
		r.Get("/documents/{id}/suggestions", s.handle(s.listSuggestions))
		r.Post("/documents/{id}/suggestions", s.handle(s.postSuggestions))
		r.Post("/documents/{id}/suggestions/apply", s.handle(s.applySuggestions))
		r.Get("/trash", s.handle(s.listTrash))
		r.Delete("/trash", s.handle(s.emptyTrash))
		r.Delete("/trash/{id}", s.handle(s.purgeDocument))

		r.Get("/folders", s.handle(s.listFolders))
		r.Post("/folders", s.handle(s.createFolder))
		r.Patch("/folders/{id}", s.handle(s.patchFolder))
		r.Delete("/folders/{id}", s.handle(s.deleteFolder))

		r.Get("/tags", s.handle(s.listTags))
		r.Post("/tags", s.handle(s.createTag))
		r.Patch("/tags/{id}", s.handle(s.patchTag))
		r.Delete("/tags/{id}", s.handle(s.deleteTag))

		s.entityRoutes(r, "/correspondents", store.Correspondents)
		s.entityRoutes(r, "/document-types", store.DocumentTypes)

		r.Get("/search", s.handle(s.search))
		r.Get("/graph", s.handle(s.graph))
		r.Post("/chat", s.handle(s.postChat))
		r.Get("/chat/{id}", s.handle(s.getChat))
		r.Get("/stats", s.handle(s.stats))
		r.Get("/events", s.events)
		r.Get("/system/status", s.handle(s.systemStatus))
		s.automationRoutes(r)
		s.mountSourceRoutes(r)
		s.captureRoutes(r)
		s.smartRoutes(r)
		s.accessRoutes(r)
		s.ssoRoutes(r)

		r.Group(func(r chi.Router) {
			r.Use(requireAdmin)
			r.Get("/settings", s.handle(s.getSettings))
			r.Patch("/settings", s.handle(s.patchSettings))
			r.Get("/ai/settings", s.handle(s.getAISettings))
			r.Put("/ai/settings", s.handle(s.putAISettings))
			r.Post("/ai/test", s.handle(s.testAI))
			r.Get("/ai/activity", s.handle(s.getAIActivity))
			r.Post("/ai/match/rerun", s.handle(s.rerunAIMatching))
			r.Post("/ai/match/preview", s.handle(s.previewAIMatching))
			r.Get("/users", s.handle(s.listUsers))
			r.Post("/users", s.handle(s.createUser))
			r.Patch("/users/{id}", s.handle(s.patchUser))
			r.Post("/users/{id}/password", s.handle(s.resetUserPassword))
			s.reliabilityAdminRoutes(r)
			s.ssoAdminRoutes(r)
		})
	})
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := s.store.DB.PingContext(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "error", "error": "database unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": s.version})
}
