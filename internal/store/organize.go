package store

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/access"
)

// OrgFilter holds document list filters for organization features.
type OrgFilter struct {
	NeedsReview    *bool
	ReviewQueue    bool     // needs review OR in the inbox (no folder, no tags)
	EntityIDs      []string // documents about every listed entity
	ToEntityID     string   // who the document is addressed to
	MissingFields  bool     // required fields of the Kind are empty
	HideSuperseded bool
	Duplicates     bool // flagged as possible duplicate
	Fields         []FieldFilter
	Location       string // physical location, exact (case-insensitive)
	PaperStatus    string // effective paper status: shred_ok, keep_original, unknown
}

func (s *Store) applyOrgFilter(ctx context.Context, w *where, f OrgFilter) error {
	if f.NeedsReview != nil {
		if *f.NeedsReview {
			w.add("d.needs_review = TRUE")
		} else {
			w.add("d.needs_review = FALSE")
		}
	}
	if f.ReviewQueue {
		w.add(`(d.needs_review = TRUE OR (d.folder_id IS NULL AND NOT EXISTS (SELECT 1 FROM document_tags dt WHERE dt.document_id = d.id)))`)
	}
	for _, id := range f.EntityIDs {
		w.add("EXISTS (SELECT 1 FROM document_people dp WHERE dp.document_id = d.id AND dp.person_id = ?)", id)
	}
	if f.ToEntityID != "" {
		w.add("d.to_entity_id = ?", f.ToEntityID)
	}
	if f.MissingFields {
		w.add(missingFieldsCond)
	}
	if f.HideSuperseded {
		w.add(`NOT EXISTS (SELECT 1 FROM document_relations rs JOIN documents nd ON nd.id = rs.from_id
			WHERE rs.to_id = d.id AND rs.type = 'supersedes' AND nd.deleted_at IS NULL)`)
	}
	if f.Duplicates {
		w.add("d.possible_duplicate_of IS NOT NULL")
	}
	s.applyCaptureFilter(w, f)
	if len(f.Fields) > 0 {
		idx, err := s.fieldIndex(ctx)
		if err != nil {
			return err
		}
		for _, ff := range f.Fields {
			def := lookupField(idx, ff.Field)
			if def == nil {
				return fmt.Errorf("%w: unknown field %q", ErrInvalidInput, ff.Field)
			}
			cond, args, err := s.fieldCond(def, ff)
			if err != nil {
				return err
			}
			w.add(cond, args...)
		}
	}
	return nil
}

const missingFieldsCond = `EXISTS (SELECT 1 FROM kind_fields kf WHERE kf.document_type_id = d.document_type_id AND kf.required = TRUE
	AND NOT EXISTS (SELECT 1 FROM document_field_values fv WHERE fv.document_id = d.id AND fv.field_id = kf.field_id))`

// OrgPatch carries organization fields of a document PATCH.
type OrgPatch struct {
	ToEntityID  Optional[string]
	PersonIDs   Optional[[]string]
	NeedsReview Optional[bool]
	Fields      map[string]json.RawMessage // field ID or key -> value (null clears)
	Location    Optional[string]
	PaperStatus Optional[string]
	SourceURL   Optional[string]
}

