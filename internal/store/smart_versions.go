package store

import "context"

// VersionText returns the extracted text of one version of a document. The
// current version's text is the live content; an older version's text exists
// only if it was saved when a newer version replaced it, so ok is false for
// versions that were replaced before text snapshots existed. Callers check
// that the viewer may see the document first.
func (s *Store) VersionText(ctx context.Context, docID string, version int) (text string, ok bool, err error) {
	var cur int
	if err := s.r.queryRow(ctx, `SELECT current_version FROM documents WHERE id = ?`, docID).Scan(&cur); err != nil {
		return "", false, mapErr(err)
	}
	if _, err := s.GetVersion(ctx, docID, version); err != nil {
		return "", false, err
	}
	if version == cur {
		err := s.r.queryRow(ctx, `SELECT content FROM documents WHERE id = ?`, docID).Scan(&text)
		return text, err == nil, mapErr(err)
	}
	err = s.r.queryRow(ctx, `SELECT content FROM document_version_texts WHERE document_id = ? AND version = ?`, docID, version).Scan(&text)
	if mapErr(err) == ErrNotFound {
		return "", false, nil
	}
	return text, err == nil, mapErr(err)
}
