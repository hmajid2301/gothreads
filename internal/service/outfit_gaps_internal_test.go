package service

import (
	"slices"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/ai"
	"gothreads/internal/service/outfitformula"
)

func TestUnitGapCandidates(t *testing.T) {
	t.Parallel()

	candidates := gapCandidates()

	require.Len(t, candidates, 144, "17 swatches x 4 formality levels for tops and bottoms, plus 4 each for shoes and dresses")
	perSlot := map[outfitformula.Slot]int{}
	keys := map[string]bool{}
	for _, c := range candidates {
		perSlot[c.Slot]++
		keys[gapKey(c)] = true
		if swatchless(c.Slot) {
			assert.Empty(t, c.Swatch, gapKey(c))
		} else {
			assert.NotEmpty(t, c.Swatch, gapKey(c))
		}
		assert.Nil(t, c.Seasons)
	}
	assert.Equal(t, map[outfitformula.Slot]int{
		outfitformula.SlotTop: 68, outfitformula.SlotBottom: 68, outfitformula.SlotShoes: 4, outfitformula.SlotDress: 4,
	}, perSlot)
	assert.Len(t, keys, 144, "keys are unique")
	assert.True(t, keys["bottom:Navy:smart_casual"])
	assert.True(t, keys["shoes::smart"])
}

func TestUnitParseGapKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		key     string
		want    outfitformula.Piece
		wantErr bool
	}{
		{key: "bottom:Navy:smart_casual", want: outfitformula.Piece{Slot: outfitformula.SlotBottom, Swatch: "Navy", Formality: "smart_casual"}},
		{key: "top:Light blue:casual", want: outfitformula.Piece{Slot: outfitformula.SlotTop, Swatch: "Light blue", Formality: "casual"}},
		{key: "shoes::smart", want: outfitformula.Piece{Slot: outfitformula.SlotShoes, Formality: "smart"}},
		{key: "dress::formal", want: outfitformula.Piece{Slot: outfitformula.SlotDress, Formality: "formal"}},
		{key: "shoes:Black:smart", wantErr: true},
		{key: "top::casual", wantErr: true},
		{key: "top:Teal:casual", wantErr: true},
		{key: "layer:Navy:casual", wantErr: true},
		{key: "top:Navy:black_tie", wantErr: true},
		{key: "top:Navy", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			t.Parallel()

			got, err := parseGapKey(tt.key)

			if tt.wantErr {
				require.ErrorIs(t, err, ErrInvalidGap)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.key, gapKey(got))
		})
	}
}

func TestUnitOwnedCombos(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		items []Item
		want  []string
	}{
		{name: "same slot swatch and formality", items: []Item{{Category: "Bottoms", ColorSwatch: "Navy", Formality: "smart_casual"}}, want: []string{"bottom:Navy:smart_casual"}},
		{name: "colour text fallback", items: []Item{{Category: "Tops", Color: "Midnight navy", Formality: "casual"}}, want: []string{"top:Navy:casual"}},
		{name: "shoes on formality only", items: []Item{{Category: "Shoes", ColorSwatch: "Brown", Formality: "smart"}}, want: []string{"shoes::smart"}},
		{name: "shoes without a swatch still own", items: []Item{{Category: "Shoes", Formality: "casual"}}, want: []string{"shoes::casual"}},
		{name: "suit owns a bottom", items: []Item{{Category: "Outerwear", OuterwearType: "Suit", ColorSwatch: "Grey", Formality: "formal"}}, want: []string{"bottom:Grey:formal"}},
		{name: "missing formality owns nothing", items: []Item{{Category: "Tops", ColorSwatch: "White"}}},
		{name: "missing swatch owns nothing", items: []Item{{Category: "Tops", Formality: "casual"}}},
		{name: "layers never own", items: []Item{{Category: "Outerwear", ColorSwatch: "Navy", Formality: "smart"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			owned := ownedCombos(FormulaPieces(withIDs(tt.items), FitNone))

			want := map[string]bool{}
			for _, k := range tt.want {
				want[k] = true
			}
			assert.Equal(t, want, owned)
		})
	}
}

