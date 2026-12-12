package cloud

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/secrets"
	"github.com/crate-docs/crate/internal/store"
)

// Modes.
const (
	ModeOnce  = "once"
	ModeWatch = "watch"
)

// Post-actions.
const (
	PostKeep   = "keep"
	PostMove   = "move"
	PostDelete = "delete"
)

// Config is a source's non-secret configuration.
type Config struct {
	RemotePath      string            `json:"remotePath"`
	Mode            string            `json:"mode"`
	IntervalMinutes int               `json:"intervalMinutes"`
	MapFolders      bool              `json:"mapFolders"`
	TargetFolderID  *string           `json:"targetFolderId"`
	PostAction      string            `json:"postAction"`
	ProcessedPath   string            `json:"processedPath"`
	Include         []string          `json:"include"`
	Exclude         []string          `json:"exclude"`
	TagIDs          []string          `json:"tagIds"`
	Options         map[string]string `json:"options"`
}

// Normalize fills defaults and validates c for provider p.
func (c *Config) Normalize(p *Provider) error {
	c.RemotePath = strings.Trim(strings.TrimSpace(c.RemotePath), "/")
	switch c.Mode {
	case "":
		c.Mode = ModeWatch
	case ModeOnce, ModeWatch:
	default:
		return fmt.Errorf("mode must be once or watch")
	}
	if c.IntervalMinutes == 0 {
		c.IntervalMinutes = 15
	}
	if c.IntervalMinutes < 1 || c.IntervalMinutes > 7*24*60 {
		return fmt.Errorf("intervalMinutes must be between 1 and 10080")
	}
	switch c.PostAction {
	case "":
		c.PostAction = PostKeep
	case PostKeep, PostDelete:
	case PostMove:
		c.ProcessedPath = strings.Trim(strings.TrimSpace(c.ProcessedPath), "/")
		if c.ProcessedPath == "" {
			c.ProcessedPath = "Processed by Crate"
		}
		if strings.Contains(c.ProcessedPath, "..") {
			return fmt.Errorf("processedPath cannot contain '..'")
		}
	default:
		return fmt.Errorf("postAction must be keep, move or delete")
	}
	for _, pat := range append(append([]string{}, c.Include...), c.Exclude...) {
		if _, err := path.Match(strings.ReplaceAll(pat, "**", "*"), "x"); err != nil {
			return fmt.Errorf("invalid pattern %q", pat)
		}
	}
	if c.Options == nil {
		c.Options = map[string]string{}
	}
	if c.TagIDs == nil {
		c.TagIDs = []string{}
	}
	if c.Include == nil {
		c.Include = []string{}
	}
	if c.Exclude == nil {
		c.Exclude = []string{}
	}
	if p != nil {
		allowed := map[string]bool{"client_id": true, "drive_id": true, "drive_type": true, "hostname": true, "root_folder_id": true, "region": true}
		for _, f := range p.Fields {
			if !f.Secret {
				allowed[f.Key] = true
			}
		}
		for k := range c.Options {
			if !allowed[k] {
				delete(c.Options, k)
			}
		}
	}
	return nil
}

