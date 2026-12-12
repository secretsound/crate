package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/crate-docs/crate/internal/store"
)

// ApplyResult reports which suggestion fields were written.
type ApplyResult struct {
	Applied  []string          `json:"applied"`
	Errors   map[string]string `json:"errors,omitempty"`
	Document *store.Document   `json:"document,omitempty"`
}

// Apply writes the pending suggestions named by fields. An empty fields list
// applies every pending suggestion (used by the automation action).
func (s *Service) Apply(ctx context.Context, docID string, fields []string) (ApplyResult, error) {
	doc, err := s.st.GetDocument(ctx, docID)
	if err != nil {
		return ApplyResult{}, err
	}
	pending, err := s.st.ListSuggestions(ctx, docID, "pending")
	if err != nil {
		return ApplyResult{}, err
	}
	byField := map[string]store.Suggestion{}
	for _, it := range pending {
		byField[it.Field] = it
	}
	if len(fields) == 0 {
		// Applying everything never creates options the user has not accepted.
		for _, it := range pending {
			if !it.IsNew {
				fields = append(fields, it.Field)
			}
		}
	}
	res := ApplyResult{Applied: []string{}}
	for _, field := range fields {
		it, ok := byField[field]
		if !ok {
			// Allow "amount" as shorthand for "field:amount".
			if alt, ok2 := byField["field:"+field]; ok2 {
				it, field, ok = alt, "field:"+field, true
			}
		}
		if !ok {
			if res.Errors == nil {
				res.Errors = map[string]string{}
			}
			res.Errors[field] = "no pending suggestion"
			continue
		}
		if err := s.applyOne(ctx, doc, it); err != nil {
			if res.Errors == nil {
				res.Errors = map[string]string{}
			}
			res.Errors[field] = err.Error()
			continue
		}
		_ = s.st.MarkSuggestionApplied(ctx, docID, it.Field)
		res.Applied = append(res.Applied, it.Field)
		if updated, err := s.st.GetDocument(ctx, docID); err == nil {
			doc = updated
		}
	}
	res.Document = doc
	if s.broker != nil && len(res.Applied) > 0 {
		s.broker.Document("updated", docID)
	}
	return res, nil
}

func (s *Service) applyOne(ctx context.Context, doc *store.Document, it store.Suggestion) error {
	switch it.Field {
	case "title":
		var title string
		if err := json.Unmarshal(it.Value, &title); err != nil {
			return err
		}
		return s.st.UpdateDocument(ctx, doc.ID, store.DocumentPatch{Title: opt(title)})
	case "documentDate":
		var date string
		if err := json.Unmarshal(it.Value, &date); err != nil {
			return err
		}
		return s.st.UpdateDocument(ctx, doc.ID, store.DocumentPatch{DocumentDate: opt(date)})
	case "correspondent":
		var name string
		if err := json.Unmarshal(it.Value, &name); err != nil {
			return err
		}
		id, err := s.ensureEntity(ctx, store.Correspondents, name)
		if err != nil {
			return err
		}
		return s.st.UpdateDocument(ctx, doc.ID, store.DocumentPatch{CorrespondentID: opt(id)})
	case "documentType":
		var name string
		if err := json.Unmarshal(it.Value, &name); err != nil {
			return err
		}
		id, err := s.ensureEntity(ctx, store.DocumentTypes, name)
		if err != nil {
			return err
		}
		return s.st.UpdateDocument(ctx, doc.ID, store.DocumentPatch{DocumentTypeID: opt(id)})
	case "tags":
		var names []string
		if err := json.Unmarshal(it.Value, &names); err != nil {
			return err
		}
		ids := append([]string{}, doc.TagIDs...)
		have := map[string]bool{}
		for _, id := range ids {
			have[id] = true
		}
		for _, name := range names {
			id, err := s.ensureTag(ctx, name)
			if err != nil {
				return err
			}
			if !have[id] {
				have[id] = true
				ids = append(ids, id)
			}
		}
		return s.st.UpdateDocument(ctx, doc.ID, store.DocumentPatch{TagIDs: optSlice(ids)})
	default:
		if spec, ok := specForField(it.Field); ok {
			return s.applyMatch(ctx, doc, spec, it)
		}
		key := strings.TrimPrefix(it.Field, "field:")
		if key == it.Field {
			return fmt.Errorf("unknown suggestion field %q", it.Field)
		}
		return s.st.SetDocumentFields(ctx, doc.ID, map[string]json.RawMessage{key: it.Value})
	}
}