func TestUnitScoreGapsSkipsOwnedAndZero(t *testing.T) {
	t.Parallel()

	items := withIDs([]Item{
		{Category: "Tops", ColorSwatch: "White", Formality: "casual"},
		{Category: "Bottoms", ColorSwatch: "Navy", Formality: "casual"},
		{Category: "Shoes", ColorSwatch: "White", Formality: "casual"},
	})
	in := outfitformula.Input{Pieces: FormulaPieces(items, FitNone)}

	scores := scoreGaps(in)

	keys := map[string]int{}
	for _, s := range scores {
		keys[gapKey(s.piece)] = s.newOutfits
		assert.Positive(t, s.newOutfits)
	}
	assert.NotContains(t, keys, "top:White:casual", "owned")
	assert.NotContains(t, keys, "bottom:Navy:casual", "owned")
	assert.NotContains(t, keys, "shoes::casual", "owned")
	assert.NotContains(t, keys, "top:White:formal", "+0: too far from casual")
	assert.Equal(t, 1, keys["bottom:Black:casual"])
	assert.Equal(t, 1, keys["shoes::smart_casual"])
}

func TestUnitScoreGapsDressesOnlyForDressWearers(t *testing.T) {
	t.Parallel()

	core := []Item{
		{Category: "Tops", ColorSwatch: "White", Formality: "casual"},
		{Category: "Bottoms", ColorSwatch: "Navy", Formality: "casual"},
		{Category: "Shoes", ColorSwatch: "White", Formality: "casual"},
	}
	tests := []struct {
		name       string
		items      []Item
		wantDress  string
		wantDresses bool
	}{
		{name: "no dresses owned", items: core},
		{name: "owns a dress", items: append(slices.Clone(core), Item{Category: "Dresses", ColorSwatch: "Black", Formality: "smart"}), wantDress: "dress::casual", wantDresses: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			scores := scoreGaps(outfitformula.Input{Pieces: FormulaPieces(withIDs(tt.items), FitNone)})

			var dresses []string
			for _, s := range scores {
				if s.piece.Slot == outfitformula.SlotDress {
					dresses = append(dresses, gapKey(s.piece))
				}
			}
			if !tt.wantDresses {
				assert.Empty(t, dresses)
				return
			}
			assert.Contains(t, dresses, tt.wantDress)
		})
	}
}

func TestUnitCompareGapTie(t *testing.T) {
	t.Parallel()

	score := func(swatch string, good, ok int) gapScore {
		return gapScore{piece: outfitformula.Piece{Slot: outfitformula.SlotBottom, Swatch: swatch}, good: good, ok: ok}
	}
	tests := []struct {
		name string
		a, b gapScore
	}{
		{name: "neutral beats more good pairs", a: score("White", 0, 3), b: score("Blue", 5, 0)},
		{name: "more good pairs", a: score("Blue", 3, 0), b: score("Green", 2, 0)},
		{name: "fewer OK pairs", a: score("Green", 2, 0), b: score("Blue", 2, 1)},
		{name: "swatch order", a: score("Blue", 2, 1), b: score("Green", 2, 1)},
		{name: "neutrals in swatch order", a: score("Beige", 0, 0), b: score("Navy", 0, 0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Negative(t, compareGapTie(tt.a, tt.b))
			assert.Positive(t, compareGapTie(tt.b, tt.a))
		})
	}
}

func TestUnitPairingsUseOverrides(t *testing.T) {
	t.Parallel()

	tops := []outfitformula.Piece{
		{Slot: outfitformula.SlotTop, Swatch: "Pink"},
		{Slot: outfitformula.SlotTop, Swatch: "Black"},
		{Slot: outfitformula.SlotBottom, Swatch: "Pink"},
	}
	red := outfitformula.Piece{Slot: outfitformula.SlotBottom, Swatch: "Red"}
	tests := []struct {
		name      string
		overrides []outfitformula.Override
		candidate outfitformula.Piece
		pieces    []outfitformula.Piece
		good, ok  int
	}{
		{name: "built-in matrix", candidate: red, pieces: tops, good: 1},
		{name: "fine override adds a good pair", overrides: []outfitformula.Override{{A: "Red", B: "Pink", Verdict: outfitformula.VerdictFine}}, candidate: red, pieces: tops, good: 2},
		{name: "no opposite pieces ties", candidate: red, pieces: tops[2:]},
		{name: "shoes never pair", candidate: outfitformula.Piece{Slot: outfitformula.SlotShoes}, pieces: tops},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			good, ok := pairings(tt.pieces, tt.candidate, outfitformula.EffectiveHarmonies(tt.overrides))

			assert.Equal(t, tt.good, good)
			assert.Equal(t, tt.ok, ok)
		})
	}
}

