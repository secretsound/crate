package ai

import "sort"

// rrfK is the reciprocal-rank-fusion constant. A document that ranks well in
// both full-text and vector results outranks one that ranks well in only one.
const rrfK = 60

// MergeHybrid combines two ranked id lists (best first) with reciprocal rank
// fusion. Ids that appear in both lists sort ahead of ids that appear in one.
// The result is truncated to limit. An empty input list contributes nothing,
// so hybrid search with no embeddings keeps keyword order.
func MergeHybrid(keyword, vector []string, limit int) []string {
	if limit < 1 {
		return nil
	}
	scores := map[string]float64{}
	add := func(ids []string) {
		seen := map[string]bool{}
		for i, id := range ids {
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			scores[id] += 1 / float64(rrfK+i+1)
		}
	}
	add(keyword)
	add(vector)
	ids := make([]string, 0, len(scores))
	for id := range scores {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if scores[ids[i]] != scores[ids[j]] {
			return scores[ids[i]] > scores[ids[j]]
		}
		return ids[i] < ids[j]
	})
	if len(ids) > limit {
		ids = ids[:limit]
	}
	return ids
}
