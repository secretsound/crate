package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/automation"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/notify"
	"github.com/crate-docs/crate/internal/store"
)

var errAutomationsOff = &apiError{http.StatusServiceUnavailable, "unavailable", "automations are not available"}

// automationRoutes registers automation, notification and push endpoints
// (inside the authenticated group).
func (s *Server) automationRoutes(r chi.Router) {
	r.Get("/notifications", s.handle(s.listNotifications))
	r.Patch("/notifications", s.handle(s.markNotifications))
	r.Post("/notifications/test", s.handle(s.testMyNotification))
	r.Get("/me/notification-preferences", s.handle(s.getNotificationPrefs))
	r.Put("/me/notification-preferences", s.handle(s.putNotificationPrefs))
	r.Get("/push/vapid-public-key", s.handle(s.vapidPublicKey))
	r.Post("/push/subscriptions", s.handle(s.pushSubscribe))
	r.Delete("/push/subscriptions", s.handle(s.pushUnsubscribe))

	r.Group(func(r chi.Router) {
		r.Use(requireAdmin)
		r.Get("/automations", s.handle(s.listAutomations))
		r.Post("/automations", s.handle(s.createAutomation))
		r.Get("/automations/meta", s.handle(s.automationMeta))
		r.Get("/automations/templates", s.handle(s.automationTemplates))
		r.Post("/automations/test", s.handle(s.testUnsavedAutomation))
		r.Get("/automations/{id}", s.handle(s.getAutomation))
		r.Put("/automations/{id}", s.handle(s.putAutomation))
		r.Patch("/automations/{id}", s.handle(s.patchAutomation))
		r.Delete("/automations/{id}", s.handle(s.deleteAutomation))
		r.Post("/automations/{id}/test", s.handle(s.testAutomation))
		r.Get("/automations/{id}/runs", s.handle(s.automationRuns))
		r.Post("/automations/{id}/run", s.handle(s.runAutomation))

		r.Get("/notification-destinations", s.handle(s.listDestinations))
		r.Post("/notification-destinations", s.handle(s.createDestination))
		r.Get("/notification-destinations/providers", s.handle(s.destinationProviders))
		r.Post("/notification-destinations/test", s.handle(s.testUnsavedDestination))
		r.Get("/notification-destinations/{id}", s.handle(s.getDestination))
		r.Patch("/notification-destinations/{id}", s.handle(s.patchDestination))
		r.Delete("/notification-destinations/{id}", s.handle(s.deleteDestination))
		r.Post("/notification-destinations/{id}/test", s.handle(s.testDestination))
	})
}

// observeOrigin tells the notifier where the UI lives, for links.
func (s *Server) observeOrigin(r *http.Request) {
	if s.notify == nil || r.Host == "" {
		return
	}
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	s.notify.ObserveOrigin(scheme + "://" + r.Host + s.cfg.BasePath)
}

// ---- document change hooks (called from document handlers)

// emitDocumentChanged publishes the domain event for a single update.
func (s *Server) emitDocumentChanged(r *http.Request, before, after *store.Document) {
	if ev, ok := events.DocumentChanged(before, after, userIDPtr(r.Context())); ok {
		s.broker.Emit(ev)
	}
}

// snapshotDocuments loads documents before a bulk change (nil for deletes,
// which automations don't react to).
func (s *Server) snapshotDocuments(ctx context.Context, ids []string, action string) []*store.Document {
	if action == "delete" || len(ids) > 1000 {
		return nil
	}
	out := make([]*store.Document, 0, len(ids))
	for _, id := range ids {
		if d, err := s.store.GetDocument(ctx, id); err == nil && d.DeletedAt == nil {
			out = append(out, d)
		}
	}
	return out
}

// emitFieldChanges publishes field.changed for custom values that differ.
func (s *Server) emitFieldChanges(r *http.Request, docID string, before, after map[string]any) {
	if s.broker == nil {
		return
	}
	seen := map[string]struct{}{}
	for k := range before {
		seen[k] = struct{}{}
	}
	for k := range after {
		seen[k] = struct{}{}
	}
	actor := userIDPtr(r.Context())
	for key := range seen {
		if fieldJSONEqual(before[key], after[key]) {
			continue
		}
		s.broker.Emit(events.DomainEvent{Type: events.FieldChanged, DocumentID: docID, Field: key, ActorID: actor})
	}
}

func fieldJSONEqual(a, b any) bool {
	ab, ea := json.Marshal(a)
	bb, eb := json.Marshal(b)
	return ea == nil && eb == nil && string(ab) == string(bb)
}

