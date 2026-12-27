package visual

import (
	"fmt"
	"math"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitCosine(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		a, b []float32
		want float32
	}{
		{name: "identical unit vectors", a: []float32{1, 0}, b: []float32{1, 0}, want: 1},
		{name: "orthogonal", a: []float32{1, 0}, b: []float32{0, 1}, want: 0},
		{name: "opposite", a: []float32{0, 1}, b: []float32{0, -1}, want: -1},
		{name: "angled", a: []float32{1, 0}, b: unit(0.8), want: 0.8},
		{name: "length mismatch", a: []float32{1, 0}, b: []float32{1}, want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.InDelta(t, tt.want, Cosine(tt.a, tt.b), 1e-6)
		})
	}
}

func TestUnitHitPool(t *testing.T) {
	t.Parallel()

	query := testItem("query", "Tops", 0)
	group := query.ID
	query.GroupID = &group
	copyOfQuery := testItem("copy", "Tops", 0)
	copyOfQuery.GroupID = &group
	draft := testItem("draft", "Tops", 0)
	draft.IsDraft = true
	archived := testItem("archived", "Tops", 0)
	archived.Archived = true
	noVector := testItem("no-vector", "Tops", 0)
	kept := testItem("kept", "Tops", 0)

	tests := []struct {
		name  string
		query service.Item
		want  []string
	}{
		{name: "excludes query, copies, drafts, archived and unembedded", query: query, want: []string{"kept"}},
		{name: "free-text query keeps every published copy", query: service.Item{}, want: []string{"query", "copy", "kept"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			items := []service.Item{query, copyOfQuery, draft, archived, noVector, kept}
			vectors := vectorsFor(vec{query, unit(1)}, vec{copyOfQuery, unit(1)}, vec{draft, unit(1)}, vec{archived, unit(1)}, vec{kept, unit(1)})

			pool := hitPool(items, vectors, tt.query, nil)

			var names []string
			for _, c := range pool {
				names = append(names, c.item.Name)
			}
			require.Equal(t, tt.want, names)
		})
	}
}

func TestUnitRankCopyGroups(t *testing.T) {
	t.Parallel()

	query := testItem("new oxford", "Tops", 0)
	ownGroup := query.ID
	query.GroupID = &ownGroup
	ownCopy := testItem("own copy", "Tops", 0)
	ownCopy.GroupID = &ownGroup
	socksA := testItem("socks a", "Accessories", 0)
	socks := socksA.ID
	socksA.GroupID = &socks
	socksB := testItem("socks b", "Accessories", 0)
	socksB.GroupID = &socks
	socksC := testItem("socks c", "Accessories", 0)
	socksC.GroupID = &socks
	tee := testItem("tee", "Tops", 0)
	dismissed := testItem("dismissed", "Tops", 0)
	items := []service.Item{query, ownCopy, socksA, socksB, socksC, tee, dismissed}
	vectors := vectorsFor(vec{query, unit(1)}, vec{ownCopy, unit(1)}, vec{socksA, unit(0.95)}, vec{socksB, unit(0.97)}, vec{tee, unit(0.9)}, vec{dismissed, unit(0.99)})

	tests := []struct {
		name       string
		query      service.Item
		skip       map[uuid.UUID]bool
		want       []string
		wantCopies []int
	}{
		{
			name:       "the query's group never shows and another group shows once with its count",
			query:      query,
			want:       []string{"dismissed", "socks b", "tee"},
			wantCopies: []int{1, 3, 1},
		},
		{
			name:       "a dismissed item is skipped",
			query:      query,
			skip:       map[uuid.UUID]bool{dismissed.ID: true},
			want:       []string{"socks b", "tee"},
			wantCopies: []int{3, 1},
		},
		{
			name:       "skipping one copy skips its whole group",
			query:      service.Item{},
			skip:       map[uuid.UUID]bool{socksA.ID: true, query.ID: true},
			want:       []string{"dismissed", "tee"},
			wantCopies: []int{1, 1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := collapseCopies(rank(unit(1), hitPool(items, vectors, tt.query, skippedGroups(items, tt.skip))), items)

			require.Equal(t, tt.want, names(got))
			copies := make([]int, len(got))
			for i, h := range got {
				copies[i] = h.Item.CopyCount
			}
			require.Equal(t, tt.wantCopies, copies)
		})
	}
}

