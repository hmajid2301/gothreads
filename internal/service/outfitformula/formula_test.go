package outfitformula_test

import (
	"slices"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	f "gothreads/internal/service/outfitformula"
)

func TestUnitCount(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		pieces    []f.Piece
		overrides []f.Override
		want      f.Result
	}{
		{
			name:   "top bottom shoes",
			pieces: []f.Piece{top(1, "Navy"), bottom(2, "White"), shoes(3, "Black")},
			want:   f.Result{Valid: 1, Good: 1},
		},
		{
			name:   "dress and shoes",
			pieces: []f.Piece{dress(1, "Red"), shoes(2, "Pink")},
			want:   f.Result{Valid: 1, Good: 1},
		},
		{
			name:   "every combination is counted",
			pieces: []f.Piece{top(1, "Navy"), top(2, "White"), bottom(3, "Grey"), bottom(4, "Beige"), shoes(5, ""), shoes(6, ""), dress(7, "")},
			want:   f.Result{Valid: 10, Good: 10},
		},
		{
			name:   "layers do not multiply",
			pieces: []f.Piece{top(1, "Navy"), bottom(2, "White"), shoes(3, ""), layer(4, ""), layer(5, "")},
			want:   f.Result{Valid: 1, Good: 1, Layers: 2},
		},
		{
			name:   "missing shoes makes nothing",
			pieces: []f.Piece{top(1, "Navy"), bottom(2, "White"), dress(3, "")},
			want:   f.Result{},
		},
		{
			name:   "seasons overlap",
			pieces: []f.Piece{seasons(top(1, ""), "spring", "summer"), seasons(bottom(2, ""), "summer"), shoes(3, "")},
			want:   f.Result{Valid: 1, Good: 1},
		},
		{
			name: "seasons must be common to every item, not pairwise",
			pieces: []f.Piece{
				seasons(top(1, ""), "spring", "summer"),
				seasons(bottom(2, ""), "summer", "autumn"),
				seasons(shoes(3, ""), "autumn", "spring"),
			},
			want: f.Result{Rejected: f.Rejections{Season: 1}},
		},
		{
			name:   "untagged items pass the season rule",
			pieces: []f.Piece{seasons(top(1, ""), "winter"), bottom(2, ""), seasons(shoes(3, ""), "winter")},
			want:   f.Result{Valid: 1, Good: 1},
		},
		{
			name:   "formality within one level",
			pieces: []f.Piece{formal(top(1, ""), "casual"), formal(bottom(2, ""), "smart_casual"), shoes(3, "")},
			want:   f.Result{Valid: 1, Good: 1},
		},
		{
			name:   "formality two apart rejects",
			pieces: []f.Piece{formal(top(1, ""), "casual"), bottom(2, ""), formal(shoes(3, ""), "smart")},
			want:   f.Result{Rejected: f.Rejections{Formality: 1}},
		},
		{
			name:   "unset formality matches anything",
			pieces: []f.Piece{formal(top(1, ""), "formal"), bottom(2, ""), shoes(3, "")},
			want:   f.Result{Valid: 1, Good: 1},
		},
		{
			name:   "two patterned clothing pieces reject",
			pieces: []f.Piece{top(1, "Pattern"), bottom(2, "Stripes"), shoes(3, "")},
			want:   f.Result{Rejected: f.Rejections{Pattern: 1}},
		},
		{
			name:   "patterned shoes pass",
			pieces: []f.Piece{top(1, "Pattern"), bottom(2, "Navy"), shoes(3, "Stripes")},
			want:   f.Result{Valid: 1, Good: 1},
		},
		{
			name:   "colour clash rejects",
			pieces: []f.Piece{top(1, "Red"), bottom(2, "Pink"), shoes(3, "")},
			want:   f.Result{Rejected: f.Rejections{Colour: 1}},
		},
		{
			name:   "neutral piece passes colour",
			pieces: []f.Piece{top(1, ""), bottom(2, "Red"), shoes(3, "")},
			want:   f.Result{Valid: 1, Good: 1},
		},
		{
			name:   "shoes are not colour checked",
			pieces: []f.Piece{top(1, "Red"), bottom(2, "Navy"), shoes(3, "Pink")},
			want:   f.Result{Valid: 1, Good: 1},
		},
		{
			name:   "first failing rule wins",
			pieces: []f.Piece{seasons(top(1, "Red"), "summer"), seasons(bottom(2, "Pink"), "winter"), shoes(3, "")},
			want:   f.Result{Rejected: f.Rejections{Season: 1}},
		},
		{
			name:   "ok pair counts as ok",
			pieces: []f.Piece{top(1, "Black"), bottom(2, "Navy"), shoes(3, "")},
			want:   f.Result{Valid: 1, OK: 1},
		},
		{
			name:      "fine override turns a clash into good",
			pieces:    []f.Piece{top(1, "Red"), bottom(2, "Pink"), shoes(3, "")},
			overrides: []f.Override{{A: "Red", B: "Pink", Verdict: "fine"}},
			want:      f.Result{Valid: 1, Good: 1},
		},
		{
			name:      "override is order insensitive",
			pieces:    []f.Piece{top(1, "Red"), bottom(2, "Pink"), shoes(3, "")},
			overrides: []f.Override{{A: "Pink", B: "Red", Verdict: "fine"}},
			want:      f.Result{Valid: 1, Good: 1},
		},
		{
			name:      "clash override turns good into a clash",
			pieces:    []f.Piece{top(1, "White"), bottom(2, "Navy"), shoes(3, "")},
			overrides: []f.Override{{A: "Navy", B: "White", Verdict: "clash"}},
			want:      f.Result{Rejected: f.Rejections{Colour: 1}},
		},
		{
			name:      "pattern pair override is ignored",
			pieces:    []f.Piece{top(1, "Pattern"), bottom(2, "Navy"), shoes(3, "")},
			overrides: []f.Override{{A: "Pattern", B: "Stripes", Verdict: "fine"}},
			want:      f.Result{Valid: 1, Good: 1},
		},
		{
			name:   "layer is counted once",
			pieces: []f.Piece{top(1, ""), top(2, ""), bottom(3, ""), shoes(4, ""), layer(5, "")},
			want:   f.Result{Valid: 2, Good: 2, Layers: 1},
		},
		{
			name:   "layer rejected by season",
			pieces: []f.Piece{seasons(top(1, ""), "summer"), bottom(2, ""), shoes(3, ""), seasons(layer(4, ""), "winter")},
			want:   f.Result{Valid: 1, Good: 1},
		},
		{
			name:   "layer with no seasons passes",
			pieces: []f.Piece{seasons(top(1, ""), "summer"), bottom(2, ""), shoes(3, ""), layer(4, "")},
			want:   f.Result{Valid: 1, Good: 1, Layers: 1},
		},
		{
			name: "layer checked against the season intersection",
			pieces: []f.Piece{
				seasons(top(1, ""), "spring", "summer"), seasons(bottom(2, ""), "summer", "autumn"), shoes(3, ""),
				seasons(layer(4, ""), "spring"),
			},
			want: f.Result{Valid: 1, Good: 1},
		},
		{
			name:   "layer checked against all seasons when no core item is tagged",
			pieces: []f.Piece{top(1, ""), bottom(2, ""), shoes(3, ""), seasons(layer(4, ""), "winter")},
			want:   f.Result{Valid: 1, Good: 1, Layers: 1},
		},
		{
			name:   "layer rejected by formality",
			pieces: []f.Piece{formal(top(1, ""), "casual"), bottom(2, ""), shoes(3, ""), formal(layer(4, ""), "smart"), formal(layer(5, ""), "smart_casual")},
			want:   f.Result{Valid: 1, Good: 1, Layers: 1},
		},
		{
			name:   "layer rejected by colour",
			pieces: []f.Piece{top(1, "Navy"), bottom(2, "Red"), shoes(3, ""), layer(4, "Pink")},
			want:   f.Result{Valid: 1, Good: 1},
		},
		{
			name:   "layers ignore the pattern rule",
			pieces: []f.Piece{top(1, "Pattern"), bottom(2, "Navy"), shoes(3, ""), layer(4, "Pink")},
			want:   f.Result{Valid: 1, Good: 1, Layers: 1},
		},
		{
			name:   "patterned layer over a patterned piece is a colour clash",
			pieces: []f.Piece{top(1, "Pattern"), bottom(2, "Navy"), shoes(3, ""), layer(4, "Stripes")},
			want:   f.Result{Valid: 1, Good: 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := f.Count(f.Input{Pieces: tt.pieces, Overrides: tt.overrides})

			assert.Equal(t, tt.want, got)
			assert.Equal(t, got.Valid, got.Good+got.OK)
			assert.Equal(t, combinations(tt.pieces), got.Valid+got.Rejected.Total())
		})
	}
}