// emitBulkChanges publishes update events after a bulk change.
func (s *Server) emitBulkChanges(r *http.Request, befores []*store.Document) {
	for _, before := range befores {
		if after, err := s.store.GetDocument(r.Context(), before.ID); err == nil {
			s.emitDocumentChanged(r, before, after)
		}
	}
}

// ---- automations

type ruleView struct {
	*automation.Rule
	NextRunAt *time.Time `json:"nextRunAt"`
}

func viewRule(r *automation.Rule) ruleView {
	return ruleView{Rule: r, NextRunAt: automation.NextRun(r, time.Now())}
}

func (s *Server) listAutomations(w http.ResponseWriter, r *http.Request) error {
	if s.automation == nil {
		return errAutomationsOff
	}
	s.observeOrigin(r)
	rules, err := s.automation.List(r.Context())
	if err != nil {
		return err
	}
	out := make([]ruleView, 0, len(rules))
	for _, rule := range rules {
		out = append(out, viewRule(rule))
	}
	writeJSON(w, http.StatusOK, items[ruleView]{Items: out})
	return nil
}

func decodeRule(r *http.Request) (*automation.Rule, error) {
	rule := &automation.Rule{Enabled: true}
	if err := decodeJSON(r, rule); err != nil {
		return nil, err
	}
	return rule, nil
}

func (s *Server) createAutomation(w http.ResponseWriter, r *http.Request) error {
	if s.automation == nil {
		return errAutomationsOff
	}
	s.observeOrigin(r)
	rule, err := decodeRule(r)
	if err != nil {
		return err
	}
	created, err := s.automation.Create(r.Context(), rule, userIDPtr(r.Context()))
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "automation.create", "automation", created.ID, map[string]string{"name": created.Name})
	writeJSON(w, http.StatusCreated, viewRule(created))
	return nil
}

func (s *Server) getAutomation(w http.ResponseWriter, r *http.Request) error {
	if s.automation == nil {
		return errAutomationsOff
	}
	rule, err := s.automation.Get(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		return notFound("automation")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, viewRule(rule))
	return nil
}

func (s *Server) putAutomation(w http.ResponseWriter, r *http.Request) error {
	if s.automation == nil {
		return errAutomationsOff
	}
	rule, err := decodeRule(r)
	if err != nil {
		return err
	}
	updated, err := s.automation.Update(r.Context(), chi.URLParam(r, "id"), rule)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("automation")
	}
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "automation.update", "automation", updated.ID, nil)
	writeJSON(w, http.StatusOK, viewRule(updated))
	return nil
}

// patchAutomation merges the given fields into the stored rule.
func (s *Server) patchAutomation(w http.ResponseWriter, r *http.Request) error {
	if s.automation == nil {
		return errAutomationsOff
	}
	id := chi.URLParam(r, "id")
	var p patchFields
	if err := decodeJSON(r, &p); err != nil {
		return err
	}
	rule, err := s.automation.Get(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("automation")
	}
	if err != nil {
		return err
	}
	if len(p) == 1 && p.has("enabled") {
		var enabled bool
		if err := json.Unmarshal(p["enabled"], &enabled); err != nil {
			return badRequest("enabled must be a boolean")
		}
		updated, err := s.automation.SetEnabled(r.Context(), id, enabled)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, viewRule(updated))
		return nil
	}
	merged, _ := json.Marshal(p)
	if err := json.Unmarshal(merged, rule); err != nil {
		return badRequest("invalid automation: %v", err)
	}
	updated, err := s.automation.Update(r.Context(), id, rule)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, viewRule(updated))
	return nil
}

