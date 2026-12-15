package e2e

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EOutfitDrafts_AutosaveAndPublish(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "outfit-drafts@example.com")
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Draft Tee %s", suffix)
	jeansName := fmt.Sprintf("Draft Jeans %s", suffix)
	outfitName := fmt.Sprintf("Draft Outfit %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	createItemViaAPI(t, page, jeansName, "Bottoms")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	waitForAlpine(t, page)

	wardrobe := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe items"})
	require.NoError(t, wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: teeName}).Click())
	require.NoError(t, expect.Locator(page.Locator("#draft-status")).ToHaveText("Saved"))
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/outfits/[0-9a-f-]+/edit$`)))
	editURL := page.URL()
	draftPath := strings.TrimPrefix(editURL, webappURL)

	_, err := page.Reload()
	require.NoError(t, err)
	waitForAlpine(t, page)
	wardrobe = page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe items"})
	require.NoError(t, expect.Locator(wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: teeName})).ToHaveAttribute("aria-pressed", "true"))

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits?tab=drafts", webappURL))
	draftLink := page.Locator(fmt.Sprintf("a[href='%s']", draftPath))
	require.NoError(t, expect.Locator(draftLink).ToHaveCount(1))
	require.NoError(t, draftLink.Click())
	require.NoError(t, page.WaitForURL(editURL))
	waitForAlpine(t, page)

	wardrobe = page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe items"})
	require.NoError(t, wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: jeansName}).Click())
	require.NoError(t, page.Locator("#outfit-details summary").Click())
	require.NoError(t, page.GetByLabel("Name", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill(outfitName))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save Outfit"}).Click())

	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))
	body := page.Locator("body")
	require.NoError(t, expect.Locator(body).ToContainText(outfitName))
	require.NoError(t, expect.Locator(body).ToContainText(jeansName))

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits?tab=drafts", webappURL))
	require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("a[href='%s']", draftPath))).ToHaveCount(0))
	gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))
	require.NoError(t, expect.Locator(page.Locator("body")).ToContainText(outfitName))
}

func TestE2EOutfitDrafts_FinishedOutfitDoesNotAutosave(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "outfit-drafts-finished@example.com")
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Finished Tee %s", suffix)
	jeansName := fmt.Sprintf("Finished Jeans %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	createItemViaAPI(t, page, jeansName, "Bottoms")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	waitForAlpine(t, page)
	wardrobe := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe items"})
	require.NoError(t, wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: teeName}).Click())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Create Outfit"}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Edit", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+/edit$`)))
	waitForAlpine(t, page)

	wardrobe = page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe items"})
	require.NoError(t, wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: jeansName}).Click())
	require.NoError(t, expect.Locator(page.Locator("#draft-autosave")).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.Locator("#draft-status")).ToHaveCount(0))
	_, err := page.Reload()
	require.NoError(t, err)
	waitForAlpine(t, page)

	wardrobe = page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe items"})
	require.NoError(t, expect.Locator(wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: jeansName})).ToHaveAttribute("aria-pressed", "false"))

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits?tab=drafts", webappURL))
	require.NoError(t, expect.Locator(page.Locator("body")).ToContainText("No drafts"))
}