func TestUnitGroupGaps(t *testing.T) {
	t.Parallel()

	bottom := func(swatch, level string, n, good int) gapScore {
		return gapScore{piece: outfitformula.Piece{Slot: outfitformula.SlotBottom, Swatch: swatch, Formality: level}, newOutfits: n, good: good}
	}
	top := func(swatch, level string, n int) gapScore {
		return gapScore{piece: outfitformula.Piece{Slot: outfitformula.SlotTop, Swatch: swatch, Formality: level}, newOutfits: n}
	}
	shoes := func(level string, n int) gapScore {
		return gapScore{piece: outfitformula.Piece{Slot: outfitformula.SlotShoes, Formality: level}, newOutfits: n}
	}

	rows := groupGaps([]gapScore{
		bottom("Blue", "casual", 6, 3),
		bottom("Navy", "casual", 6, 1),
		bottom("Green", "casual", 6, 2),
		bottom("Black", "casual", 6, 1),
		bottom("Red", "casual", 4, 9),
		top("Green", "casual", 6),
		top("White", "smart", 9),
		shoes("smart", 6),
		shoes("casual", 6),
	})

	require.Len(t, rows, 5)
	assert.Equal(t, "top:White:smart", rows[0].Key, "highest +N first")
	assert.Equal(t, "bottom:Black:casual", rows[1].Key, "equal +N: bottoms before tops before shoes; neutrals lead in swatch order")
	assert.Equal(t, []string{"Navy", "Blue", "Green"}, rows[1].AlsoIn, "only equal-+N members, in tie order")
	assert.Equal(t, "Black bottoms · casual", rows[1].Name)
	assert.Equal(t, "top:Green:casual", rows[2].Key)
	assert.Equal(t, "shoes::casual", rows[3].Key, "formality order breaks slot ties")
	assert.Equal(t, "shoes::smart", rows[4].Key)
	assert.Nil(t, rows[3].AlsoIn)
	assert.Equal(t, "Casual shoes", rows[3].Name)
}

func TestUnitGroupGapsCapsRows(t *testing.T) {
	t.Parallel()

	in := outfitformula.Input{Pieces: FormulaPieces(withIDs([]Item{
		{Category: "Tops", ColorSwatch: "White"},
		{Category: "Bottoms", ColorSwatch: "Navy"},
		{Category: "Shoes"},
		{Category: "Dresses"},
	}), FitNone)}

	rows := groupGaps(scoreGaps(in))

	assert.Len(t, rows, 16, "four slots by four formality levels")
	assert.LessOrEqual(t, len(rows), MaxGaps)
}

func TestUnitGapName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		slot          outfitformula.Slot
		swatch, level string
		want          string
	}{
		{slot: outfitformula.SlotBottom, swatch: "Navy", level: "smart_casual", want: "Navy bottoms · smart casual"},
		{slot: outfitformula.SlotTop, swatch: "Light blue", level: "casual", want: "Light blue tops · casual"},
		{slot: outfitformula.SlotShoes, level: "smart", want: "Smart shoes"},
		{slot: outfitformula.SlotDress, level: "formal", want: "Formal dresses"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, GapName(tt.slot, tt.swatch, tt.level))
		})
	}
}

func TestUnitGapFingerprint(t *testing.T) {
	t.Parallel()

	rows := gapRows(12)
	reversed := make([]Gap, 10)
	for i := range 10 {
		reversed[i] = rows[9-i]
	}
	changed := gapRows(12)
	changed[3].NewOutfits++
	tailChanged := gapRows(12)
	tailChanged[11].NewOutfits++

	assert.Equal(t, gapFingerprint(rows), gapFingerprint(reversed), "stable under order and only the top 10 count")
	assert.Equal(t, gapFingerprint(rows), gapFingerprint(tailChanged))
	assert.NotEqual(t, gapFingerprint(rows), gapFingerprint(changed))
	assert.Len(t, gapFingerprint(nil), 64)
}

