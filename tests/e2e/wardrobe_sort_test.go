package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EWardrobe_Sort(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, fmt.Sprintf("wardrobe-sort-%s@example.com", uuid.Must(uuid.NewV7())))
	wears := map[string]int{"Grey merino crew": 0, "White oxford": 3, "Navy overshirt": 1}
	for _, name := range []string{"Grey merino crew", "White oxford", "Navy overshirt"} {
		createItemViaAPI(t, page, name, "Tops")
	}

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	cards := page.Locator("#wardrobe-grid a[href*='/items/']")
	require.NoError(t, expect.Locator(cards).ToHaveCount(3))
	for name, n := range wears {
		href, err := cards.Filter(playwright.LocatorFilterOptions{HasText: name}).GetAttribute("href")
		require.NoError(t, err)
		logWears(t, page, href, n)
	}

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, expect.Locator(cards).ToContainText([]string{"Navy overshirt", "White oxford", "Grey merino crew"}, playwright.LocatorAssertionsToContainTextOptions{UseInnerText: playwright.Bool(true)}))

	sortSelect := page.GetByLabel("Sort", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})
	_, err := sortSelect.SelectOption(playwright.SelectOptionValues{Labels: playwright.StringSlice("Most worn")})
	require.NoError(t, err)
	require.NoError(t, page.WaitForURL("**/wardrobe?*sort=most-worn*"))
	require.NoError(t, expect.Locator(cards).ToContainText([]string{"White oxford", "Navy overshirt", "Grey merino crew"}, playwright.LocatorAssertionsToContainTextOptions{UseInnerText: playwright.Bool(true)}))

	_, err = sortSelect.SelectOption(playwright.SelectOptionValues{Labels: playwright.StringSlice("Category")})
	require.NoError(t, err)
	require.NoError(t, page.WaitForURL(func(url string) bool { return !strings.Contains(url, "sort=") }))
	require.NoError(t, expect.Locator(cards).ToContainText([]string{"Navy overshirt", "White oxford", "Grey merino crew"}, playwright.LocatorAssertionsToContainTextOptions{UseInnerText: playwright.Bool(true)}))
}
