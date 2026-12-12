package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/access"
)

// ChecklistRule links existing documents to a checklist item. Every set
// field must match; inside a field "a|b" means a or b. Names compare without
// regard to case.
//
//	Kind    the document's Kind name
//	Tag     one of the document's tag names
//	Entity  one of the document's entity names, or "$assigned" for the
//	        entity the checklist is assigned to
//	Field   a custom field key that has a value; "key=value" also compares it
//	Text    a word in the title or file name
type ChecklistRule struct {
	Kind   string `json:"kind,omitempty"`
	Tag    string `json:"tag,omitempty"`
	Entity string `json:"entity,omitempty"`
	Field  string `json:"field,omitempty"`
	Text   string `json:"text,omitempty"`
}

// Empty reports whether the rule has no criteria (it never matches).
func (r ChecklistRule) Empty() bool {
	return r.Kind == "" && r.Tag == "" && r.Entity == "" && r.Field == "" && r.Text == ""
}

// Checklist is a life-event checklist.
type Checklist struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	TemplateID  string    `json:"templateId"`
	Description string    `json:"description"`
	EntityID    *string   `json:"entityId"`
	Entity      string    `json:"entity"`
	DueDate     *string   `json:"dueDate"`
	OwnerID     *string   `json:"ownerId"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// ChecklistItem is one step of a checklist.
type ChecklistItem struct {
	ID          string        `json:"id"`
	ChecklistID string        `json:"checklistId"`
	Position    int           `json:"position"`
	Title       string        `json:"title"`
	Description string        `json:"description"`
	Rule        ChecklistRule `json:"rule"`
	Done        bool          `json:"done"`
	DoneAt      *time.Time    `json:"doneAt"`
	DueDate     *string       `json:"dueDate"`
}

// ItemDocument is a document attached to a checklist item.
type ItemDocument struct {
	ItemID     string
	DocumentID string
	Title      string
}

const checklistCols = `c.id, c.name, c.template_id, c.description, c.person_id, COALESCE(p.name, ''), c.due_date, c.owner_id, c.created_at, c.updated_at`
const checklistFrom = ` FROM checklists c LEFT JOIN people p ON p.id = c.person_id`

func scanChecklist(row scanner) (*Checklist, error) {
	var (
		c              Checklist
		created, saved nullTime
	)
	if err := row.Scan(&c.ID, &c.Name, &c.TemplateID, &c.Description, &c.EntityID, &c.Entity, &c.DueDate, &c.OwnerID, &created, &saved); err != nil {
		return nil, mapErr(err)
	}
	c.CreatedAt, c.UpdatedAt = created.Time, saved.Time
	return &c, nil
}

// ChecklistInput creates or updates a checklist.
type ChecklistInput struct {
	Name        string
	TemplateID  string
	Description string
	EntityID    *string
	DueDate     *string
	OwnerID     *string
}

// ChecklistItemInput creates an item.
type ChecklistItemInput struct {
	Title       string
	Description string
	Rule        ChecklistRule
	DueDate     *string
}

// CreateChecklist stores a checklist with its items in one transaction.
func (s *Store) CreateChecklist(ctx context.Context, in ChecklistInput, items []ChecklistItemInput) (*Checklist, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, invalid("name is required")
	}
	id := NewID()
	t := s.ts(now())
	err := s.tx(ctx, func(r runner) error {
		if _, err := r.exec(ctx, `INSERT INTO checklists (id, name, template_id, description, person_id, due_date, owner_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, name, in.TemplateID, in.Description, in.EntityID, in.DueDate, in.OwnerID, t, t); err != nil {
			return mapErr(err)
		}
		for i, it := range items {
			if err := insertChecklistItem(ctx, r, id, i, it); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetChecklist(ctx, id)
}

func insertChecklistItem(ctx context.Context, r runner, checklistID string, pos int, it ChecklistItemInput) error {
	title := strings.TrimSpace(it.Title)
	if title == "" {
		return invalid("item title is required")
	}
	rule, _ := json.Marshal(it.Rule)
	_, err := r.exec(ctx, `INSERT INTO checklist_items (id, checklist_id, position, title, description, rule, done, due_date)
		VALUES (?, ?, ?, ?, ?, ?, FALSE, ?)`, NewID(), checklistID, pos, title, it.Description, string(rule), it.DueDate)
	return mapErr(err)
}

