package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestE2ESeed_SeedUserPopulatesWardrobe(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("seed-user@example.com")
	page := setupTestWithLogin(t, email)

	seedUser(t, email)

	gotoAndWait(t, page, webappURL+"/wardrobe")

	err := expect.Locator(page.Locator("body")).ToContainText("Rust Bomber Jacket")
	require.NoError(t, err)
}

func TestE2ESeed_SeedItemPopulatesWardrobe(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("seed-item@example.com")
	page := setupTestWithLogin(t, email)

	seedItem(t, email, "leather")

	gotoAndWait(t, page, webappURL+"/wardrobe")

	err := expect.Locator(page.Locator("body")).ToContainText("Black Leather Jacket")
	require.NoError(t, err)
}

func TestE2ESeed_SeedOutfitPopulatesOutfits(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("seed-outfit@example.com")
	page := setupTestWithLogin(t, email)

	seedOutfit(t, email, "market")

	gotoAndWait(t, page, webappURL+"/outfits")

	err := expect.Locator(page.Locator("body")).ToContainText("Saturday Market Run")
	require.NoError(t, err)
}
