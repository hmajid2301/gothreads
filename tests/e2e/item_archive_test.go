package e2e

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_ArchiveAndUnarchive(t *testing.T) {
	t.Parallel()

	name := fmt.Sprintf("Retired Jacket %s", uuid.Must(uuid.NewV7()).String()[:8])
	page := setupTestWithLogin(t, "item-archive@example.com")
	page.On("dialog", func(d playwright.Dialog) { _ = d.Accept() })
	createItemViaAPI(t, page, name, "Outerwear")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	card := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", name))
	href, err := card.First().GetAttribute("href")
	require.NoError(t, err)

	gotoAndWait(t, page, webappURL+href)
	openItemMenu(t, page)
	require.NoError(t, page.GetByRole("menuitem", playwright.PageGetByRoleOptions{Name: "Archive", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.Locator(`textarea[name="note"]`).Fill("Sold on Vinted"))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Archive", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("main")).ToContainText("Archived"))
	require.NoError(t, expect.Locator(page.Locator("main")).ToContainText("Sold on Vinted"))
	unarchive := page.GetByRole("menuitem", playwright.PageGetByRoleOptions{Name: "Unarchive"})

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, expect.Locator(card).ToHaveCount(0))
	showArchived := page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Show archived"})
	require.NoError(t, showArchived.Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/wardrobe?archived=1", webappURL)))
	require.NoError(t, expect.Locator(card).ToHaveCount(1))

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	require.NoError(t, expect.Locator(page.Locator("body")).Not().ToContainText(name))

	gotoAndWait(t, page, webappURL+href)
	openItemMenu(t, page)
	require.NoError(t, unarchive.Click())
	openItemMenu(t, page)
	require.NoError(t, expect.Locator(page.GetByRole("menuitem", playwright.PageGetByRoleOptions{Name: "Archive", Exact: playwright.Bool(true)})).ToBeVisible())
	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, expect.Locator(card).ToHaveCount(1))
}

func openItemMenu(t *testing.T, page playwright.Page) {
	t.Helper()

	waitForAlpine(t, page)
	trigger := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "More actions"})
	if expanded, _ := trigger.GetAttribute("aria-expanded"); expanded != "true" {
		require.NoError(t, trigger.Click())
	}
	require.NoError(t, expect.Locator(page.GetByRole("menu", playwright.PageGetByRoleOptions{Name: "More actions"})).ToBeVisible())
}
