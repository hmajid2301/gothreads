package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItemCopies_AddByHandWithQuantity(t *testing.T) {
	t.Parallel()

	name := fmt.Sprintf("Navy Socks %s", uuid.Must(uuid.NewV4()).String()[:8])
	page := setupTestWithLogin(t, uniqueEmail("item-quantity@example.com"))
	gotoAndWait(t, page, fmt.Sprintf("%s/items/new", webappURL))
	waitForAlpine(t, page)

	require.NoError(t, page.Locator("#add-by-hand-link").Click())
	form := page.Locator("#by-hand-form")
	require.NoError(t, form.Locator("input[name='name']").Fill(name))
	_, err := form.Locator("select[name='category']").SelectOption(playwright.SelectOptionValues{Values: &[]string{"Accessories"}})
	require.NoError(t, err)
	more := form.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "One more"})
	for range 3 {
		require.NoError(t, more.Click())
	}
	require.NoError(t, expect.Locator(form.Locator("#by-hand-quantity")).ToHaveValue("4"))
	require.NoError(t, form.Locator("button[type='submit']").Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/items/[^/]+/edit$`)))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	tile := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", name))
	require.NoError(t, expect.Locator(tile).ToHaveCount(1))
	require.NoError(t, expect.Locator(tile.Locator("span:has-text('×4')")).ToBeVisible())
}

func TestE2EItemCopies_ItemPagePlusMinusAndArchive(t *testing.T) {
	t.Parallel()

	name := fmt.Sprintf("Grey Socks %s", uuid.Must(uuid.NewV4()).String()[:8])
	page := setupTestWithLogin(t, uniqueEmail("item-copies-page@example.com"))
	createItemViaAPI(t, page, name, "Accessories")
	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := wardrobeCard(page, name).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	waitForAlpine(t, page)

	copies := page.Locator("#item-copies")
	heading := page.Locator("#item-copies-heading")
	require.NoError(t, expect.Locator(heading).ToContainText("×1"))
	require.NoError(t, expect.Locator(copies.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Archive a copy"})).ToBeDisabled())

	for _, want := range []string{"×2", "×3"} {
		require.NoError(t, page.Locator("#item-copies").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Add a copy"}).Click())
		require.NoError(t, expect.Locator(heading).ToContainText(want))
	}

	require.NoError(t, page.Locator("#item-copies").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Archive a copy"}).Click())
	chooser := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Which copy goes?"})
	require.NoError(t, expect.Locator(chooser).ToBeVisible())
	require.NoError(t, chooser.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Copy 3"}).Click())
	require.NoError(t, expect.Locator(heading).ToContainText("×2"))

	page.OnDialog(func(d playwright.Dialog) { _ = d.Accept() })
	require.NoError(t, page.Locator("#item-copies").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Archive copy 2"}).Click())
	require.NoError(t, expect.Locator(heading).ToContainText("×1"))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, expect.Locator(wardrobeCard(page, name)).ToHaveCount(1))
	require.NoError(t, expect.Locator(wardrobeCard(page, name).Locator("span:has-text('×')")).ToHaveCount(0))
}

func TestE2EItemCopies_GroupAsCopiesFromWardrobe(t *testing.T) {
	t.Parallel()

	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	name := fmt.Sprintf("White Oxford %s", suffix)
	page := setupTestWithLogin(t, uniqueEmail("item-group-copies@example.com"))
	createItemViaAPI(t, page, fmt.Sprintf("%s (1 of 2)", name), "Tops")
	createItemViaAPI(t, page, fmt.Sprintf("%s (2 of 2)", name), "Tops")
	createItemViaAPI(t, page, fmt.Sprintf("Navy Chinos %s", suffix), "Bottoms")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	waitForAlpine(t, page)
	require.NoError(t, page.Locator("#wardrobe-select button").Click())
	bar := page.Locator("#bulk-items")
	group := bar.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Group as copies…"})

	require.NoError(t, page.GetByLabel(fmt.Sprintf("Select Navy Chinos %s", suffix)).Check())
	require.NoError(t, page.GetByLabel(fmt.Sprintf("Select %s (1 of 2)", name)).Check())
	require.NoError(t, group.Click())
	require.NoError(t, expect.Locator(page.Locator("#bulk-copies")).ToContainText("Pick items from one category"))

	require.NoError(t, page.GetByLabel(fmt.Sprintf("Select Navy Chinos %s", suffix)).Uncheck())
	require.NoError(t, page.GetByLabel(fmt.Sprintf("Select %s (2 of 2)", name)).Check())
	require.NoError(t, group.Click())
	require.NoError(t, group.Click())
	nameField := page.Locator("#bulk-copies input[name='copy_name']")
	require.NoError(t, expect.Locator(nameField).ToHaveValue(name))
	require.NoError(t, page.Locator("#bulk-copies").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Group as copies", Exact: playwright.Bool(true)}).Click())

	tile := wardrobeCard(page, name)
	require.NoError(t, expect.Locator(tile).ToHaveCount(1))
	require.NoError(t, expect.Locator(tile.Locator("span:has-text('×2')")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-grid").GetByText("(1 of 2)")).ToHaveCount(0))
}
