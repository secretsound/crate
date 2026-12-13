package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// FilingRefs names taxonomy to attach to a document. Each value is an id or
// a case-insensitive name. A folder may also be a path such as /Taxes/2025.
type FilingRefs struct {
	Folder        string
	Correspondent string
	DocumentType  string
	Tags          []string
	Entities      []string
}

// Filing is FilingRefs resolved to ids.
type Filing struct {
	FolderID        *string
	CorrespondentID *string
	DocumentTypeID  *string
	TagIDs          []string
	EntityIDs       []string
}

// ResolveFiling turns names and ids into ids. An unknown name is ErrNotFound.
// A folder name that matches more than one folder is ErrInvalidInput; a path
// such as /Taxes/2025 picks one.
func (s *Store) ResolveFiling(ctx context.Context, in FilingRefs) (Filing, error) {
	var out Filing
	if ref := strings.TrimSpace(in.Folder); ref != "" {
		id, err := s.ResolveFolderID(ctx, ref)
		if err != nil {
			return Filing{}, err
		}
		out.FolderID = &id
	}
	if ref := strings.TrimSpace(in.Correspondent); ref != "" {
		id, err := s.resolveNamedID(ctx, Correspondents, "correspondent", ref)
		if err != nil {
			return Filing{}, err
		}
		out.CorrespondentID = &id
	}
	if ref := strings.TrimSpace(in.DocumentType); ref != "" {
		id, err := s.resolveNamedID(ctx, DocumentTypes, "kind", ref)
		if err != nil {
			return Filing{}, err
		}
		out.DocumentTypeID = &id
	}
	var err error
	if out.TagIDs, err = s.resolveEach(ctx, in.Tags, s.ResolveTagID); err != nil {
		return Filing{}, err
	}
	if out.EntityIDs, err = s.resolveEach(ctx, in.Entities, s.ResolvePersonID); err != nil {
		return Filing{}, err
	}
	return out, nil
}

func (s *Store) resolveEach(ctx context.Context, refs []string, resolve func(context.Context, string) (string, error)) ([]string, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(refs))
	seen := map[string]struct{}{}
	for _, ref := range refs {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			continue
		}
		id, err := resolve(ctx, ref)
		if err != nil {
			return nil, err
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}

// ResolvePersonID returns the id of an entity (person, pet, vehicle, …)
// given its id or its name.
func (s *Store) ResolvePersonID(ctx context.Context, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", fmt.Errorf("%w: entity is required", ErrInvalidInput)
	}
	if p, err := s.GetPerson(ctx, ref); err == nil {
		return p.ID, nil
	} else if !errors.Is(err, ErrNotFound) {
		return "", err
	}
	q, args := taxQuery(ctx, personSelect, taxPerson, "p", "lower(p.name) = lower(?)", ref)
	p, err := scanPerson(s.r.queryRow(ctx, q, args...))
	if errors.Is(err, ErrNotFound) {
		return "", unknownRef("entity", ref)
	}
	if err != nil {
		return "", err
	}
	return p.ID, nil
}

// ResolveTagID returns the id of a tag given its id or its name.
func (s *Store) ResolveTagID(ctx context.Context, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", fmt.Errorf("%w: tag is required", ErrInvalidInput)
	}
	if t, err := s.GetTag(ctx, ref); err == nil {
		return t.ID, nil
	} else if !errors.Is(err, ErrNotFound) {
		return "", err
	}
	q, args := taxQuery(ctx, tagSelect, taxTag, "t", "lower(t.name) = lower(?)", ref)
	t, err := scanTag(s.r.queryRow(ctx, q, args...))
	if errors.Is(err, ErrNotFound) {
		return "", unknownRef("tag", ref)
	}
	if err != nil {
		return "", err
	}
	return t.ID, nil
}

func (s *Store) resolveNamedID(ctx context.Context, table, kind, ref string) (string, error) {
	if e, err := s.GetEntity(ctx, table, ref); err == nil {
		return e.ID, nil
	} else if !errors.Is(err, ErrNotFound) {
		return "", err
	}
	q, args := taxQuery(ctx, s.entitySelect(table), entityKind(table), "e", "lower(e.name) = lower(?)", ref)
	e, err := scanEntity(s.r.queryRow(ctx, q, args...))
	if errors.Is(err, ErrNotFound) {
		return "", unknownRef(kind, ref)
	}
	if err != nil {
		return "", err
	}
	return e.ID, nil
}

// ResolveFolderID returns the id of a folder given its id, its path
// (/Taxes/2025), or a name that matches exactly one folder.
func (s *Store) ResolveFolderID(ctx context.Context, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", fmt.Errorf("%w: folder is required", ErrInvalidInput)
	}
	if f, err := s.GetFolder(ctx, ref); err == nil {
		return f.ID, nil
	} else if !errors.Is(err, ErrNotFound) {
		return "", err
	}
	folders, err := s.ListFolders(ctx)
	if err != nil {
		return "", err
	}
	want := folderPath(ref)
	var byPath, byName []*Folder
	for _, f := range folders {
		if strings.EqualFold(f.Path, want) {
			byPath = append(byPath, f)
		}
		if strings.EqualFold(f.Name, ref) {
			byName = append(byName, f)
		}
	}
	if len(byPath) == 1 {
		return byPath[0].ID, nil
	}
	if len(byName) == 1 {
		return byName[0].ID, nil
	}
	if len(byName) > 1 || len(byPath) > 1 {
		return "", fmt.Errorf("%w: folder %q matches more than one folder; pass an id or a path like /Taxes/2025", ErrInvalidInput, ref)
	}
	return "", unknownRef("folder", ref)
}

func folderPath(ref string) string {
	ref = strings.TrimSpace(ref)
	ref = strings.TrimRight(ref, "/")
	if ref == "" {
		return ""
	}
	if !strings.HasPrefix(ref, "/") {
		ref = "/" + ref
	}
	return ref
}

func unknownRef(kind, ref string) error {
	return fmt.Errorf("%w: unknown %s %q", ErrNotFound, kind, ref)
}
