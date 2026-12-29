package pages_test

import (
	"bytes"
	"html"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitSizesSetup(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		page    service.SizesPage
		step    int
		want    []string
		wantNot []string
	}{
		{
			name: "first step starts on the wardrobe size",
			page: setupFixture(),
			step: 1,
			want: []string{
				`id="sizes-setup"`, "1 of 6 · Sizes", "What size top do you usually buy?",
				`hx-post="/sizes/mine" hx-target="#sizes-setup" hx-swap="outerHTML"`,
				`<input type="hidden" name="step" value="1">`,
				`<input type="hidden" name="category" value="Tops">`,
				`<input type="hidden" name="system" value="letter">`,
				`name="value" value="M" :value="value"`,
				`id="setup-tops-m" name="setup-tops" value="M" checked x-model="value"`,
				"You own 18 tops; 14 are M. We started you there.",
				"Next: shirts →", `href="/sizes?step=2"`, `href="/sizes?step=done"`, "Skip setup",
				"＋ measurements (optional, last)",
			},
			wantNot: []string{"← Back", "So far:", "What you usually take"},
		},
		{
			name: "jeans step uses waist and leg steppers without a tip",
			page: setupFixture(),
			step: 3,
			want: []string{
				"3 of 6 · Sizes", "What jeans size do you usually buy?",
				`x-data="{ waist: 32, leg: 32 }"`, `:value="waist + '/' + leg"`,
				`id="setup-bottoms-waist-down"`, `id="setup-bottoms-leg-up"`, "WAIST", "LEG",
				`href="/sizes?step=2"`, `href="/sizes?step=4"`, "← Back", "Next: shoes →",
			},
			wantNot: []string{"We started you there"},
		},
		{
			name: "saved sizes show in so far and as the default",
			page: setupSavedFixture(),
			step: 2,
			want: []string{
				"So far:", "Tops M", "Shirts 41", "Saved: 41",
				`id="setup-shirts-41" name="setup-shirts" value="41" checked`,
			},
		},
		{
			name: "jackets step combines chest and length",
			page: setupFixture(),
			step: 5,
			want: []string{
				`x-data="{ chest: "40", cut: "R", shown: [`, `:value="chest + cut"`,
				`id="setup-jackets-40" name="setup-jackets-chest" value="40" checked x-model="chest"`,
				`id="setup-jackets-cut-r" name="setup-jackets-cut" value="R" checked x-model="cut"`,
				"Regular", "Next: measurements →",
			},
		},
		{
			name: "last step offers optional measurements and finishes on the summary",
			page: setupFixture(),
			step: 6,
			want: []string{
				"6 of 6 · Sizes", `id="measurement-chest"`, `id="measurement-waist"`, `id="measurement-inside_leg"`, `id="measurement-height"`,
				"🔒 never sent to AI", "Finish →", `href="/sizes?step=5"`,
			},
			wantNot: []string{`hx-post="/sizes/mine"`, "＋ measurements (optional, last)", "@focusin", `x-ref="measure_`, `id="measure-figure"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, pages.SizesSetup(tt.page, tt.step).Render(t.Context(), &buf))
			body := html.UnescapeString(buf.String())

			for _, s := range tt.want {
				assert.Truef(t, strings.Contains(body, s), "missing %q", s)
			}
			for _, s := range tt.wantNot {
				assert.Falsef(t, strings.Contains(body, s), "unexpected %q", s)
			}
		})
	}
}

func TestUnitSizesSetupStepFragment(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	require.NoError(t, pages.SizesSetupStep(setupFixture(), 4).Render(t.Context(), &buf))
	body := html.UnescapeString(buf.String())

	assert.Contains(t, body, `id="sizes-setup"`)
	assert.Contains(t, body, "What shoe size do you take?")
	assert.NotContains(t, body, "<html")
}

func setupFixture() service.SizesPage {
	rows := emptyRows()
	rows[0].Suggestion = &service.SizeSuggestion{Size: service.Size{System: service.SizeLetter, Value: "M"}, Count: 14, Total: 18, Confident: true}
	return service.SizesPage{Units: service.UnitsMetric, Rows: rows}
}

func setupSavedFixture() service.SizesPage {
	m := service.Size{System: service.SizeLetter, Value: "M"}
	shirt := service.Size{System: service.SizeChest, Value: "41"}
	rows := emptyRows()
	rows[0].Saved = &m
	rows[1].Saved = &shirt
	return service.SizesPage{Units: service.UnitsMetric, Rows: rows, MySizes: []service.MySize{{Category: "Tops", Size: m}, {Category: "Tops", Size: shirt}}}
}