func TestUnitRankRules(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		scores []scored
		rule   func([]Hit) []string
		want   []string
	}{
		{
			name:   "similar keeps the same category at 0.70 or more",
			scores: []scored{{"tee", "Tops", 0.95}, {"shirt", "Tops", 0.71}, {"polo", "Tops", 0.75}, {"knit", "Tops", 0.69}, {"jeans", "Bottoms", 0.99}},
			rule:   func(h []Hit) []string { return names(similarHits(h, "Tops")) },
			want:   []string{"tee", "polo", "shirt"},
		},
		{
			name:   "similar tops up from other categories below three",
			scores: []scored{{"tee", "Tops", 0.9}, {"jeans", "Bottoms", 0.8}, {"coat", "Outerwear", 0.6}, {"boots", "Shoes", 0.7}},
			rule:   func(h []Hit) []string { return names(similarHits(h, "Tops")) },
			want:   []string{"tee", "jeans", "boots"},
		},
		{
			name:   "similar caps at eight",
			scores: manyScores("Tops", 10, 0.9),
			rule:   func(h []Hit) []string { return names(similarHits(h, "Tops")) },
			want:   []string{"t0", "t1", "t2", "t3", "t4", "t5", "t6", "t7"},
		},
		{
			name:   "duplicate needs 0.92 and the same category, up to three",
			scores: []scored{{"a", "Tops", 0.99}, {"b", "Tops", 0.97}, {"c", "Tops", 0.95}, {"d", "Tops", 0.93}, {"e", "Bottoms", 0.99}, {"f", "Tops", 0.91}},
			rule:   func(h []Hit) []string { return names(duplicateHits(h, "Tops")) },
			want:   []string{"a", "b", "c"},
		},
		{
			name:   "text keeps 0.68 or more in any category",
			scores: []scored{{"knit", "Tops", 0.8}, {"boots", "Shoes", 0.68}, {"cap", "Accessories", 0.67}},
			rule:   func(h []Hit) []string { return names(textHits(h, nil)) },
			want:   []string{"knit", "boots"},
		},
		{
			name:   "product needs the category and 0.80, up to three",
			scores: []scored{{"a", "Shoes", 0.95}, {"b", "Shoes", 0.85}, {"c", "Shoes", 0.81}, {"d", "Shoes", 0.80}, {"e", "Shoes", 0.79}, {"f", "Tops", 0.99}},
			rule: func(h []Hit) []string {
				var out []string
				for _, id := range productHits(h, "Shoes") {
					out = append(out, nameByID(h, id))
				}
				return out
			},
			want: []string{"a", "b", "c"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pool := make([]candidate, len(tt.scores))
			for i, s := range tt.scores {
				pool[i] = candidate{item: testItem(s.name, s.category, 0), vector: unit(s.score)}
			}

			ranked := rank([]float32{1, 0}, pool)

			require.Equal(t, tt.want, tt.rule(ranked))
		})
	}
}

func TestUnitTextHitsExcludesKeywordHits(t *testing.T) {
	t.Parallel()
	knit := testItem("knit", "Tops", 0)
	scarf := testItem("scarf", "Accessories", 0)
	ranked := rank([]float32{1, 0}, []candidate{{item: knit, vector: unit(0.9)}, {item: scarf, vector: unit(0.8)}})

	hits := textHits(ranked, map[uuid.UUID]bool{knit.ID: true})

	require.Equal(t, []string{"scarf"}, names(hits))
}

func TestUnitPhotoGroups(t *testing.T) {
	t.Parallel()
	pool := []candidate{
		{item: testItem("tee", "Tops", 0), vector: unit(0.95)},
		{item: testItem("boots", "Shoes", 0), vector: unit(0.9)},
		{item: testItem("shirt", "Tops", 0), vector: unit(0.85)},
		{item: testItem("cap", "Accessories", 0), vector: unit(0.69)},
	}

	groups := photoGroups(rank([]float32{1, 0}, pool))

	require.Len(t, groups, 2)
	require.Equal(t, "Tops", groups[0].Category)
	require.Equal(t, []string{"tee", "shirt"}, names(groups[0].Hits))
	require.Equal(t, "Shoes", groups[1].Category)
	require.Equal(t, []string{"boots"}, names(groups[1].Hits))
}

