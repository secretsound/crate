package smart

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/crate-docs/crate/internal/configio"
	"github.com/crate-docs/crate/internal/store"
)

//go:embed packs/*.json
var packFS embed.FS

// Pack is a starter taxonomy: folders, kinds, custom fields, kind field
// templates and tags for one country. The sections use the same shapes as
// the configuration export, so applying a pack goes through configio.
type Pack struct {
	ID          string                     `json:"id"`
	Name        string                     `json:"name"`
	Description string                     `json:"description"`
	Country     string                     `json:"country"`
	Sections    map[string]json.RawMessage `json:"sections"`
}

var packOrder = []string{"us", "uk", "de"}

var (
	packOnce sync.Once
	packs    []Pack
	packErr  error
)

// Packs lists the shipped starter packs (US, UK, DE).
func Packs() ([]Pack, error) {
	packOnce.Do(func() {
		entries, err := packFS.ReadDir("packs")
		if err != nil {
			packErr = err
			return
		}
		for _, e := range entries {
			raw, err := packFS.ReadFile("packs/" + e.Name())
			if err != nil {
				packErr = err
				return
			}
			var p Pack
			if err := json.Unmarshal(raw, &p); err != nil {
				packErr = fmt.Errorf("pack %s: %w", e.Name(), err)
				return
			}
			packs = append(packs, p)
		}
		rank := func(id string) int {
			for i, o := range packOrder {
				if o == id {
					return i
				}
			}
			return len(packOrder)
		}
		sort.SliceStable(packs, func(i, j int) bool {
			if rank(packs[i].ID) != rank(packs[j].ID) {
				return rank(packs[i].ID) < rank(packs[j].ID)
			}
			return packs[i].ID < packs[j].ID
		})
	})
	return packs, packErr
}

// GetPack returns one pack, or store.ErrNotFound.
func GetPack(id string) (*Pack, error) {
	list, err := Packs()
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, store.ErrNotFound
}

// PackItem is one thing a pack would add.
type PackItem struct {
	Name string `json:"name"`
	// Exists is true when the archive already has it; applying leaves it alone.
	Exists bool `json:"exists"`
}

// PackPreview says what applying a pack would add and what is already there.
type PackPreview struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Country     string     `json:"country"`
	Folders     []PackItem `json:"folders"`
	Kinds       []PackItem `json:"kinds"`
	Fields      []PackItem `json:"fields"`
	Tags        []PackItem `json:"tags"`
	// New and Existing count the items across all four lists.
	New      int `json:"new"`
	Existing int `json:"existing"`
}

type packTag struct {
	Name   string `json:"name"`
	Color  string `json:"color,omitempty"`
	Parent string `json:"parent,omitempty"`
}

type packField struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

