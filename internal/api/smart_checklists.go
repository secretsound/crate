package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/smart"
	"github.com/crate-docs/crate/internal/store"
)

func (s *Server) checklistRoutes(r chi.Router) {
	r.Get("/checklist-templates", s.handle(s.listChecklistTemplates))
	r.Get("/checklists", s.handle(s.listChecklists))
	r.Post("/checklists", s.handle(s.createChecklist))
	r.Get("/checklists/{id}", s.handle(s.getChecklist))
	r.Patch("/checklists/{id}", s.handle(s.patchChecklist))
	r.Delete("/checklists/{id}", s.handle(s.deleteChecklist))
	r.Post("/checklists/{id}/items", s.handle(s.addChecklistItem))
	r.Patch("/checklists/{id}/items/{itemId}", s.handle(s.patchChecklistItem))
	r.Delete("/checklists/{id}/items/{itemId}", s.handle(s.deleteChecklistItem))
	r.Put("/checklists/{id}/items/{itemId}/documents/{docId}", s.handle(s.attachChecklistDocument))
	r.Delete("/checklists/{id}/items/{itemId}/documents/{docId}", s.handle(s.detachChecklistDocument))
}

// maxItemDocs caps how many matching documents are listed per item.
const maxItemDocs = 5

type checklistDoc struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type checklistItemView struct {
	*store.ChecklistItem
	// Complete is true when the item is ticked by hand, has attached
	// documents or existing documents match its rule.
	Complete     bool           `json:"complete"`
	Auto         bool           `json:"auto"`
	Matched      []checklistDoc `json:"matched"`
	MatchedCount int            `json:"matchedCount"`
	Attached     []checklistDoc `json:"attached"`
}

type checklistProgress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

type checklistView struct {
	*store.Checklist
	Progress checklistProgress   `json:"progress"`
	Items    []checklistItemView `json:"items,omitempty"`
}

type templateView struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	Description string               `json:"description"`
	Items       []smart.TemplateItem `json:"items"`
	Languages   []string             `json:"languages"`
}

func (s *Server) listChecklistTemplates(w http.ResponseWriter, r *http.Request) error {
	lang := r.URL.Query().Get("lang")
	out := []templateView{}
	for _, t := range smart.ChecklistTemplates() {
		langs := []string{"en"}
		for l := range t.I18n {
			langs = append(langs, l)
		}
		l := t.Localize(lang)
		out = append(out, templateView{ID: t.ID, Name: l.Name, Description: l.Description, Items: l.Items, Languages: langs})
	}
	writeJSON(w, http.StatusOK, items[templateView]{Items: out})
	return nil
}

// evaluate builds the view of one checklist against the document facts.
func evaluate(c *store.Checklist, list []*store.ChecklistItem, attached []store.ItemDocument, facts []*store.DocFacts, withItems bool) checklistView {
	assigned := ""
	if c.EntityID != nil {
		assigned = *c.EntityID
	}
	att := map[string][]checklistDoc{}
	for _, a := range attached {
		att[a.ItemID] = append(att[a.ItemID], checklistDoc{ID: a.DocumentID, Title: a.Title})
	}
	v := checklistView{Checklist: c}
	for _, it := range list {
		matches := smart.MatchItem(it.Rule, facts, assigned)
		iv := checklistItemView{ChecklistItem: it, Matched: []checklistDoc{}, Attached: att[it.ID], MatchedCount: len(matches)}
		if iv.Attached == nil {
			iv.Attached = []checklistDoc{}
		}
		for i, m := range matches {
			if i >= maxItemDocs {
				break
			}
			iv.Matched = append(iv.Matched, checklistDoc{ID: m.ID, Title: m.Title})
		}
		iv.Auto = len(matches) > 0 || len(iv.Attached) > 0
		iv.Complete = it.Done || iv.Auto
		v.Progress.Total++
		if iv.Complete {
			v.Progress.Done++
		}
		if withItems {
			v.Items = append(v.Items, iv)
		}
	}
	if withItems && v.Items == nil {
		v.Items = []checklistItemView{}
	}
	return v
}

