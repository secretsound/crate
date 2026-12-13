package smart

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/store"
)

//go:embed starter/home.json
var starterJSON []byte

// starterPickerBlue is the blue swatch from the tag color picker. It is not
// in store.TagPalette; the rest of the starter colors are.
const starterPickerBlue = "#3b82f6"

// StarterKind is one document kind in the home starter set.
type StarterKind struct {
	Name        string `json:"name"`
	Sensitivity string `json:"sensitivity,omitempty"`
	Paper       string `json:"paper"`
}

// StarterTag is one tag in the home starter set.
type StarterTag struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

// StarterSet is the built-in kinds and tags for a home archive.
// Names are English because search matches the stored name.
// Kinds have no icon column, so the set does not assign icons.
type StarterSet struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Kinds       []StarterKind `json:"kinds"`
	Tags        []StarterTag  `json:"tags"`
}

// StarterItem is one kind or tag, and whether the archive already has it.
type StarterItem struct {
	Name   string `json:"name"`
	Exists bool   `json:"exists"`
}

// StarterReport is what applying (or previewing) the starter set would change.
// Existing kinds and tags are never renamed, recolored or reconfigured.
type StarterReport struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Kinds       []StarterItem `json:"kinds"`
	Tags        []StarterItem `json:"tags"`
	KindsAdded  int           `json:"kindsAdded"`
	TagsAdded   int           `json:"tagsAdded"`
	Present     int           `json:"present"`
	Added       int           `json:"added"`
}

var (
	starterOnce sync.Once
	starterSet  *StarterSet
	starterErr  error
)

// HomeStarter returns the shipped starter set.
func HomeStarter() (*StarterSet, error) {
	starterOnce.Do(func() {
		var s StarterSet
		if err := json.Unmarshal(starterJSON, &s); err != nil {
			starterErr = fmt.Errorf("starter set: %w", err)
			return
		}
		if err := validateStarter(&s); err != nil {
			starterErr = err
			return
		}
		starterSet = &s
	})
	return starterSet, starterErr
}

func validateStarter(s *StarterSet) error {
	if s.ID == "" || len(s.Kinds) == 0 || len(s.Tags) == 0 {
		return fmt.Errorf("starter set is empty")
	}
	seenK := map[string]bool{}
	for _, k := range s.Kinds {
		key := lower(k.Name)
		if key == "" || seenK[key] {
			return fmt.Errorf("starter set: duplicate or empty kind %q", k.Name)
		}
		seenK[key] = true
		if k.Sensitivity != "" {
			if _, ok := access.ParseSensitivity(k.Sensitivity); !ok {
				return fmt.Errorf("starter set: kind %q has bad sensitivity", k.Name)
			}
		}
		if !store.ValidPaper(k.Paper) {
			return fmt.Errorf("starter set: kind %q has bad paper status", k.Name)
		}
	}
	seenT := map[string]bool{}
	for _, t := range s.Tags {
		key := lower(t.Name)
		if key == "" || seenT[key] {
			return fmt.Errorf("starter set: duplicate or empty tag %q", t.Name)
		}
		seenT[key] = true
		if !knownStarterColor(t.Color) {
			return fmt.Errorf("starter set: tag %q color %s is not in the palette", t.Name, t.Color)
		}
	}
	return nil
}

func knownStarterColor(c string) bool {
	for _, p := range store.TagPalette {
		if strings.EqualFold(p, c) {
			return true
		}
	}
	return strings.EqualFold(c, starterPickerBlue)
}

// PreviewStarter reports what the starter set would add. It writes nothing.
func PreviewStarter(ctx context.Context, st *store.Store) (*StarterReport, error) {
	set, err := HomeStarter()
	if err != nil {
		return nil, err
	}
	return planStarter(ctx, st, set)
}

// ApplyStarter adds kinds and tags the archive does not already have.
// Match is by name, ignoring case. A kind or tag that already exists is left
// exactly as it is, including a customized color, sensitivity or paper default.
func ApplyStarter(ctx context.Context, st *store.Store) (*StarterReport, error) {
	set, err := HomeStarter()
	if err != nil {
		return nil, err
	}
	rep, err := planStarter(ctx, st, set)
	if err != nil {
		return nil, err
	}
	haveKinds := map[string]string{}
	kinds, err := st.ListEntities(ctx, store.DocumentTypes)
	if err != nil {
		return nil, err
	}
	for _, k := range kinds {
		haveKinds[lower(k.Name)] = k.ID
	}
	for _, k := range set.Kinds {
		if _, ok := haveKinds[lower(k.Name)]; ok {
			continue
		}
		ent, err := st.CreateEntity(ctx, store.DocumentTypes, k.Name)
		if err != nil {
			return nil, err
		}
		haveKinds[lower(k.Name)] = ent.ID
		sens := access.Normal
		if k.Sensitivity != "" {
			parsed, ok := access.ParseSensitivity(k.Sensitivity)
			if !ok {
				return nil, fmt.Errorf("%w: sensitivity for %s", store.ErrInvalidInput, k.Name)
			}
			sens = parsed
		}
		if sens != access.Normal {
			if _, err := st.SetKindSensitivity(ctx, ent.ID, sens); err != nil {
				return nil, err
			}
		}
		if _, err := st.PutRetentionPolicy(ctx, store.RetentionPolicy{
			DocumentTypeID: ent.ID,
			KeepYears:      0,
			Basis:          store.RetentionBasisDocumentDate,
			Action:         store.RetentionReview,
			PaperDefault:   k.Paper,
		}); err != nil {
			return nil, err
		}
	}
	haveTags := map[string]bool{}
	tags, err := st.ListTags(ctx)
	if err != nil {
		return nil, err
	}
	for _, t := range tags {
		haveTags[lower(t.Name)] = true
	}
	for _, t := range set.Tags {
		if haveTags[lower(t.Name)] {
			continue
		}
		if _, err := st.CreateTag(ctx, t.Name, t.Color, nil); err != nil {
			return nil, err
		}
		haveTags[lower(t.Name)] = true
	}
	return rep, nil
}

func planStarter(ctx context.Context, st *store.Store, set *StarterSet) (*StarterReport, error) {
	kinds, err := st.ListEntities(ctx, store.DocumentTypes)
	if err != nil {
		return nil, err
	}
	haveKinds := map[string]bool{}
	for _, k := range kinds {
		haveKinds[lower(k.Name)] = true
	}
	tags, err := st.ListTags(ctx)
	if err != nil {
		return nil, err
	}
	haveTags := map[string]bool{}
	for _, t := range tags {
		haveTags[lower(t.Name)] = true
	}
	rep := &StarterReport{
		ID: set.ID, Name: set.Name, Description: set.Description,
		Kinds: []StarterItem{}, Tags: []StarterItem{},
	}
	for _, k := range set.Kinds {
		ex := haveKinds[lower(k.Name)]
		rep.Kinds = append(rep.Kinds, StarterItem{Name: k.Name, Exists: ex})
		if ex {
			rep.Present++
		} else {
			rep.KindsAdded++
			rep.Added++
		}
	}
	for _, t := range set.Tags {
		ex := haveTags[lower(t.Name)]
		rep.Tags = append(rep.Tags, StarterItem{Name: t.Name, Exists: ex})
		if ex {
			rep.Present++
		} else {
			rep.TagsAdded++
			rep.Added++
		}
	}
	return rep, nil
}
