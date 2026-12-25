package patterns_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/colours"
	"gothreads/internal/service/patterns"
)

func TestUnitPatternVocabulary(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "none", patterns.Values[0])
	for _, v := range patterns.Values {
		assert.NotEmpty(t, patterns.Label(v), "label for %q", v)
		assert.True(t, patterns.Valid(v), "value %q must be valid", v)
	}
	assert.False(t, patterns.Valid("striped"))
	assert.False(t, patterns.Valid(""))

	raw, err := os.ReadFile("../../store/db/sqlc/migrations/20261225000002_item_pattern.sql")
	require.NoError(t, err)
	check := regexp.MustCompile(`(?s)pattern IN \((.*?)\)`).FindStringSubmatch(string(raw))
	require.Len(t, check, 2, "CHECK list not found in migration")
	var migrationValues []string
	for _, v := range strings.Split(check[1], ",") {
		migrationValues = append(migrationValues, strings.Trim(v, " \n\t'"))
	}
	assert.Equal(t, patterns.Values, migrationValues)
}

func TestUnitParsePattern(t *testing.T) {
	t.Parallel()

	tests := []struct {
		raw  string
		want string
		ok   bool
	}{
		{raw: "stripes", want: "stripes", ok: true},
		{raw: "Stripes", want: "stripes", ok: true},
		{raw: "PINSTRIPE", want: "pinstripe", ok: true},
		{raw: "Polka-dot", want: "polka_dot", ok: true},
		{raw: "polka dot", want: "polka_dot", ok: true},
		{raw: "Polka dot", want: "polka_dot", ok: true},
		{raw: "Other pattern", want: "other", ok: true},
		{raw: "none", want: "none", ok: true},
		{raw: "floral", want: "floral", ok: true},
		{raw: "", want: "", ok: false},
		{raw: "spotted", want: "", ok: false},
		{raw: "checks", want: "", ok: false},
	}

	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			t.Parallel()

			got, ok := patterns.Parse(tt.raw)
			assert.Equal(t, tt.ok, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitPatternMatch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		text string
		want string
	}{
		{text: "", want: ""},
		{text: "navy", want: ""},
		{text: "pinstripe suit", want: "pinstripe"},
		{text: "striped tee", want: "stripes"},
		{text: "navy tartan", want: "check"},
		{text: "checked shirt", want: "check"},
		{text: "houndstooth jacket", want: "houndstooth"},
		{text: "herringbone coat", want: "herringbone"},
		{text: "gingham shirt", want: "gingham"},
		{text: "polka dot dress", want: "polka_dot"},
		{text: "floral print", want: "floral"},
		{text: "camo jacket", want: "camo"},
		{text: "leopard print", want: "leopard"},
		{text: "paisley scarf", want: "paisley"},
		{text: "ribbed jumper", want: "knit"},
		{text: "knitwear", want: ""},
		{text: "tie-dye tee", want: "other"},
		{text: "multicolour scarf", want: "other"},
	}

	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, patterns.Match(tt.text))
		})
	}
}

func TestUnitPatternFromText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		color, name string
		want        string
	}{
		{color: "navy tartan", name: "plain shirt", want: "check"},
		{color: "navy", name: "breton striped tee", want: "stripes"},
		{color: "navy", name: "chambray shirt", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.color+" / "+tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, patterns.FromText(tt.color, tt.name))
		})
	}
}

func TestUnitPatternBaseColour(t *testing.T) {
	t.Parallel()

	tests := []struct {
		swatch, color string
		want          string
	}{
		{swatch: "Navy", color: "", want: "Navy"},
		{swatch: "Pattern", color: "navy tartan", want: "Navy"},
		{swatch: "Stripes", color: "navy tartan", want: "Navy"},
		{swatch: "Pattern", color: "plain", want: ""},
		{swatch: "", color: "olive", want: "Green"},
	}

	for _, tt := range tests {
		t.Run(tt.swatch+" / "+tt.color, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, patterns.BaseColour(tt.swatch, tt.color))
		})
	}
}

func TestUnitMatchSolid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		text string
		want string
	}{
		{text: "navy tartan", want: "Navy"},
		{text: "blue", want: "Blue"},
		{text: "olive", want: "Green"},
		{text: "striped", want: ""},
		{text: "floral print", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, colours.MatchSolid(tt.text))
		})
	}
}
