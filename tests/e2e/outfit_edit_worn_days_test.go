package e2e

import (
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
)

func TestE2EOutfits_EditingUpdatesEveryWornDay(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("outfit-edit-worn-days@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	seedOutfitWithItems(t, email, "Navy Errands", "white-tee", "dark-jeans")
	seedItem(t, email, "runners")
	seedItem(t, email, "grey-tee")
	days := []time.Time{utcDay(-4), utcDay(-3)}
	for _, day := range days {
		logOutfitsOn(t, page, day, "Navy Errands")
	}
	toast := page.Locator("#toast-container")
	edit := func(change func()) {
		t.Helper()
		gotoAndWait(t, page, fmt.Sprintf("%s/outfits/%s/edit", webappURL, outfitIDByName(t, email, "Navy Errands")))
		waitForAlpine(t, page)
		change()
		require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save Changes"}).Click())
		require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))
	}

	edit(func() { pickBuilderItem(t, page, "Shoes", "Grey Runners") })
	require.NoError(t, expect.Locator(toast).ToContainText("Also updated 2 days you wore it"))
	for _, day := range days {
		cell := openCalendarDay(t, page, day)
		require.NoError(t, expect.Locator(cell.Locator(`img[alt="Grey Runners"]:visible`)).ToHaveCount(1))
	}
	require.NoError(t, expectWearCount(t, page, "Grey Runners", "Worn twice"))

	edit(func() {
		require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Remove White Crew Tee"}).Click())
		require.NoError(t, expect.Locator(builderSlot(page, "Tops").Locator("button[data-open-slot]:visible")).ToHaveAttribute("x-ref", "slot-empty-Tops"))
		pickBuilderItem(t, page, "Tops", "Grey Everyday Tee")
	})
	require.NoError(t, expect.Locator(toast).ToContainText("Also updated 2 days you wore it"))
	require.NoError(t, toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Outfit and 2 days you wore it put back"))
	for _, day := range days {
		cell := openCalendarDay(t, page, day)
		require.NoError(t, expect.Locator(cell.Locator(`img[alt="White Crew Tee"]:visible`)).ToHaveCount(1))
		require.NoError(t, expect.Locator(cell.Locator(`img[alt="Grey Everyday Tee"]`)).ToHaveCount(0))
		require.NoError(t, expect.Locator(cell.Locator(`img[alt="Grey Runners"]:visible`)).ToHaveCount(1))
	}
	require.NoError(t, expectWearCount(t, page, "Grey Everyday Tee", "Not worn yet"))
	require.NoError(t, expectWearCount(t, page, "White Crew Tee", "Worn twice"))
}

func outfitIDByName(t *testing.T, email, name string) uuid.UUID {
	t.Helper()

	user := resolveUser(t, email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	var id uuid.UUID
	require.NoError(t, seedPool.QueryRow(ctx, "SELECT id FROM outfits WHERE user_id = $1 AND name = $2", user.ID, name).Scan(&id))
	return id
}