func (s *Server) listChecklists(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	all, err := s.store.ListChecklists(ctx)
	if err != nil {
		return err
	}
	facts, err := s.store.ChecklistFacts(ctx)
	if err != nil {
		return err
	}
	out := make([]checklistView, 0, len(all))
	for _, c := range all {
		list, err := s.store.ListChecklistItems(ctx, c.ID)
		if err != nil {
			return err
		}
		att, err := s.store.ChecklistAttachments(ctx, c.ID)
		if err != nil {
			return err
		}
		out = append(out, evaluate(c, list, att, facts, false))
	}
	writeJSON(w, http.StatusOK, items[checklistView]{Items: out})
	return nil
}

func (s *Server) checklistView(r *http.Request, id string) (checklistView, error) {
	ctx := r.Context()
	c, err := s.store.GetChecklist(ctx, id)
	if err != nil {
		return checklistView{}, err
	}
	list, err := s.store.ListChecklistItems(ctx, id)
	if err != nil {
		return checklistView{}, err
	}
	att, err := s.store.ChecklistAttachments(ctx, id)
	if err != nil {
		return checklistView{}, err
	}
	facts, err := s.store.ChecklistFacts(ctx)
	if err != nil {
		return checklistView{}, err
	}
	return evaluate(c, list, att, facts, true), nil
}

func (s *Server) respondChecklist(w http.ResponseWriter, r *http.Request, id string, status int) error {
	v, err := s.checklistView(r, id)
	if err != nil {
		return err
	}
	writeJSON(w, status, v)
	return nil
}

func (s *Server) getChecklist(w http.ResponseWriter, r *http.Request) error {
	return s.respondChecklist(w, r, chi.URLParam(r, "id"), http.StatusOK)
}

