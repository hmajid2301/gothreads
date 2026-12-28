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

	card := page.Locator("#outfit-panel-stack + #outfit-no-photo")
	gopher := card.GetByRole("img", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Gopher wearing %s", itemName)})
	photos := page.Locator("section[aria-label='Wear history'] + #outfit-photos")
	require.NoError(t, expect.Locator(gopher).ToBeVisible())
	require.NoError(t, expect.Locator(card).ToContainText("No photo yet"))
	require.NoError(t, expect.Locator(photos).ToBeHidden())

	for _, viewport := range []struct {
		width  int
		mobile bool
	}{
		{width: 390, mobile: true},
		{width: 1440},
	} {
		require.NoError(t, page.SetViewportSize(viewport.width, 1080))
		cardBox, err := card.BoundingBox()
		require.NoError(t, err)
		require.NotNil(t, cardBox)
		layBox, err := page.Locator("#outfit-panel-lay").BoundingBox()
		require.NoError(t, err)
		require.NotNil(t, layBox)
		titleBox, err := page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: outfitName, Exact: playwright.Bool(true)}).BoundingBox()
		require.NoError(t, err)
		require.NotNil(t, titleBox)

		require.Equal(t, layBox.X, cardBox.X)
		require.GreaterOrEqual(t, cardBox.Y, layBox.Y+layBox.Height)
		if viewport.mobile {
			require.GreaterOrEqual(t, titleBox.Y, cardBox.Y+cardBox.Height)
		} else {
			require.GreaterOrEqual(t, titleBox.X, cardBox.X+cardBox.Width)
		}
	}

	require.NoError(t, card.Locator("input[type='file'][name='image']").SetInputFiles([]playwright.InputFile{
		{Name: "me.png", MimeType: "image/png", Buffer: largeNoisyPNG(600, 750)},
	}))
	require.NoError(t, expect.Locator(photos.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "View full size photo"})).ToBeVisible())
	require.NoError(t, expect.Locator(gopher).ToHaveCount(0))
	require.NoError(t, expect.Locator(card).ToBeHidden())

	require.NoError(t, photos.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove photo"}).Click())
	require.NoError(t, expect.Locator(gopher).ToBeVisible())
	require.NoError(t, expect.Locator(card).ToContainText("No photo yet"))
	require.NoError(t, expect.Locator(photos).ToBeHidden())
}
