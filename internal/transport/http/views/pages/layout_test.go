package pages_test

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitMobileLayoutDoesNotOverflow(t *testing.T) {
	t.Parallel()

	items := []service.Item{{Name: "Tee", Category: "Tops"}}

	tests := []struct {
		name    string
		page    templ.Component
		want    []*regexp.Regexp
		missing []*regexp.Regexp
	}{
		{
			name:    "wardrobe chips keep hidden radios inside the chip",
			page:    pages.Wardrobe(pages.WardrobeView{Items: items}),
			want:    []*regexp.Regexp{regexp.MustCompile(`<label class="[^"]*\brelative\b[^"]*">\s*<input type="radio" name="category"`)},
			missing: []*regexp.Regexp{regexp.MustCompile(`<label class="flex-shrink-0 cursor-pointer">`)},
		},
		{
			name: "outfit builder columns can shrink",
			page: pages.OutfitBuilder(pages.OutfitBuilderInput{Items: items}),
			want: []*regexp.Regexp{
				regexp.MustCompile(`<div class="[^"]*\bmin-w-0\b[^"]*\blg:sticky\b`),
				regexp.MustCompile(`<div class="min-w-0"><div class="[^"]*\bflex-col\b`),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, tt.page.Render(t.Context(), &buf))
			html := buf.String()
			for _, re := range tt.want {
				assert.Regexp(t, re, html)
			}
			for _, re := range tt.missing {
				assert.NotRegexp(t, re, html)
			}
		})
	}
}

func TestUnitMobileTripControls(t *testing.T) {
	t.Parallel()

	day := time.Date(2027, 1, 8, 0, 0, 0, 0, time.UTC)
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Grey Everyday Tee", Category: "Tops"}
	poncho := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Cream Knit Poncho", Category: "Outerwear"}
	trip := service.Trip{
		ID:       uuid.Must(uuid.NewV7()),
		Settings: service.TripSettings{Destination: "Lisbon", Depart: day, Return: day.AddDate(0, 0, 1)},
		Days:     []service.TripDay{{Date: day, OutfitID: uuid.Must(uuid.NewV7()), ItemIDs: []uuid.UUID{tee.ID}}},
		Pieces:   []service.TripPiece{{Item: tee}, {Item: poncho, Extra: true}},
	}
	workspace := pages.TripWorkspace(pages.TripView{Trip: trip, Today: day, Packing: service.BuildPacking(trip)})
	builder := pages.OutfitBuilder(pages.OutfitBuilderInput{Items: []service.Item{tee}, Trip: &pages.BuilderTrip{
		TripID: trip.ID, Destination: "Lisbon", Day: day, ShoeCap: 2,
		Days: []service.TripDay{{Date: day}, {Date: day.AddDate(0, 0, 1)}},
	}})

	tests := []struct {
		name    string
		page    templ.Component
		classes [][]string
		missing []string
	}{
		{
			name:    "trip packing stats sit in one row without a duplicate summary",
			page:    workspace,
			classes: [][]string{{"grid", "grid-cols-3", "gap-2"}},
			missing: []string{`aria-label="Packing summary"`},
		},
		{
			name:    "trip packing rows keep room for the item name",
			page:    workspace,
			classes: [][]string{{"min-w-40", "flex-1", "break-words"}, {"cursor-pointer", "py-2", "sm:py-0"}},
		},
		{
			name: "trip buttons and links grow to tap size on phones",
			page: workspace,
			classes: [][]string{
				{"bg-primary", "py-2.5", "sm:py-1.5"},
				{"bg-card", "py-2.5", "sm:py-1.5"},
				{"underline", "py-2.5", "sm:py-0"},
			},
		},
		{
			name: "trip builder day pills and bag toggle are tappable",
			page: builder,
			classes: [][]string{
				{"shrink-0", "rounded-full", "py-2.5"},
				{"aria-pressed:bg-primary", "py-2.5", "lg:py-0.5"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, tt.page.Render(t.Context(), &buf))
			html := buf.String()

			attrs := classAttributes(html)
			for _, want := range tt.classes {
				assert.True(t, slices.ContainsFunc(attrs, func(attr []string) bool { return containsAll(attr, want) }), "no class attribute with %v", want)
			}
			for _, text := range tt.missing {
				assert.NotContains(t, html, text)
			}
		})
	}
}

var classAttrRe = regexp.MustCompile(`class="([^"]*)"`)

func classAttributes(html string) [][]string {
	var out [][]string
	for _, m := range classAttrRe.FindAllStringSubmatch(html, -1) {
		out = append(out, strings.Fields(m[1]))
	}
	return out
}

func containsAll(have, want []string) bool {
	for _, w := range want {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return true
}
