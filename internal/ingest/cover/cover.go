// Package cover stores printable cover sheets. A cover sheet is a page with
// a QR code (CRATE-COVER:<token>) that pre-assigns folder, tags, entities,
// kind and location to the pages scanned after it; the barcode stage redeems
// the token and drops the sheet itself.
package cover

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/ingest/barcode"
	"github.com/crate-docs/crate/internal/store"
)

// Errors returned by Redeem.
var (
	ErrUnknown = errors.New("cover sheet not found")
	ErrExpired = errors.New("cover sheet has expired")
	ErrUsed    = errors.New("one-time cover sheet was already used")
)

// Sheet is a stored cover sheet.
type Sheet struct {
	ID             string     `json:"id"`
	Token          string     `json:"token"`
	Payload        string     `json:"payload"`
	Name           string     `json:"name"`
	FolderID       *string    `json:"folderId"`
	DocumentTypeID *string    `json:"documentTypeId"`
	TagIDs         []string   `json:"tagIds"`
	EntityIDs      []string   `json:"entityIds"`
	Location       string     `json:"location"`
	OneTime        bool       `json:"oneTime"`
	UseCount       int        `json:"useCount"`
	UsedAt         *time.Time `json:"usedAt"`
	ExpiresAt      *time.Time `json:"expiresAt"`
	// Status is active, used (one-time sheets) or expired.
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
}

// Input creates a cover sheet.
type Input struct {
	Name           string
	FolderID       *string
	DocumentTypeID *string
	TagIDs         []string
	EntityIDs      []string
	Location       string
	OneTime        bool
	// ExpiresInDays is 0 for sheets that never expire.
	ExpiresInDays int
}

// Repo persists cover sheets and implements barcode.CoverResolver.
type Repo struct {
	st  *store.Store
	now func() time.Time
}

func NewRepo(st *store.Store) *Repo { return &Repo{st: st, now: time.Now} }

const cols = `id, token, name, folder_id, document_type_id, tag_ids, entity_ids, location, one_time, use_count, used_at, expires_at, created_at`

func (r *Repo) scan(row interface{ Scan(...any) error }) (*Sheet, error) {
	var (
		s              Sheet
		tags, ents     string
		usedAt, expiry store.NullTime
		created        store.NullTime
	)
	if err := row.Scan(&s.ID, &s.Token, &s.Name, &s.FolderID, &s.DocumentTypeID, &tags, &ents, &s.Location, &s.OneTime, &s.UseCount, &usedAt, &expiry, &created); err != nil {
		return nil, store.MapErr(err)
	}
	s.TagIDs, s.EntityIDs = []string{}, []string{}
	_ = json.Unmarshal([]byte(tags), &s.TagIDs)
	_ = json.Unmarshal([]byte(ents), &s.EntityIDs)
	s.UsedAt, s.ExpiresAt, s.CreatedAt = usedAt.Ptr(), expiry.Ptr(), created.Time
	s.Payload = barcode.CoverPrefix + s.Token
	s.Status = "active"
	switch {
	case s.ExpiresAt != nil && !s.ExpiresAt.After(r.now()):
		s.Status = "expired"
	case s.OneTime && s.UseCount > 0:
		s.Status = "used"
	}
	return &s, nil
}

// alphabet avoids look-alike characters so tokens survive being read aloud
// or typed from a printout.
const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// NewToken returns a random 12-character token.
func NewToken() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	out := make([]byte, len(b))
	for i, c := range b {
		out[i] = alphabet[int(c)%len(alphabet)]
	}
	return string(out)
}

