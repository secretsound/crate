package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/access"
)

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// kindDefault returns a Kind's default sensitivity (normal when unset).
func kindDefault(ctx context.Context, r runner, kindID string) access.Sensitivity {
	var s string
	if err := r.queryRow(ctx, `SELECT default_sensitivity FROM document_types WHERE id = ?`, kindID).Scan(&s); err != nil {
		return access.Normal
	}
	lvl, _ := access.ParseSensitivity(s)
	return lvl
}

// defaultAccess fills a new document's space and sensitivity: the caller's
// choice, else the caller's default space, else (for sources that only name
// an owner) Household for full roles and the owner's Personal space for
// teens and guests. A Kind's default sensitivity applies when none is set.
func (s *Store) defaultAccess(ctx context.Context, d *Document) error {
	if d.SpaceID == nil || *d.SpaceID == "" {
		var id string
		switch v := access.FromContext(ctx); {
		case v != nil && v.DefaultSpace() != "":
			id = v.DefaultSpace()
		case d.OwnerID != nil:
			var fr string
			if err := s.r.queryRow(ctx, `SELECT family_role FROM users WHERE id = ?`, *d.OwnerID).Scan(&fr); err == nil {
				if role, _ := access.ParseRole(fr); !role.Full() && role != "" {
					id, _ = s.PersonalSpaceID(ctx, *d.OwnerID)
				}
			}
		}
		if id == "" {
			id = HouseholdSpaceID
		}
		d.SpaceID = &id
	}
	if d.Sensitivity == "" {
		d.Sensitivity = access.Normal
		if d.DocumentTypeID != nil {
			d.Sensitivity = kindDefault(ctx, s.r, *d.DocumentTypeID)
		}
	}
	return nil
}

// ErrForbidden is returned when the caller (a Viewer in the context) may see
// a row but not change it.
var ErrForbidden = errors.New("forbidden")

// Taxonomy kinds for taxVis.
const (
	taxFolder = iota
	taxTag
	taxCorrespondent
	taxKind
	taxPerson
	taxField
)

// taxSel resolves the {DV} marker in a taxonomy select: the document
// visibility predicate that keeps usage counts from leaking hidden documents.
func taxSel(ctx context.Context, sel string) (string, []any) {
	c := access.FromContext(ctx).DocView("d")
	if c.SQL == access.True.SQL {
		return strings.ReplaceAll(sel, "{DV}", ""), nil
	}
	return strings.ReplaceAll(sel, "{DV}", " AND "+c.SQL), c.Args
}

// taxVis is the predicate for "viewer may see this taxonomy row" (alias is
// the table alias). Full roles see global rows and rows in their spaces.
// Restricted roles (teen, guest) see rows in their spaces plus global rows
// that one of their visible documents uses.
func taxVis(ctx context.Context, kind int, alias string) access.Cond {
	v := access.FromContext(ctx)
	if v == nil {
		return access.True
	}
	scoped := v.SpaceScoped(alias)
	if !v.Restricted() {
		return scoped
	}
	dv := v.DocView("d")
	var used string
	switch kind {
	case taxFolder:
		used = `EXISTS (SELECT 1 FROM documents d JOIN folders uc ON uc.id = d.folder_id WHERE uc.id_path LIKE ` + alias + `.id_path || '%' AND d.deleted_at IS NULL AND ` + dv.SQL + `)`
	case taxTag:
		used = `EXISTS (SELECT 1 FROM document_tags udt JOIN documents d ON d.id = udt.document_id WHERE udt.tag_id = ` + alias + `.id AND d.deleted_at IS NULL AND ` + dv.SQL + `)`
	case taxCorrespondent:
		used = `EXISTS (SELECT 1 FROM documents d WHERE (d.correspondent_id = ` + alias + `.id OR d.to_correspondent_id = ` + alias + `.id) AND d.deleted_at IS NULL AND ` + dv.SQL + `)`
	case taxKind:
		used = `EXISTS (SELECT 1 FROM documents d WHERE d.document_type_id = ` + alias + `.id AND d.deleted_at IS NULL AND ` + dv.SQL + `)`
	case taxPerson:
		used = `EXISTS (SELECT 1 FROM documents d WHERE d.deleted_at IS NULL AND ` + dv.SQL + ` AND (d.to_entity_id = ` + alias + `.id OR EXISTS (SELECT 1 FROM document_people udp WHERE udp.document_id = d.id AND udp.person_id = ` + alias + `.id)))`
	case taxField:
		used = `EXISTS (SELECT 1 FROM document_field_values ufv JOIN documents d ON d.id = ufv.document_id WHERE ufv.field_id = ` + alias + `.id AND d.deleted_at IS NULL AND ` + dv.SQL + `)`
	}
	global := access.Cond{SQL: "(" + alias + ".space_id IS NULL AND " + used + ")", Args: dv.Args}
	return access.OrCond(scoped, global)
}

