// Package access is Crate's single authorization model: who may see or
// change which documents, spaces and taxonomy items.
//
// # The model
//
// A caller is a Viewer: a user ID, a family role, the spaces the user can use
// (with a per-space role), and any explicit grants. Request handlers, the
// MCP server and the automation engine put a Viewer into the context
// (WithViewer); the store reads it from the context and adds the matching SQL
// conditions to every document and taxonomy query. A context without a
// Viewer is the system itself (ingest, pipeline, janitor) and is
// unrestricted. Handlers never filter lists in Go, so a new endpoint that
// goes through the store is protected by default; the REST layer only adds
// the write checks that need a decision (CanEditSpace, doc edit, reauth).
//
// Family roles (users.family_role):
//
//	owner  the setup user. Full use and all administration (admin pages, sources, settings,
//	       users). Implicit manager of every shared space. Does not see other users' Personal spaces.
//	adult  full use, no administration. Implicit editor of the Household space.
//	teen   sees and edits only what they own, what sits in spaces they were explicitly added to,
//	       and what was explicitly shared with them. Never sees sensitive or secret documents.
//	guest  read-only access to explicitly shared folders, tags or documents. Never sees sensitive
//	       or secret documents, cannot upload or change anything.
//
// The legacy users.role column (admin|member) stays for compatibility: admin
// means owner, member means anyone else.
//
// Spaces: a Personal space per user (private to that user, for every role),
// the Household space (shared by owners and adults) and custom spaces with
// explicit members (viewer, editor or manager). Documents have one space and
// an owner. Taxonomy (folders, tags, kinds, From, entities, fields) has an
// optional space; no space means global.
//
// A document is visible to a viewer when any of these holds:
//
//  1. its space is one the viewer can use (full roles: Household, spaces they are a member of, owners: every shared space, their own Personal space),
//  2. the viewer owns it,
//  3. an unexpired grant covers it (the document, its folder or a parent folder, or one of its tags).
//
// and its sensitivity is allowed: viewers that hide sensitive documents (teen, guest,
// and AI clients that have not opted in) only see "normal" documents. Secret documents
// are additionally excluded from search, similar documents and the graph for everyone
// except their owner (SearchCond). Sensitive and secret
// document content (preview, download, text) also needs a recent re-authentication, enforced by
// the REST layer using Viewer.Fresh.
//
// A document is editable when the viewer owns it, holds the editor or manager role in its space, or has an
// edit grant; guests never edit. Space-scoped taxonomy items follow the same editor rule.
//
// # Performance
//
// The Viewer is loaded once per request (two small queries: space memberships and active grants). The
// conditions are plain predicates on indexed columns (documents.space_id, documents.owner_id,
// documents.sensitivity) with short IN lists, plus correlated EXISTS probes for grants that only run
// for viewers that actually have grants. There is no per-row permission check and no N+1: list,
// search, graph, stats and counts all filter inside the single SQL statement that produces them.
package access

import (
	"context"
	"sort"
	"strings"
	"time"
)

// Role is a user's family role.
type Role string

const (
	RoleOwner Role = "owner"
	RoleAdult Role = "adult"
	RoleTeen  Role = "teen"
	RoleGuest Role = "guest"
)

// Roles lists the valid roles, most to least privileged.
var Roles = []Role{RoleOwner, RoleAdult, RoleTeen, RoleGuest}

// ParseRole accepts the new role names and the legacy admin/member values.
func ParseRole(s string) (Role, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "owner", "admin":
		return RoleOwner, true
	case "adult", "member":
		return RoleAdult, true
	case "teen":
		return RoleTeen, true
	case "guest":
		return RoleGuest, true
	}
	return "", false
}

// Valid reports whether r is a known role.
func (r Role) Valid() bool { _, ok := ParseRole(string(r)); return ok }

// IsAdmin reports whether the role may administer Crate.
func (r Role) IsAdmin() bool { return r == RoleOwner }

// Full reports whether the role has full use of shared spaces.
func (r Role) Full() bool { return r == RoleOwner || r == RoleAdult }

// Legacy maps the role to the legacy users.role value (admin or member).
func (r Role) Legacy() string {
	if r == RoleOwner {
		return "admin"
	}
	return "member"
}

// SpaceRole is a member's role inside a space.
type SpaceRole string

const (
	SpaceViewer  SpaceRole = "viewer"
	SpaceEditor  SpaceRole = "editor"
	SpaceManager SpaceRole = "manager"
)

// ParseSpaceRole validates a space role.
func ParseSpaceRole(s string) (SpaceRole, bool) {
	switch SpaceRole(strings.ToLower(strings.TrimSpace(s))) {
	case SpaceViewer:
		return SpaceViewer, true
	case SpaceEditor:
		return SpaceEditor, true
	case SpaceManager:
		return SpaceManager, true
	}
	return "", false
}

// Rank orders space roles: viewer < editor < manager.
func (r SpaceRole) Rank() int {
	switch r {
	case SpaceManager:
		return 3
	case SpaceEditor:
		return 2
	case SpaceViewer:
		return 1
	}
	return 0
}

// CanEdit reports whether the role may change content in the space.
func (r SpaceRole) CanEdit() bool { return r.Rank() >= SpaceEditor.Rank() }

// CanManage reports whether the role may manage members and settings.
func (r SpaceRole) CanManage() bool { return r == SpaceManager }

// SpaceKind distinguishes the built-in spaces from custom ones.
type SpaceKind string

const (
	KindPersonal  SpaceKind = "personal"
	KindHousehold SpaceKind = "household"
	KindCustom    SpaceKind = "custom"
)

// Sensitivity is a document's confidentiality level.
type Sensitivity string

