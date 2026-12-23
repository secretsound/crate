package access

import (
	"strings"
	"time"
)

// Cond is a SQL predicate with positional "?" arguments.
type Cond struct {
	SQL  string
	Args []any
}

// True is a predicate that matches everything (system access).
var True = Cond{SQL: "1=1"}

// False matches nothing.
var False = Cond{SQL: "1=0"}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

func anyOf(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func or(parts []Cond) Cond {
	if len(parts) == 0 {
		return False
	}
	var sb []string
	var args []any
	for _, p := range parts {
		sb = append(sb, p.SQL)
		args = append(args, p.Args...)
	}
	return Cond{SQL: "(" + strings.Join(sb, " OR ") + ")", Args: args}
}

func and(a, b Cond) Cond {
	return Cond{SQL: "(" + a.SQL + " AND " + b.SQL + ")", Args: append(append([]any{}, a.Args...), b.Args...)}
}

func (v *Viewer) expired() bool {
	return !v.ExpiresAt.IsZero() && time.Now().After(v.ExpiresAt)
}

// grantConds builds one predicate per grant kind at the given minimum
// level. alias is the documents table alias.
func (v *Viewer) grantConds(alias string, editOnly bool) []Cond {
	var docs, folders, tags []string
	for _, g := range v.Grants {
		if editOnly && g.Level != LevelEdit {
			continue
		}
		switch g.Kind {
		case TargetDocument:
			docs = append(docs, g.TargetID)
		case TargetFolder:
			folders = append(folders, g.TargetID)
		case TargetTag:
			tags = append(tags, g.TargetID)
		}
	}
	var out []Cond
	if len(docs) > 0 {
		out = append(out, Cond{SQL: alias + ".id IN (" + placeholders(len(docs)) + ")", Args: anyOf(docs)})
	}
	if len(folders) > 0 {
		out = append(out, Cond{
			SQL: alias + `.folder_id IN (SELECT c.id FROM folders c JOIN folders gf ON c.id_path LIKE gf.id_path || '%' WHERE gf.id IN (` +
				placeholders(len(folders)) + `))`,
			Args: anyOf(folders),
		})
	}
	if len(tags) > 0 {
		out = append(out, Cond{
			SQL: `EXISTS (SELECT 1 FROM document_tags gdt WHERE gdt.document_id = ` + alias + `.id AND gdt.tag_id IN (` +
				placeholders(len(tags)) + `))`,
			Args: anyOf(tags),
		})
	}
	return out
}

// sensitivityCond hides sensitive and secret documents from viewers that may not see them.
func (v *Viewer) sensitivityCond(alias string) Cond {
	if v != nil && v.AIGate {
		return v.aiGateCond(alias)
	}
	if v.SeesProtected() {
		return True
	}
	return Cond{SQL: alias + ".sensitivity = 'normal'"}
}

// aiGateCond is the MCP filter: the token user's visibility, minus documents
// marked Exclude from AI. Secret documents stay owner-only, matching search.
func (v *Viewer) aiGateCond(alias string) Cond {
	included := Cond{SQL: alias + ".exclude_from_ai = FALSE"}
	if v == nil || !v.SeesProtected() {
		return and(included, Cond{SQL: alias + ".sensitivity = 'normal'"})
	}
	secret := Cond{
		SQL:  "(" + alias + ".sensitivity <> 'secret' OR " + alias + ".owner_id = ?)",
		Args: []any{v.UserID},
	}
	return and(included, secret)
}

// AICorpus is the document filter for one user's own AI retrieval.
// Documents that are not excluded, limited to what the viewer may search.
// A nil viewer, a teen, a guest, or a hidden feed only gets normal documents,
// which is how shared feeds stay clear of sensitive text.
func AICorpus(v *Viewer, alias string) Cond {
	included := Cond{SQL: alias + ".exclude_from_ai = FALSE"}
	if v == nil || !v.SeesProtected() {
		return and(included, Cond{SQL: alias + ".sensitivity = 'normal'"})
	}
	return included
}

// DocView is the predicate for "viewer may see this document". alias is the
// documents table alias (e.g. "d"). A nil viewer (system) sees everything.
func (v *Viewer) DocView(alias string) Cond {
	if v == nil {
		return True
	}
	if v.expired() {
		return False
	}
	var parts []Cond
	if v.Role != RoleGuest {
		if ids := v.SpaceIDs(); len(ids) > 0 {
			parts = append(parts, Cond{SQL: alias + ".space_id IN (" + placeholders(len(ids)) + ")", Args: anyOf(ids)})
		}
		if v.UserID != "" {
			parts = append(parts, Cond{SQL: alias + ".owner_id = ?", Args: []any{v.UserID}})
		}
	}
	parts = append(parts, v.grantConds(alias, false)...)
	if len(parts) == 0 {
		return False
	}
	return and(or(parts), v.sensitivityCond(alias))
}

// DocEdit is the predicate for "viewer may change this document".
func (v *Viewer) DocEdit(alias string) Cond {
	if v == nil {
		return True
	}
	if v.Role == RoleGuest || v.expired() {
		return False
	}
	var parts []Cond
	if ids := v.EditableSpaceIDs(); len(ids) > 0 {
		parts = append(parts, Cond{SQL: alias + ".space_id IN (" + placeholders(len(ids)) + ")", Args: anyOf(ids)})
	}
	if v.UserID != "" {
		parts = append(parts, Cond{SQL: alias + ".owner_id = ?", Args: []any{v.UserID}})
	}
	parts = append(parts, v.grantConds(alias, true)...)
	if len(parts) == 0 {
		return False
	}
	return and(v.DocView(alias), or(parts))
}

// DocSearch is DocView plus the secret rule: secret documents appear in
// search, similar documents, the graph and AI retrieval only for their owner.
func (v *Viewer) DocSearch(alias string) Cond {
	if v == nil {
		return True
	}
	return and(v.DocView(alias), Cond{
		SQL:  "(" + alias + ".sensitivity <> 'secret' OR " + alias + ".owner_id = ?)",
		Args: []any{v.UserID},
	})
}

// SpaceScoped is the predicate for taxonomy rows with a nullable space_id:
// global rows plus rows in spaces the viewer can use. Restricted viewers
// (teen, guest) get only the space-scoped rows here; the store adds
// "used by a visible document" for their global rows.
func (v *Viewer) SpaceScoped(alias string) Cond {
	if v == nil {
		return True
	}
	ids := v.SpaceIDs()
	in := Cond{}
	if len(ids) > 0 {
		in = Cond{SQL: alias + ".space_id IN (" + placeholders(len(ids)) + ")", Args: anyOf(ids)}
	}
	if v.Role.Full() {
		if in.SQL == "" {
			return Cond{SQL: alias + ".space_id IS NULL"}
		}
		return Cond{SQL: "(" + alias + ".space_id IS NULL OR " + in.SQL + ")", Args: in.Args}
	}
	if in.SQL == "" {
		return False
	}
	return in
}

// Restricted reports whether global taxonomy must be limited to what the viewer's documents use.
func (v *Viewer) Restricted() bool { return v != nil && !v.Role.Full() }

// TaxEdit is the predicate for "viewer may change this taxonomy row": rows
// in spaces the viewer can edit, plus global rows for full roles.
func (v *Viewer) TaxEdit(alias string) Cond {
	if v == nil {
		return True
	}
	if v.Role == RoleGuest || v.expired() {
		return False
	}
	var parts []Cond
	if v.Role.Full() {
		parts = append(parts, Cond{SQL: alias + ".space_id IS NULL"})
	}
	if ids := v.EditableSpaceIDs(); len(ids) > 0 {
		parts = append(parts, Cond{SQL: alias + ".space_id IN (" + placeholders(len(ids)) + ")", Args: anyOf(ids)})
	}
	return or(parts)
}

// OrCond combines predicates with OR (exported for the store).
func OrCond(parts ...Cond) Cond { return or(parts) }
