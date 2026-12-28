package components_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitDressedGopher(t *testing.T) {
	t.Parallel()

	tee := service.Item{Name: "White Crew Tee", Category: "Tops"}
	chinos := service.Item{Name: "Stone Chinos", Category: "Bottoms", ColorSwatch: "Beige"}
	for _, tt := range []struct {
		name    string
		input   components.DressedGopherInput
		label   string
		viewBox string
		want    []string
		absent  []string
	}{
		{
			name:    "dressed",
			input:   components.DressedGopherInput{Items: []service.Item{tee, chinos}, Variant: components.DressedGopherDressed},
			label:   "Gopher wearing White Crew Tee and Stone Chinos",
			viewBox: "16 20 262 236",
			want:    []string{"text-swatch-white", "text-swatch-beige"},
			absent:  []string{"-hanger-", "-umbrella", "-sunglasses", "-rain\"", "-sun\""},
		},
		{
			name:    "dressed with nothing wearable shows the hanger",
			input:   components.DressedGopherInput{Items: []service.Item{{Name: "Leather Belt", Category: "Accessories"}}, Variant: components.DressedGopherDressed},
			label:   "Gopher holding an empty hanger",
			viewBox: "16 20 262 236",
			want:    []string{"-hanger-tag\"", ">?</text>"},
		},
		{
			name:    "hanger ignores items",
			input:   components.DressedGopherInput{Items: []service.Item{tee}, Variant: components.DressedGopherHanger},
			label:   "Gopher holding an empty hanger",
			viewBox: "16 20 262 236",
			want:    []string{"-hanger-tag\"", ">?</text>"},
			absent:  []string{"text-swatch-white"},
		},
		{
			name:    "rain",
			input:   components.DressedGopherInput{Items: []service.Item{tee}, Variant: components.DressedGopherRain},
			label:   "Gopher under an umbrella, wearing White Crew Tee",
			viewBox: "4 -56 274 312",
			want:    []string{`-umbrella"`, `-rain"`, "text-swatch-white"},
			absent:  []string{"-hanger-", "-sunglasses"},
		},
		{
			name:    "bare rain",
			input:   components.DressedGopherInput{Variant: components.DressedGopherRain},
			label:   "Gopher under an umbrella",
			viewBox: "4 -56 274 312",
			want:    []string{`-umbrella"`},
			absent:  []string{"-hanger-"},
		},
		{
			name:    "sun",
			input:   components.DressedGopherInput{Items: []service.Item{tee}, Variant: components.DressedGopherSun},
			label:   "Gopher in sunglasses, wearing White Crew Tee",
			viewBox: "4 -56 274 312",
			want:    []string{`-sunglasses"`, `-sun"`},
			absent:  []string{"-hanger-", "-umbrella"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.DressedGopher(tt.input).Render(t.Context(), &buf))
			html := buf.String()

			assert.Contains(t, html, `aria-label="`+tt.label+`"`)
			assert.Contains(t, html, `viewBox="`+tt.viewBox+`"`)
			assert.NotContains(t, html, "motion-safe:animate-gopher-pop")
			for _, want := range tt.want {
				assert.Contains(t, html, want)
			}
			for _, absent := range tt.absent {
				assert.NotContains(t, html, absent)
			}
		})
	}
}

func TestUnitDressedGopherStickerEdge(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		variant  components.DressedGopherVariant
		outlined []string
		loose    []string
	}{
		{name: "hanger", variant: components.DressedGopherHanger, outlined: []string{`-hanger-bar"`, `-hanger-hook"`}},
		{name: "rain", variant: components.DressedGopherRain, outlined: []string{`-umbrella"`, `-umbrella-shaft"`}, loose: []string{`-rain"`}},
		{name: "sun", variant: components.DressedGopherSun, outlined: []string{`-sunglasses"`}, loose: []string{`-sun"`}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.DressedGopher(components.DressedGopherInput{Variant: tt.variant}).Render(t.Context(), &buf))
			edge, rest := stickerEdge(t, buf.String())

			for _, held := range tt.outlined {
				assert.Contains(t, edge, held, "held props get the sticker edge")
			}
			for _, loose := range tt.loose {
				assert.NotContains(t, edge, loose)
				assert.Contains(t, rest, loose, "loose bits are drawn outside the sticker edge")
			}
		})
	}
}

func TestUnitDressedGopherAnimate(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	require.NoError(t, components.DressedGopher(components.DressedGopherInput{Variant: components.DressedGopherHanger, Animate: true}).Render(t.Context(), &buf))

	assert.Contains(t, buf.String(), "motion-safe:animate-gopher-pop")
}

func TestUnitDressedGopherScopedIDs(t *testing.T) {
	t.Parallel()

	ids := regexp.MustCompile(`id="(gopher-[0-9a-f]{8})-silhouette"`)
	prefix := func(in components.DressedGopherInput) string {
		var buf bytes.Buffer
		require.NoError(t, components.DressedGopher(in).Render(t.Context(), &buf))
		m := ids.FindStringSubmatch(buf.String())
		require.Len(t, m, 2)
		assert.NotContains(t, buf.String(), `href="#gopher-silhouette"`)
		return m[1]
	}
	tee := []service.Item{{Name: "White Crew Tee", Category: "Tops"}}

	rain := prefix(components.DressedGopherInput{Items: tee, Variant: components.DressedGopherRain})

	assert.Equal(t, rain, prefix(components.DressedGopherInput{Items: tee, Variant: components.DressedGopherRain, Animate: true}), "same scene shares defs")
	assert.NotEqual(t, rain, prefix(components.DressedGopherInput{Items: tee, Variant: components.DressedGopherSun}))
	assert.NotEqual(t, rain, prefix(components.DressedGopherInput{Variant: components.DressedGopherRain}))
}

func stickerEdge(t *testing.T, html string) (string, string) {
	t.Helper()

	start := strings.Index(html, `-silhouette"`)
	require.GreaterOrEqual(t, start, 0)
	end := strings.Index(html[start:], "</defs>")
	require.GreaterOrEqual(t, end, 0)
	return html[start : start+end], html[start+end:]
}