func TestUnitCountCap(t *testing.T) {
	t.Parallel()

	pieces := []f.Piece{
		top(1, "Red"), top(2, "Navy"), top(3, "White"),
		bottom(4, "Pink"), bottom(5, "Grey"), bottom(6, "Black"),
		shoes(7, ""), shoes(8, ""), layer(9, ""),
	}
	reversed := slices.Clone(pieces)
	slices.Reverse(reversed)

	got := f.Count(f.Input{Pieces: pieces, Cap: 5})
	again := f.Count(f.Input{Pieces: reversed, Cap: 5})

	assert.True(t, got.Capped)
	assert.Equal(t, 5, got.Valid)
	assert.Equal(t, got, again)
	assert.False(t, f.Count(f.Input{Pieces: pieces}).Capped)
}

func TestUnitNewCores(t *testing.T) {
	t.Parallel()

	base := []f.Piece{
		seasons(top(1, "Red"), "summer"), top(2, "Pattern"), formal(top(3, "Navy"), "casual"),
		bottom(4, "Pink"), seasons(bottom(5, "Stripes"), "winter", "summer"), formal(bottom(6, "Black"), "smart"),
		shoes(7, ""), formal(shoes(8, "Brown"), "formal"),
		dress(9, "Green"), layer(10, ""),
	}
	overrides := []f.Override{{A: "Black", B: "Navy", Verdict: "clash"}}

	tests := []struct {
		name      string
		candidate f.Piece
	}{
		{name: "top", candidate: top(20, "White")},
		{name: "patterned top", candidate: seasons(top(20, "Stripes"), "summer")},
		{name: "bottom", candidate: formal(bottom(20, "Grey"), "smart_casual")},
		{name: "clashing bottom", candidate: bottom(20, "Orange")},
		{name: "dress", candidate: dress(20, "")},
		{name: "shoes", candidate: seasons(shoes(20, "Black"), "summer")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			with := f.Count(f.Input{Pieces: append(slices.Clone(base), tt.candidate), Overrides: overrides})
			without := f.Count(f.Input{Pieces: base, Overrides: overrides})

			assert.Equal(t, with.Valid-without.Valid, f.NewCores(f.Input{Pieces: base, Overrides: overrides}, tt.candidate))
		})
	}
}

