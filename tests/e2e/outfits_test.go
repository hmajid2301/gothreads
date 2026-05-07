package e2e

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestE2EOutfits(t *testing.T) {
	t.Parallel()

	t.Run("EmptyState", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "outfits-empty@example.com")

		gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))

		err := expect.Locator(page.Locator("body")).ToContainText("No outfits yet")
		require.NoError(t, err)

		buildBtn := page.Locator("a:has-text('Build First Outfit')")
		count, err := buildBtn.Count()
		require.NoError(t, err)
		require.Equal(t, 1, count)
	})

	t.Run("OutfitBuilderPageWithItems", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "outfits-builder@example.com")

		gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))

		require.NoError(t, expect.Locator(page.Locator("body")).ToContainText("Build Outfit"))
	})

	t.Run("OutfitsListShowsNav", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "outfits-nav@example.com")

		gotoAndWait(t, page, webappURL)

		outfitsLink := page.Locator("a:has-text('Outfits')")
		count, err := outfitsLink.Count()
		require.NoError(t, err)
		require.GreaterOrEqual(t, count, 1)

		require.NoError(t, outfitsLink.First().Click())

		require.NoError(t, expect.Page(page).ToHaveURL(fmt.Sprintf("%s/outfits", webappURL)))
	})
}