func applyOrgPatch(ctx context.Context, r runner, id string, p OrgPatch) error {
	sets, args := []string{}, []any{}
	if p.ToEntityID.Set {
		sets, args = append(sets, "to_entity_id = ?"), append(args, p.ToEntityID.Value)
	}
	if p.NeedsReview.Set {
		v := p.NeedsReview.Value != nil && *p.NeedsReview.Value
		sets, args = append(sets, "needs_review = ?"), append(args, v)
	}
	var err error
	if sets, args, err = capturePatchSets(ctx, r, p, sets, args); err != nil {
		return err
	}
	if len(sets) > 0 {
		args = append(args, id)
		if _, err := r.exec(ctx, `UPDATE documents SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
			return mapErr(err)
		}
	}
	if p.PersonIDs.Set {
		var ids []string
		if p.PersonIDs.Value != nil {
			ids = *p.PersonIDs.Value
		}
		if err := setDocumentPeople(ctx, r, id, ids); err != nil {
			return err
		}
	}
	// The addressee is one of the document's entities, so search and the
	// entity chips see them too.
	if p.ToEntityID.Set && p.ToEntityID.Value != nil && *p.ToEntityID.Value != "" {
		if _, err := r.exec(ctx, `INSERT INTO document_people (document_id, person_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, id, *p.ToEntityID.Value); err != nil {
			return mapErr(err)
		}
	}
	if len(p.Fields) > 0 {
		return setDocumentFieldsTx(ctx, r, id, p.Fields)
	}
	return nil
}

func setDocumentPeople(ctx context.Context, r runner, docID string, ids []string) error {
	if _, err := r.exec(ctx, `DELETE FROM document_people WHERE document_id = ?`, docID); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, p := range ids {
		if seen[p] {
			continue
		}
		seen[p] = true
		if _, err := r.exec(ctx, `INSERT INTO document_people (document_id, person_id) VALUES (?, ?)`, docID, p); err != nil {
			return mapErr(err)
		}
	}
	return nil
}

// loadOrganize fills people, custom fields, missing required fields and
// supersededBy for docs.
func (s *Store) loadOrganize(ctx context.Context, docs []*Document) error {
	if len(docs) == 0 {
		return nil
	}
	if err := s.loadCapture(ctx, docs); err != nil {
		return err
	}
	byID := make(map[string]*Document, len(docs))
	ids := make([]any, 0, len(docs))
	kinds := map[string]bool{}
	for _, d := range docs {
		byID[d.ID] = d
		ids = append(ids, d.ID)
		if d.PersonIDs == nil {
			d.PersonIDs = []string{}
		}
		d.Fields = map[string]any{}
		d.MissingFields = []string{}
		if d.DocumentTypeID != nil {
			kinds[*d.DocumentTypeID] = true
		}
	}
	in := placeholders(len(ids))

	rows, err := s.r.query(ctx, `SELECT document_id, person_id FROM document_people WHERE document_id IN (`+in+`) ORDER BY person_id`, ids...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var docID, pid string
		if err := rows.Scan(&docID, &pid); err != nil {
			rows.Close()
			return err
		}
		if d := byID[docID]; d != nil {
			d.PersonIDs = append(d.PersonIDs, pid)
		}
	}
	rows.Close()
	for _, d := range docs {
		d.EntityIDs = d.PersonIDs
	}

	rows, err = s.r.query(ctx, `SELECT v.document_id, f.id, f.type, v.value_text, v.value_number, v.value_date, v.value_bool, v.value_json
		FROM document_field_values v JOIN field_definitions f ON f.id = v.field_id WHERE v.document_id IN (`+in+`)`, ids...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var (
			docID, fid, typ string
			text, date, js  *string
			num             *float64
			b               *bool
		)
		if err := rows.Scan(&docID, &fid, &typ, &text, &num, &date, &b, &js); err != nil {
			rows.Close()
			return err
		}
		if v := fromStored(FieldType(typ), text, num, date, b, js); v != nil {
			if d := byID[docID]; d != nil {
				d.Fields[fid] = v
			}
		}
	}
	rows.Close()

	if len(kinds) > 0 {
		kids := make([]any, 0, len(kinds))
		for k := range kinds {
			kids = append(kids, k)
		}
		rows, err = s.r.query(ctx, `SELECT document_type_id, field_id FROM kind_fields WHERE required = TRUE AND document_type_id IN (`+
			placeholders(len(kids))+`) ORDER BY position`, kids...)
		if err != nil {
			return err
		}
		required := map[string][]string{}
		for rows.Next() {
			var kid, fid string
			if err := rows.Scan(&kid, &fid); err != nil {
				rows.Close()
				return err
			}
			required[kid] = append(required[kid], fid)
		}
		rows.Close()
		for _, d := range docs {
			if d.DocumentTypeID == nil {
				continue
			}
			for _, fid := range required[*d.DocumentTypeID] {
				if _, ok := d.Fields[fid]; !ok {
					d.MissingFields = append(d.MissingFields, fid)
				}
			}
		}
	}

	rows, err = s.r.query(ctx, `SELECT r.to_id, r.from_id FROM document_relations r JOIN documents nd ON nd.id = r.from_id
		WHERE r.type = 'supersedes' AND nd.deleted_at IS NULL AND r.to_id IN (`+in+`) ORDER BY r.created_at`, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var to, from string
		if err := rows.Scan(&to, &from); err != nil {
			return err
		}
		if d := byID[to]; d != nil {
			f := from
			d.SupersededBy = &f
		}
	}
	return rows.Err()
}

// GetDocumentsByIDs returns live and trashed documents for ids, in no
// particular order.
func (s *Store) GetDocumentsByIDs(ctx context.Context, ids []string) ([]*Document, error) {
	if len(ids) == 0 {
		return []*Document{}, nil
	}
	vis := access.FromContext(ctx).DocView("d")
	rows, err := s.r.query(ctx, `SELECT `+docCols+` FROM documents d WHERE `+vis.SQL+` AND d.id IN (`+placeholders(len(ids))+`)`, append(vis.Args, toAny(ids)...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	docs := []*Document{}
	for rows.Next() {
		d, err := scanDocument(ctx, rows)
		if err != nil {
			return nil, err
		}
		docs = append(docs, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return docs, s.loadTags(ctx, docs)
}

// SetNeedsReview sets or clears the review flag on documents.
func (s *Store) SetNeedsReview(ctx context.Context, ids []string, v bool) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	edit := access.FromContext(ctx).DocEdit("documents")
	res, err := s.r.exec(ctx, `UPDATE documents SET needs_review = ?, updated_at = ? WHERE `+edit.SQL+` AND id IN (`+placeholders(len(ids))+`)`,
		append(append([]any{v, s.ts(now())}, edit.Args...), toAny(ids)...)...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// --- entities ---

// EntityTypes lists valid entity types; the first is the default.
var EntityTypes = []string{"person", "pet", "vehicle", "property", "organization", "other"}

func validEntityType(t string) (string, error) {
	t = strings.ToLower(strings.TrimSpace(t))
	if t == "" {
		return EntityTypes[0], nil
	}
	if !slices.Contains(EntityTypes, t) {
		return "", fmt.Errorf("%w: type must be one of %s", ErrInvalidInput, strings.Join(EntityTypes, ", "))
	}
	return t, nil
}

// Person is an entity documents can be "about": a person, pet, vehicle,
// property, organization or anything else. Stored in the people table.
type Person struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Type          string    `json:"type"`
	Color         string    `json:"color"`
	Relationship  string    `json:"relationship"`
	DocumentCount int       `json:"documentCount"`
	CreatedAt     time.Time `json:"createdAt"`
	SpaceID       *string   `json:"spaceId"`
}

// Entity is the preferred name for Person.
type Entity = Person

// PersonPatch carries optional entity changes.
type PersonPatch struct {
	Name, Type, Color, Relationship *string
}

const personSelect = `SELECT p.id, p.name, p.type, p.color, p.relationship, p.created_at, p.space_id,
	(SELECT COUNT(*) FROM documents d WHERE d.deleted_at IS NULL{DV} AND (d.to_entity_id = p.id OR EXISTS (SELECT 1 FROM document_people dp WHERE dp.document_id = d.id AND dp.person_id = p.id)))
	FROM people p`

func scanPerson(row scanner) (*Person, error) {
	var p Person
	var ct nullTime
	if err := row.Scan(&p.ID, &p.Name, &p.Type, &p.Color, &p.Relationship, &ct, &p.SpaceID, &p.DocumentCount); err != nil {
		return nil, mapErr(err)
	}
	p.CreatedAt = ct.Time
	return &p, nil
}

func (s *Store) ListPeople(ctx context.Context) ([]*Person, error) {
	q, qargs := taxQuery(ctx, personSelect, taxPerson, "p", "")
	rows, err := s.r.query(ctx, q+` ORDER BY lower(p.name)`, qargs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Person{}
	for rows.Next() {
		p, err := scanPerson(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetPerson(ctx context.Context, id string) (*Person, error) {
	q, qargs := taxQuery(ctx, personSelect, taxPerson, "p", "p.id = ?", id)
	return scanPerson(s.r.queryRow(ctx, q, qargs...))
}

func (s *Store) CreatePerson(ctx context.Context, p *Person) (*Person, error) {
	name, err := validName(p.Name)
	if err != nil {
		return nil, err
	}
	typ, err := validEntityType(p.Type)
	if err != nil {
		return nil, err
	}
	if p.Color == "" {
		var n int
		_ = s.r.queryRow(ctx, `SELECT COUNT(*) FROM people`).Scan(&n)
		p.Color = TagPalette[n%len(TagPalette)]
	} else if !hexColor.MatchString(p.Color) {
		return nil, fmt.Errorf("%w: color must be a hex value like #6366f1", ErrInvalidInput)
	}
	if p.ID == "" {
		p.ID = NewID()
	}
	if _, err := s.r.exec(ctx, `INSERT INTO people (id, name, type, color, relationship, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		p.ID, name, typ, p.Color, strings.TrimSpace(p.Relationship), s.ts(now())); err != nil {
		return nil, mapErr(err)
	}
	scopeNew(ctx, s.r, "people", p.ID)
	return s.GetPerson(ctx, p.ID)
}

func (s *Store) UpdatePerson(ctx context.Context, id string, p PersonPatch) (*Person, error) {
	if err := taxEditable(ctx, s.r, "people", taxPerson, id); err != nil {
		return nil, err
	}
	sets, args := []string{}, []any{}
	if p.Name != nil {
		n, err := validName(*p.Name)
		if err != nil {
			return nil, err
		}
		sets, args = append(sets, "name = ?"), append(args, n)
	}
	if p.Type != nil {
		t, err := validEntityType(*p.Type)
		if err != nil {
			return nil, err
		}
		sets, args = append(sets, "type = ?"), append(args, t)
	}
	if p.Color != nil {
		if !hexColor.MatchString(*p.Color) {
			return nil, fmt.Errorf("%w: color must be a hex value like #6366f1", ErrInvalidInput)
		}
		sets, args = append(sets, "color = ?"), append(args, *p.Color)
	}
	if p.Relationship != nil {
		sets, args = append(sets, "relationship = ?"), append(args, strings.TrimSpace(*p.Relationship))
	}
	if len(sets) > 0 {
		args = append(args, id)
		if err := affected(s.r.exec(ctx, `UPDATE people SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)); err != nil {
			return nil, mapErr(err)
		}
	}
	return s.GetPerson(ctx, id)
}

func (s *Store) DeletePerson(ctx context.Context, id string) error {
	if err := taxEditable(ctx, s.r, "people", taxPerson, id); err != nil {
		return err
	}
	return affected(s.r.exec(ctx, `DELETE FROM people WHERE id = ?`, id))
}

// --- relations ---

// RelationTypes lists valid relation types. "related" is symmetric.
var RelationTypes = []string{"pays", "supersedes", "attachment-of", "related"}

// Relation is a typed link between two documents, seen from one side.
type Relation struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	// Direction is "outgoing" when the viewed document is the subject
	// ("this pays that") and "incoming" otherwise ("that pays this").
	Direction string    `json:"direction"`
	Document  *Document `json:"document"`
	CreatedAt time.Time `json:"createdAt"`
}

// CreateRelation links from -> to. Duplicates (including the reverse of a
// symmetric relation) are rejected with ErrConflict.
func (s *Store) CreateRelation(ctx context.Context, fromID, toID, typ string, userID *string) (string, error) {
	if !slices.Contains(RelationTypes, typ) {
		return "", fmt.Errorf("%w: type must be one of %s", ErrInvalidInput, strings.Join(RelationTypes, ", "))
	}
	if fromID == toID {
		return "", fmt.Errorf("%w: a document cannot be related to itself", ErrInvalidInput)
	}
	var n int
	q := `SELECT COUNT(*) FROM document_relations WHERE type = ? AND ((from_id = ? AND to_id = ?)`
	if typ == "related" || typ == "supersedes" {
		q += ` OR (from_id = ? AND to_id = ?)`
	}
	args := []any{typ, fromID, toID}
	if typ == "related" || typ == "supersedes" {
		args = append(args, toID, fromID)
	}
	if err := s.r.queryRow(ctx, q+`)`, args...).Scan(&n); err != nil {
		return "", err
	}
	if n > 0 {
		return "", fmt.Errorf("%w: relation already exists", ErrConflict)
	}
	id := NewID()
	if _, err := s.r.exec(ctx, `INSERT INTO document_relations (id, from_id, to_id, type, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, fromID, toID, typ, userID, s.ts(now())); err != nil {
		return "", mapErr(err)
	}
	return id, nil
}

// ListRelations returns all relations of a document with the other side
// loaded. Trashed counterparts are skipped.
func (s *Store) ListRelations(ctx context.Context, docID string) ([]Relation, error) {
	rows, err := s.r.query(ctx, `SELECT id, from_id, to_id, type, created_at FROM document_relations
		WHERE from_id = ? OR to_id = ? ORDER BY created_at`, docID, docID)
	if err != nil {
		return nil, err
	}
	type raw struct {
		id, from, to, typ string
		ct                nullTime
	}
	var list []raw
	for rows.Next() {
		var x raw
		if err := rows.Scan(&x.id, &x.from, &x.to, &x.typ, &x.ct); err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, x)
	}
	rows.Close()
	others := make([]string, 0, len(list))
	for _, x := range list {
		if x.from == docID {
			others = append(others, x.to)
		} else {
			others = append(others, x.from)
		}
	}
	docs, err := s.GetDocumentsByIDs(ctx, others)
	if err != nil {
		return nil, err
	}
	byID := map[string]*Document{}
	for _, d := range docs {
		byID[d.ID] = d
	}
	out := []Relation{}
	for i, x := range list {
		d := byID[others[i]]
		if d == nil || d.DeletedAt != nil {
			continue
		}
		dir := "outgoing"
		if x.to == docID {
			dir = "incoming"
		}
		if x.typ == "related" {
			dir = "outgoing"
		}
		out = append(out, Relation{ID: x.id, Type: x.typ, Direction: dir, Document: d, CreatedAt: x.ct.Time})
	}
	return out, nil
}

// DeleteRelation removes a relation that involves docID.
func (s *Store) DeleteRelation(ctx context.Context, docID, relID string) error {
	return affected(s.r.exec(ctx, `DELETE FROM document_relations WHERE id = ? AND (from_id = ? OR to_id = ?)`, relID, docID, docID))
}

// RelationPair is a relation as stored (for export).
type RelationPair struct {
	FromID string `json:"fromId"`
	ToID   string `json:"toId"`
	Type   string `json:"type"`
}
