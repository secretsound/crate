package configio

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"github.com/crate-docs/crate/internal/store"
)

// Section names and their import order.
const (
	SectionSettings       = "settings"
	SectionTags           = "tags"
	SectionFolders        = "folders"
	SectionCorrespondents = "correspondents"
	SectionKinds          = "kinds"
	SectionPeople         = "people"
	SectionFields         = "fields"
	SectionKindFields     = "kindFields"
	SectionSavedViews     = "savedViews"
)

// excludedSettings are never exported (secrets, per-instance state).
var excludedSettings = map[string]bool{"pdfPasswords": true}

func secretSetting(key string) bool {
	k := strings.ToLower(key)
	return excludedSettings[key] || strings.Contains(k, "password") || strings.Contains(k, "secret") || strings.Contains(k, "token")
}

func builtins(st *store.Store) []Section {
	return []Section{
		{Name: SectionSettings, Order: 0, Export: exportSettings(st), Import: importSettings(st)},
		{Name: SectionTags, Order: 10, Export: exportTags(st), Import: importTags(st)},
		{Name: SectionFolders, Order: 10, Export: exportFolders(st), Import: importFolders(st)},
		{Name: SectionCorrespondents, Order: 10, Export: exportEntities(st, store.Correspondents), Import: importEntities(st, store.Correspondents)},
		{Name: SectionKinds, Order: 10, Export: exportEntities(st, store.DocumentTypes), Import: importEntities(st, store.DocumentTypes)},
		{Name: SectionPeople, Order: 10, Export: exportPeople(st), Import: importPeople(st)},
		{Name: SectionFields, Order: 20, Export: exportFields(st), Import: importFields(st)},
		{Name: SectionKindFields, Order: 30, Export: exportKindFields(st), Import: importKindFields(st)},
		{Name: SectionSavedViews, Order: 40, Export: exportSavedViews(st), Import: importSavedViews(st)},
	}
}

func norm(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// --- settings

func exportSettings(st *store.Store) func(context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		all, err := st.GetSettings(ctx)
		if err != nil {
			return nil, err
		}
		out := map[string]json.RawMessage{}
		for k, v := range all {
			if !secretSetting(k) {
				out[k] = v
			}
		}
		return out, nil
	}
}

func importSettings(st *store.Store) func(context.Context, json.RawMessage, *ImportContext) (Result, error) {
	return func(ctx context.Context, raw json.RawMessage, _ *ImportContext) (Result, error) {
		var in map[string]json.RawMessage
		var res Result
		if err := json.Unmarshal(raw, &in); err != nil {
			return res, err
		}
		patch := map[string]json.RawMessage{}
		for k, v := range in {
			if secretSetting(k) || string(v) == "null" {
				res.Skipped++
				continue
			}
			patch[k] = v
			res.Updated++
		}
		return res, st.PatchSettings(ctx, patch)
	}
}

// --- tags

type tagOut struct {
	Name   string `json:"name"`
	Color  string `json:"color,omitempty"`
	Parent string `json:"parent,omitempty"`
}

func exportTags(st *store.Store) func(context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		tags, err := st.ListTags(ctx)
		if err != nil {
			return nil, err
		}
		names := map[string]string{}
		for _, t := range tags {
			names[t.ID] = t.Name
		}
		out := make([]tagOut, 0, len(tags))
		for _, t := range tags {
			o := tagOut{Name: t.Name, Color: t.Color}
			if t.ParentID != nil {
				o.Parent = names[*t.ParentID]
			}
			out = append(out, o)
		}
		return out, nil
	}
}

func importTags(st *store.Store) func(context.Context, json.RawMessage, *ImportContext) (Result, error) {
	return func(ctx context.Context, raw json.RawMessage, _ *ImportContext) (Result, error) {
		var in []tagOut
		var res Result
		if err := json.Unmarshal(raw, &in); err != nil {
			return res, err
		}
		existing, err := st.ListTags(ctx)
		if err != nil {
			return res, err
		}
		byName := map[string]*store.Tag{}
		for _, t := range existing {
			byName[norm(t.Name)] = t
		}
		for _, t := range in {
			if strings.TrimSpace(t.Name) == "" {
				res.Skipped++
				continue
			}
			if cur, ok := byName[norm(t.Name)]; ok {
				if t.Color != "" && t.Color != cur.Color {
					c := t.Color
					if _, err := st.UpdateTag(ctx, cur.ID, nil, &c, store.Optional[string]{}); err != nil {
						res.warn("tag %q: %v", t.Name, err)
						continue
					}
					res.Updated++
				}
				continue
			}
			nt, err := st.CreateTag(ctx, t.Name, t.Color, nil)
			if err != nil {
				res.warn("tag %q: %v", t.Name, err)
				continue
			}
			byName[norm(nt.Name)] = nt
			res.Created++
		}
		// Parents in a second pass, once every tag exists.
		for _, t := range in {
			cur, ok := byName[norm(t.Name)]
			if !ok || t.Parent == "" {
				continue
			}
			parent, ok := byName[norm(t.Parent)]
			if !ok || (cur.ParentID != nil && *cur.ParentID == parent.ID) {
				continue
			}
			pid := parent.ID
			if _, err := st.UpdateTag(ctx, cur.ID, nil, nil, store.Optional[string]{Set: true, Value: &pid}); err != nil {
				res.warn("tag %q parent: %v", t.Name, err)
			}
		}
		return res, nil
	}
}

