// Package filerequest stores "upload to me" links. A link drops files into
// a folder without an account, with an optional password, expiry and caps
// on how many files and how large each one may be.
package filerequest

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/crate-docs/crate/internal/auth"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/store"
)

const (
	// DefaultMaxMB is used when a link does not set its own per-file cap.
	DefaultMaxMB = 32
	// SourceType is the document source and domain-event source.
	SourceType = events.SourceFileRequest
)

var (
	ErrPassword = errors.New("password is incorrect")
	ErrExpired  = errors.New("this upload link has expired")
	ErrClosed   = errors.New("this upload link is closed")
	ErrFull     = errors.New("this upload link has reached its file limit")
	ErrTooLarge = errors.New("file is too large")
	ErrRate     = errors.New("too many uploads from this address, try again later")
	ErrNotFound = store.ErrNotFound
)

var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,80}$`)

// Request is an upload link. The password hash is never serialized.
type Request struct {
	ID           string     `json:"id"`
	Token        string     `json:"token"`
	Title        string     `json:"title"`
	Message      string     `json:"message"`
	FolderID     *string    `json:"folderId"`
	TagIDs       []string   `json:"tagIds"`
	HasPassword  bool       `json:"hasPassword"`
	ExpiresAt    *time.Time `json:"expiresAt"`
	MaxFiles     int        `json:"maxFiles"`
	MaxFileMB    int        `json:"maxFileMb"`
	Enabled      bool       `json:"enabled"`
	UploadCount  int        `json:"uploadCount"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
	OwnerID      *string    `json:"-"`
	passwordHash string
}

// Upload is one file received through a link.
type Upload struct {
	ID           string    `json:"id"`
	RequestID    string    `json:"requestId"`
	DocumentID   *string   `json:"documentId"`
	Filename     string    `json:"filename"`
	Size         int64     `json:"size"`
	UploaderName string    `json:"uploaderName"`
	Note         string    `json:"note"`
	CreatedAt    time.Time `json:"createdAt"`
}

// Public is what an unauthenticated visitor is allowed to see.
type Public struct {
	Title            string `json:"title"`
	Message          string `json:"message"`
	RequiresPassword bool   `json:"requiresPassword"`
	Expired          bool   `json:"expired"`
	Closed           bool   `json:"closed"`
	MaxFileMB        int    `json:"maxFileMb"`
	Remaining        *int   `json:"remaining"`
}

// UploadInput is one file submitted to a link.
type UploadInput struct {
	Filename     string
	Body         io.Reader
	Size         int64
	Password     string
	UploaderName string
	Note         string
	Remote       string
}

// Repo persists links and the files received through them.
type Repo struct{ st *store.Store }

func NewRepo(st *store.Store) *Repo { return &Repo{st: st} }

const requestCols = `id, token, title, message, folder_id, tag_ids, password_hash, expires_at, max_files, max_file_mb, enabled, owner_id, created_at, updated_at,
	(SELECT COUNT(*) FROM file_request_uploads u WHERE u.request_id = file_requests.id)`

func (r *Repo) scan(row interface{ Scan(...any) error }) (*Request, error) {
	var (
		req  Request
		tags string
		exp  store.NullTime
		ct   store.NullTime
		ut   store.NullTime
	)
	if err := row.Scan(&req.ID, &req.Token, &req.Title, &req.Message, &req.FolderID, &tags, &req.passwordHash, &exp,
		&req.MaxFiles, &req.MaxFileMB, &req.Enabled, &req.OwnerID, &ct, &ut, &req.UploadCount); err != nil {
		return nil, store.MapErr(err)
	}
	if tags != "" {
		_ = json.Unmarshal([]byte(tags), &req.TagIDs)
	}
	if req.TagIDs == nil {
		req.TagIDs = []string{}
	}
	req.ExpiresAt = exp.Ptr()
	req.CreatedAt, req.UpdatedAt = ct.Time, ut.Time
	req.HasPassword = req.passwordHash != ""
	return &req, nil
}

