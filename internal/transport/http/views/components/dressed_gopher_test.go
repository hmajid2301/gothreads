package components_test

import (
	"bytes"
	"fmt"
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

			assert.Contains(t, html, fmt.Sprintf(`aria-label="%s"`, tt.label))
			assert.Contains(t, html, fmt.Sprintf(`viewBox="%s"`, tt.viewBox))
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

	for _, tt := range []struct {
		name    string
		animate bool
	}{
		{name: "animated", animate: true},
		{name: "still"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := renderGopher(t, components.DressedGopherInput{Variant: components.DressedGopherHanger, Animate: tt.animate})

			assert.Equal(t, tt.animate, strings.Contains(html, "motion-safe:animate-gopher-pop"))
		})
	}
}

func TestUnitDressedGopherScopedIDs(t *testing.T) {
	t.Parallel()

	tee := []service.Item{{Name: "White Crew Tee", Category: "Tops"}}
	rain := components.DressedGopherInput{Items: tee, Variant: components.DressedGopherRain}
	for _, tt := range []struct {
		name  string
		other components.DressedGopherInput
		same  bool
	}{
		{name: "same scene shares defs", other: components.DressedGopherInput{Items: tee, Variant: components.DressedGopherRain, Animate: true}, same: true},
		{name: "different variant", other: components.DressedGopherInput{Items: tee, Variant: components.DressedGopherSun}},
		{name: "different items", other: components.DressedGopherInput{Variant: components.DressedGopherRain}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			base, other := gopherIDPrefix(t, rain), gopherIDPrefix(t, tt.other)

			assert.Equal(t, tt.same, base == other)
		})
	}
}

func renderGopher(t *testing.T, in components.DressedGopherInput) string {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, components.DressedGopher(in).Render(t.Context(), &buf))
	return buf.String()
}

var gopherIDPattern = regexp.MustCompile(`id="(gopher-[0-9a-f]{8})-silhouette"`)

func gopherIDPrefix(t *testing.T, in components.DressedGopherInput) string {
	t.Helper()

	html := renderGopher(t, in)
	m := gopherIDPattern.FindStringSubmatch(html)
	require.Len(t, m, 2)
	assert.NotContains(t, html, `href="#gopher-silhouette"`)
	return m[1]
}

func stickerEdge(t *testing.T, html string) (string, string) {
	t.Helper()

	start := strings.Index(html, `-silhouette"`)
	require.GreaterOrEqual(t, start, 0)
	end := strings.Index(html[start:], "</defs>")
	require.GreaterOrEqual(t, end, 0)
	return html[start : start+end], html[start+end:]
}
