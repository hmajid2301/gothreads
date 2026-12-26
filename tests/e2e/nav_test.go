package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2EDesktopHeaderFits(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, fmt.Sprintf("nav-fit-%s@example.com", uuid.Must(uuid.NewV7())))

	for _, width := range []int{768, 1024, 1280, 1440} {
		t.Run(fmt.Sprintf("%dpx", width), func(t *testing.T) {
			require.NoError(t, page.SetViewportSize(width, 900))
			gotoAndWait(t, page, fmt.Sprintf("%s/ask", webappURL))

			header := page.Locator("header")
			require.NoError(t, expect.Locator(header.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Ask", Exact: playwright.Bool(true)})).ToBeVisible())
			require.NoError(t, expect.Locator(header.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Account menu"})).ToBeInViewport())

			result, err := page.Evaluate(`async () => {
				await document.fonts.ready;
				const header = document.querySelector('header');
				const more = header.querySelector('[aria-controls="more-panel"]');
				const home = header.querySelector('nav a[href="/"]');
				return {
					fits: header.scrollWidth <= header.clientWidth,
					scrollWidth: header.scrollWidth,
					moreOneLine: more.getBoundingClientRect().height <= home.getBoundingClientRect().height,
				};
			}`)
			require.NoError(t, err)
			layout, ok := result.(map[string]any)
			require.True(t, ok, "unexpected layout result: %v", result)
			assert.Equal(t, true, layout["fits"], "header widths: %v", layout)
			assert.Equal(t, true, layout["moreOneLine"], "More wraps: %v", layout)
		})
	}
}

func TestE2EMobileTabBarAndMore(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("nav-mobile@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)
	require.NoError(t, page.SetViewportSize(390, 844))
	gotoAndWait(t, page, webappURL)
	waitForAlpine(t, page)

	tabs := page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Main"})
	require.NoError(t, expect.Locator(tabs.GetByRole("link")).ToHaveText([]string{"Home", "Wardrobe", "Add", "Outfits", "Calendar"}))
	require.NoError(t, expect.Locator(tabs.Locator("a[aria-current='page']")).ToHaveText("Home"))
	tabBox, err := tabs.BoundingBox()
	require.NoError(t, err)
	assert.InDelta(t, 844, tabBox.Y+tabBox.Height, 1, "tab bar sits on the bottom edge")

	covered, err := page.Evaluate(`() => {
		window.scrollTo(0, document.documentElement.scrollHeight);
		const main = document.getElementById('main');
		const last = [...main.querySelectorAll('*')].filter(el => el.getClientRects().length).reduce((a, b) => b.getBoundingClientRect().bottom > a.getBoundingClientRect().bottom ? b : a);
		const bar = document.querySelector('nav[aria-label="Main"].fixed').getBoundingClientRect();
		return last.getBoundingClientRect().bottom > bar.top;
	}`)
	require.NoError(t, err)
	assert.Equal(t, false, covered, "the tab bar covers the end of the page")

	more := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "More", Exact: playwright.Bool(true)})
	sheet := page.GetByRole("dialog")
	require.NoError(t, more.Click())
	require.NoError(t, expect.Locator(sheet).ToBeVisible())
	require.NoError(t, expect.Locator(more).ToHaveAttribute("aria-expanded", "true"))
	require.NoError(t, expect.Locator(sheet.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Close"})).ToBeFocused())
	for _, group := range []string{"Care", "Plan & shop", "You"} {
		require.NoError(t, expect.Locator(sheet.GetByRole("group", playwright.LocatorGetByRoleOptions{Name: group})).ToBeVisible())
	}
	require.NoError(t, expect.Locator(page.Locator("#more-sheet-laundry-hint")).ToHaveText(regexp.MustCompile(`^\s*(\d+ to wash|Nothing to wash)\s*$`)))
	require.NoError(t, expect.Locator(page.Locator("#more-sheet-wishlist-hint")).ToHaveText(regexp.MustCompile(`^\s*(\d+ wants?|Nothing on it yet)\s*$`)))
	require.NoError(t, expect.Locator(sheet.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Laundry"})).ToHaveAccessibleDescription(regexp.MustCompile(`to wash`)))

	require.NoError(t, page.Keyboard().Press("Escape"))
	require.NoError(t, expect.Locator(sheet).ToBeHidden())
	require.NoError(t, expect.Locator(more).ToBeFocused())
	require.NoError(t, expect.Locator(more).ToHaveAttribute("aria-expanded", "false"))

	require.NoError(t, more.Click())
	require.NoError(t, sheet.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Wishlist"}).Click())
	require.NoError(t, expect.Page(page).ToHaveURL(fmt.Sprintf("%s/wishlist", webappURL)))
	require.NoError(t, expect.Locator(sheet).ToBeHidden())
	require.NoError(t, expect.Locator(tabs.Locator("a[aria-current='page']")).ToHaveCount(0))

	gotoAndWait(t, page, fmt.Sprintf("%s%s", webappURL, itemHref(t, page, "Chambray Shirt")))
	require.NoError(t, expect.Locator(tabs.Locator("a[aria-current='page']")).ToHaveText("Wardrobe"))
	dock := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Actions"})
	require.NoError(t, expect.Locator(dock.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wear today"})).ToBeVisible())
	dockBox, err := dock.BoundingBox()
	require.NoError(t, err)
	tabBox, err = tabs.BoundingBox()
	require.NoError(t, err)
	assert.LessOrEqual(t, dockBox.Y+dockBox.Height, tabBox.Y+1, "item dock sits above the tab bar")
}