func (r *Repo) List(ctx context.Context) ([]*Request, error) {
	rows, err := r.st.Query(ctx, `SELECT `+requestCols+` FROM file_requests ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Request{}
	for rows.Next() {
		req, err := r.scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	return out, rows.Err()
}

func (r *Repo) Get(ctx context.Context, id string) (*Request, error) {
	return r.scan(r.st.QueryRow(ctx, `SELECT `+requestCols+` FROM file_requests WHERE id = ?`, id))
}

// Delete removes a link and, through the foreign key, its upload rows.
func (r *Repo) Delete(ctx context.Context, id string) error {
	return store.Affected(r.st.Exec(ctx, `DELETE FROM file_requests WHERE id = ?`, id))
}

func (r *Repo) ByToken(ctx context.Context, token string) (*Request, error) {
	if !tokenPattern.MatchString(token) {
		return nil, store.ErrNotFound
	}
	return r.scan(r.st.QueryRow(ctx, `SELECT `+requestCols+` FROM file_requests WHERE token = ?`, token))
}

// Save inserts req when ID is empty, or updates it. password nil keeps the
// current hash; a pointer to "" clears it; any other value is hashed.
func (r *Repo) Save(ctx context.Context, req *Request, password *string) error {
	if err := req.normalize(); err != nil {
		return err
	}
	if password != nil {
		if *password == "" {
			req.passwordHash = ""
		} else {
			if len(*password) < 4 || len(*password) > 200 {
				return fmt.Errorf("password must be between 4 and 200 characters")
			}
			hash, err := auth.HashPassword(*password)
			if err != nil {
				return err
			}
			req.passwordHash = hash
		}
	}
	req.HasPassword = req.passwordHash != ""
	tags, err := json.Marshal(req.TagIDs)
	if err != nil {
		return err
	}
	var exp any
	if req.ExpiresAt != nil {
		exp = r.st.TS(req.ExpiresAt.UTC())
	}
	now := time.Now().UTC()
	req.UpdatedAt = now
	if req.ID == "" {
		req.ID = store.NewID()
		req.Token = newToken()
		req.CreatedAt = now
		_, err = r.st.Exec(ctx, `INSERT INTO file_requests
			(id, token, title, message, folder_id, tag_ids, password_hash, expires_at, max_files, max_file_mb, enabled, owner_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			req.ID, req.Token, req.Title, req.Message, req.FolderID, string(tags), req.passwordHash, exp,
			req.MaxFiles, req.MaxFileMB, req.Enabled, req.OwnerID, r.st.TS(now), r.st.TS(now))
		return err
	}
	return store.Affected(r.st.Exec(ctx, `UPDATE file_requests SET title = ?, message = ?, folder_id = ?, tag_ids = ?, password_hash = ?,
		expires_at = ?, max_files = ?, max_file_mb = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		req.Title, req.Message, req.FolderID, string(tags), req.passwordHash, exp, req.MaxFiles, req.MaxFileMB, req.Enabled, r.st.TS(now), req.ID))
}

func (r *Repo) ListUploads(ctx context.Context, requestID string) ([]*Upload, error) {
	rows, err := r.st.Query(ctx, `SELECT id, request_id, document_id, filename, size, uploader_name, note, created_at
		FROM file_request_uploads WHERE request_id = ? ORDER BY created_at DESC`, requestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Upload{}
	for rows.Next() {
		var (
			u  Upload
			ct store.NullTime
		)
		if err := rows.Scan(&u.ID, &u.RequestID, &u.DocumentID, &u.Filename, &u.Size, &u.UploaderName, &u.Note, &ct); err != nil {
			return nil, err
		}
		u.CreatedAt = ct.Time
		out = append(out, &u)
	}
	return out, rows.Err()
}

func (req *Request) normalize() error {
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		return fmt.Errorf("title is required")
	}
	if len(req.Title) > 200 {
		return fmt.Errorf("title is too long")
	}
	req.Message = strings.TrimSpace(req.Message)
	if len(req.Message) > 4000 {
		return fmt.Errorf("message is too long")
	}
	if req.MaxFiles < 0 || req.MaxFiles > 100000 {
		return fmt.Errorf("maxFiles must be between 0 and 100000")
	}
	if req.MaxFileMB < 0 || req.MaxFileMB > 10240 {
		return fmt.Errorf("maxFileMb must be between 0 and 10240")
	}
	if req.TagIDs == nil {
		req.TagIDs = []string{}
	}
	if req.FolderID != nil && strings.TrimSpace(*req.FolderID) == "" {
		req.FolderID = nil
	}
	return nil
}

func (req *Request) public(now time.Time) Public {
	mb := req.MaxFileMB
	if mb <= 0 {
		mb = DefaultMaxMB
	}
	p := Public{
		Title: req.Title, Message: req.Message, RequiresPassword: req.HasPassword,
		Expired:   req.ExpiresAt != nil && !req.ExpiresAt.After(now),
		MaxFileMB: mb,
	}
	p.Closed = !req.Enabled || p.Expired || (req.MaxFiles > 0 && req.UploadCount >= req.MaxFiles)
	if req.MaxFiles > 0 {
		left := req.MaxFiles - req.UploadCount
		if left < 0 {
			left = 0
		}
		p.Remaining = &left
	}
	return p
}

func newToken() string {
	b := make([]byte, 18)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Service accepts uploads and enforces the link's limits.
type Service struct {
	Repo        *Repo
	ing         *ingest.Service
	broker      *events.Broker
	log         *slog.Logger
	absoluteMax int64

	mu      sync.Mutex
	uploads *window
	reads   *window
	locks   map[string]*sync.Mutex
}

func New(repo *Repo, ing *ingest.Service, broker *events.Broker, log *slog.Logger, absoluteMax int64) *Service {
	if absoluteMax <= 0 {
		absoluteMax = 512 << 20
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		Repo: repo, ing: ing, broker: broker, log: log, absoluteMax: absoluteMax,
		uploads: &window{n: 30, span: time.Hour, hits: map[string][]time.Time{}},
		reads:   &window{n: 120, span: time.Minute, hits: map[string][]time.Time{}},
		locks:   map[string]*sync.Mutex{},
	}
}

// SetUploadLimit overrides the per-address upload quota. Used by tests.
func (s *Service) SetUploadLimit(n int, span time.Duration) {
	s.uploads = &window{n: n, span: span, hits: map[string][]time.Time{}}
}

// Public returns the visitor-facing description of a link.
func (s *Service) Public(ctx context.Context, token, remote string) (Public, error) {
	if !s.reads.allow(remote) {
		return Public{}, ErrRate
	}
	req, err := s.Repo.ByToken(ctx, token)
	if err != nil {
		return Public{}, err
	}
	return req.public(time.Now()), nil
}

// Accept stores one file for the link and emits filerequest.uploaded.
func (s *Service) Accept(ctx context.Context, token string, in UploadInput) (*store.Document, error) {
	if !s.uploads.allow(in.Remote) {
		return nil, ErrRate
	}
	req, err := s.Repo.ByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	unlock := s.lock(req.ID)
	defer unlock()
	req, err = s.Repo.ByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if !req.Enabled {
		return nil, ErrClosed
	}
	if req.ExpiresAt != nil && !req.ExpiresAt.After(now) {
		return nil, ErrExpired
	}
	if req.MaxFiles > 0 && req.UploadCount >= req.MaxFiles {
		return nil, ErrFull
	}
	if req.HasPassword {
		ok, err := auth.VerifyPassword(in.Password, req.passwordHash)
		if err != nil || !ok {
			return nil, ErrPassword
		}
	}
	limit := s.limitBytes(req)
	if in.Size > limit && in.Size > 0 {
		return nil, ErrTooLarge
	}
	sp, err := s.ing.Spool(io.LimitReader(in.Body, limit+1), in.Filename)
	if err != nil {
		return nil, err
	}
	if sp.Size > limit {
		sp.Cleanup()
		return nil, ErrTooLarge
	}
	opts := ingest.Options{
		Source: SourceType, SourceDetail: req.Title, FolderID: req.FolderID,
		TagIDs: append([]string(nil), req.TagIDs...), OwnerID: req.OwnerID,
		Notes: strings.TrimSpace(in.Note),
	}
	if owner, space := s.ing.Store().SourceAccess(ctx, "file_requests", req.ID); space != nil {
		opts.SpaceID = space
		if owner != nil {
			opts.OwnerID = owner
		}
	}
	doc, err := s.ing.Ingest(ctx, sp, opts)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.UploaderName)
	if len(name) > 200 {
		name = name[:200]
	}
	note := strings.TrimSpace(in.Note)
	if len(note) > 2000 {
		note = note[:2000]
	}
	id := store.NewID()
	if _, err := s.Repo.st.Exec(ctx, `INSERT INTO file_request_uploads
		(id, request_id, document_id, filename, size, uploader_name, note, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, req.ID, doc.ID, doc.OriginalFilename, doc.Size, name, note, s.Repo.st.TS(now)); err != nil {
		return nil, err
	}
	if s.broker != nil {
		s.broker.Emit(events.DomainEvent{
			Type: events.FileRequestUploaded, DocumentID: doc.ID, Source: SourceType, ActorID: req.OwnerID,
			Data: map[string]any{
				"requestId": req.ID, "filename": doc.OriginalFilename, "uploader": name,
				"duplicate": doc.Duplicate,
			},
		})
	}
	return doc, nil
}

func (s *Service) limitBytes(req *Request) int64 {
	mb := req.MaxFileMB
	if mb <= 0 {
		mb = DefaultMaxMB
	}
	n := int64(mb) << 20
	if n > s.absoluteMax {
		return s.absoluteMax
	}
	return n
}

func (s *Service) lock(id string) func() {
	s.mu.Lock()
	m := s.locks[id]
	if m == nil {
		m = &sync.Mutex{}
		s.locks[id] = m
	}
	s.mu.Unlock()
	m.Lock()
	return m.Unlock
}

type window struct {
	n    int
	span time.Duration
	mu   sync.Mutex
	hits map[string][]time.Time
}

func (w *window) allow(key string) bool {
	if w == nil || w.n <= 0 {
		return true
	}
	if key == "" {
		key = "-"
	}
	now := time.Now()
	w.mu.Lock()
	defer w.mu.Unlock()
	cut := now.Add(-w.span)
	kept := w.hits[key][:0]
	for _, t := range w.hits[key] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= w.n {
		w.hits[key] = kept
		return false
	}
	w.hits[key] = append(kept, now)
	return true
}
