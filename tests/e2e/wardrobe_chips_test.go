package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EWardrobeChips_NoMatchesPanel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		width int
	}{
		{name: "desktop", width: 1440},
		{name: "mobile", width: 390},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			page := setupTestWithLogin(t, uniqueEmail(fmt.Sprintf("wardrobe-chips-%s@example.com", tt.name)))
			require.NoError(t, page.SetViewportSize(tt.width, 900))
			createItemWithBrandViaAPI(t, page, itemSeed{Name: "Oxford shirt", Category: "Tops", Brand: "Uniqlo"})
			createItemWithBrandViaAPI(t, page, itemSeed{Name: "Olive chinos", Category: "Bottoms", Brand: "Levi's"})

			gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe?category=Bottoms&brand=Uniqlo", webappURL))
			cards := page.Locator("#wardrobe-grid a[href*='/items/']")
			empty := page.Locator("#wardrobe-empty-state")
			require.NoError(t, expect.Locator(cards).ToHaveCount(0))
			require.NoError(t, expect.Locator(empty).ToContainText("No pieces match"))
			require.NoError(t, expect.Locator(page.Locator("#active-filters a")).ToHaveCount(0))
			brand := page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Remove filter: Brand: Uniqlo"})
			require.NoError(t, expect.Locator(empty.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Remove filter: Category: Bottoms"})).ToBeVisible())

			require.NoError(t, brand.Click())
			require.NoError(t, expect.Locator(cards).ToHaveCount(1))
			require.NoError(t, expect.Locator(empty).ToBeEmpty())
			row := page.Locator("#active-filters")
			require.NoError(t, expect.Locator(row.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Remove filter: Category: Bottoms"})).ToBeVisible())
			require.NoError(t, expect.Locator(row.Locator("a").Last()).ToHaveText("Clear filters"))
			fits, err := page.Evaluate("() => document.documentElement.scrollWidth <= window.innerWidth")
			require.NoError(t, err)
			require.Equal(t, true, fits)

			require.NoError(t, row.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Clear filters"}).Click())
			require.NoError(t, expect.Locator(cards).ToHaveCount(2))
			require.NoError(t, expect.Locator(row.Locator("a")).ToHaveCount(0))
		})
	}
}
