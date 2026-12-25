package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EOutfitWearTodayShowsOnCalendar(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfit-wear-today@example.com"))
	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	itemName := "Wear Today Shirt " + suffix
	outfitName := "Wear Today Fit " + suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)

	gotoAndWait(t, page, webappURL+"/outfits")
	href, err := page.Locator(fmt.Sprintf("a[href^='/outfits/']:has-text('%s')", outfitName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)

	wear := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Wear today", Exact: playwright.Bool(true)})
	for range 2 {
		resp, err := page.ExpectResponse("**/calendar/days/*", func() error { return wear.Click() })
		require.NoError(t, err)
		require.Equal(t, 200, resp.Status(), "Wear today request must succeed")
		require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText(fmt.Sprintf("Logged %s as worn", outfitName)))
	}

	today := time.Now().UTC().Format(time.DateOnly)
	gotoAndWait(t, page, webappURL+"/calendar")
	cell := page.Locator("#day-" + today)
	require.NoError(t, expect.Locator(cell).ToContainText(outfitName))
	require.NoError(t, expect.Locator(cell).ToContainText("Worn"))

	gotoAndWait(t, page, webappURL+"/wardrobe")
	itemHref, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+itemHref)
	require.NoError(t, expect.Locator(page.Locator("#wear-count")).ToHaveText("once"), "repeated Wear today must not double-count")
}

func TestE2EOutfitWearTodayThenBackToCalendar(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfit-wear-today-back@example.com"))
	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	itemName := "Back Shirt " + suffix
	outfitName := "Back Fit " + suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)

	today := time.Now().UTC().Format(time.DateOnly)
	gotoAndWait(t, page, webappURL+"/calendar")
	cell := page.Locator("#day-" + today)
	require.NoError(t, expect.Locator(cell).Not().ToContainText(outfitName))

	// Navigate in-app (boosted links) the way a user would: Calendar -> Outfits -> outfit.
	require.NoError(t, page.Locator("a[href='/outfits']:visible").First().Click())
	require.NoError(t, page.WaitForURL("**/outfits"))
	require.NoError(t, page.Locator(fmt.Sprintf("a[href^='/outfits/']:has-text('%s')", outfitName)).First().Click())
	require.NoError(t, page.WaitForURL("**/outfits/*"))

	wear := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Wear today", Exact: playwright.Bool(true)})
	require.NoError(t, wear.Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText(fmt.Sprintf("Logged %s as worn", outfitName)))

	_, err := page.GoBack()
	require.NoError(t, err)
	_, err = page.GoBack()
	require.NoError(t, err)
	require.NoError(t, page.WaitForURL("**/calendar"))
	require.NoError(t, expect.Locator(cell).ToContainText(outfitName), "Back to Calendar must not restore a stale snapshot")

	// Also via the nav link.
	require.NoError(t, page.Locator("a[href='/outfits']:visible").First().Click())
	require.NoError(t, page.WaitForURL("**/outfits"))
	require.NoError(t, page.Locator("a[href='/calendar']:visible").First().Click())
	require.NoError(t, page.WaitForURL("**/calendar"))
	require.NoError(t, expect.Locator(cell).ToContainText(outfitName))
}