// --- folders (exported as paths like "Finance/Bank")

func exportFolders(st *store.Store) func(context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		fs, err := st.ListFolders(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(fs))
		for _, f := range fs {
			out = append(out, f.Path)
		}
		return out, nil
	}
}

func importFolders(st *store.Store) func(context.Context, json.RawMessage, *ImportContext) (Result, error) {
	return func(ctx context.Context, raw json.RawMessage, _ *ImportContext) (Result, error) {
		var in []string
		var res Result
		if err := json.Unmarshal(raw, &in); err != nil {
			return res, err
		}
		existing, err := st.ListFolders(ctx)
		if err != nil {
			return res, err
		}
		byPath := map[string]string{}
		for _, f := range existing {
			// Folder paths are stored with a leading slash; imported ones are built without.
			byPath[norm(strings.TrimPrefix(f.Path, "/"))] = f.ID
		}
		for _, p := range in {
			var parent *string
			path := ""
			for _, part := range strings.Split(p, "/") {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				if path != "" {
					path += "/"
				}
				path += part
				if id, ok := byPath[norm(path)]; ok {
					parent = &id
					continue
				}
				f, err := st.CreateFolder(ctx, part, parent)
				if err != nil {
					res.warn("folder %q: %v", path, err)
					break
				}
				byPath[norm(path)] = f.ID
				id := f.ID
				parent = &id
				res.Created++
			}
		}
		return res, nil
	}
}

// --- correspondents and kinds

func exportEntities(st *store.Store, table string) func(context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		es, err := st.ListEntities(ctx, table)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(es))
		for _, e := range es {
			out = append(out, e.Name)
		}
		return out, nil
	}
}

func importEntities(st *store.Store, table string) func(context.Context, json.RawMessage, *ImportContext) (Result, error) {
	return func(ctx context.Context, raw json.RawMessage, _ *ImportContext) (Result, error) {
		var in []string
		var res Result
		if err := json.Unmarshal(raw, &in); err != nil {
			return res, err
		}
		existing, err := st.ListEntities(ctx, table)
		if err != nil {
			return res, err
		}
		have := map[string]bool{}
		for _, e := range existing {
			have[norm(e.Name)] = true
		}
		for _, name := range in {
			if strings.TrimSpace(name) == "" || have[norm(name)] {
				res.Skipped++
				continue
			}
			if _, err := st.CreateEntity(ctx, table, name); err != nil {
				res.warn("%q: %v", name, err)
				continue
			}
			have[norm(name)] = true
			res.Created++
		}
		return res, nil
	}
}

// --- people (entities)

type personOut struct {
	Name         string `json:"name"`
	Type         string `json:"type,omitempty"`
	Color        string `json:"color,omitempty"`
	Relationship string `json:"relationship,omitempty"`
}

func exportPeople(st *store.Store) func(context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		ps, err := st.ListPeople(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]personOut, 0, len(ps))
		for _, p := range ps {
			out = append(out, personOut{Name: p.Name, Type: p.Type, Color: p.Color, Relationship: p.Relationship})
		}
		return out, nil
	}
}

func importPeople(st *store.Store) func(context.Context, json.RawMessage, *ImportContext) (Result, error) {
	return func(ctx context.Context, raw json.RawMessage, _ *ImportContext) (Result, error) {
		var in []personOut
		var res Result
		if err := json.Unmarshal(raw, &in); err != nil {
			return res, err
		}
		existing, err := st.ListPeople(ctx)
		if err != nil {
			return res, err
		}
		byName := map[string]*store.Person{}
		for _, p := range existing {
			byName[norm(p.Name)] = p
		}
		for _, p := range in {
			if cur, ok := byName[norm(p.Name)]; ok {
				if (p.Color != "" && p.Color != cur.Color) || p.Relationship != cur.Relationship || (p.Type != "" && p.Type != cur.Type) {
					patch := store.PersonPatch{Relationship: &p.Relationship}
					if p.Color != "" {
						patch.Color = &p.Color
					}
					if p.Type != "" {
						patch.Type = &p.Type
					}
					if _, err := st.UpdatePerson(ctx, cur.ID, patch); err != nil {
						res.warn("person %q: %v", p.Name, err)
						continue
					}
					res.Updated++
				}
				continue
			}
			np, err := st.CreatePerson(ctx, &store.Person{Name: p.Name, Type: p.Type, Color: p.Color, Relationship: p.Relationship})
			if err != nil {
				res.warn("person %q: %v", p.Name, err)
				continue
			}
			byName[norm(np.Name)] = np
			res.Created++
		}
		return res, nil
	}
}

