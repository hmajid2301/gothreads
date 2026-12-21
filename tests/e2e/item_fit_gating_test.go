package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItemFitGating(t *testing.T) {
	t.Parallel()
	email := fmt.Sprintf("fit-gating-%s@example.com", uuid.Must(uuid.NewV7()))
	page := setupTestWithLogin(t, email)
	seedOutfit(t, email, "market")
	seedOutfit(t, email, "office")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Rust Bomber Jacket')").First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s?tab=fit", webappURL, href))
	waitForAlpine(t, page)
	tab := page.Locator("#item-tab")
	require.NoError(t, tab.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Fits badly", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(tab).ToContainText("Set by you"))

	setMinFit(t, page, "Fits well")

	tomorrow := time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)
	suggested := openDaySuggestions(t, page, tomorrow)
	require.NoError(t, expect.Locator(suggested).ToContainText("Office Tuesday"))
	require.NoError(t, expect.Locator(suggested).Not().ToContainText("Saturday Market Run"))
	require.NoError(t, expect.Locator(page.GetByText("Saturday Market Run").First()).ToBeAttached())

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe?fit=poor", webappURL))
	grid := page.Locator("#wardrobe-grid")
	require.NoError(t, expect.Locator(grid.Locator("a[href^='/items/']:not([href*='tab=fit'])")).ToHaveCount(1))
	require.NoError(t, expect.Locator(grid).ToContainText("Rust Bomber Jacket"))
	require.NoError(t, expect.Locator(grid).ToContainText("Fits badly"))

	setMinFit(t, page, "Any fit")
	suggested = openDaySuggestions(t, page, tomorrow)
	require.NoError(t, expect.Locator(suggested).ToContainText("Office Tuesday"))
	require.NoError(t, expect.Locator(suggested).ToContainText("Saturday Market Run"))
}

func setMinFit(t *testing.T, page playwright.Page, label string) {
	t.Helper()
	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	waitForAlpine(t, page)
	row := page.Locator("#suggestions")
	require.NoError(t, row.Locator("summary").Click())
	resp, err := page.ExpectResponse("**/settings/min-fit", func() error {
		return row.GetByText(label, playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}).Click()
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())
}

func openDaySuggestions(t *testing.T, page playwright.Page, day string) playwright.Locator {
	t.Helper()
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar/days/%s/edit", webappURL, day))
	suggested := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Suggested outfits"})
	require.NoError(t, expect.Locator(suggested).ToBeVisible())
	return suggested
}