const (
	Normal    Sensitivity = "normal"
	Sensitive Sensitivity = "sensitive"
	Secret    Sensitivity = "secret"
)

// ParseSensitivity validates a sensitivity level; "" means normal.
func ParseSensitivity(s string) (Sensitivity, bool) {
	switch Sensitivity(strings.ToLower(strings.TrimSpace(s))) {
	case "", Normal:
		return Normal, true
	case Sensitive:
		return Sensitive, true
	case Secret:
		return Secret, true
	}
	return "", false
}

// Protected reports whether the level restricts content and AI access.
func (s Sensitivity) Protected() bool { return s == Sensitive || s == Secret }

// Grant levels.
const (
	LevelView = "view"
	LevelEdit = "edit"
)

// Grant target kinds.
const (
	TargetDocument = "document"
	TargetFolder   = "folder"
	TargetTag      = "tag"
)

// Grant gives a user access to one document, a folder (with all subfolders)
// or a tag. Only unexpired, unrevoked grants are loaded into a Viewer.
type Grant struct {
	Kind     string
	TargetID string
	Level    string
}

// Viewer is the authenticated caller as the store sees it.
type Viewer struct {
	UserID string
	Role   Role
	// Spaces holds the effective role in every space the viewer can use.
	Spaces map[string]SpaceRole
	// PersonalSpaceID is the viewer's own Personal space ("" if none yet).
	PersonalSpaceID string
	// HouseholdSpaceID is the Household space ("" if none).
	HouseholdSpaceID string
	Grants           []Grant
	// HideSensitive hides sensitive and secret documents even from full
	// roles. Set for automations and shared feeds (calendar, Home Assistant).
	// MCP uses AIGate instead, so a token can see documents its user opted into.
	HideSensitive bool
	// AIGate limits an AI client (MCP) to normal documents plus the sensitive
	// and secret documents this user opted into. It does not change the web
	// app, where full roles can still open protected documents.
	AIGate bool
	// AIIncludeSensitive is the user's bulk opt-in. Default false.
	AIIncludeSensitive bool
	// AIDocChoice is an explicit per-document choice: true excludes the
	// document from this user's AI, false includes it. A missing key means
	// the user has not chosen, so the bulk setting applies.
	AIDocChoice map[string]bool
	// Fresh is true when the session re-authenticated recently.
	Fresh bool
	// ExpiresAt bounds a guest's access (zero: no bound).
	ExpiresAt time.Time
	// Source names how the viewer authenticated (session, token, mcp, automation).
	Source string
}

type ctxKey struct{}

// WithViewer returns ctx scoped to v.
func WithViewer(ctx context.Context, v *Viewer) context.Context {
	return context.WithValue(ctx, ctxKey{}, v)
}

// FromContext returns the Viewer in ctx, or nil for system contexts.
func FromContext(ctx context.Context) *Viewer {
	v, _ := ctx.Value(ctxKey{}).(*Viewer)
	return v
}

// Admin reports whether v may administer Crate.
func (v *Viewer) Admin() bool { return v != nil && v.Role.IsAdmin() }

// Full reports whether v has a full-use role.
func (v *Viewer) Full() bool { return v != nil && v.Role.Full() }

// SeesProtected reports whether sensitive/secret documents may be listed for v.
func (v *Viewer) SeesProtected() bool {
	return v != nil && v.Role.Full() && !v.HideSensitive
}

// SpaceRoleOf returns v's role in a space ("" when it has none).
func (v *Viewer) SpaceRoleOf(spaceID string) SpaceRole {
	if v == nil || spaceID == "" {
		return ""
	}
	return v.Spaces[spaceID]
}

// CanUseSpace reports whether v may read the space.
func (v *Viewer) CanUseSpace(spaceID string) bool { return v.SpaceRoleOf(spaceID) != "" }

// CanEditSpace reports whether v may add or change content in the space.
// Guests never can.
func (v *Viewer) CanEditSpace(spaceID string) bool {
	if v == nil {
		return true
	}
	if v.Role == RoleGuest {
		return false
	}
	return v.SpaceRoleOf(spaceID).CanEdit()
}

// CanManageSpace reports whether v may manage the space's members.
func (v *Viewer) CanManageSpace(spaceID string) bool {
	if v == nil {
		return true
	}
	return v.Role != RoleGuest && v.SpaceRoleOf(spaceID).CanManage()
}

// SpaceIDs returns the usable space IDs in a stable order.
func (v *Viewer) SpaceIDs() []string {
	if v == nil {
		return nil
	}
	ids := make([]string, 0, len(v.Spaces))
	for id := range v.Spaces {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// EditableSpaceIDs returns the spaces v may add content to.
func (v *Viewer) EditableSpaceIDs() []string {
	var ids []string
	for _, id := range v.SpaceIDs() {
		if v.CanEditSpace(id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// DefaultSpace is where new content goes when the caller names no space:
// Household for full roles, the Personal space otherwise.
func (v *Viewer) DefaultSpace() string {
	if v == nil {
		return ""
	}
	if v.Role.Full() && v.HouseholdSpaceID != "" {
		return v.HouseholdSpaceID
	}
	if v.PersonalSpaceID != "" {
		return v.PersonalSpaceID
	}
	return v.HouseholdSpaceID
}

type clientKey struct{}

// Client describes where a request came from, for audit records and access receipts.
type Client struct{ IP, UserAgent string }

// WithClient returns ctx carrying the caller's address and user agent.
func WithClient(ctx context.Context, c Client) context.Context {
	return context.WithValue(ctx, clientKey{}, c)
}

// ClientFrom returns the Client in ctx (zero when absent).
func ClientFrom(ctx context.Context) Client {
	c, _ := ctx.Value(clientKey{}).(Client)
	return c
}