// taxQuery appends the visibility predicate (and an optional extra
// condition) to a select that already contains {DV} markers.
func taxQuery(ctx context.Context, sel string, kind int, alias, extra string, extraArgs ...any) (string, []any) {
	q, args := taxSel(ctx, sel)
	vis := taxVis(ctx, kind, alias)
	q += " WHERE " + vis.SQL
	args = append(args, vis.Args...)
	if extra != "" {
		q += " AND (" + extra + ")"
		args = append(args, extraArgs...)
	}
	return q, args
}

// taxEditable fails with ErrNotFound/ErrForbidden unless the caller may change the row.
func taxEditable(ctx context.Context, r runner, table string, kind int, id string) error {
	v := access.FromContext(ctx)
	if v == nil {
		return nil
	}
	vis := taxVis(ctx, kind, "t")
	var n int
	if err := r.queryRow(ctx, `SELECT COUNT(*) FROM `+table+` t WHERE t.id = ? AND `+vis.SQL, append([]any{id}, vis.Args...)...).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	ed := v.TaxEdit("t")
	if err := r.queryRow(ctx, `SELECT COUNT(*) FROM `+table+` t WHERE t.id = ? AND `+ed.SQL, append([]any{id}, ed.Args...)...).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrForbidden
	}
	return nil
}

// scopeNew puts a taxonomy row just created by a restricted viewer into
// their Personal space so it stays visible to them (and only them).
func scopeNew(ctx context.Context, r runner, table, id string) {
	v := access.FromContext(ctx)
	if v == nil || v.Role.Full() || v.PersonalSpaceID == "" {
		return
	}
	_, _ = r.exec(ctx, `UPDATE `+table+` SET space_id = ? WHERE id = ?`, v.PersonalSpaceID, id)
}

// SetTaxonomySpace moves a taxonomy row (folders, tags, correspondents,
// document_types, people, field_definitions) into a space, or makes it
// global with a nil spaceID. The caller has checked permission to use the space.
func (s *Store) SetTaxonomySpace(ctx context.Context, table, id string, spaceID *string) error {
	switch table {
	case "folders", "tags", Correspondents, DocumentTypes, "people", "field_definitions":
	default:
		return fmt.Errorf("%w: unknown table", ErrInvalidInput)
	}
	return affected(s.r.exec(ctx, `UPDATE `+table+` SET space_id = ? WHERE id = ?`, spaceID, id))
}

// CanEditDocument reports whether the caller (the viewer in ctx) may change
// the document. System contexts always can. One indexed probe.
func (s *Store) CanEditDocument(ctx context.Context, id string) (bool, error) {
	edit := access.FromContext(ctx).DocEdit("d")
	var n int
	err := s.r.queryRow(ctx, `SELECT COUNT(*) FROM documents d WHERE d.id = ? AND `+edit.SQL, append([]any{id}, edit.Args...)...).Scan(&n)
	return n > 0, err
}

// DocumentSensitivity returns a document's level without any viewer check
// (used to redact notifications). Unknown documents are normal.
func (s *Store) DocumentSensitivity(ctx context.Context, id string) access.Sensitivity {
	var v string
	if err := s.r.queryRow(ctx, `SELECT sensitivity FROM documents WHERE id = ?`, id).Scan(&v); err != nil {
		return access.Normal
	}
	l, _ := access.ParseSensitivity(v)
	return l
}