func invalid(msg string) error { return &invalidErr{msg} }

type invalidErr struct{ msg string }

func (e *invalidErr) Error() string { return ErrInvalidInput.Error() + ": " + e.msg }
func (e *invalidErr) Unwrap() error { return ErrInvalidInput }

// GetChecklist returns one checklist.
func (s *Store) GetChecklist(ctx context.Context, id string) (*Checklist, error) {
	return scanChecklist(s.r.queryRow(ctx, `SELECT `+checklistCols+checklistFrom+` WHERE c.id = ?`, id))
}

// ListChecklists returns all checklists, newest first.
func (s *Store) ListChecklists(ctx context.Context) ([]*Checklist, error) {
	rows, err := s.r.query(ctx, `SELECT `+checklistCols+checklistFrom+` ORDER BY c.created_at DESC, c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Checklist{}
	for rows.Next() {
		c, err := scanChecklist(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ChecklistPatch updates a checklist; unset fields stay.
type ChecklistPatch struct {
	Name        Optional[string]
	Description Optional[string]
	EntityID    Optional[string]
	DueDate     Optional[string]
}

// UpdateChecklist applies a patch.
func (s *Store) UpdateChecklist(ctx context.Context, id string, p ChecklistPatch) error {
	sets, args := []string{"updated_at = ?"}, []any{s.ts(now())}
	if p.Name.Set {
		if p.Name.Value == nil || strings.TrimSpace(*p.Name.Value) == "" {
			return invalid("name is required")
		}
		sets, args = append(sets, "name = ?"), append(args, strings.TrimSpace(*p.Name.Value))
	}
	if p.Description.Set {
		d := ""
		if p.Description.Value != nil {
			d = *p.Description.Value
		}
		sets, args = append(sets, "description = ?"), append(args, d)
	}
	if p.EntityID.Set {
		sets, args = append(sets, "person_id = ?"), append(args, p.EntityID.Value)
	}
	if p.DueDate.Set {
		sets, args = append(sets, "due_date = ?"), append(args, p.DueDate.Value)
	}
	return affected(s.r.exec(ctx, `UPDATE checklists SET `+strings.Join(sets, ", ")+` WHERE id = ?`, append(args, id)...))
}

// DeleteChecklist removes a checklist with its items.
func (s *Store) DeleteChecklist(ctx context.Context, id string) error {
	return affected(s.r.exec(ctx, `DELETE FROM checklists WHERE id = ?`, id))
}

// ListChecklistItems returns the items of a checklist in order.
func (s *Store) ListChecklistItems(ctx context.Context, checklistID string) ([]*ChecklistItem, error) {
	rows, err := s.r.query(ctx, `SELECT id, checklist_id, position, title, description, rule, done, done_at, due_date
		FROM checklist_items WHERE checklist_id = ? ORDER BY position, id`, checklistID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*ChecklistItem{}
	for rows.Next() {
		var (
			it   ChecklistItem
			rule string
			done nullTime
		)
		if err := rows.Scan(&it.ID, &it.ChecklistID, &it.Position, &it.Title, &it.Description, &rule, &it.Done, &done, &it.DueDate); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(rule), &it.Rule)
		it.DoneAt = done.ptr()
		out = append(out, &it)
	}
	return out, rows.Err()
}

// GetChecklistItem returns one item of a checklist.
func (s *Store) GetChecklistItem(ctx context.Context, checklistID, itemID string) (*ChecklistItem, error) {
	items, err := s.ListChecklistItems(ctx, checklistID)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.ID == itemID {
			return it, nil
		}
	}
	return nil, ErrNotFound
}

// AddChecklistItem appends an item.
func (s *Store) AddChecklistItem(ctx context.Context, checklistID string, in ChecklistItemInput) (*ChecklistItem, error) {
	if _, err := s.GetChecklist(ctx, checklistID); err != nil {
		return nil, err
	}
	var pos int
	if err := s.r.queryRow(ctx, `SELECT COALESCE(MAX(position) + 1, 0) FROM checklist_items WHERE checklist_id = ?`, checklistID).Scan(&pos); err != nil {
		return nil, mapErr(err)
	}
	id := NewID()
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, invalid("item title is required")
	}
	rule, _ := json.Marshal(in.Rule)
	if _, err := s.r.exec(ctx, `INSERT INTO checklist_items (id, checklist_id, position, title, description, rule, done, due_date)
		VALUES (?, ?, ?, ?, ?, ?, FALSE, ?)`, id, checklistID, pos, title, in.Description, string(rule), in.DueDate); err != nil {
		return nil, mapErr(err)
	}
	if err := s.touchChecklist(ctx, checklistID); err != nil {
		return nil, err
	}
	return s.GetChecklistItem(ctx, checklistID, id)
}

// ChecklistItemPatch updates an item; unset fields stay.
type ChecklistItemPatch struct {
	Title       Optional[string]
	Description Optional[string]
	Done        Optional[bool]
	DueDate     Optional[string]
	Rule        Optional[ChecklistRule]
}

// UpdateChecklistItem applies a patch.
func (s *Store) UpdateChecklistItem(ctx context.Context, checklistID, itemID string, p ChecklistItemPatch) error {
	var sets []string
	var args []any
	if p.Title.Set {
		if p.Title.Value == nil || strings.TrimSpace(*p.Title.Value) == "" {
			return invalid("item title is required")
		}
		sets, args = append(sets, "title = ?"), append(args, strings.TrimSpace(*p.Title.Value))
	}
	if p.Description.Set {
		d := ""
		if p.Description.Value != nil {
			d = *p.Description.Value
		}
		sets, args = append(sets, "description = ?"), append(args, d)
	}
	if p.Done.Set {
		done := p.Done.Value != nil && *p.Done.Value
		sets, args = append(sets, "done = ?"), append(args, done)
		if done {
			sets, args = append(sets, "done_at = ?"), append(args, s.ts(now()))
		} else {
			sets = append(sets, "done_at = NULL")
		}
	}
	if p.DueDate.Set {
		sets, args = append(sets, "due_date = ?"), append(args, p.DueDate.Value)
	}
	if p.Rule.Set {
		var rule ChecklistRule
		if p.Rule.Value != nil {
			rule = *p.Rule.Value
		}
		raw, _ := json.Marshal(rule)
		sets, args = append(sets, "rule = ?"), append(args, string(raw))
	}
	if len(sets) == 0 {
		_, err := s.GetChecklistItem(ctx, checklistID, itemID)
		return err
	}
	if err := affected(s.r.exec(ctx, `UPDATE checklist_items SET `+strings.Join(sets, ", ")+` WHERE id = ? AND checklist_id = ?`,
		append(args, itemID, checklistID)...)); err != nil {
		return err
	}
	return s.touchChecklist(ctx, checklistID)
}

// DeleteChecklistItem removes an item.
func (s *Store) DeleteChecklistItem(ctx context.Context, checklistID, itemID string) error {
	if err := affected(s.r.exec(ctx, `DELETE FROM checklist_items WHERE id = ? AND checklist_id = ?`, itemID, checklistID)); err != nil {
		return err
	}
	return s.touchChecklist(ctx, checklistID)
}

func (s *Store) touchChecklist(ctx context.Context, id string) error {
	_, err := s.r.exec(ctx, `UPDATE checklists SET updated_at = ? WHERE id = ?`, s.ts(now()), id)
	return mapErr(err)
}

// AttachChecklistDocument links a document to an item (idempotent).
func (s *Store) AttachChecklistDocument(ctx context.Context, checklistID, itemID, docID string) error {
	if _, err := s.GetChecklistItem(ctx, checklistID, itemID); err != nil {
		return err
	}
	if _, err := s.r.exec(ctx, `INSERT INTO checklist_item_documents (item_id, document_id)
		SELECT ?, ? WHERE NOT EXISTS (SELECT 1 FROM checklist_item_documents WHERE item_id = ? AND document_id = ?)`, itemID, docID, itemID, docID); err != nil {
		return mapErr(err)
	}
	return s.touchChecklist(ctx, checklistID)
}

// DetachChecklistDocument removes the link.
func (s *Store) DetachChecklistDocument(ctx context.Context, checklistID, itemID, docID string) error {
	if _, err := s.GetChecklistItem(ctx, checklistID, itemID); err != nil {
		return err
	}
	if err := affected(s.r.exec(ctx, `DELETE FROM checklist_item_documents WHERE item_id = ? AND document_id = ?`, itemID, docID)); err != nil {
		return err
	}
	return s.touchChecklist(ctx, checklistID)
}

// ChecklistAttachments lists the visible, live documents attached to items
// of the given checklist.
func (s *Store) ChecklistAttachments(ctx context.Context, checklistID string) ([]ItemDocument, error) {
	vis := access.FromContext(ctx).DocView("d")
	rows, err := s.r.query(ctx, `SELECT cd.item_id, d.id, d.title FROM checklist_item_documents cd
		JOIN checklist_items i ON i.id = cd.item_id JOIN documents d ON d.id = cd.document_id
		WHERE i.checklist_id = ? AND d.deleted_at IS NULL AND `+vis.SQL+` ORDER BY d.title, d.id`, append([]any{checklistID}, vis.Args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ItemDocument
	for rows.Next() {
		var a ItemDocument
		if err := rows.Scan(&a.ItemID, &a.DocumentID, &a.Title); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DocFacts is what a checklist rule can look at on one document.
type DocFacts struct {
	ID        string
	Title     string
	Filename  string
	Kind      string
	Tags      []string
	Entities  []string
	EntityIDs []string
	// Fields maps lower-case field keys to a text form of the value
	// (empty values are left out).
	Fields map[string]string
}

// ChecklistFacts loads the facts of every live, ready document the caller
// can see, for rule matching.
func (s *Store) ChecklistFacts(ctx context.Context) ([]*DocFacts, error) {
	vis := access.FromContext(ctx).DocView("d")
	base := ` FROM documents d WHERE d.deleted_at IS NULL AND d.status = 'ready' AND ` + vis.SQL
	byID := map[string]*DocFacts{}
	var order []*DocFacts

	rows, err := s.r.query(ctx, `SELECT d.id, d.title, d.original_filename, COALESCE((SELECT k.name FROM document_types k WHERE k.id = d.document_type_id), '')`+base+` ORDER BY d.id`, vis.Args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		f := &DocFacts{Fields: map[string]string{}}
		if err := rows.Scan(&f.ID, &f.Title, &f.Filename, &f.Kind); err != nil {
			rows.Close()
			return nil, err
		}
		byID[f.ID] = f
		order = append(order, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(order) == 0 {
		return order, nil
	}

	each := func(q string, fn func(row scanner) error) error {
		rows, err := s.r.query(ctx, q, vis.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := fn(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	if err := each(`SELECT dt.document_id, t.name FROM document_tags dt JOIN tags t ON t.id = dt.tag_id WHERE dt.document_id IN (SELECT d.id`+base+`)`, func(r scanner) error {
		var id, name string
		if err := r.Scan(&id, &name); err != nil {
			return err
		}
		if f := byID[id]; f != nil {
			f.Tags = append(f.Tags, name)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := each(`SELECT dp.document_id, p.id, p.name FROM document_people dp JOIN people p ON p.id = dp.person_id WHERE dp.document_id IN (SELECT d.id`+base+`)`, func(r scanner) error {
		var id, pid, name string
		if err := r.Scan(&id, &pid, &name); err != nil {
			return err
		}
		if f := byID[id]; f != nil {
			f.EntityIDs = append(f.EntityIDs, pid)
			f.Entities = append(f.Entities, name)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := each(`SELECT v.document_id, f.key, COALESCE(v.value_text, CAST(v.value_number AS TEXT), v.value_date, v.value_json, '')
		FROM document_field_values v JOIN field_definitions f ON f.id = v.field_id
		WHERE v.document_id IN (SELECT d.id`+base+`)`, func(r scanner) error {
		var id, key, val string
		if err := r.Scan(&id, &key, &val); err != nil {
			return err
		}
		if f := byID[id]; f != nil && strings.TrimSpace(val) != "" {
			f.Fields[strings.ToLower(key)] = val
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return order, nil
}

// VisibleDocumentIDs returns which of ids the caller may see (live or not).
func (s *Store) VisibleDocumentIDs(ctx context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	vis := access.FromContext(ctx).DocView("d")
	for start := 0; start < len(ids); start += 200 {
		end := min(start+200, len(ids))
		chunk := ids[start:end]
		ph := strings.TrimSuffix(strings.Repeat("?, ", len(chunk)), ", ")
		args := make([]any, 0, len(chunk)+len(vis.Args))
		for _, id := range chunk {
			args = append(args, id)
		}
		args = append(args, vis.Args...)
		rows, err := s.r.query(ctx, `SELECT d.id FROM documents d WHERE d.id IN (`+ph+`) AND `+vis.SQL, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			out[id] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}
