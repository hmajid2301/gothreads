package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItemTabsOneActive(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-tabs@example.com"))
	itemName := "Tab Test " + uuid.Must(uuid.NewV7()).String()[:8]
	createItemViaAPI(t, page, itemName, "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)

	gotoAndWait(t, page, webappURL+href)
	waitForAlpine(t, page)
	assertOneActiveTab(t, page, "Overview")

	require.NoError(t, itemTabLink(page, "Wear").Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`\?tab=wear$`)))
	assertOneActiveTab(t, page, "Wear")

	require.NoError(t, itemTabLink(page, "Fit").Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`\?tab=fit$`)))
	assertOneActiveTab(t, page, "Fit")

	_, err = page.GoBack()
	require.NoError(t, err)
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`\?tab=wear$`)))
	waitForAlpine(t, page)
	assertOneActiveTab(t, page, "Wear")

	gotoAndWait(t, page, fmt.Sprintf("%s%s?tab=wear", webappURL, href))
	waitForAlpine(t, page)
	assertOneActiveTab(t, page, "Wear")

	require.NoError(t, itemTabLink(page, "Overview").Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`\?tab=overview$`)))
	assertOneActiveTab(t, page, "Overview")
}

func itemTabLink(page playwright.Page, name string) playwright.Locator {
	return page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Item sections"}).
		GetByRole("link", playwright.LocatorGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
}

func assertOneActiveTab(t *testing.T, page playwright.Page, name string) {
	t.Helper()
	nav := page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Item sections"})
	require.NoError(t, expect.Locator(nav.Locator("a.bg-primary")).ToHaveCount(1))
	require.NoError(t, expect.Locator(nav.Locator("a.bg-primary")).ToHaveText(name))
	require.NoError(t, expect.Locator(nav.Locator("a.bg-primary")).ToHaveClass(regexp.MustCompile(`\btext-ink\b`)))
	require.NoError(t, expect.Locator(nav.Locator("a.bg-primary.text-muted-foreground")).ToHaveCount(0))
	require.NoError(t, expect.Locator(nav.Locator("a[aria-current='page']")).ToHaveCount(1))
	require.NoError(t, expect.Locator(nav.Locator("a[aria-current='page']")).ToHaveText(name))
}