func TestUnitApplyGapRanking(t *testing.T) {
	t.Parallel()

	rows := gapRows(12)
	fresh := gapFingerprint(rows)
	ranked := []ai.RankedGap{
		{Key: rows[2].Key, Name: "Navy chinos", Reason: "Pairs with all your tops."},
		{Key: "dress::formal", Name: "Gown"},
		{Key: rows[0].Key, Name: "", Reason: "Basic."},
	}

	tests := []struct {
		name      string
		saved     gapRankingResult
		wantKeys  []string
		wantStale bool
	}{
		{
			name:     "fresh ranking reorders the top 10 and keeps the rest",
			saved:    gapRankingResult{Fingerprint: fresh, Ranked: ranked},
			wantKeys: []string{rows[2].Key, rows[0].Key, rows[1].Key, rows[3].Key, rows[4].Key, rows[5].Key, rows[6].Key, rows[7].Key, rows[8].Key, rows[9].Key, rows[10].Key, rows[11].Key},
		},
		{
			name:      "stale ranking keeps rule order",
			saved:     gapRankingResult{Fingerprint: "old", Ranked: ranked},
			wantKeys:  keysOf(rows),
			wantStale: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, stale := applyGapRanking(rows, tt.saved)

			assert.Equal(t, tt.wantStale, stale)
			assert.Equal(t, tt.wantKeys, keysOf(got))
			byKey := map[string]Gap{}
			for _, g := range got {
				byKey[g.Key] = g
			}
			assert.Equal(t, "Navy chinos", byKey[rows[2].Key].Name, "names are reused")
			assert.Equal(t, "Pairs with all your tops.", byKey[rows[2].Key].Reason)
			assert.Equal(t, rows[0].Name, byKey[rows[0].Key].Name, "an empty AI name keeps the generic one")
			assert.Equal(t, "Basic.", byKey[rows[0].Key].Reason)
			assert.Empty(t, byKey[rows[1].Key].Reason)
			assert.NotContains(t, byKey, "dress::formal", "unknown keys are dropped")
		})
	}
	assert.Equal(t, "Gap 0", rows[0].Name, "input rows are not changed")
}

func TestUnitMarkWanted(t *testing.T) {
	t.Parallel()

	bottoms := Gap{Key: "bottom:Navy:smart_casual", Slot: outfitformula.SlotBottom, Swatch: "Navy", Formality: "smart_casual", AlsoIn: []string{"Grey", "Blue"}}
	shoes := Gap{Key: "shoes::smart", Slot: outfitformula.SlotShoes, Formality: "smart"}
	tests := []struct {
		name         string
		want         Want
		row          Gap
		wantLead     bool
		wantWantedIn []string
	}{
		{name: "lead swatch and formality", want: Want{Category: "Bottoms", Swatch: "Navy", Formality: "smart_casual"}, row: bottoms, wantLead: true},
		{name: "chip swatch", want: Want{Category: "Bottoms", Swatch: "Blue", Formality: "smart_casual"}, row: bottoms, wantWantedIn: []string{"Blue"}},
		{name: "other formality", want: Want{Category: "Bottoms", Swatch: "Navy", Formality: "smart"}, row: bottoms},
		{name: "empty formality matches any", want: Want{Category: "Bottoms", Swatch: "Grey"}, row: bottoms, wantWantedIn: []string{"Grey"}},
		{name: "other category", want: Want{Category: "Tops", Swatch: "Navy", Formality: "smart_casual"}, row: bottoms},
		{name: "empty swatch never matches tops or bottoms", want: Want{Category: "Bottoms", Formality: "smart_casual"}, row: bottoms},
		{name: "shoes on category and formality", want: Want{Category: "Shoes", Swatch: "Brown", Formality: "smart"}, row: shoes, wantLead: true},
		{name: "empty swatch matches shoes", want: Want{Category: "Shoes"}, row: shoes, wantLead: true},
		{name: "shoes of another formality", want: Want{Category: "Shoes", Formality: "casual"}, row: shoes},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rows := []Gap{tt.row}
			markWanted(rows, []Want{tt.want})

			assert.Equal(t, tt.wantLead, rows[0].Wanted)
			assert.Equal(t, tt.wantWantedIn, rows[0].WantedIn)
		})
	}
}

func withIDs(items []Item) []Item {
	for i := range items {
		items[i].ID = uuid.Must(uuid.NewV7())
	}
	return items
}

func gapRows(n int) []Gap {
	rows := make([]Gap, n)
	for i := range rows {
		rows[i] = Gap{Key: gapKey(gapCandidates()[i]), NewOutfits: 100 - i, Name: "Gap " + string(rune('0'+i%10))}
	}
	return rows
}

func keysOf(rows []Gap) []string {
	out := make([]string, len(rows))
	for i, g := range rows {
		out[i] = g.Key
	}
	return out
}
