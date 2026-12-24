package pages_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitGapsPlacement(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		html   string
		before string
		after  string
		title  string
	}{
		{
			name:   "insights after the category breakdown and before ghosts",
			html:   render(t, pages.Insights(pages.InsightsView{Insights: service.Insights{Range: service.InsightsRange90d}})),
			before: `id="by-category"`, after: `id="closet-ghosts"`, title: "What would add the most outfits",
		},
		{
			name:   "wishlist above looking for",
			html:   render(t, pages.Wishlist(pages.WishlistView{Wants: []service.Want{{Kind: service.WantStyle, Name: "Boots"}}})),
			before: "Check a shop link", after: `id="wishlist-styles"`, title: "What to look for",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gaps := strings.Index(tt.html, `hx-get="/gaps" hx-trigger="load"`)

			assert.Greater(t, gaps, strings.Index(tt.html, tt.before))
			assert.Less(t, gaps, strings.Index(tt.html, tt.after))
			assert.Contains(t, tt.html, tt.title)
		})
	}
}

func TestUnitWantFormPickers(t *testing.T) {
	t.Parallel()

	html := render(t, pages.WishlistNew())

	assert.Contains(t, html, "Colour (optional)")
	assert.Contains(t, html, `name="swatch" value="" checked`)
	assert.Contains(t, html, "Formality (optional)")
	assert.Contains(t, html, `name="formality" value="" checked`)
	assert.NotContains(t, html, `name="color_swatch"`)
}
