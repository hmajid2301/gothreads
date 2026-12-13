package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EFavouritesAndSeasons(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "favourites-seasons@example.com")
	suffix := uuid.Must(uuid.NewV7()).String()[:8]
	linen := "Fav Linen " + suffix
	wool := "Plain Wool " + suffix
	createItemViaAPI(t, page, linen, "Tops")
	createItemViaAPI(t, page, wool, "Tops")

	// Star the linen shirt and tag it summer from its edit form.
	gotoAndWait(t, page, webappURL+"/wardrobe")
	linenHref, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", linen)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+linenHref)
	star := page.Locator("#item-favourite")
	require.NoError(t, expect.Locator(star).ToHaveAttribute("aria-pressed", "false"))
	require.NoError(t, star.Click())
	require.NoError(t, expect.Locator(page.Locator("#item-favourite")).ToHaveAttribute("aria-pressed", "true"))

	gotoAndWait(t, page, webappURL+linenHref+"/edit")
	waitForAlpine(t, page)
	require.NoError(t, page.GetByRole("checkbox", playwright.PageGetByRoleOptions{Name: "Summer"}).Check())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Update Item"}).Click())
	require.NoError(t, page.WaitForURL("**"+linenHref))
	require.NoError(t, expect.Locator(page.GetByRole("list", playwright.PageGetByRoleOptions{Name: "Seasons"})).ToContainText("Summer"))
	require.NoError(t, expect.Locator(page.Locator("#item-favourite")).ToHaveAttribute("aria-pressed", "true"), "saving the edit form keeps the star")

	// Wardrobe filters: favourites, season, and both together.
	for _, tc := range []struct{ query, want, notWant string }{
		{"?fav=1", linen, wool},
		{"?season=summer", linen, wool},
		{"?fav=1&season=winter", "", linen},
	} {
		gotoAndWait(t, page, webappURL+"/wardrobe"+tc.query)
		grid := page.Locator("#wardrobe-grid")
		if tc.want != "" {
			require.NoError(t, expect.Locator(grid).ToContainText(tc.want), tc.query)
		}
		require.NoError(t, expect.Locator(grid).Not().ToContainText(tc.notWant), tc.query)
	}
	gotoAndWait(t, page, webappURL+"/wardrobe")
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-grid")).ToContainText(wool), "untagged pieces still list without filters")

	// Outfits: star one, filter by favourites.
	starredOutfit := "Fav Fit " + suffix
	otherOutfit := "Other Fit " + suffix
	createOutfitViaUI(t, page, starredOutfit, linen)
	createOutfitViaUI(t, page, otherOutfit, wool)
	gotoAndWait(t, page, webappURL+"/outfits")
	outfitHref, err := page.Locator(fmt.Sprintf("a[href^='/outfits/']:has-text('%s')", starredOutfit)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+outfitHref)
	require.NoError(t, page.Locator("#outfit-favourite").Click())
	require.NoError(t, expect.Locator(page.Locator("#outfit-favourite")).ToHaveAttribute("aria-pressed", "true"))

	gotoAndWait(t, page, webappURL+"/outfits")
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "★ Favourites"}).Click())
	list := page.Locator("#outfits-list")
	require.NoError(t, expect.Locator(list).ToContainText(starredOutfit))
	require.NoError(t, expect.Locator(list).Not().ToContainText(otherOutfit))
	require.NoError(t, expect.Page(page).ToHaveURL(webappURL+"/outfits?fav=1"))
}

func TestE2ETripPickerFavourites(t *testing.T) {
	t.Parallel()

	page, tripURL := createReviewTrip(t, "trip-picker-favourites@example.com")
	suffix := uuid.Must(uuid.NewV7()).String()[:8]
	starred, plain := "Picker Star "+suffix, "Picker Plain "+suffix
	createItemViaAPI(t, page, starred, "Tops")
	createItemViaAPI(t, page, plain, "Tops")
	gotoAndWait(t, page, webappURL+"/wardrobe")
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", starred)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, page.Locator("#item-favourite").Click())
	require.NoError(t, expect.Locator(page.Locator("#item-favourite")).ToHaveAttribute("aria-pressed", "true"))

	gotoAndWait(t, page, tripURL+"?day=2027-06-13")
	pieces := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe pieces"})
	require.NoError(t, expect.Locator(pieces).ToContainText(plain))
	filters := page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Filter wardrobe pieces and outfits"})
	require.NoError(t, filters.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "★ Favourites"}).Click())
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`fav=1`)))
	require.NoError(t, expect.Locator(pieces).ToContainText(starred))
	require.NoError(t, expect.Locator(pieces).Not().ToContainText(plain))

	require.NoError(t, pieces.GetByLabel(starred).Check())
	require.NoError(t, page.GetByLabel("Look name").Fill("Starred day"))
	require.NoError(t, tripReviewButton(page.Locator("main"), "Save look").Click())
	require.NoError(t, expect.Locator(page.Locator("#trip-day-2027-06-13")).ToContainText(starred))
}