func (s *Server) deleteAutomation(w http.ResponseWriter, r *http.Request) error {
	if s.automation == nil {
		return errAutomationsOff
	}
	id := chi.URLParam(r, "id")
	if err := s.automation.Delete(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("automation")
		}
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "automation.delete", "automation", id, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) testAutomation(w http.ResponseWriter, r *http.Request) error {
	if s.automation == nil {
		return errAutomationsOff
	}
	s.observeOrigin(r)
	var body struct {
		DocumentID string `json:"documentId"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			return err
		}
	}
	rule, err := s.automation.Get(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		return notFound("automation")
	}
	if err != nil {
		return err
	}
	return s.writeTest(w, r, rule, body.DocumentID)
}

func (s *Server) testUnsavedAutomation(w http.ResponseWriter, r *http.Request) error {
	if s.automation == nil {
		return errAutomationsOff
	}
	s.observeOrigin(r)
	var body struct {
		Rule       automation.Rule `json:"rule"`
		DocumentID string          `json:"documentId"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	return s.writeTest(w, r, &body.Rule, body.DocumentID)
}

func (s *Server) writeTest(w http.ResponseWriter, r *http.Request, rule *automation.Rule, docID string) error {
	res, err := s.automation.Test(r.Context(), rule, docID)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("document")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

func (s *Server) automationRuns(w http.ResponseWriter, r *http.Request) error {
	if s.automation == nil {
		return errAutomationsOff
	}
	limit, err := parseLimit(r.URL.Query().Get("limit"), 50, 200)
	if err != nil {
		return err
	}
	runs, err := s.automation.Runs(r.Context(), chi.URLParam(r, "id"), limit)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("automation")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[automation.Run]{Items: runs})
	return nil
}

func (s *Server) runAutomation(w http.ResponseWriter, r *http.Request) error {
	if s.automation == nil {
		return errAutomationsOff
	}
	s.observeOrigin(r)
	id := chi.URLParam(r, "id")
	if err := s.automation.RunNow(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("automation")
		}
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "automation.run", "automation", id, nil)
	writeJSON(w, http.StatusAccepted, map[string]bool{"queued": true})
	return nil
}

func (s *Server) automationTemplates(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, http.StatusOK, items[automation.Template]{Items: automation.Templates()})
	return nil
}

func (s *Server) automationMeta(w http.ResponseWriter, r *http.Request) error {
	if s.automation == nil {
		return errAutomationsOff
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"triggers": automation.TriggerTypes,
		"sources":  automation.Sources,
		"actions":  automation.ActionTypes(),
		"fields":   s.automation.FieldList(r.Context()),
	})
	return nil
}

// ---- notification destinations

func (s *Server) listDestinations(w http.ResponseWriter, r *http.Request) error {
	if s.notify == nil {
		return errAutomationsOff
	}
	s.observeOrigin(r)
	list, err := s.notify.ListDestinations(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[*notify.Destination]{Items: list})
	return nil
}

func (s *Server) destinationProviders(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, http.StatusOK, items[*notify.ProviderSpec]{Items: notify.Providers()})
	return nil
}

func (s *Server) createDestination(w http.ResponseWriter, r *http.Request) error {
	if s.notify == nil {
		return errAutomationsOff
	}
	var in notify.DestinationInput
	if err := decodeJSON(r, &in); err != nil {
		return err
	}
	d, err := s.notify.CreateDestination(r.Context(), in, userIDPtr(r.Context()))
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "destination.create", "destination", d.ID, map[string]string{"provider": d.Provider})
	writeJSON(w, http.StatusCreated, d)
	return nil
}

func (s *Server) getDestination(w http.ResponseWriter, r *http.Request) error {
	if s.notify == nil {
		return errAutomationsOff
	}
	d, err := s.notify.GetDestination(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		return notFound("destination")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, d)
	return nil
}

func (s *Server) patchDestination(w http.ResponseWriter, r *http.Request) error {
	if s.notify == nil {
		return errAutomationsOff
	}
	var in notify.DestinationInput
	if err := decodeJSON(r, &in); err != nil {
		return err
	}
	d, err := s.notify.UpdateDestination(r.Context(), chi.URLParam(r, "id"), in)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("destination")
	}
	if err != nil {
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "destination.update", "destination", d.ID, nil)
	writeJSON(w, http.StatusOK, d)
	return nil
}