func TestUnitPrefilter(t *testing.T) {
	t.Parallel()

	base := testItem("base", "Tops", 0)
	lookAlike := testItem("look-alike", "Tops", 1)
	otherTop := testItem("other-top", "Tops", 2)
	jeansA := testItem("jeans-a", "Bottoms", 3)
	jeansB := testItem("jeans-b", "Bottoms", 9)
	chinos := testItem("chinos", "Bottoms", 1)
	noVector := testItem("no-vector", "Shoes", 0)
	similarCategoryElse := testItem("similar-shoe", "Shoes", 0)

	tests := []struct {
		name       string
		candidates []service.Item
		vectors    map[uuid.UUID][]float32
		want       []string
	}{
		{
			name:       "drops look-alikes of the base in its category",
			candidates: []service.Item{lookAlike, otherTop, similarCategoryElse},
			vectors:    vectorsFor(vec{base, []float32{1, 0}}, vec{lookAlike, unit(0.75)}, vec{otherTop, unit(0.3)}, vec{similarCategoryElse, unit(0.9)}),
			want:       []string{"other-top", "similar-shoe"},
		},
		{
			name:       "collapses near-identical candidates to the most-worn, keeping order",
			candidates: []service.Item{jeansA, chinos, jeansB, noVector},
			vectors:    vectorsFor(vec{base, []float32{0, 1}}, vec{jeansA, []float32{1, 0}}, vec{jeansB, unit(0.95)}, vec{chinos, unit(0.2)}),
			want:       []string{"chinos", "jeans-b", "no-vector"},
		},
		{
			name:       "passes items through when nothing is embedded",
			candidates: []service.Item{otherTop, jeansA, noVector},
			vectors:    map[uuid.UUID][]float32{},
			want:       []string{"other-top", "jeans-a", "no-vector"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := prefilter(base, tt.candidates, tt.vectors)

			var gotNames []string
			for _, item := range got {
				gotNames = append(gotNames, item.Name)
			}
			require.Equal(t, tt.want, gotNames)
		})
	}
}

func TestUnitEmbeddingCurrent(t *testing.T) {
	t.Parallel()

	key := ModelKey{Model: "m", Dims: 2}
	base := Embedding{Model: "m", Dims: 2, ImageKey: "/images/a.png", Vector: []float32{1, 0}}

	tests := []struct {
		name     string
		mutate   func(e *Embedding)
		imageURL string
		want     bool
	}{
		{name: "current", imageURL: "/images/a.png", want: true},
		{name: "cover changed", imageURL: "/images/b.png", want: false},
		{name: "no cover", imageURL: "", mutate: func(e *Embedding) { e.ImageKey = "" }, want: false},
		{name: "model changed", imageURL: "/images/a.png", mutate: func(e *Embedding) { e.Model = "old" }, want: false},
		{name: "dims changed", imageURL: "/images/a.png", mutate: func(e *Embedding) { e.Dims = 3; e.Vector = []float32{1, 0, 0} }, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := base
			if tt.mutate != nil {
				tt.mutate(&e)
			}
			require.Equal(t, tt.want, e.Current(tt.imageURL, key))
		})
	}
}

type scored struct {
	name     string
	category string
	score    float32
}

func unit(cos float32) []float32 {
	return []float32{cos, float32(math.Sqrt(float64(1 - cos*cos)))}
}

func testItem(name, category string, wears int) service.Item {
	return service.Item{ID: uuid.NewV5(uuid.NamespaceOID, name), Name: name, Category: category, WearCount: wears}
}

type vec struct {
	item   service.Item
	vector []float32
}

func vectorsFor(in ...vec) map[uuid.UUID][]float32 {
	out := make(map[uuid.UUID][]float32, len(in))
	for _, v := range in {
		out[v.item.ID] = v.vector
	}
	return out
}

func names(hits []Hit) []string {
	var out []string
	for _, h := range hits {
		out = append(out, h.Item.Name)
	}
	return out
}

func nameByID(hits []Hit, id uuid.UUID) string {
	for _, h := range hits {
		if h.Item.ID == id {
			return h.Item.Name
		}
	}
	return ""
}

func manyScores(category string, n int, score float32) []scored {
	out := make([]scored, n)
	for i := range n {
		out[i] = scored{name: fmt.Sprintf("t%d", i), category: category, score: score - float32(i)*0.01}
	}
	return out
}