// --- custom fields

type fieldOut struct {
	Key         string             `json:"key"`
	Name        string             `json:"name"`
	Type        store.FieldType    `json:"type"`
	Options     store.FieldOptions `json:"options"`
	Description string             `json:"description,omitempty"`
}

func exportFields(st *store.Store) func(context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		fs, err := st.ListFieldDefinitions(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]fieldOut, 0, len(fs))
		for _, f := range fs {
			out = append(out, fieldOut{Key: f.Key, Name: f.Name, Type: f.Type, Options: f.Options, Description: f.Description})
		}
		return out, nil
	}
}

func importFields(st *store.Store) func(context.Context, json.RawMessage, *ImportContext) (Result, error) {
	return func(ctx context.Context, raw json.RawMessage, _ *ImportContext) (Result, error) {
		var in []fieldOut
		var res Result
		if err := json.Unmarshal(raw, &in); err != nil {
			return res, err
		}
		for _, f := range in {
			cur, err := st.GetFieldDefinition(ctx, f.Key)
			if errors.Is(err, store.ErrNotFound) {
				if _, err := st.CreateFieldDefinition(ctx, &store.FieldDefinition{Key: f.Key, Name: f.Name, Type: f.Type, Options: f.Options, Description: f.Description}); err != nil {
					res.warn("field %q: %v", f.Key, err)
					continue
				}
				res.Created++
				continue
			} else if err != nil {
				return res, err
			}
			p := store.FieldDefinitionPatch{Name: &f.Name, Options: &f.Options, Description: &f.Description}
			if f.Type != cur.Type {
				p.Type = &f.Type
			}
			if _, err := st.UpdateFieldDefinition(ctx, cur.ID, p); err != nil {
				res.warn("field %q: %v", f.Key, err)
				continue
			}
			res.Updated++
		}
		return res, nil
	}
}

// --- kind field templates: {"Invoice": [{"field": "due_date", "required": true}]}

type kindFieldOut struct {
	Field    string `json:"field"`
	Required bool   `json:"required,omitempty"`
}

func exportKindFields(st *store.Store) func(context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		all, err := st.ListAllKindFields(ctx)
		if err != nil {
			return nil, err
		}
		kinds, err := st.ListEntities(ctx, store.DocumentTypes)
		if err != nil {
			return nil, err
		}
		fields, err := st.ListFieldDefinitions(ctx)
		if err != nil {
			return nil, err
		}
		keys := map[string]string{}
		for _, f := range fields {
			keys[f.ID] = f.Key
		}
		out := map[string][]kindFieldOut{}
		for _, k := range kinds {
			list := all[k.ID]
			if len(list) == 0 {
				continue
			}
			items := make([]kindFieldOut, 0, len(list))
			for _, kf := range list {
				items = append(items, kindFieldOut{Field: keys[kf.FieldID], Required: kf.Required})
			}
			out[k.Name] = items
		}
		return out, nil
	}
}

func importKindFields(st *store.Store) func(context.Context, json.RawMessage, *ImportContext) (Result, error) {
	return func(ctx context.Context, raw json.RawMessage, _ *ImportContext) (Result, error) {
		var in map[string][]kindFieldOut
		var res Result
		if err := json.Unmarshal(raw, &in); err != nil {
			return res, err
		}
		kinds, err := st.ListEntities(ctx, store.DocumentTypes)
		if err != nil {
			return res, err
		}
		byName := map[string]string{}
		for _, k := range kinds {
			byName[norm(k.Name)] = k.ID
		}
		for name, items := range in {
			kid, ok := byName[norm(name)]
			if !ok {
				res.warn("kind %q does not exist", name)
				res.Skipped++
				continue
			}
			list := make([]store.KindField, 0, len(items))
			for i, it := range items {
				f, err := st.GetFieldDefinition(ctx, it.Field)
				if err != nil {
					res.warn("kind %q: field %q does not exist", name, it.Field)
					continue
				}
				list = append(list, store.KindField{FieldID: f.ID, Required: it.Required, Position: i})
			}
			if err := st.SetKindFields(ctx, kid, list); err != nil {
				res.warn("kind %q: %v", name, err)
				continue
			}
			res.Updated++
		}
		return res, nil
	}
}

