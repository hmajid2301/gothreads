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
