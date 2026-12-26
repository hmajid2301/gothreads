package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItemHistoryFilterChips(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("item-history@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 1000))
	name := fmt.Sprintf("Navy Overshirt %s", uuid.Must(uuid.NewV7()).String()[:8])
	createItemViaAPI(t, page, name, "Outerwear")
	openDockItem(t, page, name)
	dock := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Actions"})

	require.NoError(t, dock.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wear today", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#item-sentence-wears")).ToHaveText("Worn once, today."))
	require.NoError(t, page.Locator("#laundry-status").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Already washed it"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Marked as washed"))

	require.NoError(t, itemTabLink(page, "History").Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`\?tab=history$`)))
	timeline := page.GetByRole("region", playwright.PageGetByRoleOptions{Name: "Timeline"})
	chips := timeline.GetByRole("group", playwright.LocatorGetByRoleOptions{Name: "Show"})
	chip := func(label string) playwright.Locator {
		return chips.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: label, Exact: playwright.Bool(true)})
	}
	require.NoError(t, expect.Locator(chip("Everything")).ToHaveAttribute("aria-pressed", "true"))
	require.NoError(t, expect.Locator(chip("Repairs 1")).ToHaveCount(0))
	require.NoError(t, expect.Locator(timeline.Locator("li[data-kind='wear']")).ToBeVisible())
	require.NoError(t, expect.Locator(timeline.Locator("li[data-kind='wash']")).ToContainText("Washed · after 1 wear"))
	require.NoError(t, expect.Locator(timeline.Locator("li[data-kind='purchase']")).ToContainText("Added to your wardrobe"))

	require.NoError(t, chip("Washes 1").Click())

	require.NoError(t, expect.Locator(chip("Washes 1")).ToHaveAttribute("aria-pressed", "true"))
	require.NoError(t, expect.Locator(chip("Everything")).ToHaveAttribute("aria-pressed", "false"))
	require.NoError(t, expect.Locator(timeline.Locator("li[data-kind='wash']")).ToBeVisible())
	require.NoError(t, expect.Locator(timeline.Locator("li[data-kind='wear']")).ToBeHidden())
	require.NoError(t, expect.Locator(timeline.Locator("li[data-kind='purchase']")).ToBeHidden())

	require.NoError(t, chip("Everything").Click())
	require.NoError(t, expect.Locator(timeline.Locator("li[data-kind='wear']")).ToBeVisible())
}
