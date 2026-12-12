package scanner

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

// Profile sources and values.
const (
	SourceFlatbed = "flatbed"
	SourceADF     = "adf"
)

// Scanner is a saved network scanner.
type Scanner struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Address      string        `json:"address"`
	Capabilities *Capabilities `json:"capabilities"`
	CreatedAt    time.Time     `json:"createdAt"`
	UpdatedAt    time.Time     `json:"updatedAt"`
}

// Profile is a saved set of scan settings and where the result goes.
type Profile struct {
	ID             string    `json:"id"`
	ScannerID      string    `json:"scannerId"`
	Name           string    `json:"name"`
	Source         string    `json:"source"`
	Duplex         bool      `json:"duplex"`
	DPI            int       `json:"dpi"`
	ColorMode      string    `json:"colorMode"`
	Format         string    `json:"format"`
	FolderID       *string   `json:"folderId"`
	DocumentTypeID *string   `json:"documentTypeId"`
	TagIDs         []string  `json:"tagIds"`
	EntityIDs      []string  `json:"entityIds"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// Repo persists scanners and profiles.
type Repo struct{ st *store.Store }

func NewRepo(st *store.Store) *Repo { return &Repo{st: st} }

const scannerCols = `id, name, address, capabilities, created_at, updated_at`

func scanScanner(row interface{ Scan(...any) error }) (*Scanner, error) {
	var (
		s       Scanner
		caps    string
		created store.NullTime
		updated store.NullTime
	)
	if err := row.Scan(&s.ID, &s.Name, &s.Address, &caps, &created, &updated); err != nil {
		return nil, store.MapErr(err)
	}
	s.CreatedAt, s.UpdatedAt = created.Time, updated.Time
	var c Capabilities
	if json.Unmarshal([]byte(caps), &c) == nil && (c.Platen != nil || c.Feeder != nil || c.FeederDuplex != nil) {
		s.Capabilities = &c
	}
	return &s, nil
}

func validName(kind, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return "", fmt.Errorf("%w: %s name must be 1 to 80 characters", store.ErrInvalidInput, kind)
	}
	return name, nil
}

// ListScanners returns all scanners by name.
func (r *Repo) ListScanners(ctx context.Context) ([]*Scanner, error) {
	rows, err := r.st.Query(ctx, `SELECT `+scannerCols+` FROM scanners ORDER BY lower(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Scanner{}
	for rows.Next() {
		s, err := scanScanner(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// GetScanner returns one scanner.
func (r *Repo) GetScanner(ctx context.Context, id string) (*Scanner, error) {
	return scanScanner(r.st.QueryRow(ctx, `SELECT `+scannerCols+` FROM scanners WHERE id = ?`, id))
}

// CreateScanner saves a scanner whose address has already been normalized.
func (r *Repo) CreateScanner(ctx context.Context, name, address string, caps *Capabilities) (*Scanner, error) {
	name, err := validName("scanner", name)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(caps)
	now := r.st.TS(time.Now())
	id := store.NewID()
	if _, err := r.st.Exec(ctx, `INSERT INTO scanners (`+scannerCols+`) VALUES (?, ?, ?, ?, ?, ?)`,
		id, name, address, string(raw), now, now); err != nil {
		return nil, err
	}
	return r.GetScanner(ctx, id)
}

// UpdateScanner renames a scanner and/or replaces its address and capabilities.
func (r *Repo) UpdateScanner(ctx context.Context, id string, name, address *string, caps *Capabilities) (*Scanner, error) {
	cur, err := r.GetScanner(ctx, id)
	if err != nil {
		return nil, err
	}
	if name != nil {
		if cur.Name, err = validName("scanner", *name); err != nil {
			return nil, err
		}
	}
	if address != nil {
		cur.Address = *address
	}
	if caps != nil {
		cur.Capabilities = caps
	}
	raw, _ := json.Marshal(cur.Capabilities)
	if err := store.Affected(r.st.Exec(ctx, `UPDATE scanners SET name = ?, address = ?, capabilities = ?, updated_at = ? WHERE id = ?`,
		cur.Name, cur.Address, string(raw), r.st.TS(time.Now()), id)); err != nil {
		return nil, err
	}
	return r.GetScanner(ctx, id)
}

// DeleteScanner removes a scanner and, by cascade, its profiles.
func (r *Repo) DeleteScanner(ctx context.Context, id string) error {
	return store.Affected(r.st.Exec(ctx, `DELETE FROM scanners WHERE id = ?`, id))
}

const profileCols = `id, scanner_id, name, source, duplex, dpi, color_mode, format, folder_id, document_type_id, tag_ids, entity_ids, created_at, updated_at`

func scanProfile(row interface{ Scan(...any) error }) (*Profile, error) {
	var (
		p                Profile
		tags, ents       string
		created, updated store.NullTime
	)
	if err := row.Scan(&p.ID, &p.ScannerID, &p.Name, &p.Source, &p.Duplex, &p.DPI, &p.ColorMode, &p.Format,
		&p.FolderID, &p.DocumentTypeID, &tags, &ents, &created, &updated); err != nil {
		return nil, store.MapErr(err)
	}
	p.TagIDs, p.EntityIDs = []string{}, []string{}
	_ = json.Unmarshal([]byte(tags), &p.TagIDs)
	_ = json.Unmarshal([]byte(ents), &p.EntityIDs)
	p.CreatedAt, p.UpdatedAt = created.Time, updated.Time
	return &p, nil
}

// Validate normalizes and checks a profile's settings.
func (p *Profile) Validate() error {
	var err error
	if p.Name, err = validName("profile", p.Name); err != nil {
		return err
	}
	if p.Source == "" {
		p.Source = SourceFlatbed
	}
	if p.Source != SourceFlatbed && p.Source != SourceADF {
		return fmt.Errorf("%w: source must be flatbed or adf", store.ErrInvalidInput)
	}
	if p.Duplex && p.Source != SourceADF {
		return fmt.Errorf("%w: two-sided scanning needs the document feeder", store.ErrInvalidInput)
	}
	if p.DPI == 0 {
		p.DPI = 300
	}
	if p.DPI < 75 || p.DPI > 1200 {
		return fmt.Errorf("%w: resolution must be between 75 and 1200 dpi", store.ErrInvalidInput)
	}
	if p.ColorMode == "" {
		p.ColorMode = "color"
	}
	switch p.ColorMode {
	case "color", "gray", "bw":
	default:
		return fmt.Errorf("%w: color mode must be color, gray or bw", store.ErrInvalidInput)
	}
	if p.Format == "" {
		p.Format = "pdf"
	}
	if p.Format != "pdf" && p.Format != "jpeg" {
		return fmt.Errorf("%w: format must be pdf or jpeg", store.ErrInvalidInput)
	}
	if p.TagIDs == nil {
		p.TagIDs = []string{}
	}
	if p.EntityIDs == nil {
		p.EntityIDs = []string{}
	}
	return nil
}

// ListProfiles returns profiles, optionally for one scanner.
func (r *Repo) ListProfiles(ctx context.Context, scannerID string) ([]*Profile, error) {
	q := `SELECT ` + profileCols + ` FROM scan_profiles`
	var args []any
	if scannerID != "" {
		q += ` WHERE scanner_id = ?`
		args = append(args, scannerID)
	}
	rows, err := r.st.Query(ctx, q+` ORDER BY lower(name), id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Profile{}
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetProfile returns one profile.
func (r *Repo) GetProfile(ctx context.Context, id string) (*Profile, error) {
	return scanProfile(r.st.QueryRow(ctx, `SELECT `+profileCols+` FROM scan_profiles WHERE id = ?`, id))
}

// CreateProfile saves a new profile.
func (r *Repo) CreateProfile(ctx context.Context, p Profile) (*Profile, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	if _, err := r.GetScanner(ctx, p.ScannerID); err != nil {
		return nil, fmt.Errorf("%w: unknown scanner", store.ErrInvalidInput)
	}
	tags, _ := json.Marshal(p.TagIDs)
	ents, _ := json.Marshal(p.EntityIDs)
	now := r.st.TS(time.Now())
	id := store.NewID()
	if _, err := r.st.Exec(ctx, `INSERT INTO scan_profiles (`+profileCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, p.ScannerID, p.Name, p.Source, p.Duplex, p.DPI, p.ColorMode, p.Format,
		p.FolderID, p.DocumentTypeID, string(tags), string(ents), now, now); err != nil {
		return nil, err
	}
	return r.GetProfile(ctx, id)
}

// UpdateProfile replaces a profile's settings. The scanner cannot change.
func (r *Repo) UpdateProfile(ctx context.Context, id string, p Profile) (*Profile, error) {
	cur, err := r.GetProfile(ctx, id)
	if err != nil {
		return nil, err
	}
	p.ScannerID = cur.ScannerID
	if err := p.Validate(); err != nil {
		return nil, err
	}
	tags, _ := json.Marshal(p.TagIDs)
	ents, _ := json.Marshal(p.EntityIDs)
	if err := store.Affected(r.st.Exec(ctx, `UPDATE scan_profiles SET name = ?, source = ?, duplex = ?, dpi = ?, color_mode = ?, format = ?,
		folder_id = ?, document_type_id = ?, tag_ids = ?, entity_ids = ?, updated_at = ? WHERE id = ?`,
		p.Name, p.Source, p.Duplex, p.DPI, p.ColorMode, p.Format, p.FolderID, p.DocumentTypeID,
		string(tags), string(ents), r.st.TS(time.Now()), id)); err != nil {
		return nil, err
	}
	return r.GetProfile(ctx, id)
}

// DeleteProfile removes a profile.
func (r *Repo) DeleteProfile(ctx context.Context, id string) error {
	return store.Affected(r.st.Exec(ctx, `DELETE FROM scan_profiles WHERE id = ?`, id))
}
