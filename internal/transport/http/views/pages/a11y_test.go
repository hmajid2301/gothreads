package pages_test

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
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
			component: pages.NewItem(pages.NewItemInput{}),
			want:      []string{`<label for="new-item-photo"`, `id="new-item-photo"`},
		},
		{
			name:      "new item links",
			component: pages.NewItem(pages.NewItemInput{}),
			want:      []string{`for="import-urls"`, `id="import-urls"`, `name="urls"`},
		},
		{
			name:      "edit item",
			component: pages.EditItem(pages.EditItemInput{Item: item}),
			want: []string{
				`for="name"`, `for="description"`, `id="description"`, `<legend`, `name="category"`,
				`for="brand"`, `for="color"`, `for="size_system"`, `for="size_value"`, `for="price"`, `for="source_url"`,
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

	outfit := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Brunch"}

	var buf bytes.Buffer
	require.NoError(t, pages.Outfits(pages.OutfitsView{Outfits: []service.Outfit{outfit}, Today: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)}).Render(t.Context(), &buf))
	html := buf.String()

	assert.Contains(t, html, `>Brunch</h2>`)
	assert.NotContains(t, html, "<h3")
}

func TestUnitCalendarOutOfMonthDaysKeepContrast(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)

	var buf bytes.Buffer
	in := pages.CalendarMonthInput{Month: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Week: pages.WeekGrid(today)[0], Today: today}
	require.NoError(t, pages.CalendarMonth(in).Render(t.Context(), &buf))
	html := buf.String()

	assert.NotContains(t, html, "opacity-40")
	assert.Regexp(t, fmt.Sprintf(`data-month-day="%s"[^>]*class="[^"]*\btext-muted-foreground\b[^"]*"><span class="[^"]*">30</span>`, day.Format(time.DateOnly)), html)
}