type checklistBody struct {
	TemplateID  string  `json:"templateId"`
	Lang        string  `json:"lang"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	EntityID    *string `json:"entityId"`
	DueDate     *string `json:"dueDate"`
}

func cleanDate(p *string) (*string, error) {
	if p == nil || strings.TrimSpace(*p) == "" {
		return nil, nil
	}
	v := strings.TrimSpace(*p)
	if _, err := time.Parse("2006-01-02", v); err != nil {
		return nil, badRequest("dates look like 2026-03-31")
	}
	return &v, nil
}

func cleanOptionalID(p *string) *string {
	if p == nil || strings.TrimSpace(*p) == "" {
		return nil
	}
	v := strings.TrimSpace(*p)
	return &v
}

func (s *Server) createChecklist(w http.ResponseWriter, r *http.Request) error {
	var b checklistBody
	if err := decodeJSON(r, &b); err != nil {
		return err
	}
	due, err := cleanDate(b.DueDate)
	if err != nil {
		return err
	}
	in := store.ChecklistInput{
		Name: b.Name, Description: strings.TrimSpace(b.Description), EntityID: cleanOptionalID(b.EntityID), DueDate: due,
		OwnerID: &userFrom(r.Context()).ID,
	}
	var seed []store.ChecklistItemInput
	if b.TemplateID != "" {
		tpl, ok := smart.TemplateByID(b.TemplateID)
		if !ok {
			return badRequest("unknown template")
		}
		tpl = tpl.Localize(b.Lang)
		in.TemplateID = tpl.ID
		if strings.TrimSpace(in.Name) == "" {
			in.Name = tpl.Name
		}
		if in.Description == "" {
			in.Description = tpl.Description
		}
		for _, it := range tpl.Items {
			seed = append(seed, store.ChecklistItemInput{Title: it.Title, Description: it.Description, Rule: it.Rule})
		}
	}
	if len(strings.TrimSpace(in.Name)) > 200 {
		return badRequest("name is too long (max 200 characters)")
	}
	c, err := s.store.CreateChecklist(r.Context(), in, seed)
	if err != nil {
		return err
	}
	return s.respondChecklist(w, r, c.ID, http.StatusCreated)
}

// presence decodes a JSON object so PATCH can tell "not sent" from null.
func presence(r *http.Request) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := decodeJSON(r, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func optString(m map[string]json.RawMessage, key string) (store.Optional[string], error) {
	raw, ok := m[key]
	if !ok {
		return store.Optional[string]{}, nil
	}
	var v *string
	if err := json.Unmarshal(raw, &v); err != nil {
		return store.Optional[string]{}, badRequest("%s must be text", key)
	}
	return store.Optional[string]{Set: true, Value: v}, nil
}

func optDate(m map[string]json.RawMessage, key string) (store.Optional[string], error) {
	o, err := optString(m, key)
	if err != nil || !o.Set {
		return o, err
	}
	o.Value, err = cleanDate(o.Value)
	return o, err
}

func (s *Server) patchChecklist(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	m, err := presence(r)
	if err != nil {
		return err
	}
	var p store.ChecklistPatch
	if p.Name, err = optString(m, "name"); err != nil {
		return err
	}
	if p.Description, err = optString(m, "description"); err != nil {
		return err
	}
	if p.EntityID, err = optString(m, "entityId"); err != nil {
		return err
	}
	p.EntityID.Value = cleanOptionalID(p.EntityID.Value)
	if p.DueDate, err = optDate(m, "dueDate"); err != nil {
		return err
	}
	if err := s.store.UpdateChecklist(r.Context(), id, p); err != nil {
		return err
	}
	return s.respondChecklist(w, r, id, http.StatusOK)
}

func (s *Server) deleteChecklist(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeleteChecklist(r.Context(), chi.URLParam(r, "id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type itemBody struct {
	Title       string              `json:"title"`
	Description string              `json:"description"`
	DueDate     *string             `json:"dueDate"`
	Rule        store.ChecklistRule `json:"rule"`
}

func (s *Server) addChecklistItem(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	var b itemBody
	if err := decodeJSON(r, &b); err != nil {
		return err
	}
	if len(b.Title) > 300 {
		return badRequest("title is too long (max 300 characters)")
	}
	due, err := cleanDate(b.DueDate)
	if err != nil {
		return err
	}
	if _, err := s.store.AddChecklistItem(r.Context(), id, store.ChecklistItemInput{Title: b.Title, Description: b.Description, DueDate: due, Rule: b.Rule}); err != nil {
		return err
	}
	return s.respondChecklist(w, r, id, http.StatusCreated)
}

func (s *Server) patchChecklistItem(w http.ResponseWriter, r *http.Request) error {
	id, itemID := chi.URLParam(r, "id"), chi.URLParam(r, "itemId")
	m, err := presence(r)
	if err != nil {
		return err
	}
	var p store.ChecklistItemPatch
	if p.Title, err = optString(m, "title"); err != nil {
		return err
	}
	if p.Description, err = optString(m, "description"); err != nil {
		return err
	}
	if p.DueDate, err = optDate(m, "dueDate"); err != nil {
		return err
	}
	if raw, ok := m["done"]; ok {
		var done bool
		if err := json.Unmarshal(raw, &done); err != nil {
			return badRequest("done must be true or false")
		}
		p.Done = store.Optional[bool]{Set: true, Value: &done}
	}
	if raw, ok := m["rule"]; ok {
		var rule store.ChecklistRule
		if err := json.Unmarshal(raw, &rule); err != nil {
			return badRequest("rule is not valid")
		}
		p.Rule = store.Optional[store.ChecklistRule]{Set: true, Value: &rule}
	}
	if err := s.store.UpdateChecklistItem(r.Context(), id, itemID, p); err != nil {
		return err
	}
	return s.respondChecklist(w, r, id, http.StatusOK)
}

func (s *Server) deleteChecklistItem(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	if err := s.store.DeleteChecklistItem(r.Context(), id, chi.URLParam(r, "itemId")); err != nil {
		return err
	}
	return s.respondChecklist(w, r, id, http.StatusOK)
}

func (s *Server) attachChecklistDocument(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	// The caller must be able to see the document to attach it.
	if _, err := s.store.GetDocument(r.Context(), chi.URLParam(r, "docId")); err != nil {
		return err
	}
	if err := s.store.AttachChecklistDocument(r.Context(), id, chi.URLParam(r, "itemId"), chi.URLParam(r, "docId")); err != nil {
		return err
	}
	return s.respondChecklist(w, r, id, http.StatusOK)
}

func (s *Server) detachChecklistDocument(w http.ResponseWriter, r *http.Request) error {
	id := chi.URLParam(r, "id")
	if err := s.store.DetachChecklistDocument(r.Context(), id, chi.URLParam(r, "itemId"), chi.URLParam(r, "docId")); err != nil {
		return err
	}
	return s.respondChecklist(w, r, id, http.StatusOK)
}
