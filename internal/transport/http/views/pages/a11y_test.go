package pages_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitFormControlsHaveAccessibleNames(t *testing.T) {
	t.Parallel()

	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"}

	tests := []struct {
		name      string
		component templ.Component
		want      []string
	}{
		{
			name:      "new item photo",
			component: pages.NewItem(),
			want:      []string{`<label for="new-item-photo"`, `id="new-item-photo"`},
		},
		{
			name:      "new item review",
			component: pages.NewItemUploadedFull(item, ai.AnalyzeResult{}),
			want:      []string{`for="description"`, `id="description"`, `for="category"`, `id="category"`, `for="name"`},
		},
		{
			name:      "edit item",
			component: pages.EditItem(item, false, nil),
			want: []string{
				`for="name"`, `for="description"`, `id="description"`, `for="category"`, `id="category"`,
				`for="brand"`, `for="color"`, `for="size"`, `for="price"`, `for="source_url"`,
			},
		},
		{
			name:      "from link preview",
			component: pages.FromLinkPreview(service.ProductDetails{}, "https://example.com"),
			want: []string{
				`aria-label="Name"`, `aria-label="Category"`, `aria-label="Brand"`,
				`aria-label="Color"`, `aria-label="Price"`, `aria-label="Description"`,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, tc.component.Render(t.Context(), &buf))
			html := buf.String()
			for _, want := range tc.want {
				assert.Contains(t, html, want)
			}
		})
	}
}

func TestUnitOutfitCardHeadingFollowsPageTitle(t *testing.T) {
	t.Parallel()

	outfits := []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Brunch"}}

	var buf bytes.Buffer
	require.NoError(t, pages.Outfits(outfits, nil, service.OutfitFilter{}).Render(t.Context(), &buf))
	html := buf.String()

	assert.Contains(t, html, `font-semibold">Brunch</h2>`)
	assert.NotContains(t, html, "<h3")
}

func TestUnitCalendarOutOfMonthDaysKeepContrast(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)

	var buf bytes.Buffer
	require.NoError(t, pages.DayCell(pages.DayCellInput{Day: day, Today: today}).Render(t.Context(), &buf))
	html := buf.String()

	assert.NotContains(t, html, "opacity-40")
	assert.Regexp(t, `<span class=[^>]*\btext-muted\b[^>]*>30</span>`, html)
}
