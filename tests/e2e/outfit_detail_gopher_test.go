package e2e

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EOutfitDetail_GopherStandsInUntilPhoto(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfit-detail-gopher@example.com"))
	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	itemName, outfitName := fmt.Sprintf("Gopher Oxford Shirt %s", suffix), fmt.Sprintf("Gopher Fit %s", suffix)
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)
	openOutfit(t, page, outfitName)

	photos := page.Locator("#outfit-photos")
	gopher := photos.GetByRole("img", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Gopher wearing %s", itemName)})
	require.NoError(t, expect.Locator(gopher).ToBeVisible())
	require.NoError(t, expect.Locator(photos).ToContainText("No photo yet"))

	require.NoError(t, photos.Locator("input[type='file'][name='image']").SetInputFiles([]playwright.InputFile{
		{Name: "me.png", MimeType: "image/png", Buffer: largeNoisyPNG(600, 750)},
	}))
	require.NoError(t, expect.Locator(photos.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "View full size photo"})).ToBeVisible())
	require.NoError(t, expect.Locator(gopher).ToHaveCount(0))
	require.NoError(t, expect.Locator(photos).Not().ToContainText("No photo yet"))

	require.NoError(t, photos.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove photo"}).Click())
	require.NoError(t, expect.Locator(gopher).ToBeVisible())
	require.NoError(t, expect.Locator(photos).ToContainText("No photo yet"))
}
