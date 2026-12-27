package visual

import (
	"cmp"
	"slices"
	"strings"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
)

type Hit struct {
	Item  service.Item
	Score float32
}

type HitGroup struct {
	Category string
	Hits     []Hit
}

type candidate struct {
	item   service.Item
	vector []float32
}

func Cosine(a, b []float32) float32 {
	if len(a) != len(b) {
		return 0
	}
	var dot float32
	for i := range a {
		dot += a[i] * b[i]
	}
	return dot
}

// hitPool keeps published, active items with a current embedding, minus the query item, its copies and skipped groups.
func hitPool(items []service.Item, vectors map[uuid.UUID][]float32, query service.Item, skip map[uuid.UUID]bool) []candidate {
	pool := make([]candidate, 0, len(items))
	for _, item := range items {
		vec, ok := vectors[item.ID]
		if !ok || item.IsDraft || item.Archived || item.ID == query.ID || sameGroup(item, query) || skip[groupKey(item)] {
			continue
		}
		pool = append(pool, candidate{item: item, vector: vec})
	}
	return pool
}

func groupKey(item service.Item) uuid.UUID {
	if item.GroupID != nil {
		return *item.GroupID
	}
	return item.ID
}

func skippedGroups(items []service.Item, skip map[uuid.UUID]bool) map[uuid.UUID]bool {
	if len(skip) == 0 {
		return nil
	}
	out := make(map[uuid.UUID]bool, len(skip))
	for _, item := range items {
		if skip[item.ID] {
			out[groupKey(item)] = true
		}
	}
	return out
}

// collapseCopies keeps the best-ranked hit of each copy group, carrying the group's active copy count.
func collapseCopies(ranked []Hit, items []service.Item) []Hit {
	counts := make(map[uuid.UUID]int)
	for _, item := range items {
		if !item.Archived {
			counts[groupKey(item)]++
		}
	}
	seen := make(map[uuid.UUID]bool, len(ranked))
	out := make([]Hit, 0, len(ranked))
	for _, hit := range ranked {
		key := groupKey(hit.Item)
		if seen[key] {
			continue
		}
		seen[key] = true
		hit.Item.CopyCount = max(counts[key], 1)
		out = append(out, hit)
	}
	return out
}

func sameGroup(a, b service.Item) bool {
	return (a.GroupID != nil && b.GroupID != nil && *a.GroupID == *b.GroupID) ||
		(a.GroupID != nil && *a.GroupID == b.ID) ||
		(b.GroupID != nil && *b.GroupID == a.ID)
}

func rank(query []float32, pool []candidate) []Hit {
	hits := make([]Hit, len(pool))
	for i, c := range pool {
		hits[i] = Hit{Item: c.item, Score: Cosine(query, c.vector)}
	}
	slices.SortStableFunc(hits, func(a, b Hit) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), strings.Compare(a.Item.ID.String(), b.Item.ID.String()))
	})
	return hits
}

func take(ranked []Hit, limit int, keep func(Hit) bool) []Hit {
	var out []Hit
	for _, hit := range ranked {
		if len(out) == limit {
			break
		}
		if keep(hit) {
			out = append(out, hit)
		}
	}
	return out
}

func similarHits(ranked []Hit, category string) []Hit {
	hits := take(ranked, SimilarLimit, func(h Hit) bool { return h.Item.Category == category && h.Score >= SimilarMin })
	if len(hits) >= SimilarTopUpBelow {
		return hits
	}
	return append(hits, take(ranked, SimilarLimit-len(hits), func(h Hit) bool {
		return h.Item.Category != category && h.Score >= SimilarMin
	})...)
}

func duplicateHits(ranked []Hit, category string) []Hit {
	return take(ranked, DuplicateLimit, func(h Hit) bool { return h.Item.Category == category && h.Score >= DuplicateMin })
}

func textHits(ranked []Hit, exclude map[uuid.UUID]bool) []Hit {
	return take(ranked, TextLimit, func(h Hit) bool { return h.Score >= TextMin && !exclude[h.Item.ID] })
}

func photoGroups(ranked []Hit) []HitGroup {
	var groups []HitGroup
	index := make(map[string]int)
	for _, hit := range take(ranked, PhotoLimit, func(h Hit) bool { return h.Score >= PhotoMin }) {
		i, ok := index[hit.Item.Category]
		if !ok {
			i = len(groups)
			index[hit.Item.Category] = i
			groups = append(groups, HitGroup{Category: hit.Item.Category})
		}
		groups[i].Hits = append(groups[i].Hits, hit)
	}
	return groups
}

func productHits(ranked []Hit, category string) []uuid.UUID {
	hits := take(ranked, ProductLimit, func(h Hit) bool { return h.Item.Category == category && h.Score >= ProductMin })
	ids := make([]uuid.UUID, len(hits))
	for i, hit := range hits {
		ids[i] = hit.Item.ID
	}
	return ids
}

// prefilter drops the base's look-alikes and keeps only the most-worn of each near-identical cluster,
// otherwise preserving the candidates' order. Items without an embedding pass through.
func prefilter(base service.Item, candidates []service.Item, vectors map[uuid.UUID][]float32) []service.Item {
	baseVec := vectors[base.ID]
	var kept []service.Item
	for _, item := range candidates {
		vec, ok := vectors[item.ID]
		if ok && baseVec != nil && item.Category == base.Category && Cosine(baseVec, vec) >= StyleLookAlikeMin {
			continue
		}
		kept = append(kept, item)
	}

	cluster := make([]int, len(kept))
	for i := range cluster {
		cluster[i] = i
	}
	root := func(i int) int {
		for cluster[i] != i {
			i = cluster[i]
		}
		return i
	}
	for i := range kept {
		a, ok := vectors[kept[i].ID]
		if !ok {
			continue
		}
		for j := i + 1; j < len(kept); j++ {
			if b, ok := vectors[kept[j].ID]; ok && Cosine(a, b) >= StyleClusterMin {
				cluster[root(j)] = root(i)
			}
		}
	}
	best := make(map[int]int)
	for i, item := range kept {
		r := root(i)
		if current, ok := best[r]; !ok || item.WearCount > kept[current].WearCount {
			best[r] = i
		}
	}
	out := make([]service.Item, 0, len(best))
	for i, item := range kept {
		if best[root(i)] == i {
			out = append(out, item)
		}
	}
	return out
}