func TestUnitNewCoresEdges(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		in        f.Input
		candidate f.Piece
		want      int
	}{
		{
			name:      "piece with the candidate's ID is dropped first",
			in:        f.Input{Pieces: []f.Piece{bottom(1, "Navy"), bottom(2, "White"), shoes(3, "")}},
			candidate: top(1, "Grey"),
			want:      1,
		},
		{
			name:      "cap applies to its own count",
			in:        f.Input{Pieces: []f.Piece{bottom(1, ""), bottom(2, ""), bottom(3, ""), bottom(4, ""), shoes(5, "")}, Cap: 3},
			candidate: top(9, ""),
			want:      3,
		},
		{
			name:      "layer candidate returns zero",
			in:        f.Input{Pieces: []f.Piece{top(1, ""), bottom(2, ""), shoes(3, "")}},
			candidate: layer(9, ""),
			want:      0,
		},
		{
			name:      "fine override applies",
			in:        f.Input{Pieces: []f.Piece{bottom(1, "Pink"), shoes(2, "")}, Overrides: []f.Override{{A: "Pink", B: "Red", Verdict: "fine"}}},
			candidate: top(9, "Red"),
			want:      1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, f.NewCores(tt.in, tt.candidate))
		})
	}
}

func TestUnitPartners(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		in        f.Input
		candidate f.Piece
		want      []uuid.UUID
	}{
		{
			name:      "top pairs with the bottoms and shoes of its valid cores",
			in:        f.Input{Pieces: []f.Piece{bottom(1, "Navy"), bottom(2, "Stripes"), shoes(3, ""), top(4, "White")}},
			candidate: top(9, "Pattern"),
			want:      []uuid.UUID{id(1), id(3)},
		},
		{
			name:      "clashing colour is left out",
			in:        f.Input{Pieces: []f.Piece{bottom(1, "Red"), bottom(2, "Grey"), shoes(3, "")}},
			candidate: top(9, "Orange"),
			want:      []uuid.UUID{id(2), id(3)},
		},
		{
			name:      "shoes pair with tops, bottoms and dresses",
			in:        f.Input{Pieces: []f.Piece{top(1, ""), bottom(2, ""), dress(3, "")}},
			candidate: shoes(9, ""),
			want:      []uuid.UUID{id(1), id(2), id(3)},
		},
		{
			name:      "dress pairs with shoes",
			in:        f.Input{Pieces: []f.Piece{shoes(1, ""), top(2, "")}},
			candidate: dress(9, ""),
			want:      []uuid.UUID{id(1)},
		},
		{
			name:      "stops at the cap like NewCores",
			in:        f.Input{Pieces: []f.Piece{bottom(1, ""), bottom(2, ""), bottom(3, ""), shoes(4, "")}, Cap: 2},
			candidate: top(9, ""),
			want:      []uuid.UUID{id(1), id(4), id(2)},
		},
		{
			name:      "layer has no partners",
			in:        f.Input{Pieces: []f.Piece{top(1, ""), bottom(2, ""), shoes(3, "")}},
			candidate: layer(9, ""),
		},
		{
			name:      "no shoes means no cores",
			in:        f.Input{Pieces: []f.Piece{bottom(1, "")}},
			candidate: top(9, ""),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, f.Partners(tt.in, tt.candidate))
		})
	}
}

func id(n int) uuid.UUID {
	var u uuid.UUID
	u[15] = byte(n)
	u[14] = byte(n >> 8)
	return u
}

func piece(n int, slot f.Slot, swatch string) f.Piece {
	return f.Piece{ID: id(n), Slot: slot, Swatch: swatch}
}

func top(n int, swatch string) f.Piece    { return piece(n, f.SlotTop, swatch) }
func bottom(n int, swatch string) f.Piece { return piece(n, f.SlotBottom, swatch) }
func dress(n int, swatch string) f.Piece  { return piece(n, f.SlotDress, swatch) }
func shoes(n int, swatch string) f.Piece  { return piece(n, f.SlotShoes, swatch) }
func layer(n int, swatch string) f.Piece  { return piece(n, f.SlotLayer, swatch) }

func seasons(p f.Piece, s ...string) f.Piece {
	p.Seasons = s
	return p
}

func formal(p f.Piece, level string) f.Piece {
	p.Formality = level
	return p
}

func combinations(pieces []f.Piece) int {
	n := map[f.Slot]int{}
	for _, p := range pieces {
		n[p.Slot]++
	}
	return (n[f.SlotTop]*n[f.SlotBottom] + n[f.SlotDress]) * n[f.SlotShoes]
}
