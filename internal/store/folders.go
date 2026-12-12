package store

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"
)

const folderSelect = `SELECT f.id, f.name, f.parent_id, f.path, f.id_path, f.created_at, f.space_id,
	(SELECT COUNT(*) FROM documents d WHERE d.folder_id = f.id AND d.deleted_at IS NULL{DV})
	FROM folders f`

func scanFolder(row scanner) (*Folder, error) {
	var (
		f  Folder
		ct nullTime
	)
	if err := row.Scan(&f.ID, &f.Name, &f.ParentID, &f.Path, &f.IDPath, &ct, &f.SpaceID, &f.DocumentCount); err != nil {
		return nil, mapErr(err)
	}
	f.CreatedAt = ct.Time
	return &f, nil
}

// ValidateFolderName checks a folder name and returns it trimmed.
func ValidateFolderName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("%w: folder name is required", ErrInvalidInput)
	}
	if strings.Contains(name, "/") {
		return "", fmt.Errorf("%w: folder name cannot contain '/'", ErrInvalidInput)
	}
	if utf8.RuneCountInString(name) > 255 {
		return "", fmt.Errorf("%w: folder name too long", ErrInvalidInput)
	}
	return name, nil
}

// ListFolders returns every folder ordered by path.
func (s *Store) ListFolders(ctx context.Context) ([]*Folder, error) {
	q, args := taxQuery(ctx, folderSelect, taxFolder, "f", "")
	rows, err := s.r.query(ctx, q+` ORDER BY lower(f.path)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Folder{}
	for rows.Next() {
		f, err := scanFolder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) GetFolder(ctx context.Context, id string) (*Folder, error) {
	return getFolder(ctx, s.r, id)
}

func getFolder(ctx context.Context, r runner, id string) (*Folder, error) {
	q, args := taxQuery(ctx, folderSelect, taxFolder, "f", "f.id = ?", id)
	return scanFolder(r.queryRow(ctx, q, args...))
}

// CreateFolder creates a folder under parentID (nil for root).
func (s *Store) CreateFolder(ctx context.Context, name string, parentID *string) (*Folder, error) {
	name, err := ValidateFolderName(name)
	if err != nil {
		return nil, err
	}
	var f *Folder
	err = s.tx(ctx, func(r runner) error {
		var err error
		f, err = createFolder(ctx, r, name, parentID)
		return err
	})
	return f, err
}

func createFolder(ctx context.Context, r runner, name string, parentID *string) (*Folder, error) {
	id := NewID()
	idPath, path := "/"+id+"/", "/"+name
	if parentID != nil {
		parent, err := getFolder(ctx, r, *parentID)
		if err != nil {
			if err == ErrNotFound {
				return nil, fmt.Errorf("%w: parent folder not found", ErrInvalidRef)
			}
			return nil, err
		}
		idPath = parent.IDPath + id + "/"
		path = parent.Path + "/" + name
	}
	t := now()
	var spaceID *string
	if parentID != nil {
		if parent, err := getFolder(ctx, r, *parentID); err == nil {
			spaceID = parent.SpaceID
		}
	}
	if _, err := r.exec(ctx, `INSERT INTO folders (id, name, parent_id, id_path, path, space_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, name, parentID, idPath, path, spaceID, tsFor(r.d, t), tsFor(r.d, t)); err != nil {
		return nil, mapErr(err)
	}
	if spaceID == nil {
		scopeNew(ctx, r, "folders", id)
	}
	return getFolder(ctx, r, id)
}

// EnsureFolderPath returns the folder at the given name path (e.g.
// ["Taxes", "2025"]), creating missing segments.
func (s *Store) EnsureFolderPath(ctx context.Context, names []string) (*Folder, error) {
	var f *Folder
	err := s.tx(ctx, func(r runner) error {
		var parentID *string
		for _, raw := range names {
			name, err := ValidateFolderName(raw)
			if err != nil {
				return err
			}
			var id string
			vis := taxVis(ctx, taxFolder, "folders")
			q := `SELECT id FROM folders WHERE lower(name) = lower(?) AND parent_id IS NULL AND ` + vis.SQL
			args := append([]any{name}, vis.Args...)
			if parentID != nil {
				q = `SELECT id FROM folders WHERE lower(name) = lower(?) AND parent_id = ? AND ` + vis.SQL
				args = append([]any{name, *parentID}, vis.Args...)
			}
			err = r.queryRow(ctx, q, args...).Scan(&id)
			switch mapErr(err) {
			case nil:
				f, err = getFolder(ctx, r, id)
			case ErrNotFound:
				f, err = createFolder(ctx, r, name, parentID)
			}
			if err != nil {
				return err
			}
			parentID = &f.ID
		}
		return nil
	})
	return f, err
}

// UpdateFolder renames and/or moves a folder. When moveTo.Set is true the
// folder is moved under moveTo.Value (nil means root). Descendant paths are
// rewritten in the same transaction. Moving a folder into itself or one of
// its descendants returns ErrCycle.
func (s *Store) UpdateFolder(ctx context.Context, id string, name *string, moveTo Optional[string]) (*Folder, error) {
	var out *Folder
	err := s.tx(ctx, func(r runner) error {
		if err := taxEditable(ctx, r, "folders", taxFolder, id); err != nil {
			return err
		}
		f, err := getFolder(ctx, r, id)
		if err != nil {
			return err
		}
		newName := f.Name
		if name != nil {
			if newName, err = ValidateFolderName(*name); err != nil {
				return err
			}
		}
		newParent := f.ParentID
		if moveTo.Set {
			newParent = moveTo.Value
		}

		parentIDPath, parentPath := "/", ""
		if newParent != nil {
			if *newParent == f.ID {
				return ErrCycle
			}
			p, err := getFolder(ctx, r, *newParent)
			if err != nil {
				if err == ErrNotFound {
					return fmt.Errorf("%w: parent folder not found", ErrInvalidRef)
				}
				return err
			}
			if strings.HasPrefix(p.IDPath, f.IDPath) {
				return ErrCycle
			}
			parentIDPath, parentPath = p.IDPath, p.Path
		}
		newIDPath := parentIDPath + f.ID + "/"
		newPath := parentPath + "/" + newName

		t := tsFor(r.d, now())
		if _, err := r.exec(ctx, `UPDATE folders SET name = ?, parent_id = ?, id_path = ?, path = ?, updated_at = ? WHERE id = ?`,
			newName, newParent, newIDPath, newPath, t, f.ID); err != nil {
			return mapErr(err)
		}
		if newIDPath != f.IDPath || newPath != f.Path {
			// Rewrite descendants: replace the old prefixes with the new ones.
			oldIDLen := utf8.RuneCountInString(f.IDPath)
			oldPathLen := utf8.RuneCountInString(f.Path)
			if _, err := r.exec(ctx, `UPDATE folders
				SET id_path = ? || substr(id_path, ?), path = ? || substr(path, ?), updated_at = ?
				WHERE id_path LIKE ? AND id <> ?`,
				newIDPath, oldIDLen+1, newPath, oldPathLen+1, t, f.IDPath+"%", f.ID); err != nil {
				return mapErr(err)
			}
		}
		out, err = getFolder(ctx, r, f.ID)
		return err
	})
	return out, err
}

// DeleteFolder deletes a folder and all its descendants. Documents inside
// become unfiled. It returns the IDs of affected documents.
func (s *Store) DeleteFolder(ctx context.Context, id string) ([]string, error) {
	var docIDs []string
	err := s.tx(ctx, func(r runner) error {
		if err := taxEditable(ctx, r, "folders", taxFolder, id); err != nil {
			return err
		}
		f, err := getFolder(ctx, r, id)
		if err != nil {
			return err
		}
		like := f.IDPath + "%"
		rows, err := r.query(ctx, `SELECT id FROM documents WHERE folder_id IN (SELECT id FROM folders WHERE id_path LIKE ?)`, like)
		if err != nil {
			return err
		}
		for rows.Next() {
			var d string
			if err := rows.Scan(&d); err != nil {
				rows.Close()
				return err
			}
			docIDs = append(docIDs, d)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if _, err := r.exec(ctx, `UPDATE documents SET folder_id = NULL, updated_at = ?
			WHERE folder_id IN (SELECT id FROM folders WHERE id_path LIKE ?)`, tsFor(r.d, now()), like); err != nil {
			return err
		}
		_, err = r.exec(ctx, `DELETE FROM folders WHERE id_path LIKE ?`, like)
		return err
	})
	return docIDs, err
}
