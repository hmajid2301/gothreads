package e2e

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2EPageFrameSharesOneLeftEdge(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("page-frame@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 900))

	paths := []string{"/wardrobe", "/collections", "/outfits", "/calendar", "/ask", "/insights", "/wishlist", "/repairs", "/trips", "/sharing", "/sizes", "/settings"}

	for _, path := range paths {
		gotoAndWait(t, page, fmt.Sprintf("%s%s", webappURL, path))

		result, err := page.Evaluate(`async () => {
			await document.fonts.ready;
			const h1 = document.querySelector('main [data-page-header] h1');
			if (!h1) return null;
			const prev = document.querySelector('main [data-page-header] [aria-label="Previous month"]');
			const card = document.getElementById('calendar-grid')?.parentElement;
			return {
				left: h1.getBoundingClientRect().left, size: getComputedStyle(h1).fontSize,
				prevLeft: prev ? prev.getBoundingClientRect().left : -1, cardLeft: card ? card.getBoundingClientRect().left : -2,
			};
		}`)
		require.NoError(t, err)
		frame, ok := result.(map[string]any)
		require.True(t, ok, "%s has no page header h1", path)

		if path == "/calendar" {
			// The calendar title sits between its month arrows, so the left arrow lines up with the grid card instead.
			assert.InDelta(t, toFloat(frame["cardLeft"]), toFloat(frame["prevLeft"]), 0.5, "calendar arrow left edge")
		} else {
			assert.InDelta(t, 160, toFloat(frame["left"]), 0.5, "%s title left edge", path)
		}
		assert.Equal(t, "36px", frame["size"], "%s title size", path)
	}
}

func toFloat(v any) float64 {
	switch n := v.(type) {
	case int:
		return float64(n)
	case float64:
		return n
	}
	return -1
}
