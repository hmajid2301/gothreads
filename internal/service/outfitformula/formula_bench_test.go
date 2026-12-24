package outfitformula_test

import (
	"testing"

	"gothreads/internal/service/colours"
	"gothreads/internal/service/formality"
	f "gothreads/internal/service/outfitformula"
)

func BenchmarkCount(b *testing.B) {
	in := benchInput()
	for b.Loop() {
		f.Count(in)
	}
}

func BenchmarkNewCores(b *testing.B) {
	in := benchInput()
	candidates := benchCandidates()
	b.ReportMetric(float64(len(candidates)), "calls/op")
	for b.Loop() {
		for _, c := range candidates {
			f.NewCores(in, c)
		}
	}
}

var benchSeasons = [][]string{
	{"spring", "summer"}, {"summer"}, {"autumn", "winter"}, {"spring", "autumn"},
	{"spring", "summer", "autumn"}, {"winter"}, {"summer", "autumn"},
}

// 60 tops, 45 bottoms + 5 suits, 10 dresses, 25 shoes, 30 layers; the 25
// accessories in the fixture never become pieces, so they are left out.
func benchInput() f.Input {
	groups := []struct {
		slot f.Slot
		n    int
	}{
		{f.SlotTop, 60}, {f.SlotBottom, 50}, {f.SlotDress, 10}, {f.SlotShoes, 25}, {f.SlotLayer, 30},
	}
	var pieces []f.Piece
	i := 0
	for _, g := range groups {
		for range g.n {
			i++
			p := f.Piece{ID: id(i), Slot: g.slot}
			if i%5 != 0 {
				p.Swatch = colours.Swatches[(i*7)%len(colours.Swatches)]
			}
			if i%5 != 1 {
				p.Formality = formality.Values[(i/3)%len(formality.Values)]
			}
			if i%5 != 2 {
				p.Seasons = benchSeasons[i%len(benchSeasons)]
			}
			pieces = append(pieces, p)
		}
	}
	return f.Input{Pieces: pieces, Overrides: []f.Override{{A: "Black", B: "Navy", Verdict: "fine"}}}
}

func benchCandidates() []f.Piece {
	var out []f.Piece
	for _, slot := range []f.Slot{f.SlotTop, f.SlotBottom, f.SlotDress, f.SlotShoes} {
		for _, s := range colours.Swatches {
			for _, level := range formality.Values {
				out = append(out, f.Piece{ID: id(1000 + len(out)), Slot: slot, Swatch: s, Formality: level})
			}
		}
	}
	return out
}