func (s *Server) deleteDestination(w http.ResponseWriter, r *http.Request) error {
	if s.notify == nil {
		return errAutomationsOff
	}
	id := chi.URLParam(r, "id")
	if err := s.notify.DeleteDestination(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("destination")
		}
		return err
	}
	_ = s.store.Audit(r.Context(), userIDPtr(r.Context()), "destination.delete", "destination", id, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type testResult struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

func (s *Server) testDestination(w http.ResponseWriter, r *http.Request) error {
	if s.notify == nil {
		return errAutomationsOff
	}
	s.observeOrigin(r)
	d, err := s.notify.GetDestination(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		return notFound("destination")
	}
	if err != nil {
		return err
	}
	d.Enabled = true
	return s.writeDestinationTest(w, r, d)
}

// testUnsavedDestination sends a test with form values; with an id, unset
// secrets come from the saved destination.
func (s *Server) testUnsavedDestination(w http.ResponseWriter, r *http.Request) error {
	if s.notify == nil {
		return errAutomationsOff
	}
	s.observeOrigin(r)
	var body struct {
		notify.DestinationInput
		ID string `json:"id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	d, err := s.notify.PreviewDestination(r.Context(), body.ID, body.DestinationInput)
	if err != nil {
		return err
	}
	return s.writeDestinationTest(w, r, d)
}

func (s *Server) writeDestinationTest(w http.ResponseWriter, r *http.Request, d *notify.Destination) error {
	err := s.notify.Deliver(r.Context(), d, s.notify.TestMessage(r.Context()), notify.Ref{})
	res := testResult{OK: err == nil}
	if err != nil {
		res.Error = err.Error()
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

// ---- in-app notifications, preferences, push

func (s *Server) listNotifications(w http.ResponseWriter, r *http.Request) error {
	if s.notify == nil {
		return errAutomationsOff
	}
	limit, err := parseLimit(r.URL.Query().Get("limit"), 50, 200)
	if err != nil {
		return err
	}
	unread, _ := strconv.ParseBool(r.URL.Query().Get("unread"))
	list, count, err := s.notify.ListNotifications(r.Context(), userFrom(r.Context()).ID, unread, limit)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list, "unreadCount": count})
	return nil
}

func (s *Server) markNotifications(w http.ResponseWriter, r *http.Request) error {
	if s.notify == nil {
		return errAutomationsOff
	}
	body := struct {
		IDs  []string `json:"ids"`
		All  bool     `json:"all"`
		Read *bool    `json:"read"`
	}{}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if len(body.IDs) == 0 && !body.All {
		return badRequest("ids or all is required")
	}
	if len(body.IDs) > 500 {
		return badRequest("too many ids (max 500)")
	}
	read := body.Read == nil || *body.Read
	ids := body.IDs
	if body.All {
		ids = nil
	}
	if err := s.notify.MarkRead(r.Context(), userFrom(r.Context()).ID, ids, read); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) testMyNotification(w http.ResponseWriter, r *http.Request) error {
	if s.notify == nil {
		return errAutomationsOff
	}
	s.observeOrigin(r)
	msg := s.notify.TestMessage(r.Context())
	msg.Link = ""
	err := s.notify.NotifyUsers(r.Context(), []string{userFrom(r.Context()).ID}, msg, notify.Ref{Level: "success"})
	res := testResult{OK: err == nil}
	if err != nil {
		res.Error = err.Error()
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

type prefsView struct {
	notify.Preferences
	PushDevices int `json:"pushDevices"`
}

func (s *Server) getNotificationPrefs(w http.ResponseWriter, r *http.Request) error {
	if s.notify == nil {
		return errAutomationsOff
	}
	uid := userFrom(r.Context()).ID
	p, err := s.notify.Preferences(r.Context(), uid)
	if err != nil {
		return err
	}
	n, _ := s.notify.CountSubscriptions(r.Context(), uid)
	writeJSON(w, http.StatusOK, prefsView{Preferences: p, PushDevices: n})
	return nil
}

func (s *Server) putNotificationPrefs(w http.ResponseWriter, r *http.Request) error {
	if s.notify == nil {
		return errAutomationsOff
	}
	uid := userFrom(r.Context()).ID
	p := notify.DefaultPreferences()
	if err := decodeJSON(r, &p); err != nil {
		return err
	}
	if err := s.notify.SetPreferences(r.Context(), uid, p); err != nil {
		return err
	}
	return s.getNotificationPrefs(w, r)
}

func (s *Server) vapidPublicKey(w http.ResponseWriter, r *http.Request) error {
	if s.notify == nil {
		return errAutomationsOff
	}
	k, err := s.notify.VAPIDPublicKey(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]string{"publicKey": k})
	return nil
}

func (s *Server) pushSubscribe(w http.ResponseWriter, r *http.Request) error {
	if s.notify == nil {
		return errAutomationsOff
	}
	s.observeOrigin(r)
	var body struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	sub := notify.PushSubscription{Endpoint: body.Endpoint, P256dh: body.Keys.P256dh, Auth: body.Keys.Auth}
	if err := s.notify.Subscribe(r.Context(), userFrom(r.Context()).ID, sub, r.UserAgent()); err != nil {
		return err
	}
	w.WriteHeader(http.StatusCreated)
	return nil
}

func (s *Server) pushUnsubscribe(w http.ResponseWriter, r *http.Request) error {
	if s.notify == nil {
		return errAutomationsOff
	}
	endpoint := r.URL.Query().Get("endpoint")
	if endpoint == "" && r.ContentLength != 0 {
		var body struct {
			Endpoint string `json:"endpoint"`
		}
		if err := decodeJSON(r, &body); err != nil {
			return err
		}
		endpoint = body.Endpoint
	}
	if endpoint == "" {
		return badRequest("endpoint is required")
	}
	if err := s.notify.Unsubscribe(r.Context(), userFrom(r.Context()).ID, endpoint); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
