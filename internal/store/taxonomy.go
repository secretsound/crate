package store

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/crate-docs/crate/internal/access"
)

// TagPalette is a curated, accessible set of default tag colors.
var TagPalette = []string{
	"#6366f1", "#0ea5e9", "#14b8a6", "#22c55e", "#84cc16",
	"#eab308", "#f97316", "#ef4444", "#ec4899", "#a855f7", "#64748b",
}

var hexColor = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("%w: name is required", ErrInvalidInput)
	}
	if len(name) > 255 {
		return "", fmt.Errorf("%w: name too long", ErrInvalidInput)
	}
	return name, nil
}

// --- tags ---

const tagSelect = `SELECT t.id, t.name, t.color, t.parent_id, t.space_id,
	(SELECT COUNT(*) FROM document_tags dt JOIN documents d ON d.id = dt.document_id
	 WHERE dt.tag_id = t.id AND d.deleted_at IS NULL{DV})
	FROM tags t`

func scanTag(row scanner) (*Tag, error) {
	var t Tag
	if err := row.Scan(&t.ID, &t.Name, &t.Color, &t.ParentID, &t.SpaceID, &t.DocumentCount); err != nil {
		return nil, mapErr(err)
	}
	return &t, nil
}

func (s *Store) ListTags(ctx context.Context) ([]*Tag, error) {
	q, args := taxQuery(ctx, tagSelect, taxTag, "t", "")
	rows, err := s.r.query(ctx, q+` ORDER BY lower(t.name)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Tag{}
	for rows.Next() {
		t, err := scanTag(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) GetTag(ctx context.Context, id string) (*Tag, error) {
	q, args := taxQuery(ctx, tagSelect, taxTag, "t", "t.id = ?", id)
	return scanTag(s.r.queryRow(ctx, q, args...))
}

func (s *Store) CreateTag(ctx context.Context, name, color string, parentID *string) (*Tag, error) {
	name, err := validName(name)
	if err != nil {
		return nil, err
	}
	if color == "" {
		var n int
		_ = s.r.queryRow(ctx, `SELECT COUNT(*) FROM tags`).Scan(&n)
		color = TagPalette[n%len(TagPalette)]
	} else if !hexColor.MatchString(color) {
		return nil, fmt.Errorf("%w: color must be a hex value like #6366f1", ErrInvalidInput)
	}
	id := NewID()
	if _, err := s.r.exec(ctx, `INSERT INTO tags (id, name, color, parent_id, created_at) VALUES (?, ?, ?, ?, ?)`,
		id, name, color, parentID, s.ts(now())); err != nil {
		return nil, mapErr(err)
	}
	scopeNew(ctx, s.r, "tags", id)
	return s.GetTag(ctx, id)
}

func (s *Store) UpdateTag(ctx context.Context, id string, name, color *string, parent Optional[string]) (*Tag, error) {
	if err := taxEditable(ctx, s.r, "tags", taxTag, id); err != nil {
		return nil, err
	}
	sets, args := []string{}, []any{}
	if name != nil {
		n, err := validName(*name)
		if err != nil {
			return nil, err
		}
		sets, args = append(sets, "name = ?"), append(args, n)
	}
	if color != nil {
		if !hexColor.MatchString(*color) {
			return nil, fmt.Errorf("%w: color must be a hex value like #6366f1", ErrInvalidInput)
		}
		sets, args = append(sets, "color = ?"), append(args, *color)
	}
	if parent.Set {
		if parent.Value != nil {
			if *parent.Value == id {
				return nil, fmt.Errorf("%w: tag cannot be its own parent", ErrInvalidInput)
			}
			if err := s.checkTagCycle(ctx, id, *parent.Value); err != nil {
				return nil, err
			}
		}
		sets, args = append(sets, "parent_id = ?"), append(args, parent.Value)
	}
	if len(sets) > 0 {
		args = append(args, id)
		if err := affected(s.r.exec(ctx, `UPDATE tags SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)); err != nil {
			return nil, err
		}
	}
	return s.GetTag(ctx, id)
}

// checkTagCycle walks up from newParent and fails if it reaches id.
func (s *Store) checkTagCycle(ctx context.Context, id, newParent string) error {
	cur := &newParent
	for i := 0; cur != nil && i < 100; i++ {
		if *cur == id {
			return fmt.Errorf("%w: tag hierarchy cycle", ErrInvalidInput)
		}
		var next *string
		if err := s.r.queryRow(ctx, `SELECT parent_id FROM tags WHERE id = ?`, *cur).Scan(&next); err != nil {
			if mapErr(err) == ErrNotFound {
				return fmt.Errorf("%w: parent tag not found", ErrInvalidRef)
			}
			return err
		}
		cur = next
	}
	return nil
}

