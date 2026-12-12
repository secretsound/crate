package api

import (
	"errors"
	"net/http"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/store"
)

// accessPatch validates and copies the access fields (spaceId, sensitivity,
// ownerId) of a document PATCH into the store patch. Lowering the level of a
// protected document needs a fresh re-authentication; moving a document needs
// write access to the target space; only the owner (or an admin) may hand a
// document to someone else.
func (s *Server) accessPatch(r *http.Request, p patchFields, id string, patch *store.DocumentPatch) error {
	if !p.has("spaceId") && !p.has("sensitivity") && !p.has("ownerId") {
		return nil
	}
	v := viewerFrom(r.Context())
	cur, err := s.store.GetDocument(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("document")
		}
		return err
	}
	if p.has("spaceId") {
		if p.isNull("spaceId") {
			return badRequest("spaceId cannot be null")
		}
		sp, err := p.optString("spaceId")
		if err != nil {
			return err
		}
		if err := s.checkSpaceWrite(r, *sp.Value); err != nil {
			return err
		}
		patch.SpaceID = sp
	}
	if p.has("sensitivity") {
		sv, err := p.optString("sensitivity")
		if err != nil {
			return err
		}
		lvl, ok := access.ParseSensitivity(deref(sv.Value))
		if !ok {
			return badRequest("sensitivity must be normal, sensitive or secret")
		}
		if cur.Sensitivity.Protected() && lvl != cur.Sensitivity && v != nil && !v.Fresh {
			return errReauth
		}
		patch.Sensitivity = store.Optional[string]{Set: true, Value: ptr(string(lvl))}
	}
	if p.has("ownerId") {
		ov, err := p.optID("ownerId")
		if err != nil {
			return err
		}
		if v != nil && !v.Admin() && (cur.OwnerID == nil || *cur.OwnerID != v.UserID) {
			return errForbidden
		}
		if ov.Value != nil {
			if _, err := s.store.GetUser(r.Context(), *ov.Value); err != nil {
				return &apiError{http.StatusBadRequest, "invalid_reference", "owner not found"}
			}
		}
		patch.OwnerID = ov
	}
	return nil
}

func ptr[T any](v T) *T { return &v }

// afterAccessChange audits sensitivity/space/owner changes and keeps the AI
// index consistent with the new level.
func (s *Server) afterAccessChange(r *http.Request, before, after *store.Document) {
	if before == nil || after == nil {
		return
	}
	if before.Sensitivity != after.Sensitivity {
		s.auditDoc(r, "document.sensitivity", after, map[string]string{"from": string(before.Sensitivity), "to": string(after.Sensitivity)})
		if s.ai != nil {
			if after.Sensitivity.Protected() {
				_ = s.ai.Forget(r.Context(), after.ID)
			} else if !after.ExcludeFromAI {
				s.ai.EnqueueProcessed(r.Context(), after.ID)
			}
		}
	}
	if deref(before.SpaceID) != deref(after.SpaceID) {
		s.auditDoc(r, "document.space", after, map[string]string{"from": deref(before.SpaceID), "to": deref(after.SpaceID)})
	}
	if deref(before.OwnerID) != deref(after.OwnerID) {
		s.auditDoc(r, "document.owner", after, map[string]string{"from": deref(before.OwnerID), "to": deref(after.OwnerID)})
	}
}

// checkBulkAccess validates the access-related parameters of a bulk action.
func (s *Server) checkBulkAccess(r *http.Request, action, sensitivity string, spaceID *string) error {
	switch action {
	case "setSensitivity":
		if _, ok := access.ParseSensitivity(sensitivity); !ok {
			return badRequest("sensitivity must be normal, sensitive or secret")
		}
		if sensitivity == string(access.Normal) {
			if v := viewerFrom(r.Context()); v != nil && !v.Fresh {
				return errReauth // lowering protection needs a fresh confirmation
			}
		}
	case "setSpace":
		if spaceID == nil || *spaceID == "" {
			return badRequest("spaceId is required")
		}
		return s.checkSpaceWrite(r, *spaceID)
	}
	return nil
}

// afterBulkAccess audits the per-document effect of a bulk access change and
// removes newly protected documents from the AI index.
func (s *Server) afterBulkAccess(r *http.Request, action, sensitivity string, spaceID *string, ids []string) {
	if action != "setSensitivity" && action != "setSpace" {
		return
	}
	for i, id := range ids {
		if i >= 500 {
			break
		}
		d, err := s.store.GetDocument(r.Context(), id)
		if err != nil {
			continue
		}
		if action == "setSensitivity" {
			s.auditDoc(r, "document.sensitivity", d, map[string]string{"to": sensitivity, "bulk": "1"})
			if s.ai != nil && d.Sensitivity.Protected() {
				_ = s.ai.Forget(r.Context(), id)
			}
		} else {
			s.auditDoc(r, "document.space", d, map[string]string{"to": deref(spaceID), "bulk": "1"})
		}
	}
}
