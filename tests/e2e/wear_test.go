package e2e

import (
	"fmt"
	"net/http"
	"regexp"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EWear_LogFromItemDetail(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("wear-log@example.com"))

	itemName := "Wear Test Shirt"
	createItemViaAPI(t, page, itemName, "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	waitForAlpine(t, page)

	wearCount := page.Locator("#item-sentence-wears")
	require.NoError(t, expect.Locator(wearCount).ToHaveText("Not worn yet."))

	wearBtn := page.Locator("button:has-text('Wear today')")
	require.NoError(t, wearBtn.Click())
	require.NoError(t, expect.Locator(wearCount).ToHaveText("Worn once, today."))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Logged wear #1"))

	require.NoError(t, wearBtn.Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Logged wear #1"))
	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(wearCount).ToHaveText("Worn once, today."), "a second wear on the same day counts once")

	logWearOn(t, page, href, time.Now().UTC().AddDate(0, 0, -1))
	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("#wear-count")).ToHaveText("twice"))
}

func TestE2EWear_HistoryShowsWornDay(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("wear-history@example.com"))

	itemName := "Wear History " + uuid.Must(uuid.NewV4()).String()[:8]
	createItemViaAPI(t, page, itemName, "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	waitForAlpine(t, page)
	require.NoError(t, page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Item sections"}).GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "History"}).Click())

	history := page.Locator("section[aria-label='Wear history']")
	require.NoError(t, expect.Locator(history).ToContainText("Not worn yet"))
	require.NoError(t, expect.Locator(history.GetByRole("grid")).ToHaveCount(0))

	require.NoError(t, history.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Mark as worn today"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#wear-count")).ToHaveText("once"))
	require.NoError(t, expect.Locator(history).ToContainText("Worn once · last on"))
	require.NoError(t, expect.Locator(history).Not().ToContainText("Not worn yet"))
	require.NoError(t, expect.Locator(history.Locator(`[role="gridcell"] [aria-current="date"]`)).ToHaveAttribute("aria-label", regexp.MustCompile(`, worn, today$`)))
	require.NoError(t, expect.Locator(history.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Mark as worn today"})).ToHaveCount(0))
}

func logWearOn(t *testing.T, page playwright.Page, itemPath string, day time.Time) {
	t.Helper()

	resp, err := page.Request().Post(fmt.Sprintf("%s%s/wear", webappURL, itemPath), playwright.APIRequestContextPostOptions{
		Data: map[string]string{"worn_on": day.Format(time.DateOnly)},
	})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.Status())
}
