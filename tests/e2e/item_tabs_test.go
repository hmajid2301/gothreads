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
	require.NoError(t, page.SetViewportSize(390, 844))
	itemName := "Tab Test " + uuid.Must(uuid.NewV4()).String()[:8]
	createItemViaAPI(t, page, itemName, "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)

	gotoAndWait(t, page, webappURL+href)
	waitForAlpine(t, page)
	assertOneActiveTab(t, page, "Overview")
	require.NoError(t, expect.Locator(itemTabLink(page, "Fit")).ToHaveCount(0))

	require.NoError(t, itemTabLink(page, "History").Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`\?tab=history$`)))
	assertOneActiveTab(t, page, "History")
	require.NoError(t, expect.Locator(page.Locator("#item-tab")).ToContainText("Wear history"))

	require.NoError(t, itemTabLink(page, "Overview").Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(regexp.QuoteMeta(href)+`$`)))
	assertOneActiveTab(t, page, "Overview")

	_, err = page.GoBack()
	require.NoError(t, err)
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`\?tab=history$`)))
	waitForAlpine(t, page)
	assertOneActiveTab(t, page, "History")

	gotoAndWait(t, page, fmt.Sprintf("%s%s?tab=wear", webappURL, href))
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`\?tab=history$`)))
	assertOneActiveTab(t, page, "History")

	gotoAndWait(t, page, fmt.Sprintf("%s%s?tab=fit", webappURL, href))
	require.NoError(t, page.WaitForURL(regexp.MustCompile(regexp.QuoteMeta(href)+`#fit$`)))
	assertOneActiveTab(t, page, "Overview")
	require.NoError(t, expect.Locator(page.Locator("#fit")).ToBeInViewport())

	gotoAndWait(t, page, fmt.Sprintf("%s%s?tab=repairs", webappURL, href))
	require.NoError(t, page.WaitForURL(regexp.MustCompile(regexp.QuoteMeta(href)+`#care-repairs$`)))
	require.NoError(t, expect.Locator(page.Locator("#care-repairs").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "It's away now"})).ToBeVisible())
}

func itemTabLink(page playwright.Page, name string) playwright.Locator {
	return page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Item sections"}).
		GetByRole("link", playwright.LocatorGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
}

func assertOneActiveTab(t *testing.T, page playwright.Page, name string) {
	t.Helper()
	nav := page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Item sections"})
	require.NoError(t, expect.Locator(nav.Locator("a.border-primary")).ToHaveCount(1))
	require.NoError(t, expect.Locator(nav.Locator("a.border-primary")).ToHaveText(name))
	require.NoError(t, expect.Locator(nav.Locator("a.border-primary")).ToHaveClass(regexp.MustCompile(`\btext-foreground\b`)))
	require.NoError(t, expect.Locator(nav.Locator("a.border-primary.text-muted-foreground")).ToHaveCount(0))
	require.NoError(t, expect.Locator(nav.Locator("a[aria-current='page']")).ToHaveCount(1))
	active := nav.Locator("a[aria-current='page']")
	require.NoError(t, expect.Locator(active).ToHaveText(name))
	fullyPainted, err := active.Evaluate(`tab => {
		const nav = tab.parentElement;
		return tab.getBoundingClientRect().bottom <= nav.getBoundingClientRect().top + nav.clientTop + nav.clientHeight;
	}`, nil)
	require.NoError(t, err)
	require.Equal(t, true, fullyPainted, "the active underline must fit inside the scrollport")
}
