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
