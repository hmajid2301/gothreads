package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/store/db"
)

func TestE2ECalendar_SwappingPiecesMovesTheDayToAnUnsavedOutfit(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-day-outfit@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	seedSwapDay(t, page, email)
	swapped := "White Crew Tee + Dark Straight Jeans"

	swapTodayCard(t, page, "Brown Work Boots", "White Court Sneakers")
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText(fmt.Sprintf("Swapped · now %s", swapped)))
	require.Equal(t, 3, outfitCount(t, email), "the new pieces get their own outfit")

	gotoAndWait(t, page, webappURL+"/outfits")
	require.NoError(t, expect.Locator(page.Locator("main").GetByText("Office Classic", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("main").GetByText(swapped, playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})).ToHaveCount(0), "unsaved outfits stay out of Saved")
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Worn", Exact: playwright.Bool(true)}).Click())
	worn := page.GetByRole("list", playwright.PageGetByRoleOptions{Name: "Worn outfits"})
	require.NoError(t, expect.Locator(worn).ToContainText(swapped))
	require.NoError(t, expect.Locator(worn).ToContainText(fmt.Sprintf("Worn %s", utcDay(0).Format("Mon 2 Jan"))))
	cell := openCalendarDay(t, page, utcDay(0))
	require.NoError(t, expect.Locator(cell.Locator(`img[alt="White Court Sneakers"]:visible`)).ToHaveCount(1))
	require.NoError(t, expect.Locator(cell.Locator(`img[alt="Brown Work Boots"]`)).ToHaveCount(0))
	require.NoError(t, expect.Locator(dayPanel(page).GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save outfit"})).ToBeVisible())

	swapTodayCard(t, page, "White Court Sneakers", "Grey Runners")
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Swapped · now Runner Day"))
	require.Equal(t, 2, outfitCount(t, email), "pieces matching a saved outfit reuse it, and the orphaned unsaved outfit is deleted")

	gotoAndWait(t, page, webappURL+"/outfits?tab=worn")
	require.NoError(t, expect.Locator(page.Locator("main")).ToContainText("Nothing here yet"))
	require.NoError(t, expect.Locator(page.Locator("main").GetByText(swapped)).ToHaveCount(0))
}

func TestE2ECalendar_SaveOutfitFromADay(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-save-outfit@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	seedSwapDay(t, page, email)
	swapTodayCard(t, page, "Brown Work Boots", "White Court Sneakers")
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Swapped · now"))

	cell := openCalendarDay(t, page, utcDay(0))
	panel := dayPanel(page)
	_, err := panel.Evaluate(`el => { el.dataset.testEditor = 'original'; }`, nil)
	require.NoError(t, err)
	require.NoError(t, panel.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save outfit"}).Click())
	dialog := panel.GetByRole("dialog", playwright.LocatorGetByRoleOptions{Name: "Save outfit"})
	name := dialog.GetByLabel("Name")
	require.NoError(t, expect.Locator(name).ToHaveValue("White Crew Tee + Dark Straight Jeans"), "prefilled with the auto-name")
	require.NoError(t, name.Fill("Sneaker Friday"))
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save outfit"}).Click())

	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Saved to Outfits"))
	require.NoError(t, expect.Locator(panel).ToContainText("Sneaker Friday"))
	require.NoError(t, expect.Locator(cell).ToContainText("Sneaker Friday"))
	waitForCalendarIdle(t, page)
	require.NoError(t, expect.Locator(panel).ToHaveAttribute("data-test-editor", "original"))
	require.NoError(t, expect.Locator(panel.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save outfit"})).ToHaveCount(0))
	gotoAndWait(t, page, webappURL+"/outfits")
	require.NoError(t, expect.Locator(page.Locator("main").GetByText("Sneaker Friday", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible())
	gotoAndWait(t, page, webappURL+"/outfits?tab=worn")
	require.NoError(t, expect.Locator(page.Locator("main")).ToContainText("Nothing here yet"))
}

func seedSwapDay(t *testing.T, page playwright.Page, email string) {
	t.Helper()

	seedOutfitWithItems(t, email, "Office Classic", "white-tee", "dark-jeans", "boots")
	seedItem(t, email, "runners")
	seedItem(t, email, "court")
	outfitFromOwnItems(t, email, "Runner Day", "White Crew Tee", "Dark Straight Jeans", "Grey Runners")
	logOutfitsToday(t, page, "Office Classic")
}

func swapTodayCard(t *testing.T, page playwright.Page, from, to string) {
	t.Helper()

	gotoAndWait(t, page, webappURL+"/")
	waitForAlpine(t, page)
	card := page.Locator("#today-card")
	dialog := page.GetByRole("dialog")
	require.NoError(t, card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Swap %s", from), Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(dialog.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Swap your %s", from)})).ToBeVisible())
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: to}).Click())
	require.NoError(t, expect.Locator(dialog).ToBeHidden())
}

func utcDay(offset int) time.Time {
	y, m, d := time.Now().UTC().Date()
	return time.Date(y, m, d+offset, 0, 0, 0, 0, time.UTC)
}

func outfitFromOwnItems(t *testing.T, email, name string, itemNames ...string) {
	t.Helper()

	user := resolveUser(t, email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	ids := make([]uuid.UUID, len(itemNames))
	for i, itemName := range itemNames {
		require.NoError(t, seedPool.QueryRow(ctx, "SELECT id FROM items WHERE user_id = $1 AND name = $2", user.ID, itemName).Scan(&ids[i]))
	}
	_, err := db.New(seedPool).CreateOutfit(ctx, db.CreateOutfitParams{UserID: user.ID, Name: name, ItemIds: ids, Tags: []string{}, Seasons: []string{}})
	require.NoError(t, err)
}

func outfitCount(t *testing.T, email string) int {
	t.Helper()

	user := resolveUser(t, email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	var n int
	require.NoError(t, seedPool.QueryRow(ctx, "SELECT count(*) FROM outfits WHERE user_id = $1 AND NOT is_draft", user.ID).Scan(&n))
	return n
}
