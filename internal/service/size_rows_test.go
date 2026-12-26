package service_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitSuggestSize(t *testing.T) {
	t.Parallel()

	letter := func(v string) service.Size { return service.Size{System: service.SizeLetter, Value: v} }
	owned := func(category, brand string, s service.Size, n int) service.OwnedSize {
		return service.OwnedSize{Category: category, Brand: brand, Size: s, Count: n}
	}

	tests := []struct {
		name   string
		owned  []service.OwnedSize
		want   service.SizeSuggestion
		wantOK bool
	}{
		{
			name:   "confident at 14 of 18 summed across brands",
			owned:  []service.OwnedSize{owned("Tops", "Uniqlo", letter("M"), 10), owned("Tops", "", letter("M"), 4), owned("Tops", "", letter("L"), 4)},
			want:   service.SizeSuggestion{Size: letter("M"), Count: 14, Total: 18, Confident: true},
			wantOK: true,
		},
		{
			name:   "exactly 60 percent is confident",
			owned:  []service.OwnedSize{owned("Tops", "", letter("M"), 3), owned("Tops", "", letter("L"), 2)},
			want:   service.SizeSuggestion{Size: letter("M"), Count: 3, Total: 5, Confident: true},
			wantOK: true,
		},
		{
			name:   "below 60 percent is a suggestion",
			owned:  []service.OwnedSize{owned("Tops", "", letter("M"), 5), owned("Tops", "", letter("L"), 4)},
			want:   service.SizeSuggestion{Size: letter("M"), Count: 5, Total: 9},
			wantOK: true,
		},
		{
			name:   "fewer than 3 items is a suggestion",
			owned:  []service.OwnedSize{owned("Tops", "", letter("M"), 2)},
			want:   service.SizeSuggestion{Size: letter("M"), Count: 2, Total: 2},
			wantOK: true,
		},
		{
			name:   "tie picks the smaller size",
			owned:  []service.OwnedSize{owned("Tops", "", letter("L"), 2), owned("Tops", "", letter("M"), 2)},
			want:   service.SizeSuggestion{Size: letter("M"), Count: 2, Total: 4},
			wantOK: true,
		},
		{
			name:  "other categories and systems ignored",
			owned: []service.OwnedSize{owned("Bottoms", "", letter("M"), 5), owned("Tops", "", service.Size{System: service.SizeChest, Value: "40"}, 5)},
		},
		{name: "no items"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := service.SuggestSize(tt.owned, service.SizeRowQuery{Category: "Tops", System: service.SizeLetter})

			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitSizeRows(t *testing.T) {
	t.Parallel()

	m := service.Size{System: service.SizeLetter, Value: "M"}
	l := service.Size{System: service.SizeLetter, Value: "L"}
	uk9 := service.Size{System: service.SizeUK, Value: "9"}
	eu43 := service.Size{System: service.SizeEU, Value: "43"}
	chest40 := service.Size{System: service.SizeChest, Value: "40"}
	mine := []service.MySize{
		{Category: "Tops", Size: m},
		{Category: "Tops", Brand: "Uniqlo", Size: l},
		{Category: "Shoes", Size: eu43},
		{Category: "Accessories", Size: service.Size{System: service.SizeOneSize, Value: "One size"}},
	}
	owned := []service.OwnedSize{
		{Category: "Tops", Size: chest40, Count: 2},
		{Category: "Shoes", Size: uk9, Count: 4},
	}

	rows, other := service.SizeRows(owned, mine)

	require.Len(t, rows, 5)
	assert.Equal(t, []string{"tops", "shirts", "bottoms", "shoes", "jackets"}, []string{rows[0].Key, rows[1].Key, rows[2].Key, rows[3].Key, rows[4].Key})
	assert.Equal(t, &m, rows[0].Saved)
	assert.Equal(t, []service.MySize{{Category: "Tops", Brand: "Uniqlo", Size: l}}, rows[0].Exceptions)
	assert.Nil(t, rows[0].Suggestion)
	assert.Nil(t, rows[1].Saved)
	assert.Equal(t, &service.SizeSuggestion{Size: chest40, Count: 2, Total: 2}, rows[1].Suggestion)
	assert.Equal(t, &service.SizeSuggestion{Size: uk9, Count: 4, Total: 4, Confident: true}, rows[3].Suggestion)
	assert.Equal(t, []service.MySize{mine[2], mine[3]}, other)
}

func TestUnitSizeRowAnchorAndChoices(t *testing.T) {
	t.Parallel()

	row := func(system service.SizeSystem, saved, suggested string) service.SizeRow {
		r := service.SizeRow{System: system}
		switch system {
		case service.SizeLetter, service.SizeChest:
			r.Category = "Tops"
		case service.SizeUK:
			r.Category = "Shoes"
		case service.SizeUKTailored:
			r.Category = "Outerwear"
		default:
			r.Category = "Bottoms"
		}
		if saved != "" {
			r.Saved = &service.Size{System: system, Value: saved}
		}
		if suggested != "" {
			r.Suggestion = &service.SizeSuggestion{Size: service.Size{System: system, Value: suggested}}
		}
		return r
	}

	tests := []struct {
		name        string
		row         service.SizeRow
		wantAnchor  string
		wantChoices []string
	}{
		{name: "letter shows every size", row: row(service.SizeLetter, "", ""), wantAnchor: "M", wantChoices: []string{"XXS", "XS", "S", "M", "L", "XL", "XXL", "XXXL"}},
		{name: "chest windows round the default", row: row(service.SizeChest, "", ""), wantAnchor: "40", wantChoices: []string{"37", "38", "39", "40", "41", "42", "43"}},
		{name: "saved beats suggestion", row: row(service.SizeChest, "44", "38"), wantAnchor: "44", wantChoices: []string{"41", "42", "43", "44", "45", "46", "47"}},
		{name: "window clamps at the end", row: row(service.SizeChest, "", "50"), wantAnchor: "50", wantChoices: []string{"44", "45", "46", "47", "48", "49", "50"}},
		{name: "shoes in half sizes", row: row(service.SizeUK, "9", ""), wantAnchor: "9", wantChoices: []string{"7.5", "8", "8.5", "9", "9.5", "10", "10.5"}},
		{name: "tailored chips are chest numbers", row: row(service.SizeUKTailored, "38L", ""), wantAnchor: "38L", wantChoices: []string{"35", "36", "37", "38", "39", "40", "41"}},
		{name: "waist and leg default", row: row(service.SizeWaistLeg, "", ""), wantAnchor: "32/32"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.wantAnchor, tt.row.Anchor().Value)
			assert.Equal(t, tt.wantChoices, tt.row.Choices())
		})
	}
}

func TestUnitStepWaistLeg(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		value  string
		waist  int
		leg    int
		want   string
		wantOK bool
	}{
		{name: "waist up", value: "32/32", waist: 1, want: "33/32", wantOK: true},
		{name: "leg down", value: "32/32", leg: -1, want: "32/31", wantOK: true},
		{name: "waist at min", value: "24/30", waist: -1},
		{name: "leg at max", value: "34/38", leg: 1},
		{name: "waist at max", value: "48/32", waist: 1},
		{name: "leg at min", value: "32/26", leg: -1},
		{name: "waist down from max", value: "48/32", waist: -1, want: "47/32", wantOK: true},
		{name: "leg up from min", value: "32/26", leg: 1, want: "32/27", wantOK: true},
		{name: "not waist leg", value: "M", waist: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := service.StepWaistLeg(tt.value, service.WaistLegStep{Waist: tt.waist, Leg: tt.leg})

			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitSplitTailored(t *testing.T) {
	t.Parallel()

	tests := []struct {
		value     string
		wantChest string
		wantCut   string
	}{
		{value: "40R", wantChest: "40", wantCut: "R"},
		{value: "38L", wantChest: "38", wantCut: "L"},
		{value: "42", wantChest: "42", wantCut: "R"},
	}

	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			t.Parallel()

			chest, cut := service.SplitTailored(tt.value)

			assert.Equal(t, tt.wantChest, chest)
			assert.Equal(t, tt.wantCut, cut)
		})
	}
}