// Source is a configured cloud source. Secrets are never serialized.
type Source struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Provider  string    `json:"provider"`
	Enabled   bool      `json:"enabled"`
	Connected bool      `json:"connected"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	OwnerID   *string   `json:"-"`
	Config

	secret string
}

// Repo persists sources and processed objects.
type Repo struct {
	st  *store.Store
	box *secrets.Box
}

func NewRepo(st *store.Store, box *secrets.Box) *Repo { return &Repo{st: st, box: box} }

const sourceCols = `id, name, provider, enabled, config, secret, owner_id, created_at, updated_at`

func (r *Repo) scan(row interface{ Scan(...any) error }) (*Source, error) {
	var (
		s      Source
		cfg    string
		ct, ut store.NullTime
	)
	if err := row.Scan(&s.ID, &s.Name, &s.Provider, &s.Enabled, &cfg, &s.secret, &s.OwnerID, &ct, &ut); err != nil {
		return nil, store.MapErr(err)
	}
	_ = json.Unmarshal([]byte(cfg), &s.Config)
	_ = s.Config.Normalize(nil)
	s.CreatedAt, s.UpdatedAt = ct.Time, ut.Time
	s.Connected = r.connected(&s)
	return &s, nil
}

func (r *Repo) connected(s *Source) bool {
	p := FindProvider(s.Provider)
	if p == nil {
		return false
	}
	sec, err := r.Secrets(s)
	if err != nil {
		return false
	}
	if p.OAuth {
		return sec["token"] != ""
	}
	for _, f := range p.Fields {
		if f.Required && s.Options[f.Key] == "" && sec[f.Key] == "" {
			return false
		}
	}
	return true
}

// List returns all sources.
func (r *Repo) List(ctx context.Context) ([]*Source, error) {
	rows, err := r.st.Query(ctx, `SELECT `+sourceCols+` FROM cloud_sources ORDER BY lower(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Source{}
	for rows.Next() {
		s, err := r.scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Get returns one source.
func (r *Repo) Get(ctx context.Context, id string) (*Source, error) {
	return r.scan(r.st.QueryRow(ctx, `SELECT `+sourceCols+` FROM cloud_sources WHERE id = ?`, id))
}

// Secrets decrypts the source's secret options.
func (r *Repo) Secrets(s *Source) (map[string]string, error) {
	out := map[string]string{}
	if err := r.box.OpenJSON(s.secret, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Save inserts or updates s. Non-nil secrets replace keys present in the
// map; empty values delete a key.
func (r *Repo) Save(ctx context.Context, s *Source, secretPatch map[string]string) error {
	if secretPatch != nil {
		cur, err := r.Secrets(s)
		if err != nil {
			cur = map[string]string{}
		}
		for k, v := range secretPatch {
			if v == "" {
				delete(cur, k)
			} else {
				cur[k] = v
			}
		}
		if len(cur) == 0 {
			s.secret = ""
		} else if s.secret, err = r.box.SealJSON(cur); err != nil {
			return err
		}
	}
	cfg, err := json.Marshal(s.Config)
	if err != nil {
		return err
	}
	t := time.Now().UTC()
	s.UpdatedAt = t
	s.Connected = r.connected(s)
	if s.ID == "" {
		s.ID, s.CreatedAt = store.NewID(), t
		_, err = r.st.Exec(ctx, `INSERT INTO cloud_sources (id, name, provider, enabled, config, secret, owner_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			s.ID, s.Name, s.Provider, s.Enabled, string(cfg), s.secret, s.OwnerID, r.st.TS(t), r.st.TS(t))
		return err
	}
	return store.Affected(r.st.Exec(ctx, `UPDATE cloud_sources SET name = ?, enabled = ?, config = ?, secret = ?, updated_at = ? WHERE id = ?`,
		s.Name, s.Enabled, string(cfg), s.secret, r.st.TS(t), s.ID))
}

// Delete removes a source and its object history.
func (r *Repo) Delete(ctx context.Context, id string) error {
	return store.Affected(r.st.Exec(ctx, `DELETE FROM cloud_sources WHERE id = ?`, id))
}

// Fingerprints returns path -> fingerprint of processed objects.
func (r *Repo) Fingerprints(ctx context.Context, sourceID string) (map[string]string, error) {
	rows, err := r.st.Query(ctx, `SELECT path, fingerprint FROM cloud_objects WHERE source_id = ?`, sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var p, f string
		if err := rows.Scan(&p, &f); err != nil {
			return nil, err
		}
		out[p] = f
	}
	return out, rows.Err()
}

// MarkObject records a processed object.
func (r *Repo) MarkObject(ctx context.Context, sourceID, p, fingerprint string, docID *string) error {
	_, err := r.st.Exec(ctx, `INSERT INTO cloud_objects (source_id, path, fingerprint, document_id, processed_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (source_id, path) DO UPDATE SET fingerprint = EXCLUDED.fingerprint, document_id = EXCLUDED.document_id, processed_at = EXCLUDED.processed_at`,
		sourceID, p, fingerprint, docID, r.st.TS(time.Now()))
	return err
}
