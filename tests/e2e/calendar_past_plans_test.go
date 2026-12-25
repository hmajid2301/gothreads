package e2e

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/store"
)

func TestE2ECalendar_PastPlanIsNotConfirmedUntilMarkedWorn(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-past-plan@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	seedOutfitWithItems(t, email, "Market Layers", "white-tee", "dark-jeans")
	day := utcDay(-2)
	planPastDay(t, email, "Market Layers", day)

	gotoAndWait(t, page, webappURL+"/insights")
	ghost := page.Locator("#closet-ghosts li").Filter(playwright.LocatorFilterOptions{HasText: "White Crew Tee"})
	require.NoError(t, expect.Locator(ghost).ToHaveCount(1))

	cell := openCalendarDay(t, page, day)
	require.NoError(t, expect.Locator(cell.Locator("[data-not-confirmed]").GetByText("Not confirmed")).ToBeVisible())
	entry := dayEntries(page.Locator("#day-editor")).Filter(playwright.LocatorFilterOptions{HasText: "Market Layers"})
	require.NoError(t, expect.Locator(entry).ToContainText("Not confirmed"))
	require.NoError(t, expect.Locator(entry.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Didn't wear it"})).ToBeVisible())

	require.NoError(t, entry.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Mark worn"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Logged Market Layers as worn"))
	require.NoError(t, expect.Locator(cell.Locator("[data-not-confirmed]")).ToHaveCount(0))
	require.NoError(t, expect.Locator(entry).ToContainText("Worn"))

	require.NoError(t, expectWearCount(t, page, "White Crew Tee", "1×"))
	gotoAndWait(t, page, webappURL+"/insights")
	require.NoError(t, expect.Locator(ghost).ToHaveCount(0))
}

func planPastDay(t *testing.T, email, outfitName string, day time.Time) {
	t.Helper()

	user := resolveUser(t, email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	var outfitID uuid.UUID
	require.NoError(t, seedPool.QueryRow(ctx, "SELECT id FROM outfits WHERE user_id = $1 AND name = $2", user.ID, outfitName).Scan(&outfitID))
	_, err := store.NewWearStore(seedPool).SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: outfitID, Status: service.OutfitDayPlanned})
	require.NoError(t, err)
}
