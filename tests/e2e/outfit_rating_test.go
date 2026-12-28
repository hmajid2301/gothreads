package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EOutfits_ManualAndAIRating(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfits-manual-rating@example.com"))
	setupSmockerMocks(t, "docker/smocker/outfit_manual_rating.yaml")
	createItemViaAPI(t, page, "Manual Rating Linen Shirt", "Tops")
	createOutfitViaUI(t, page, "Linen Weekend", "Manual Rating Linen Shirt")
	openOutfit(t, page, "Linen Weekend")
	detailURL := page.URL()
	manual := page.Locator("#manual-outfit-rating")
	card := page.Locator("a[data-nav-card]:has-text('Linen Weekend')")

	require.NoError(t, expect.Locator(manual).ToContainText("Not rated"))
	require.NoError(t, manual.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "8 out of 10", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(manual).ToContainText("8/10"))

	gotoAndWait(t, page, detailURL)
	require.NoError(t, expect.Locator(manual).ToContainText("8/10"))
	gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))
	require.NoError(t, expect.Locator(card).ToContainText("8/10"))
	require.NoError(t, expect.Locator(card).ToContainText("Your rating: 8 out of 10"))

	gotoAndWait(t, page, detailURL)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Get an AI rating"}).Click())
	waitForText(t, page, "#rating-result", "Linen keeps this relaxed.")
	result := page.Locator("#rating-result")
	require.NoError(t, expect.Locator(ratingSectionToggle(result, "Full review")).ToHaveAttribute("aria-expanded", "true"))
	require.NoError(t, expect.Locator(result.Locator("#rating-review")).ToBeVisible())
	require.NoError(t, expect.Locator(ratingSummary(result)).ToBeHidden())
	require.NoError(t, ratingSectionToggle(result, "Full review").Click())
	require.NoError(t, expect.Locator(ratingSummary(result)).ToBeVisible())
	expandRatingSection(t, result, "Full review")
	require.NoError(t, expect.Locator(ratingSummary(result)).ToBeHidden())
	require.NoError(t, expect.Locator(result.Locator("#rating-strengths")).ToBeHidden())
	expandRatingSection(t, result, "Strengths (1)")
	require.NoError(t, expect.Locator(result.Locator("#rating-strengths")).ToContainText("Easy palette"))
	expandRatingSection(t, result, "Improvements (1)")
	require.NoError(t, expect.Locator(result.Locator("#rating-improvements")).ToContainText("Try loafers"))
	require.NoError(t, expect.Locator(manual).ToContainText("8/10"))

	gotoAndWait(t, page, detailURL)
	require.NoError(t, expect.Locator(ratingSectionToggle(result, "Full review")).ToHaveAttribute("aria-expanded", "false"))
	require.NoError(t, expect.Locator(result.Locator("#rating-review")).ToBeHidden())
	require.NoError(t, expect.Locator(ratingSummary(result)).ToBeVisible())

	require.NoError(t, manual.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Clear"}).Click())
	require.NoError(t, expect.Locator(manual).ToContainText("Not rated"))
	gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))
	require.NoError(t, expect.Locator(card).ToContainText("AI · 7/10"))
	require.NoError(t, expect.Locator(card).ToContainText("AI rating: 7 out of 10"))
}

func TestE2EOutfits_RatingHarmonyFromPhotos(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfits-harmony-photos@example.com"))
	setupSmockerMocks(t, "docker/smocker/outfit_rating_success.yaml")
	createItemWithBrandViaAPI(t, page, itemSeed{Name: "Harmony Photo Blazer", Category: "Tops", Color: "Navy"})
	createOutfitViaUI(t, page, "Harmony Navy Fit", "Harmony Photo Blazer")
	openOutfit(t, page, "Harmony Navy Fit")
	require.NoError(t, page.Locator("#outfit-no-photo input[type='file'][name='image']").SetInputFiles([]playwright.InputFile{
		{Name: "me.png", MimeType: "image/png", Buffer: largeNoisyPNG(600, 800)},
	}))
	require.NoError(t, expect.Locator(page.Locator("#outfit-photos img")).ToHaveCount(1))

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Get an AI rating"}).Click())

	waitForText(t, page, "#rating-result", "Navy on navy tends to read calm and tidy.")
	result := page.Locator("#rating-result")
	require.NoError(t, expect.Locator(result).ToContainText("Colours 8/10"))
	harmony := result.Locator("[data-harmony='photos']")
	require.NoError(t, expect.Locator(harmony).ToContainText("Monochrome"))
	require.NoError(t, expect.Locator(harmony.GetByRole("list", playwright.LocatorGetByRoleOptions{Name: "Palette"})).ToContainText("navy"))
	swaps := harmony.GetByRole("list", playwright.LocatorGetByRoleOptions{Name: "Colour swaps"}).Locator("li")
	require.NoError(t, expect.Locator(swaps).ToHaveCount(1))
	require.NoError(t, expect.Locator(swaps).ToContainText("Harmony Photo Blazer: A camel blazer would add warmth."))
	require.NoError(t, expect.Locator(result).Not().ToContainText("from colour rules"))
}

func TestE2EOutfits_RatingHarmonyFromColourRules(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfits-harmony-rules@example.com"))
	setupSmockerMocks(t, "docker/smocker/outfit_rating_success.yaml")
	createItemWithBrandViaAPI(t, page, itemSeed{Name: "Harmony Rules Red Tee", Category: "Tops", Color: "Red"})
	createItemWithBrandViaAPI(t, page, itemSeed{Name: "Harmony Rules Pink Trousers", Category: "Bottoms", Color: "Pink"})
	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	pickBuilderItem(t, page, "Tops", "Harmony Rules Red Tee")
	pickBuilderItem(t, page, "Bottoms", "Harmony Rules Pink Trousers")
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(2))

	require.NoError(t, page.Locator("button:has-text('Get an AI rating')").Click())

	waitForText(t, page, "#rating-result", "Smocker rates the red and pink look.")
	result := page.Locator("#rating-result")
	require.NoError(t, expect.Locator(result).ToContainText("Colours 7/10"))
	harmony := result.Locator("[data-harmony='rules']")
	require.NoError(t, expect.Locator(harmony).ToContainText("tend to clash"))
	require.NoError(t, expect.Locator(harmony).ToContainText("from colour rules"))
	require.NoError(t, expect.Locator(harmony.GetByRole("list", playwright.LocatorGetByRoleOptions{Name: "Palette"}).Locator("li")).ToHaveCount(2))
	require.NoError(t, expect.Locator(harmony.GetByRole("list", playwright.LocatorGetByRoleOptions{Name: "Colour swaps"})).ToHaveCount(0))
}

func ratingSectionToggle(scope playwright.Locator, name string) playwright.Locator {
	return scope.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
}

func ratingSummary(scope playwright.Locator) playwright.Locator {
	return scope.Locator("p.line-clamp-2")
}

func expandRatingSection(t *testing.T, scope playwright.Locator, name string) {
	t.Helper()

	toggle := ratingSectionToggle(scope, name)
	require.NoError(t, toggle.Click())
	require.NoError(t, expect.Locator(toggle).ToHaveAttribute("aria-expanded", "true"))
}
