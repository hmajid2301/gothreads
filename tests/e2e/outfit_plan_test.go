package e2e

import (
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EOutfitBuilder_BuildForFutureDay(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfit-plan@example.com"))
	itemName := "Plan Ahead Shirt"
	createItemViaAPI(t, page, itemName, "Tops")
	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month()+2, 12, 0, 0, 0, 0, time.UTC)

	openCalendarDay(t, page, day)
	editor := dayPanel(page)
	require.NoError(t, editor.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Build a new outfit"}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(fmt.Sprintf(`/outfits/new\?date=%s$`, day.Format(time.DateOnly)))))
	waitForAlpine(t, page)

	require.NoError(t, expect.Locator(page.Locator("#weather-badge")).ToContainText(fmt.Sprintf("For %s", day.Format("Mon 2 Jan"))))
	require.NoError(t, expect.Locator(page.Locator("#outfit-planned-on")).ToHaveValue(day.Format(time.DateOnly)))
	pickBuilderItem(t, page, "Tops", itemName)
	require.NoError(t, page.Locator("#outfit-name").Fill("Planned Ahead"))
	submitNewOutfit(t, page)

	require.NoError(t, page.WaitForURL(regexp.MustCompile(fmt.Sprintf(`/calendar\?month=%s$`, day.Format("2006-01")))))
	cell := page.Locator(fmt.Sprintf("#day-%s", day.Format(time.DateOnly)))
	require.NoError(t, expect.Locator(cell).ToContainText("Planned Ahead"))
	require.NoError(t, expect.Locator(cell.Locator("[data-planned-bar]")).ToHaveCount(1))
}

func TestE2EOutfitBuilderReuseForFutureDay(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfit-plan-reuse@example.com"))
	const shirt = "Navy Oxford"
	createItemViaAPI(t, page, shirt, "Tops")
	createOutfitViaUI(t, page, "Original Plan", shirt)
	day := time.Now().UTC().AddDate(0, 0, 5)

	openCalendarDay(t, page, day)
	require.NoError(t, dayPanel(page).GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Build a new outfit"}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(fmt.Sprintf(`/outfits/new\?date=%s$`, day.Format(time.DateOnly)))))
	waitForAlpine(t, page)
	pickBuilderItem(t, page, "Tops", shirt)
	require.NoError(t, expect.Locator(page.Locator("#builder-reuse-notice")).ToContainText("Original Plan"))
	submitNewOutfit(t, page)

	require.NoError(t, page.WaitForURL(regexp.MustCompile(fmt.Sprintf(`/calendar\?month=%s$`, day.Format("2006-01")))))
	cell := page.Locator(fmt.Sprintf("#day-%s", day.Format(time.DateOnly)))
	require.NoError(t, expect.Locator(cell).ToContainText("Original Plan"))
	require.NoError(t, expect.Locator(cell.Locator("[data-planned-bar]")).ToHaveCount(1))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Added your existing outfit to the calendar"))
}