// Create stores a new cover sheet.
func (r *Repo) Create(ctx context.Context, in Input, userID *string) (*Sheet, error) {
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Name) > 120 {
		return nil, fmt.Errorf("%w: name is too long", store.ErrInvalidInput)
	}
	loc, err := store.ValidLocation(in.Location)
	if err != nil {
		return nil, err
	}
	if in.ExpiresInDays < 0 || in.ExpiresInDays > 3650 {
		return nil, fmt.Errorf("%w: expiry must be between 0 and 3650 days", store.ErrInvalidInput)
	}
	tags, err := r.existing(ctx, "tags", in.TagIDs)
	if err != nil {
		return nil, err
	}
	ents, err := r.existing(ctx, "people", in.EntityIDs)
	if err != nil {
		return nil, err
	}
	if len(tags) != len(dedupe(in.TagIDs)) {
		return nil, fmt.Errorf("%w: a selected tag no longer exists", store.ErrInvalidInput)
	}
	if len(ents) != len(dedupe(in.EntityIDs)) {
		return nil, fmt.Errorf("%w: a selected entity no longer exists", store.ErrInvalidInput)
	}
	var expires any
	if in.ExpiresInDays > 0 {
		expires = r.st.TS(r.now().Add(time.Duration(in.ExpiresInDays) * 24 * time.Hour))
	}
	id := store.NewID()
	tj, _ := json.Marshal(tags)
	ej, _ := json.Marshal(ents)
	for range 3 {
		_, err = r.st.Exec(ctx, `INSERT INTO cover_sheets (`+cols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, NULL, ?, ?)`,
			id, NewToken(), in.Name, in.FolderID, in.DocumentTypeID, string(tj), string(ej), loc, in.OneTime, expires, r.st.TS(r.now()))
		if !errors.Is(err, store.ErrConflict) {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	if _, err := r.st.Exec(ctx, `UPDATE cover_sheets SET created_by = ? WHERE id = ?`, userID, id); err != nil {
		return nil, err
	}
	if loc != "" {
		_ = r.st.EnsureLocation(ctx, loc)
	}
	return r.Get(ctx, id)
}

// Get returns one cover sheet.
func (r *Repo) Get(ctx context.Context, id string) (*Sheet, error) {
	return r.scan(r.st.QueryRow(ctx, `SELECT `+cols+` FROM cover_sheets WHERE id = ?`, id))
}

// List returns cover sheets, newest first. createdBy limits the list to one
// user's sheets; "" lists all of them (administrators).
func (r *Repo) List(ctx context.Context, createdBy string) ([]*Sheet, error) {
	q, args := `SELECT `+cols+` FROM cover_sheets ORDER BY created_at DESC, id`, []any(nil)
	if createdBy != "" {
		q, args = `SELECT `+cols+` FROM cover_sheets WHERE created_by = ? ORDER BY created_at DESC, id`, []any{createdBy}
	}
	rows, err := r.st.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Sheet{}
	for rows.Next() {
		s, err := r.scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Delete removes a cover sheet. Printed copies stop working. createdBy
// restricts the delete to that user's sheets; "" deletes any (administrators).
func (r *Repo) Delete(ctx context.Context, id, createdBy string) error {
	if createdBy != "" {
		return store.Affected(r.st.Exec(ctx, `DELETE FROM cover_sheets WHERE id = ? AND created_by = ?`, id, createdBy))
	}
	return store.Affected(r.st.Exec(ctx, `DELETE FROM cover_sheets WHERE id = ?`, id))
}

// Redeem validates a scanned token, counts the use and returns what it
// assigns. A one-time sheet can be redeemed once; the claim is atomic so two
// concurrent scans cannot both succeed.
func (r *Repo) Redeem(ctx context.Context, token string) (*barcode.CoverMeta, error) {
	token = strings.ToUpper(strings.TrimSpace(token))
	s, err := r.scan(r.st.QueryRow(ctx, `SELECT `+cols+` FROM cover_sheets WHERE token = ?`, token))
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrUnknown
	}
	if err != nil {
		return nil, err
	}
	if s.Status == "expired" {
		return nil, ErrExpired
	}
	q := `UPDATE cover_sheets SET use_count = use_count + 1, used_at = ? WHERE id = ?`
	if s.OneTime {
		q += ` AND use_count = 0`
	}
	res, err := r.st.Exec(ctx, q, r.st.TS(r.now()), s.ID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrUsed
	}
	tags, err := r.existing(ctx, "tags", s.TagIDs)
	if err != nil {
		return nil, err
	}
	ents, err := r.existing(ctx, "people", s.EntityIDs)
	if err != nil {
		return nil, err
	}
	return &barcode.CoverMeta{
		Name: s.Name, FolderID: s.FolderID, DocumentTypeID: s.DocumentTypeID,
		TagIDs: tags, EntityIDs: ents, Location: s.Location,
	}, nil
}

// existing returns the ids that still exist in table, without duplicates.
func (r *Repo) existing(ctx context.Context, table string, ids []string) ([]string, error) {
	ids = dedupe(ids)
	if len(ids) == 0 {
		return []string{}, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := r.st.Query(ctx, `SELECT id FROM `+table+` WHERE id IN (`+store.Placeholders(len(ids))+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	have := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		have[id] = true
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if have[id] {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
