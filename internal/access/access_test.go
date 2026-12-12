package access

import (
	"strings"
	"testing"
	"time"
)

func TestRoles(t *testing.T) {
	for in, want := range map[string]Role{"owner": RoleOwner, "adult": RoleAdult, "teen": RoleTeen, "guest": RoleGuest} {
		got, ok := ParseRole(in)
		if !ok || got != want {
			t.Errorf("ParseRole(%q) = %q, %v", in, got, ok)
		}
	}
	if _, ok := ParseRole("root"); ok {
		t.Error("unknown role accepted")
	}
	if !RoleOwner.IsAdmin() || RoleAdult.IsAdmin() {
		t.Error("only owner is admin")
	}
	if !RoleAdult.Full() || RoleTeen.Full() || RoleGuest.Full() {
		t.Error("only owner and adult have full use")
	}
	if RoleOwner.Legacy() != "admin" || RoleTeen.Legacy() != "member" {
		t.Error("legacy admin flag mapping")
	}
}

func TestSensitivity(t *testing.T) {
	if Normal.Protected() || !Sensitive.Protected() || !Secret.Protected() {
		t.Error("only sensitive and secret are protected")
	}
	if _, ok := ParseSensitivity("top"); ok {
		t.Error("unknown level accepted")
	}
}

func TestSpaceRoles(t *testing.T) {
	if SpaceViewer.CanEdit() || !SpaceEditor.CanEdit() || !SpaceManager.CanEdit() {
		t.Error("editor and manager may edit")
	}
	if SpaceEditor.CanManage() || !SpaceManager.CanManage() {
		t.Error("only manager manages")
	}
}

func viewer(role Role) *Viewer {
	return &Viewer{
		UserID: "u1", Role: role, PersonalSpaceID: "p1", HouseholdSpaceID: "h1",
		Spaces: map[string]SpaceRole{"p1": SpaceManager, "h1": SpaceEditor, "b1": SpaceViewer},
	}
}

func TestSystemViewerSeesEverything(t *testing.T) {
	var v *Viewer
	for name, c := range map[string]Cond{"view": v.DocView("d"), "edit": v.DocEdit("d"), "search": v.DocSearch("d"), "tax": v.SpaceScoped("t")} {
		if c.SQL != True.SQL {
			t.Errorf("%s: nil viewer must be unrestricted, got %q", name, c.SQL)
		}
	}
}

func TestDocViewScopesToSpacesAndOwner(t *testing.T) {
	c := viewer(RoleAdult).DocView("d")
	for _, want := range []string{"d.space_id IN (?, ?, ?)", "d.owner_id = ?"} {
		if !strings.Contains(c.SQL, want) {
			t.Errorf("DocView SQL %q lacks %q", c.SQL, want)
		}
	}
	if len(c.Args) != 4 {
		t.Errorf("args = %v, want three spaces and the owner", c.Args)
	}
	// Index-friendly: plain column comparisons, no functions on the columns.
	if strings.Contains(strings.ToLower(c.SQL), "lower(") || strings.Contains(c.SQL, "||") {
		t.Errorf("predicate must stay sargable: %q", c.SQL)
	}
}

func TestTeenNeverSeesProtected(t *testing.T) {
	c := viewer(RoleTeen).DocView("d")
	if !strings.Contains(c.SQL, "d.sensitivity = 'normal'") {
		t.Errorf("teen predicate must require normal sensitivity: %q", c.SQL)
	}
	if strings.Contains(viewer(RoleAdult).DocView("d").SQL, "sensitivity = 'normal'") {
		t.Error("adults see protected documents")
	}
	hidden := viewer(RoleOwner)
	hidden.HideSensitive = true
	if !strings.Contains(hidden.DocView("d").SQL, "d.sensitivity = 'normal'") {
		t.Error("HideSensitive (AI tokens, automations) must hide protected documents even from the owner")
	}
}

func TestGuestOnlySeesGrants(t *testing.T) {
	g := &Viewer{UserID: "g1", Role: RoleGuest, Spaces: map[string]SpaceRole{"h1": SpaceViewer}}
	if c := g.DocView("d"); c.SQL != False.SQL {
		t.Errorf("guest without grants sees nothing, got %q", c.SQL)
	}
	g.Grants = []Grant{{Kind: TargetDocument, TargetID: "doc1", Level: "view"}}
	c := g.DocView("d")
	if strings.Contains(c.SQL, "space_id") || strings.Contains(c.SQL, "owner_id") {
		t.Errorf("guests are never scoped by space or ownership: %q", c.SQL)
	}
	if !strings.Contains(c.SQL, "doc1") && len(c.Args) == 0 {
		t.Errorf("grant not bound: %q %v", c.SQL, c.Args)
	}
	if c := g.DocEdit("d"); c.SQL != False.SQL {
		t.Errorf("guests are read-only, got %q", c.SQL)
	}
}

func TestExpiredGuestSeesNothing(t *testing.T) {
	g := &Viewer{UserID: "g1", Role: RoleGuest, ExpiresAt: time.Now().Add(-time.Minute), Grants: []Grant{{Kind: TargetDocument, TargetID: "doc1", Level: "view"}}}
	if c := g.DocView("d"); c.SQL != False.SQL {
		t.Errorf("expired guest must see nothing, got %q", c.SQL)
	}
}

func TestSecretOnlyForOwnerInSearch(t *testing.T) {
	c := viewer(RoleAdult).DocSearch("d")
	if !strings.Contains(c.SQL, "d.sensitivity <> 'secret' OR d.owner_id = ?") {
		t.Errorf("search predicate must exclude other people's secret documents: %q", c.SQL)
	}
}

func TestEditNeedsEditorSpaceOrOwnership(t *testing.T) {
	v := viewer(RoleAdult)
	if v.CanEditSpace("b1") {
		t.Error("viewer role in a space must not edit")
	}
	if !v.CanEditSpace("h1") || !v.CanManageSpace("p1") || v.CanManageSpace("h1") {
		t.Error("space role ranks")
	}
	ids := v.EditableSpaceIDs()
	if len(ids) != 2 || ids[0] != "h1" || ids[1] != "p1" {
		t.Errorf("EditableSpaceIDs = %v", ids)
	}
	if v.DefaultSpace() != "h1" {
		t.Errorf("adults default to the household space, got %q", v.DefaultSpace())
	}
	if viewer(RoleTeen).DefaultSpace() != "p1" {
		t.Error("teens default to their personal space")
	}
}

func TestTaxonomyScope(t *testing.T) {
	full := viewer(RoleAdult).SpaceScoped("f")
	if !strings.Contains(full.SQL, "f.space_id IS NULL") {
		t.Errorf("full roles also see global taxonomy: %q", full.SQL)
	}
	teen := viewer(RoleTeen)
	if strings.Contains(teen.SpaceScoped("f").SQL, "IS NULL") || !teen.Restricted() {
		t.Error("teens get only space-scoped rows here; the store adds used-by-visible-document for globals")
	}
	if c := viewer(RoleGuest).TaxEdit("f"); c.SQL != False.SQL {
		t.Errorf("guests cannot edit taxonomy: %q", c.SQL)
	}
}
