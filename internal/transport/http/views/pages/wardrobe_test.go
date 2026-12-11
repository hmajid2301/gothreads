package pages_test

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitWardrobeInsights(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Blue Tee", Category: "Tops", ImageURL: "/images/tee.png", WearCount: 4}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Old Jeans", Category: "Bottoms"}

	tests := []struct {
		name  string
		stats service.WardrobeStats
		want  []string
	}{
		{
			name:  "most worn row has an image thumbnail",
			stats: service.WardrobeStats{TotalItems: 2, MostWorn: []service.Item{tee}},
			want: []string{
				fmt.Sprintf(`href="/items/%s"`, tee.ID), `<img src="/images/tee.png" alt=""`, "h-6 w-6", "Blue Tee",
			},
		},
		{
			name:  "least worn row without an image shows the category emoji",
			stats: service.WardrobeStats{TotalItems: 2, LeastWorn: []service.Item{jeans}},
			want:  []string{fmt.Sprintf(`href="/items/%s"`, jeans.ID), "h-6 w-6", "👖", "Old Jeans"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.WardrobeStats(tt.stats))
			common := []string{
				`id="wardrobe-stats"`,
				`<button type="button"`,
				`aria-controls="wardrobe-insights"`,
				`:aria-expanded="open"`,
				"Insights",
				`x-data="{ open: localStorage.getItem('wardrobeInsightsOpen') === null ? matchMedia('(min-width: 48rem)').matches : localStorage.getItem('wardrobeInsightsOpen') === '1' }"`,
				`@click="open = !open; localStorage.setItem('wardrobeInsightsOpen', open ? '1' : '0')"`,
				`id="wardrobe-insights" x-show="open" x-cloak`,
				`id="wardrobe-analysis"`,
				"Most worn",
			}
			for _, s := range append(common, tt.want...) {
				assert.Contains(t, html, s)
			}
		})
	}
}