// GuestInviter returns who invited a guest ("" when unknown).
func (s *Store) GuestInviter(ctx context.Context, guestID string) string {
	var by *string
	_ = s.r.queryRow(ctx, `SELECT created_by FROM guest_access WHERE user_id = ?`, guestID).Scan(&by)
	return deref(by)
}

// UserCanSeeDocument reports whether a user (not the caller) may see a
// document; used to decide who gets notified about it. Deleted or missing
// documents count as visible so existing notification flows are unchanged.
func (s *Store) UserCanSeeDocument(ctx context.Context, u *User, docID string) bool {
	v, err := s.LoadViewer(ctx, u)
	if err != nil {
		return false
	}
	cond := v.DocView("d")
	var n, total int
	if err := s.r.queryRow(ctx, `SELECT COUNT(*) FROM documents d WHERE d.id = ?`, docID).Scan(&total); err != nil || total == 0 {
		return true
	}
	if err := s.r.queryRow(ctx, `SELECT COUNT(*) FROM documents d WHERE d.id = ? AND `+cond.SQL, append([]any{docID}, cond.Args...)...).Scan(&n); err != nil {
		return false
	}
	return n > 0
}

// Ingest sources that carry their own owner and space.
var sourceTables = map[string]bool{"email_accounts": true, "cloud_sources": true, "file_requests": true, "folder_sources": true}

// SourceAccess returns the owner and space configured on an email account,
// cloud source or upload link.
func (s *Store) SourceAccess(ctx context.Context, table, id string) (owner, space *string) {
	if !sourceTables[table] {
		return nil, nil
	}
	_ = s.r.queryRow(ctx, `SELECT owner_id, space_id FROM `+table+` WHERE id = ?`, id).Scan(&owner, &space)
	return owner, space
}

// SetSourceAccess changes the owner and/or space of an ingest source.
// A nil value with the matching set flag clears it (space) or is rejected (owner).
func (s *Store) SetSourceAccess(ctx context.Context, table, id string, owner *string, setOwner bool, space *string, setSpace bool) error {
	if !sourceTables[table] {
		return fmt.Errorf("%w: unknown source", ErrInvalidInput)
	}
	if setOwner {
		if owner == nil || *owner == "" {
			return fmt.Errorf("%w: owner is required", ErrInvalidInput)
		}
		if _, err := s.r.exec(ctx, `UPDATE `+table+` SET owner_id = ? WHERE id = ?`, *owner, id); err != nil {
			return mapErr(err)
		}
	}
	if setSpace {
		if space != nil && *space == "" {
			space = nil
		}
		if _, err := s.r.exec(ctx, `UPDATE `+table+` SET space_id = ? WHERE id = ?`, space, id); err != nil {
			return mapErr(err)
		}
	}
	return nil
}

// TaxonomyEditable checks that the caller may change a taxonomy row
// (folders, tags, correspondents, document_types, people, field_definitions).
func (s *Store) TaxonomyEditable(ctx context.Context, table, id string) error {
	kinds := map[string]int{"folders": taxFolder, "tags": taxTag, Correspondents: taxCorrespondent, DocumentTypes: taxKind, "people": taxPerson, "field_definitions": taxField}
	k, ok := kinds[table]
	if !ok {
		return fmt.Errorf("%w: unknown table", ErrInvalidInput)
	}
	return taxEditable(ctx, s.r, table, k, id)
}

// RecentAudit reports whether the same action on the same entity by the same
// user was recorded within the window (used to collapse repeated views).
func (s *Store) RecentAudit(ctx context.Context, userID *string, action, docID string, window time.Duration) bool {
	if userID == nil {
		return false
	}
	var n int
	err := s.r.queryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE doc_id = ? AND user_id = ? AND action = ? AND created_at > ?`,
		docID, *userID, action, s.ts(now().Add(-window))).Scan(&n)
	return err == nil && n > 0
}
