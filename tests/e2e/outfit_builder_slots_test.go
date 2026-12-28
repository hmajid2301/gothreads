package e2e

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EOutfitBuilderMobileSlots(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, uniqueEmail("builder-mobile-slots@example.com"))
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Mobile Tee %s", suffix)
	jeansName := fmt.Sprintf("Mobile Jeans %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	createItemViaAPI(t, page, jeansName, "Bottoms")
	require.NoError(t, page.SetViewportSize(390, 844))

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	waitForAlpine(t, page)

	openTop := builderSlot(page, "Tops").Locator("button[data-open-slot]:visible")
	require.NoError(t, expect.Locator(openTop).ToBeVisible())
	box, err := openTop.BoundingBox()
	require.NoError(t, err)
	require.Less(t, box.Y, 400.0, "the first empty slot sits above the fold")
	require.NoError(t, expect.Locator(page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Main"})).ToBeHidden(), "the save dock replaces the tab bar")
	require.NoError(t, expect.Locator(page.Locator("#builder-picker")).ToBeHidden(), "phones keep the picker closed until a slot is tapped")

	require.NoError(t, openTop.Click())
	sheet := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Choose a top"})
	require.NoError(t, expect.Locator(sheet).ToBeVisible())
	require.NoError(t, page.Keyboard().Press("Escape"))
	require.NoError(t, expect.Locator(page.Locator("#builder-picker")).ToBeHidden(), "Escape closes the sheet")
	require.NoError(t, expect.Locator(openTop).ToBeFocused(), "focus returns to the slot")

	require.NoError(t, openTop.Click())
	require.NoError(t, sheet.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Done"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#builder-picker")).ToBeHidden(), "Done closes the sheet")

	require.NoError(t, openTop.Click())
	require.NoError(t, expect.Locator(sheet).ToBeVisible())
	require.NoError(t, expect.Locator(sheet.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: jeansName})).ToHaveCount(0))
	require.NoError(t, sheet.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: teeName}).Click())
	require.NoError(t, expect.Locator(page.Locator("#builder-picker")).ToBeHidden())
	require.NoError(t, expect.Locator(builderSlot(page, "Tops")).ToContainText(teeName))

	save := page.Locator("#builder-submit-mobile")
	require.NoError(t, expect.Locator(save).ToBeInViewport())
	require.NoError(t, save.Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))
	require.NoError(t, expect.Locator(page.Locator("body")).ToContainText(teeName))
}

func TestE2EOutfitBuilderPickerFollowsSelection(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, uniqueEmail("builder-picker-sync@example.com"))
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Sync Tee %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	id := strings.TrimPrefix(itemHref(t, page, teeName), "/items/")
	require.NoError(t, page.SetViewportSize(1440, 900))

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new?items=%s", webappURL, id))
	waitForAlpine(t, page)
	require.NoError(t, builderSlot(page, "Tops").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Change %s", teeName)}).Click())
	card := builderPickerItem(page, "Tops", teeName)
	require.NoError(t, expect.Locator(card).ToHaveAttribute("aria-pressed", "true"))

	require.NoError(t, builderSlot(page, "Tops").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Remove %s", teeName)}).Click())
	require.NoError(t, expect.Locator(card).ToHaveAttribute("aria-pressed", "false"), "the open picker follows the slot's ✕")
	require.NoError(t, expect.Locator(builderPicker(page, "Tops")).Not().ToContainText("In outfit"))
}

func TestE2EOutfitBuilderPreselectsItems(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, uniqueEmail("builder-preselect@example.com"))
	suffix := time.Now().Format("150405.000")
	shoesName := fmt.Sprintf("Preselect Loafers %s", suffix)
	createItemViaAPI(t, page, shoesName, "Shoes")
	id := strings.TrimPrefix(itemHref(t, page, shoesName), "/items/")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new?items=%s", webappURL, id))
	waitForAlpine(t, page)

	require.NoError(t, expect.Locator(builderSlot(page, "Shoes")).ToContainText(shoesName))
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(1))
	require.NoError(t, expect.Locator(builderPicker(page, "Tops")).ToBeVisible(), "the picker opens on the first empty slot")
}

func TestE2EOutfitBuilderGopherFollowsPickOrder(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, uniqueEmail("builder-gopher-order@example.com"))
	suffix := time.Now().Format("150405.000")
	hoodieName := fmt.Sprintf("Grey Pullover Hoodie %s", suffix)
	jumperName := fmt.Sprintf("Lambswool Jumper %s", suffix)
	createItemViaAPI(t, page, hoodieName, "Tops")
	createItemViaAPI(t, page, jumperName, "Outerwear")
	require.NoError(t, page.SetViewportSize(1440, 900))
	gopher := page.Locator("#builder-gopher svg[role='img']")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	waitForAlpine(t, page)
	pickBuilderItem(t, page, "Tops", hoodieName)
	require.NoError(t, expect.Locator(gopher).ToHaveAttribute("aria-label", fmt.Sprintf("Gopher wearing %s", hoodieName)))
	pickBuilderItem(t, page, "Outerwear", jumperName)
	require.NoError(t, expect.Locator(gopher).ToHaveAttribute("aria-label", fmt.Sprintf("Gopher wearing %s", jumperName)), "the newest pick wins the shared slot")

	removeHoodie := builderSlot(page, "Tops").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Remove %s", hoodieName)})
	require.NoError(t, removeHoodie.Click())
	require.NoError(t, expect.Locator(removeHoodie).ToHaveCount(0))
	require.NoError(t, expect.Locator(builderSlot(page, "Tops").Locator("button[data-open-slot]:visible")).ToHaveAttribute("x-ref", "slot-empty-Tops"))
	pickBuilderItem(t, page, "Tops", hoodieName)
	require.NoError(t, expect.Locator(gopher).ToHaveAttribute("aria-label", fmt.Sprintf("Gopher wearing %s", hoodieName)), "a re-picked item goes back on top")

	require.NoError(t, page.GetByLabel("Name", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill(fmt.Sprintf("Gopher order %s", suffix)))
	submitNewOutfit(t, page)
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))

	list, err := page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Items", Exact: playwright.Bool(true)}).Locator("xpath=..").InnerText()
	require.NoError(t, err)
	jumper, hoodie := strings.Index(list, jumperName), strings.Index(list, hoodieName)
	require.True(t, jumper >= 0 && jumper < hoodie, "saved order should follow the rows (Outerwear, Tops), got %q", list)
}
