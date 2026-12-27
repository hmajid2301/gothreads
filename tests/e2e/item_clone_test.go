package e2e

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItem_AddACopyFromTheMenu(t *testing.T) {
	t.Parallel()

	name := fmt.Sprintf("Twin Shirt %s", uuid.Must(uuid.NewV4()).String()[:8])
	page := setupTestWithLogin(t, uniqueEmail("item-clone@example.com"))
	createItemViaAPI(t, page, name, "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := wardrobeCard(page, name).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	openItemMenu(t, page)
	require.NoError(t, page.GetByRole("menuitem", playwright.PageGetByRoleOptions{Name: "Add a copy"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#item-copies-heading")).ToContainText("×2"))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	tile := wardrobeCard(page, name)
	require.NoError(t, expect.Locator(tile).ToHaveCount(1))
	require.NoError(t, expect.Locator(tile.Locator("span:has-text('×2')")).ToBeVisible())
}