// --- saved views. Query values that are entity IDs are exported as
// "~type:name" references and resolved again on import.

type savedViewOut struct {
	Name           string `json:"name"`
	Query          string `json:"query"`
	View           string `json:"view,omitempty"`
	Icon           string `json:"icon,omitempty"`
	ShowInSidebar  bool   `json:"showInSidebar"`
	PinToDashboard bool   `json:"pinToDashboard"`
	Position       int    `json:"position"`
}

type refIndex struct {
	byID   map[string]string // id -> "~type:name"
	byName map[string]string // "~type:name" (lowercased) -> id
}

func buildRefs(ctx context.Context, st *store.Store) (*refIndex, error) {
	ix := &refIndex{byID: map[string]string{}, byName: map[string]string{}}
	add := func(typ, id, name string) {
		ref := "~" + typ + ":" + name
		ix.byID[id] = ref
		ix.byName[strings.ToLower(ref)] = id
	}
	tags, err := st.ListTags(ctx)
	if err != nil {
		return nil, err
	}
	for _, t := range tags {
		add("tag", t.ID, t.Name)
	}
	folders, err := st.ListFolders(ctx)
	if err != nil {
		return nil, err
	}
	for _, f := range folders {
		add("folder", f.ID, f.Path)
	}
	for typ, table := range map[string]string{"correspondent": store.Correspondents, "kind": store.DocumentTypes} {
		es, err := st.ListEntities(ctx, table)
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			add(typ, e.ID, e.Name)
		}
	}
	people, err := st.ListPeople(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range people {
		add("person", p.ID, p.Name)
	}
	return ix, nil
}

func (ix *refIndex) mapQuery(q string, toRef bool) string {
	vals, err := url.ParseQuery(strings.TrimPrefix(q, "?"))
	if err != nil {
		return q
	}
	for k, vs := range vals {
		for i, v := range vs {
			if toRef {
				if ref, ok := ix.byID[v]; ok {
					vs[i] = ref
				}
			} else if strings.HasPrefix(v, "~") {
				if id, ok := ix.byName[strings.ToLower(v)]; ok {
					vs[i] = id
				}
			}
		}
		vals[k] = vs
	}
	return vals.Encode()
}

func exportSavedViews(st *store.Store) func(context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		views, err := st.ListSavedViews(ctx, UserFrom(ctx))
		if err != nil {
			return nil, err
		}
		ix, err := buildRefs(ctx, st)
		if err != nil {
			return nil, err
		}
		out := make([]savedViewOut, 0, len(views))
		for _, v := range views {
			out = append(out, savedViewOut{Name: v.Name, Query: ix.mapQuery(v.Query, true), View: v.View, Icon: v.Icon,
				ShowInSidebar: v.ShowInSidebar, PinToDashboard: v.PinToDashboard, Position: v.Position})
		}
		return out, nil
	}
}

func importSavedViews(st *store.Store) func(context.Context, json.RawMessage, *ImportContext) (Result, error) {
	return func(ctx context.Context, raw json.RawMessage, ic *ImportContext) (Result, error) {
		var in []savedViewOut
		var res Result
		if err := json.Unmarshal(raw, &in); err != nil {
			return res, err
		}
		ix, err := buildRefs(ctx, st)
		if err != nil {
			return res, err
		}
		existing, err := st.ListSavedViews(ctx, ic.UserID)
		if err != nil {
			return res, err
		}
		byName := map[string]*store.SavedView{}
		for _, v := range existing {
			byName[norm(v.Name)] = v
		}
		var owner *string
		if ic.UserID != "" {
			owner = &ic.UserID
		}
		for _, v := range in {
			q := ix.mapQuery(v.Query, false)
			if cur, ok := byName[norm(v.Name)]; ok {
				p := store.SavedViewPatch{Query: &q, View: &v.View, Icon: &v.Icon, ShowInSidebar: &v.ShowInSidebar, PinToDashboard: &v.PinToDashboard, Position: &v.Position}
				if _, err := st.UpdateSavedView(ctx, cur.ID, ic.UserID, p); err != nil {
					res.warn("view %q: %v", v.Name, err)
					continue
				}
				res.Updated++
				continue
			}
			if _, err := st.CreateSavedView(ctx, &store.SavedView{Name: v.Name, Query: q, View: v.View, Icon: v.Icon,
				ShowInSidebar: v.ShowInSidebar, PinToDashboard: v.PinToDashboard, Position: v.Position, OwnerID: owner}); err != nil {
				res.warn("view %q: %v", v.Name, err)
				continue
			}
			res.Created++
		}
		return res, nil
	}
}
