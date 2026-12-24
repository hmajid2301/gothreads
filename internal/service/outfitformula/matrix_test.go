package outfitformula_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/colours"
	"gothreads/internal/service/outfitformula"
)

func TestUnitMatrixShape(t *testing.T) {
	t.Parallel()

	require.Len(t, colours.Swatches, 17)
	counts := map[outfitformula.Level]int{}
	for i, a := range colours.Swatches {
		_, ok := outfitformula.SwatchIndex(a)
		require.True(t, ok, a)
		for j, b := range colours.Swatches {
			assert.Equal(t, outfitformula.Harmony(a, b), outfitformula.Harmony(b, a), "%s+%s", a, b)
			if j >= i {
				counts[outfitformula.Harmony(a, b)]++
			}
		}
	}

	assert.Equal(t, 153, counts[outfitformula.LevelGood]+counts[outfitformula.LevelOK]+counts[outfitformula.LevelClash])
	assert.Equal(t, 91, counts[outfitformula.LevelGood])
	assert.Equal(t, 46, counts[outfitformula.LevelOK])
	assert.Equal(t, 16, counts[outfitformula.LevelClash])
}

func TestUnitHarmony(t *testing.T) {
	t.Parallel()

	tests := []struct {
		a, b string
		want outfitformula.Level
	}{
		{a: "Navy", b: "White", want: outfitformula.LevelGood},
		{a: "Black", b: "Navy", want: outfitformula.LevelOK},
		{a: "Black", b: "Green", want: outfitformula.LevelOK},
		{a: "Red", b: "Pink", want: outfitformula.LevelClash},
		{a: "Blue", b: "Orange", want: outfitformula.LevelGood},
		{a: "Pattern", b: "Stripes", want: outfitformula.LevelClash},
		{a: "Green", b: "Green", want: outfitformula.LevelOK},
		{a: "Light blue", b: "Pink", want: outfitformula.LevelGood},
		{a: "", b: "Red", want: outfitformula.LevelGood},
	}
	for _, tt := range tests {
		t.Run(tt.a+"+"+tt.b, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, outfitformula.Harmony(tt.a, tt.b))
			assert.Equal(t, tt.want, outfitformula.Harmony(tt.b, tt.a))
		})
	}
}

func TestUnitEffectiveHarmonies(t *testing.T) {
	t.Parallel()

	overrides := []outfitformula.Override{
		{A: "Red", B: "Pink", Verdict: outfitformula.VerdictFine},
		{A: "Navy", B: "White", Verdict: outfitformula.VerdictClash},
	}
	tests := []struct {
		name      string
		overrides []outfitformula.Override
		a, b      string
		want      outfitformula.Level
	}{
		{name: "no overrides keeps the matrix", a: "Red", b: "Pink", want: outfitformula.LevelClash},
		{name: "fine override", overrides: overrides, a: "Pink", b: "Red", want: outfitformula.LevelGood},
		{name: "clash override", overrides: overrides, a: "White", b: "Navy", want: outfitformula.LevelClash},
		{name: "untouched pair", overrides: overrides, a: "Black", b: "Navy", want: outfitformula.LevelOK},
		{name: "no swatch is good", overrides: overrides, a: "", b: "Red", want: outfitformula.LevelGood},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, outfitformula.EffectiveHarmonies(tt.overrides).Level(tt.a, tt.b))
		})
	}
	assert.Equal(t, outfitformula.LevelClash, outfitformula.Harmony("Red", "Pink"), "overrides never change the shared matrix")
}