func lower(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// planPack compares a pack with the archive. It returns the preview and the
// configuration document to import, which holds only what is missing:
// nothing existing is renamed, recolored or re-templated, so applying is
// purely additive.
func planPack(ctx context.Context, st *store.Store, p *Pack) (*PackPreview, *configio.Document, error) {
	var tags []packTag
	var folders, kinds []string
	var fields []json.RawMessage
	kindFields := map[string]json.RawMessage{}
	for name, dst := range map[string]any{"tags": &tags, "folders": &folders, "kinds": &kinds, "fields": &fields, "kindFields": &kindFields} {
		if raw, ok := p.Sections[name]; ok {
			if err := json.Unmarshal(raw, dst); err != nil {
				return nil, nil, fmt.Errorf("pack %s: %s: %w", p.ID, name, err)
			}
		}
	}

	haveTags := map[string]bool{}
	existingTags, err := st.ListTags(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, t := range existingTags {
		haveTags[lower(t.Name)] = true
	}
	haveFolders := map[string]bool{}
	existingFolders, err := st.ListFolders(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, f := range existingFolders {
		haveFolders[lower(strings.TrimPrefix(f.Path, "/"))] = true
	}
	haveKinds := map[string]bool{}
	existingKinds, err := st.ListEntities(ctx, store.DocumentTypes)
	if err != nil {
		return nil, nil, err
	}
	for _, k := range existingKinds {
		haveKinds[lower(k.Name)] = true
	}
	haveFields := map[string]bool{}
	existingFields, err := st.ListFieldDefinitions(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, f := range existingFields {
		haveFields[lower(f.Key)] = true
	}

	pv := &PackPreview{ID: p.ID, Name: p.Name, Description: p.Description, Country: p.Country,
		Folders: []PackItem{}, Kinds: []PackItem{}, Fields: []PackItem{}, Tags: []PackItem{}}
	count := func(exists bool) {
		if exists {
			pv.Existing++
		} else {
			pv.New++
		}
	}
	doc := &configio.Document{Format: "crate-config", Version: configio.FormatVersion, Sections: map[string]json.RawMessage{}}
	put := func(name string, v any) error {
		b, err := json.Marshal(v)
		doc.Sections[name] = b
		return err
	}

	var newTags []packTag
	for _, t := range tags {
		ex := haveTags[lower(t.Name)]
		pv.Tags = append(pv.Tags, PackItem{Name: t.Name, Exists: ex})
		count(ex)
		if !ex {
			newTags = append(newTags, t)
		}
	}
	var newFolders []string
	for _, f := range folders {
		ex := haveFolders[lower(f)]
		pv.Folders = append(pv.Folders, PackItem{Name: f, Exists: ex})
		count(ex)
		if !ex {
			newFolders = append(newFolders, f)
		}
	}
	var newKinds []string
	newKindSet := map[string]bool{}
	for _, k := range kinds {
		ex := haveKinds[lower(k)]
		pv.Kinds = append(pv.Kinds, PackItem{Name: k, Exists: ex})
		count(ex)
		if !ex {
			newKinds = append(newKinds, k)
			newKindSet[lower(k)] = true
		}
	}
	var newFields []json.RawMessage
	for _, raw := range fields {
		var f packField
		if err := json.Unmarshal(raw, &f); err != nil {
			return nil, nil, fmt.Errorf("pack %s: field: %w", p.ID, err)
		}
		ex := haveFields[lower(f.Key)]
		pv.Fields = append(pv.Fields, PackItem{Name: f.Name, Exists: ex})
		count(ex)
		if !ex {
			newFields = append(newFields, raw)
		}
	}
	// Field templates only for kinds this pack creates; a kind that already
	// exists keeps the fields its owner chose.
	newKindFields := map[string]json.RawMessage{}
	for k, v := range kindFields {
		if newKindSet[lower(k)] {
			newKindFields[k] = v
		}
	}

	for _, sec := range []struct {
		name string
		n    int
		v    any
	}{
		{"tags", len(newTags), newTags},
		{"folders", len(newFolders), newFolders},
		{"kinds", len(newKinds), newKinds},
		{"fields", len(newFields), newFields},
		{"kindFields", len(newKindFields), newKindFields},
	} {
		if sec.n == 0 {
			continue
		}
		if err := put(sec.name, sec.v); err != nil {
			return nil, nil, err
		}
	}
	return pv, doc, nil
}

// PreviewPack shows what applying the pack would add.
func PreviewPack(ctx context.Context, st *store.Store, p *Pack) (*PackPreview, error) {
	pv, _, err := planPack(ctx, st, p)
	return pv, err
}

// starterPackSetting records the packs applied so far.
const starterPackSetting = "starterPacksApplied"

// AppliedPacks lists the ids of packs that were applied on this instance.
func AppliedPacks(ctx context.Context, st *store.Store) []string {
	all, err := st.GetSettings(ctx)
	if err != nil {
		return []string{}
	}
	var ids []string
	_ = json.Unmarshal(all[starterPackSetting], &ids)
	if ids == nil {
		ids = []string{}
	}
	return ids
}

// ApplyPack adds what the pack has and the archive lacks, through the
// configuration import. Existing tags, folders, kinds and fields are never
// changed or removed. The import results are keyed by section.
func ApplyPack(ctx context.Context, st *store.Store, p *Pack, userID string) (map[string]configio.Result, error) {
	_, doc, err := planPack(ctx, st, p)
	if err != nil {
		return nil, err
	}
	res := map[string]configio.Result{}
	if len(doc.Sections) > 0 {
		res, err = configio.New(st).Import(ctx, doc, nil, &configio.ImportContext{UserID: userID})
		if err != nil {
			return nil, err
		}
	}
	applied := AppliedPacks(ctx, st)
	found := false
	for _, id := range applied {
		found = found || id == p.ID
	}
	if !found {
		applied = append(applied, p.ID)
		b, _ := json.Marshal(applied)
		if err := st.PatchSettings(ctx, map[string]json.RawMessage{starterPackSetting: b}); err != nil {
			return nil, err
		}
	}
	return res, nil
}