func TestUnitShoeConversion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		uk     string
		wantEU string
		wantUS string
		wantOK bool
	}{
		{uk: "6", wantEU: "39", wantUS: "7", wantOK: true},
		{uk: "8", wantEU: "42", wantUS: "9", wantOK: true},
		{uk: "8.5", wantEU: "42.5", wantUS: "9.5", wantOK: true},
		{uk: "9", wantEU: "43", wantUS: "10", wantOK: true},
		{uk: "9.5", wantEU: "44", wantUS: "10.5", wantOK: true},
		{uk: "10.5", wantEU: "45", wantUS: "11.5", wantOK: true},
		{uk: "12", wantEU: "47", wantUS: "13", wantOK: true},
		{uk: "big"},
		{uk: "9.25"},
	}

	for _, tt := range tests {
		t.Run(tt.uk, func(t *testing.T) {
			t.Parallel()

			got, ok := service.ShoeConversion(tt.uk)

			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.wantEU, got.EU)
			assert.Equal(t, tt.wantUS, got.US)
		})
	}
}

func TestUnitShoeConversionEveryHalfSize(t *testing.T) {
	t.Parallel()

	row := service.SizeRow{Category: "Shoes", System: service.SizeUK}
	prevEU := 0.0
	for _, uk := range row.Options() {
		got, ok := service.ShoeConversion(uk)
		require.True(t, ok, "UK %s", uk)

		eu, err := strconv.ParseFloat(got.EU, 64)
		require.NoError(t, err)
		assert.Greater(t, eu, prevEU, "UK %s shares an EU size with the half size below", uk)
		prevEU = eu

		ukValue, err := strconv.ParseFloat(uk, 64)
		require.NoError(t, err)
		assert.Equal(t, strconv.FormatFloat(ukValue+1, 'f', -1, 64), got.US, "UK %s", uk)
	}
}

func TestUnitSizeRowCountNoun(t *testing.T) {
	t.Parallel()

	rows, _ := service.SizeRows(nil, nil)

	tests := []struct {
		row  service.SizeRow
		n    int
		want string
	}{
		{row: rows[0], n: 18, want: "18 tops"},
		{row: rows[1], n: 1, want: "1 shirt"},
		{row: rows[3], n: 2, want: "2 pairs of shoes"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.row.CountNoun(tt.n))
		})
	}
}