func opt(v string) store.Optional[string] {
	return store.Optional[string]{Set: true, Value: &v}
}

func optSlice(v []string) store.Optional[[]string] {
	return store.Optional[[]string]{Set: true, Value: &v}
}

func (s *Service) ensureEntity(ctx context.Context, table, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("name is empty")
	}
	if e, err := s.st.EntityByName(ctx, table, name); err == nil {
		return e.ID, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	e, err := s.st.CreateEntity(ctx, table, name)
	if errors.Is(err, store.ErrConflict) {
		e, err = s.st.EntityByName(ctx, table, name)
	}
	if err != nil {
		return "", err
	}
	return e.ID, nil
}

func (s *Service) ensureTag(ctx context.Context, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("tag name is empty")
	}
	if id, err := s.st.TagIDByName(ctx, name); err == nil {
		return id, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	t, err := s.st.CreateTag(ctx, name, "", nil)
	if errors.Is(err, store.ErrConflict) {
		return s.st.TagIDByName(ctx, name)
	}
	if err != nil {
		return "", err
	}
	return t.ID, nil
}

// applyMatch writes a matching suggestion: an existing option by id, or, for a
// proposal the user accepted, a new option created now.
func (s *Service) applyMatch(ctx context.Context, doc *store.Document, spec targetSpec, it store.Suggestion) error {
	var v matchValue
	if err := json.Unmarshal(it.Value, &v); err != nil {
		return err
	}
	id := v.ID
	if id == "" {
		if !it.IsNew && !v.New {
			return fmt.Errorf("suggestion %q has no option", it.Field)
		}
		var err error
		if id, err = s.createOption(ctx, spec, v); err != nil {
			return err
		}
	} else if err := s.optionExists(ctx, spec, id); err != nil {
		return err
	}
	switch spec.name {
	case store.MatchTag:
		if contains(doc.TagIDs, id) {
			return nil
		}
		return s.st.UpdateDocument(ctx, doc.ID, store.DocumentPatch{TagIDs: optSlice(append(append([]string{}, doc.TagIDs...), id))})
	case store.MatchEntity:
		if contains(doc.PersonIDs, id) {
			return nil
		}
		return s.st.UpdateDocument(ctx, doc.ID, store.DocumentPatch{Org: store.OrgPatch{PersonIDs: optSlice(append(append([]string{}, doc.PersonIDs...), id))}})
	case store.MatchSender:
		return s.st.UpdateDocument(ctx, doc.ID, store.DocumentPatch{CorrespondentID: opt(id)})
	case store.MatchKind:
		return s.st.UpdateDocument(ctx, doc.ID, store.DocumentPatch{DocumentTypeID: opt(id)})
	case store.MatchFolder:
		return s.st.UpdateDocument(ctx, doc.ID, store.DocumentPatch{FolderID: opt(id)})
	}
	return fmt.Errorf("unknown match target %q", spec.name)
}

func (s *Service) createOption(ctx context.Context, spec targetSpec, v matchValue) (string, error) {
	switch spec.name {
	case store.MatchTag:
		return s.ensureTag(ctx, v.Name)
	case store.MatchEntity:
		name := strings.TrimSpace(v.Name)
		for _, p := range mustPeople(s, ctx) {
			if normName(p.Name) == normName(name) {
				return p.ID, nil
			}
		}
		p, err := s.st.CreatePerson(ctx, &store.Person{Name: name, Type: v.Type})
		if err != nil {
			return "", err
		}
		return p.ID, nil
	case store.MatchSender:
		return s.ensureEntity(ctx, store.Correspondents, v.Name)
	case store.MatchKind:
		return s.ensureEntity(ctx, store.DocumentTypes, v.Name)
	}
	return "", fmt.Errorf("%s options cannot be created from a suggestion", spec.name)
}

func mustPeople(s *Service, ctx context.Context) []*store.Person {
	list, _ := s.st.ListPeople(ctx)
	return list
}

// optionExists guards against an option deleted since the suggestion was made.
func (s *Service) optionExists(ctx context.Context, spec targetSpec, id string) error {
	opts, err := s.listOptions(ctx, spec.name)
	if err != nil {
		return err
	}
	for _, o := range opts {
		if o.ID == id {
			return nil
		}
	}
	return fmt.Errorf("that %s no longer exists", spec.name)
}
