package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EOutfitViewTabsArrowKeys(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfit-view-tabs@example.com"))
	suffix := uuid.Must(uuid.NewV7()).String()[:8]
	itemName := "Tabs Oxford " + suffix
	outfitName := "Tabs Fit " + suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)

	gotoAndWait(t, page, webappURL+"/outfits")
	href, err := page.Locator(fmt.Sprintf("a[href^='/outfits/']:has-text('%s')", outfitName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)

	tab := func(name string) playwright.Locator {
		return page.GetByRole("tab", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	require.NoError(t, expect.Locator(tab("Flat lay")).ToHaveAttribute("aria-selected", "true"))
	require.NoError(t, expect.Locator(page.Locator("#outfit-layout")).ToBeVisible())

	require.NoError(t, tab("Flat lay").Focus())
	require.NoError(t, page.Keyboard().Press("ArrowRight"))
	require.NoError(t, expect.Locator(tab("Card")).ToHaveAttribute("aria-selected", "true"))
	require.NoError(t, expect.Locator(tab("Card")).ToBeFocused())
	require.NoError(t, expect.Locator(page.Locator("#outfit-card")).ToBeVisible())
	card := page.Locator("#outfit-card")
	require.NoError(t, expect.Locator(card.GetByRole("img", playwright.LocatorGetByRoleOptions{Name: "Not rated"})).ToBeVisible())
	require.NoError(t, expect.Locator(card).ToContainText("OUT-"))
	require.NoError(t, expect.Locator(card).ToContainText("You/?"))
	require.NoError(t, expect.Locator(card).ToContainText(regexp.MustCompile(`(Normal|Effect|Ritual) Monster|(Spell|Trap) Card`)))
	require.NoError(t, expect.Locator(page.Locator("#outfit-layout")).ToBeHidden())

	require.NoError(t, page.Keyboard().Press("ArrowLeft"))
	require.NoError(t, page.Keyboard().Press("ArrowLeft"))
	require.NoError(t, expect.Locator(tab("Head to toe")).ToHaveAttribute("aria-selected", "true"))
	require.NoError(t, expect.Locator(page.Locator("#outfit-stack")).ToBeVisible())
}
