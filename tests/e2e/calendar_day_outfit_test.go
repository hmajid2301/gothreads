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

func TestE2ECalendar_SwappingPiecesMovesTheDayToAnOutfit(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-day-outfit@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	seedOutfitWithItems(t, email, "Office Classic", "white-tee", "dark-jeans", "boots")
	seedItem(t, email, "runners")
	seedItem(t, email, "court")
	outfitFromOwnItems(t, email, "Runner Day", "White Crew Tee", "Dark Straight Jeans", "Grey Runners")
	logOutfitsToday(t, page, "Office Classic")

	gotoAndWait(t, page, webappURL+"/")
	waitForAlpine(t, page)
	card := page.Locator("#today-card")
	toast := page.Locator("#toast-container")
	dialog := page.GetByRole("dialog")
	swap := func(from, to string) {
		t.Helper()
		require.NoError(t, card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Swap %s", from), Exact: playwright.Bool(true)}).Click())
		require.NoError(t, expect.Locator(dialog.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Swap your %s", from)})).ToBeVisible())
		require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: to}).Click())
		require.NoError(t, expect.Locator(dialog).ToBeHidden())
	}

	swap("Brown Work Boots", "White Court Sneakers")
	require.NoError(t, expect.Locator(toast).ToContainText("Swapped · now White Crew Tee + Dark Straight Jeans"))
	require.NoError(t, expect.Locator(card).ToContainText("White Crew Tee + Dark Straight Jeans"))
	require.Equal(t, 3, outfitCount(t, email), "the new pieces get their own outfit")

	gotoAndWait(t, page, webappURL+"/outfits")
	require.NoError(t, expect.Locator(page.Locator("main").GetByText("White Crew Tee + Dark Straight Jeans", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible())
	cell := openCalendarDay(t, page, utcDay(0))
	require.NoError(t, expect.Locator(cell.Locator(`img[alt="White Court Sneakers"]:visible`)).ToHaveCount(1))
	require.NoError(t, expect.Locator(cell.Locator(`img[alt="Brown Work Boots"]`)).ToHaveCount(0))

	gotoAndWait(t, page, webappURL+"/")
	waitForAlpine(t, page)
	swap("White Court Sneakers", "Grey Runners")
	require.NoError(t, expect.Locator(toast).ToContainText("Swapped · now Runner Day"))
	require.NoError(t, expect.Locator(card).ToContainText("Runner Day"))
	require.Equal(t, 3, outfitCount(t, email), "pieces matching a saved outfit reuse it")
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
