package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EOutfitPlanADay(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfit-plan-a-day@example.com"))
	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	itemName := "Plan Day Shirt " + suffix
	outfitName := "Plan Day Fit " + suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)

	gotoAndWait(t, page, webappURL+"/outfits")
	href, err := page.Locator(fmt.Sprintf("a[href^='/outfits/']:has-text('%s')", outfitName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)

	require.NoError(t, expect.Locator(page.Locator("#outfit-layout")).ToContainText(itemName))

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Plan a day"}).Click())
	dateInput := page.GetByLabel("Plan for date")
	require.NoError(t, expect.Locator(dateInput).ToBeVisible())

	day := time.Now().UTC().AddDate(0, 2, 0)
	require.NoError(t, dateInput.Fill(day.Format(time.DateOnly)))

	resp, err := page.ExpectResponse("**/calendar/entries", func() error {
		return page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Plan", Exact: playwright.Bool(true)}).Click()
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText(fmt.Sprintf("Planned %s", outfitName)))

	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, day.Format("2006-01")))
	cell := page.Locator(fmt.Sprintf("#day-%s", day.Format(time.DateOnly)))
	require.NoError(t, expect.Locator(cell).ToContainText(outfitName))
	require.NoError(t, expect.Locator(cell.Locator("[data-planned-bar]")).ToHaveCount(1))
}