func (s *Store) DeleteTag(ctx context.Context, id string) error {
	if err := taxEditable(ctx, s.r, "tags", taxTag, id); err != nil {
		return err
	}
	return affected(s.r.exec(ctx, `DELETE FROM tags WHERE id = ?`, id))
}

// --- correspondents and document types ---

// Entity tables that share the NamedEntity shape.
const (
	Correspondents = "correspondents"
	DocumentTypes  = "document_types"
)

func entityFK(table string) string {
	if table == Correspondents {
		return "correspondent_id"
	}
	return "document_type_id"
}

func checkEntityTable(table string) {
	if table != Correspondents && table != DocumentTypes {
		panic("store: unknown entity table " + table)
	}
}

func (s *Store) entitySelect(table string) string {
	extra := `'', `
	if table == DocumentTypes {
		extra = `e.default_sensitivity, `
	}
	return `SELECT e.id, e.name, ` + extra + `e.space_id, (SELECT COUNT(*) FROM documents d WHERE d.` + entityFK(table) + ` = e.id AND d.deleted_at IS NULL{DV}) FROM ` + table + ` e`
}

func entityKind(table string) int {
	if table == DocumentTypes {
		return taxKind
	}
	return taxCorrespondent
}

func scanEntity(row scanner) (*NamedEntity, error) {
	var e NamedEntity
	if err := row.Scan(&e.ID, &e.Name, &e.DefaultSensitivity, &e.SpaceID, &e.DocumentCount); err != nil {
		return nil, mapErr(err)
	}
	return &e, nil
}

func (s *Store) ListEntities(ctx context.Context, table string) ([]*NamedEntity, error) {
	checkEntityTable(table)
	q, args := taxQuery(ctx, s.entitySelect(table), entityKind(table), "e", "")
	rows, err := s.r.query(ctx, q+` ORDER BY lower(e.name)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*NamedEntity{}
	for rows.Next() {
		e, err := scanEntity(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) GetEntity(ctx context.Context, table, id string) (*NamedEntity, error) {
	checkEntityTable(table)
	q, args := taxQuery(ctx, s.entitySelect(table), entityKind(table), "e", "e.id = ?", id)
	return scanEntity(s.r.queryRow(ctx, q, args...))
}

func (s *Store) CreateEntity(ctx context.Context, table, name string) (*NamedEntity, error) {
	checkEntityTable(table)
	name, err := validName(name)
	if err != nil {
		return nil, err
	}
	id := NewID()
	if _, err := s.r.exec(ctx, `INSERT INTO `+table+` (id, name, created_at) VALUES (?, ?, ?)`, id, name, s.ts(now())); err != nil {
		return nil, mapErr(err)
	}
	scopeNew(ctx, s.r, table, id)
	return s.GetEntity(ctx, table, id)
}

func (s *Store) RenameEntity(ctx context.Context, table, id, name string) (*NamedEntity, error) {
	checkEntityTable(table)
	name, err := validName(name)
	if err != nil {
		return nil, err
	}
	if err := taxEditable(ctx, s.r, table, entityKind(table), id); err != nil {
		return nil, err
	}
	if err := affected(s.r.exec(ctx, `UPDATE `+table+` SET name = ? WHERE id = ?`, name, id)); err != nil {
		return nil, err
	}
	return s.GetEntity(ctx, table, id)
}

// SetKindSensitivity sets the sensitivity new documents of a Kind start with.
func (s *Store) SetKindSensitivity(ctx context.Context, id string, lvl access.Sensitivity) (*NamedEntity, error) {
	if err := taxEditable(ctx, s.r, DocumentTypes, taxKind, id); err != nil {
		return nil, err
	}
	if err := affected(s.r.exec(ctx, `UPDATE document_types SET default_sensitivity = ? WHERE id = ?`, string(lvl), id)); err != nil {
		return nil, err
	}
	return s.GetEntity(ctx, DocumentTypes, id)
}

func (s *Store) DeleteEntity(ctx context.Context, table, id string) error {
	checkEntityTable(table)
	if err := taxEditable(ctx, s.r, table, entityKind(table), id); err != nil {
		return err
	}
	return affected(s.r.exec(ctx, `DELETE FROM `+table+` WHERE id = ?`, id))
}
