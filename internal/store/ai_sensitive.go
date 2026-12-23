package store

import "context"

// ExcludedFromAI reports whether AI should skip this document.
// The stored Exclude from AI switch is the choice for normal, sensitive,
// and secret documents. Sensitive and secret documents start excluded.
func (s *Store) ExcludedFromAI(ctx context.Context, d *Document) bool {
	_ = ctx
	return d == nil || d.ExcludeFromAI
}
