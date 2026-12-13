package folder

import (
	"context"
	"encoding/json"
	"path"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/store"
)

// Post-actions after a file is imported.
const (
	PostKeep   = "keep"
	PostMove   = "move"
	PostDelete = "delete"
)

// RunType is the source_runs type for every folder source, including the
// built-in consume folder.
const RunType = "folder"

// BuiltinID is the stable id of the CRATE_CONSUME_DIR source.
const BuiltinID = "consume"

// BuiltinName is the display name of that source.
const BuiltinName = "Consume folder"

// ProcessedDir is the subdirectory PostMove uses.
const ProcessedDir = "processed"

// Defaults for a folder someone adds. The built-in consume folder uses a
// shorter minimum age and deletes files, matching the original watcher.
const (
	DefaultPollSeconds = 5
	DefaultMinAge      = 5
)

// Source is one watched directory.
type Source struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Path             string    `json:"path"`
	Enabled          bool      `json:"enabled"`
	Builtin          bool      `json:"builtin"`
	PathLocked       bool      `json:"pathLocked"`
	PollSeconds      int       `json:"pollSeconds"`
	SubdirsAsFolders bool      `json:"subdirsAsFolders"`
	PostAction       string    `json:"postAction"`
	Pattern          string    `json:"pattern"`
	MinAgeSeconds    int       `json:"minAgeSeconds"`
	FolderID         *string   `json:"folderId"`
	DocumentTypeID   *string   `json:"documentTypeId"`
	TagIDs           []string  `json:"tagIds"`
	EntityIDs        []string  `json:"entityIds"`
	OwnerID          *string   `json:"ownerId"`
	SpaceID          *string   `json:"spaceId"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// DocumentSource is the document source string ("consume" for the built-in
// folder, "folder" for the rest).
func (s *Source) DocumentSource() string {
	if s.Builtin {
		return events.SourceConsume
	}
	return events.SourceFolder
}

func (s *Source) normalize() error {
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" || len(s.Name) > 200 {
		return invalid("name must be 1 to 200 characters")
	}
	s.Path = strings.TrimSpace(s.Path)
	switch s.PostAction {
	case "":
		if s.Builtin {
			s.PostAction = PostDelete
		} else {
			s.PostAction = PostMove
		}
	case PostKeep, PostMove, PostDelete:
	default:
		return invalid("postAction must be keep, move or delete")
	}
	if s.PollSeconds == 0 {
		s.PollSeconds = DefaultPollSeconds
	}
	if s.PollSeconds < 1 || s.PollSeconds > 24*60*60 {
		return invalid("pollSeconds must be between 1 and 86400")
	}
	if s.MinAgeSeconds < 0 || s.MinAgeSeconds > 3600 {
		return invalid("minAgeSeconds must be between 0 and 3600")
	}
	s.Pattern = strings.TrimSpace(s.Pattern)
	if s.Pattern != "" {
		if _, err := path.Match(strings.ToLower(s.Pattern), "x"); err != nil {
			return invalid("file pattern is not a valid glob")
		}
	}
	if s.TagIDs == nil {
		s.TagIDs = []string{}
	}
	if s.EntityIDs == nil {
		s.EntityIDs = []string{}
	}
	s.PathLocked = s.Builtin
	return nil
}

// Repo persists folder sources.
type Repo struct{ st *store.Store }

func NewRepo(st *store.Store) *Repo { return &Repo{st: st} }

const sourceCols = `id, name, path, enabled, builtin, poll_seconds, subdirs_as_folders, post_action, pattern, min_age_seconds, folder_id, document_type_id, tag_ids, entity_ids, owner_id, space_id, created_at, updated_at`

func scanSource(row interface{ Scan(...any) error }) (*Source, error) {
	var (
		s          Source
		tags, ents string
		ct, ut     store.NullTime
	)
	if err := row.Scan(&s.ID, &s.Name, &s.Path, &s.Enabled, &s.Builtin, &s.PollSeconds, &s.SubdirsAsFolders,
		&s.PostAction, &s.Pattern, &s.MinAgeSeconds, &s.FolderID, &s.DocumentTypeID, &tags, &ents,
		&s.OwnerID, &s.SpaceID, &ct, &ut); err != nil {
		return nil, store.MapErr(err)
	}
	s.TagIDs = decodeIDs(tags)
	s.EntityIDs = decodeIDs(ents)
	s.CreatedAt, s.UpdatedAt = ct.Time, ut.Time
	s.PathLocked = s.Builtin
	return &s, nil
}

func decodeIDs(s string) []string {
	if s == "" {
		return []string{}
	}
	var ids []string
	if json.Unmarshal([]byte(s), &ids) != nil || ids == nil {
		return []string{}
	}
	return ids
}

func encodeIDs(ids []string) string {
	if ids == nil {
		ids = []string{}
	}
	b, _ := json.Marshal(ids)
	return string(b)
}

// List returns every folder source, built-in first.
func (r *Repo) List(ctx context.Context) ([]*Source, error) {
	rows, err := r.st.Query(ctx, `SELECT `+sourceCols+` FROM folder_sources ORDER BY builtin DESC, lower(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Source{}
	for rows.Next() {
		s, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Get returns one folder source.
func (r *Repo) Get(ctx context.Context, id string) (*Source, error) {
	return scanSource(r.st.QueryRow(ctx, `SELECT `+sourceCols+` FROM folder_sources WHERE id = ?`, id))
}

// Builtin returns the consume-folder row, or store.ErrNotFound.
func (r *Repo) Builtin(ctx context.Context) (*Source, error) {
	return scanSource(r.st.QueryRow(ctx, `SELECT `+sourceCols+` FROM folder_sources WHERE builtin = TRUE`))
}

// Insert stores a new source. ID is assigned when empty.
func (r *Repo) Insert(ctx context.Context, s *Source) error {
	if err := s.normalize(); err != nil {
		return err
	}
	if s.ID == "" {
		s.ID = store.NewID()
	}
	now := time.Now().UTC()
	s.CreatedAt, s.UpdatedAt = now, now
	_, err := r.st.Exec(ctx, `INSERT INTO folder_sources (
		id, name, path, enabled, builtin, poll_seconds, subdirs_as_folders, post_action, pattern, min_age_seconds,
		folder_id, document_type_id, tag_ids, entity_ids, owner_id, space_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.Name, s.Path, s.Enabled, s.Builtin, s.PollSeconds, s.SubdirsAsFolders, s.PostAction, s.Pattern, s.MinAgeSeconds,
		s.FolderID, s.DocumentTypeID, encodeIDs(s.TagIDs), encodeIDs(s.EntityIDs), s.OwnerID, s.SpaceID, r.st.TS(now), r.st.TS(now))
	return store.MapErr(err)
}

// Update replaces the editable columns of a source.
func (r *Repo) Update(ctx context.Context, s *Source) error {
	if err := s.normalize(); err != nil {
		return err
	}
	now := time.Now().UTC()
	s.UpdatedAt = now
	return store.Affected(r.st.Exec(ctx, `UPDATE folder_sources SET name = ?, path = ?, enabled = ?, poll_seconds = ?, subdirs_as_folders = ?,
		post_action = ?, pattern = ?, min_age_seconds = ?, folder_id = ?, document_type_id = ?, tag_ids = ?, entity_ids = ?,
		owner_id = ?, space_id = ?, updated_at = ? WHERE id = ?`,
		s.Name, s.Path, s.Enabled, s.PollSeconds, s.SubdirsAsFolders, s.PostAction, s.Pattern, s.MinAgeSeconds,
		s.FolderID, s.DocumentTypeID, encodeIDs(s.TagIDs), encodeIDs(s.EntityIDs), s.OwnerID, s.SpaceID, r.st.TS(now), s.ID))
}

// Delete removes a source. The built-in consume folder cannot be removed.
func (r *Repo) Delete(ctx context.Context, id string) error {
	s, err := r.Get(ctx, id)
	if err != nil {
		return err
	}
	if s.Builtin {
		return invalid("the consume folder is built in and cannot be removed")
	}
	return store.Affected(r.st.Exec(ctx, `DELETE FROM folder_sources WHERE id = ?`, id))
}
