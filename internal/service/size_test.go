package service_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitNormalizeItemSize(t *testing.T) {
	sz := func(system service.SizeSystem, value string) *service.Size {
		return &service.Size{System: system, Value: value}
	}

	tests := []struct {
		name     string
		category string
		in       service.ItemSize
		want     service.ItemSize
		wantErr  error
	}{
		{name: "shoes uk trims trailing .0", category: "Shoes", in: service.ItemSize{Main: sz(service.SizeUK, " 9.0 ")}, want: service.ItemSize{Main: sz(service.SizeUK, "9")}},
		{name: "shoes eu half step", category: "Shoes", in: service.ItemSize{Main: sz(service.SizeEU, "42.5")}, want: service.ItemSize{Main: sz(service.SizeEU, "42.5")}},
		{name: "shoes uk bad step", category: "Shoes", in: service.ItemSize{Main: sz(service.SizeUK, "9.25")}, wantErr: service.ErrSizeValueInvalid},
		{name: "shoes uk out of range", category: "Shoes", in: service.ItemSize{Main: sz(service.SizeUK, "17")}, wantErr: service.ErrSizeValueInvalid},
		{name: "shoes us in range", category: "Shoes", in: service.ItemSize{Main: sz(service.SizeUS, "17")}, want: service.ItemSize{Main: sz(service.SizeUS, "17")}},
		{name: "shoes cm", category: "Shoes", in: service.ItemSize{Main: sz(service.SizeCM, "26.5")}, want: service.ItemSize{Main: sz(service.SizeCM, "26.5")}},
		{name: "shoes cm too small", category: "Shoes", in: service.ItemSize{Main: sz(service.SizeCM, "19.5")}, wantErr: service.ErrSizeValueInvalid},
		{name: "shoes text", category: "Shoes", in: service.ItemSize{Main: sz(service.SizeUK, "nine")}, wantErr: service.ErrSizeValueInvalid},
		{name: "bottoms waist leg W L", category: "Bottoms", in: service.ItemSize{Main: sz(service.SizeWaistLeg, "W32 L34")}, want: service.ItemSize{Main: sz(service.SizeWaistLeg, "32/34")}},
		{name: "bottoms waist leg spaced x", category: "Bottoms", in: service.ItemSize{Main: sz(service.SizeWaistLeg, "32 X 32")}, want: service.ItemSize{Main: sz(service.SizeWaistLeg, "32/32")}},
		{name: "bottoms waist leg slash", category: "Bottoms", in: service.ItemSize{Main: sz(service.SizeWaistLeg, "32/32")}, want: service.ItemSize{Main: sz(service.SizeWaistLeg, "32/32")}},
		{name: "bottoms leg out of range", category: "Bottoms", in: service.ItemSize{Main: sz(service.SizeWaistLeg, "32x50")}, wantErr: service.ErrSizeValueInvalid},
		{name: "tops letter upper-cased", category: "Tops", in: service.ItemSize{Main: sz(service.SizeLetter, "m")}, want: service.ItemSize{Main: sz(service.SizeLetter, "M")}},
		{name: "tops letter unknown", category: "Tops", in: service.ItemSize{Main: sz(service.SizeLetter, "huge")}, wantErr: service.ErrSizeValueInvalid},
		{name: "tops chest", category: "Tops", in: service.ItemSize{Main: sz(service.SizeChest, "38")}, want: service.ItemSize{Main: sz(service.SizeChest, "38")}},
		{name: "tops eu even", category: "Tops", in: service.ItemSize{Main: sz(service.SizeEU, "40")}, want: service.ItemSize{Main: sz(service.SizeEU, "40")}},
		{name: "tops eu odd", category: "Tops", in: service.ItemSize{Main: sz(service.SizeEU, "41")}, wantErr: service.ErrSizeValueInvalid},
		{name: "tops uk system not allowed", category: "Tops", in: service.ItemSize{Main: sz(service.SizeUK, "9")}, wantErr: service.ErrSizeSystemNotAllowed},
		{name: "unknown category rejects system", category: "Hats", in: service.ItemSize{Main: sz(service.SizeLetter, "M")}, wantErr: service.ErrSizeSystemNotAllowed},
		{name: "outerwear uk tailored", category: "Outerwear", in: service.ItemSize{Main: sz(service.SizeUKTailored, "38 r")}, want: service.ItemSize{Main: sz(service.SizeUKTailored, "38R")}},
		{name: "outerwear eu tailored odd", category: "Outerwear", in: service.ItemSize{Main: sz(service.SizeEUTailored, "45R")}, wantErr: service.ErrSizeValueInvalid},
		{name: "outerwear eu tailored even", category: "Outerwear", in: service.ItemSize{Main: sz(service.SizeEUTailored, "48l")}, want: service.ItemSize{Main: sz(service.SizeEUTailored, "48L")}},
		{name: "outerwear tailored no cut", category: "Outerwear", in: service.ItemSize{Main: sz(service.SizeUKTailored, "38")}, wantErr: service.ErrSizeValueInvalid},
		{name: "dresses uk dress odd", category: "Dresses", in: service.ItemSize{Main: sz(service.SizeUKDress, "13")}, wantErr: service.ErrSizeValueInvalid},
		{name: "dresses us zero", category: "Dresses", in: service.ItemSize{Main: sz(service.SizeUS, "0")}, want: service.ItemSize{Main: sz(service.SizeUS, "0")}},
		{name: "dresses us too big", category: "Dresses", in: service.ItemSize{Main: sz(service.SizeUS, "22")}, wantErr: service.ErrSizeValueInvalid},
		{name: "accessories one size", category: "Accessories", in: service.ItemSize{Main: sz(service.SizeOneSize, "one size")}, want: service.ItemSize{Main: sz(service.SizeOneSize, "One size")}},
		{name: "other trimmed", category: "Tops", in: service.ItemSize{Main: sz(service.SizeOther, "  Petite 8 ")}, want: service.ItemSize{Main: sz(service.SizeOther, "Petite 8")}},
		{name: "other any category", category: "", in: service.ItemSize{Main: sz(service.SizeOther, "Petite 8")}, want: service.ItemSize{Main: sz(service.SizeOther, "Petite 8")}},
		{name: "other too long", category: "Tops", in: service.ItemSize{Main: sz(service.SizeOther, strings.Repeat("a", 21))}, wantErr: service.ErrSizeValueInvalid},
		{name: "other empty", category: "Tops", in: service.ItemSize{Main: sz(service.SizeOther, "  ")}, wantErr: service.ErrSizeValueInvalid},
		{name: "extra without main", category: "Shoes", in: service.ItemSize{Extra: []service.Size{{System: service.SizeEU, Value: "42"}}}, wantErr: service.ErrExtraSizeWithoutMain},
		{
			name: "four extras", category: "Shoes",
			in: service.ItemSize{Main: sz(service.SizeUK, "9"), Extra: []service.Size{
				{System: service.SizeEU, Value: "42"}, {System: service.SizeUS, Value: "10"}, {System: service.SizeCM, Value: "27"}, {System: service.SizeOther, Value: "x"},
			}},
			wantErr: service.ErrTooManyExtraSizes,
		},
		{
			name: "extra identical to main dropped", category: "Shoes",
			in:   service.ItemSize{Main: sz(service.SizeUK, "9"), Extra: []service.Size{{System: service.SizeUK, Value: "9.0"}, {System: service.SizeEU, Value: "43"}}},
			want: service.ItemSize{Main: sz(service.SizeUK, "9"), Extra: []service.Size{{System: service.SizeEU, Value: "43"}}},
		},
		{name: "extra invalid", category: "Shoes", in: service.ItemSize{Main: sz(service.SizeUK, "9"), Extra: []service.Size{{System: service.SizeLetter, Value: "M"}}}, wantErr: service.ErrSizeSystemNotAllowed},
		{name: "fit valid and note trimmed", category: "Tops", in: service.ItemSize{Main: sz(service.SizeLetter, "M"), Fit: service.FitSmall, FitNote: "  tight arms "}, want: service.ItemSize{Main: sz(service.SizeLetter, "M"), Fit: service.FitSmall, FitNote: "tight arms"}},
		{name: "fit invalid", category: "Tops", in: service.ItemSize{Main: sz(service.SizeLetter, "M"), Fit: "tight"}, wantErr: service.ErrFitInvalid},
		{name: "fit note too long", category: "Tops", in: service.ItemSize{Fit: service.FitTrue, FitNote: strings.Repeat("a", 101)}, wantErr: service.ErrFitNoteTooLong},
		{name: "fit dropped without main", category: "Tops", in: service.ItemSize{Fit: service.FitLarge, FitNote: "roomy"}, want: service.ItemSize{}},
		{name: "zero value", category: "Tops", in: service.ItemSize{}, want: service.ItemSize{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := service.NormalizeItemSize(tt.category, tt.in)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitSizeLabel(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"uk", service.Size{System: service.SizeUK, Value: "9"}.String(), "UK 9"},
		{"eu", service.Size{System: service.SizeEU, Value: "42.5"}.String(), "EU 42.5"},
		{"us", service.Size{System: service.SizeUS, Value: "9"}.String(), "US 9"},
		{"cm", service.Size{System: service.SizeCM, Value: "26.5"}.String(), "26.5 cm"},
		{"letter", service.Size{System: service.SizeLetter, Value: "M"}.String(), "M"},
		{"chest", service.Size{System: service.SizeChest, Value: "38"}.String(), "Chest 38"},
		{"uk dress", service.Size{System: service.SizeUKDress, Value: "12"}.String(), "UK 12"},
		{"eu top", service.Size{System: service.SizeEU, Value: "40"}.String(), "EU 40"},
		{"uk tailored", service.Size{System: service.SizeUKTailored, Value: "38R"}.String(), "UK 38R"},
		{"eu tailored", service.Size{System: service.SizeEUTailored, Value: "48R"}.String(), "EU 48R"},
		{"waist leg", service.Size{System: service.SizeWaistLeg, Value: "32/32"}.String(), "32/32"},
		{"one size", service.Size{System: service.SizeOneSize, Value: "One size"}.String(), "One size"},
		{"other", service.Size{System: service.SizeOther, Value: "Petite 8"}.String(), "Petite 8"},
		{
			"item with extra",
			service.ItemSize{
				Main:  &service.Size{System: service.SizeUKTailored, Value: "38R"},
				Extra: []service.Size{{System: service.SizeEUTailored, Value: "48R"}},
			}.Label(),
			"UK 38R / EU 48R",
		},
		{"item without main", service.ItemSize{}.Label(), ""},
		{"fit small", service.FitSmall.Label(), "Runs small"},
		{"fit true", service.FitTrue.Label(), "True to size"},
		{"fit large", service.FitLarge.Label(), "Runs large"},
		{"key", service.Size{System: service.SizeUK, Value: "9"}.Key(), "uk:9"},
		{"system label", service.SystemLabel(service.SizeUKTailored), "UK tailored"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.got)
		})
	}
}

func TestUnitParseSizeKey(t *testing.T) {
	tests := []struct {
		name   string
		key    string
		want   service.Size
		wantOK bool
	}{
		{"valid", "uk:9", service.Size{System: service.SizeUK, Value: "9"}, true},
		{"value with colon", "other:a:b", service.Size{System: service.SizeOther, Value: "a:b"}, true},
		{"garbage", "garbage", service.Size{}, false},
		{"unknown system", "zz:9", service.Size{}, false},
		{"empty", "", service.Size{}, false},
		{"empty value", "uk:", service.Size{}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := service.ParseSizeKey(tt.key)
			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitSizeOptions(t *testing.T) {
	tests := []struct {
		name     string
		category string
		system   service.SizeSystem
		first    string
		last     string
		count    int
	}{
		{"letter", "Tops", service.SizeLetter, "XXS", "XXXL", 8},
		{"uk dress", "Dresses", service.SizeUKDress, "4", "24", 11},
		{"eu tops", "Tops", service.SizeEU, "30", "52", 12},
		{"us dresses", "Dresses", service.SizeUS, "0", "20", 11},
		{"chest", "Tops", service.SizeChest, "32", "50", 19},
		{"uk tailored", "Outerwear", service.SizeUKTailored, "34S", "50L", 51},
		{"eu tailored", "Outerwear", service.SizeEUTailored, "44S", "60L", 27},
		{"one size", "Accessories", service.SizeOneSize, "One size", "One size", 1},
		{"typed shoes", "Shoes", service.SizeUK, "", "", 0},
		{"typed eu shoes", "Shoes", service.SizeEU, "", "", 0},
		{"typed other", "Tops", service.SizeOther, "", "", 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := service.SizeOptions(tt.category, tt.system)
			require.Len(t, got, tt.count)
			if tt.count > 0 {
				assert.Equal(t, tt.first, got[0])
				assert.Equal(t, tt.last, got[len(got)-1])
			}
		})
	}
}

func TestUnitSortSizes(t *testing.T) {
	t.Parallel()

	sz := func(system service.SizeSystem, values ...string) []service.Size {
		out := make([]service.Size, 0, len(values))
		for _, v := range values {
			out = append(out, service.Size{System: system, Value: v})
		}
		return out
	}
	tests := []struct {
		name string
		in   []service.Size
		want []service.Size
	}{
		{"letters", sz(service.SizeLetter, "XXL", "L", "XS", "M", "XL", "S"), sz(service.SizeLetter, "XS", "S", "M", "L", "XL", "XXL")},
		{"shoe uk", sz(service.SizeUK, "10", "9.5", "8", "11", "9"), sz(service.SizeUK, "8", "9", "9.5", "10", "11")},
		{"waist leg", sz(service.SizeWaistLeg, "32/32", "32/30", "30/32"), sz(service.SizeWaistLeg, "30/32", "32/30", "32/32")},
		{"tailored", sz(service.SizeUKTailored, "40R", "38R", "40S"), sz(service.SizeUKTailored, "38R", "40S", "40R")},
		{"other case-insensitive", sz(service.SizeOther, "b", "A", "c"), sz(service.SizeOther, "A", "b", "c")},
		{
			"cross system",
			append(sz(service.SizeOther, "x"), append(sz(service.SizeLetter, "M"), sz(service.SizeUK, "9")...)...),
			append(sz(service.SizeUK, "9"), append(sz(service.SizeLetter, "M"), sz(service.SizeOther, "x")...)...),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			service.SortSizes(tt.in)
			assert.Equal(t, tt.want, tt.in)
		})
	}
}
