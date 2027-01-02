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
	preview := cell.Locator("[data-week-outfit]")
	require.NoError(t, expect.Locator(preview.GetByText("Not confirmed")).ToBeVisible())
	require.NoError(t, expect.Locator(preview.Locator("[data-status]")).ToHaveAttribute("data-status", "planned"))
	entry := dayEntries(dayPanel(page)).Filter(playwright.LocatorFilterOptions{HasText: "Market Layers"})
	didntWear := entry.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Didn't wear it"})
	require.NoError(t, expect.Locator(entry.Locator("[data-day-sentence]")).ToContainText("you'd planned"))
	require.NoError(t, expect.Locator(didntWear).ToBeVisible())

	require.NoError(t, entry.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "✓ Log as worn"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Logged Market Layers as worn"))
	require.NoError(t, expect.Locator(preview).Not().ToContainText("Not confirmed"))
	require.NoError(t, expect.Locator(preview.Locator("[data-status]")).ToHaveAttribute("data-status", "worn"))
	require.NoError(t, expect.Locator(preview).ToContainText("Worn"))
	require.NoError(t, expect.Locator(entry.Locator("[data-day-sentence]")).ToContainText("you wore"))
	require.NoError(t, expect.Locator(didntWear).ToHaveCount(0))

	require.NoError(t, expectWearCount(t, page, "White Crew Tee", "Worn once"))
	gotoAndWait(t, page, webappURL+"/insights")
	require.NoError(t, expect.Locator(ghost).ToHaveCount(0))
}

func TestE2EHome_ConfirmPastPlans(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("home-past-plans@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfitWithItems(t, email, "Gallery Day", "white-tee", "dark-jeans")
	seedOutfitWithItems(t, email, "Sunday Walk", "grey-tee", "levis")
	planPastDay(t, email, "Gallery Day", utcDay(-1))
	planPastDay(t, email, "Sunday Walk", utcDay(-3))

	gotoAndWait(t, page, webappURL+"/")
	prompt := page.Locator("#past-plans")
	require.NoError(t, expect.Locator(prompt).ToContainText("Did you wear these?"))
	require.NoError(t, expect.Locator(prompt.Locator("li")).ToHaveCount(2))

	walk := prompt.Locator("li").Filter(playwright.LocatorFilterOptions{HasText: "Sunday Walk"})
	require.NoError(t, walk.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Didn't"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Removed the plan you didn't wear"))
	require.NoError(t, expect.Locator(prompt.Locator("li")).ToHaveCount(1))

	gallery := prompt.Locator("li").Filter(playwright.LocatorFilterOptions{HasText: "Gallery Day"})
	require.NoError(t, gallery.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wore it"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Logged Gallery Day as worn"))
	require.NoError(t, expect.Locator(prompt).ToHaveCount(0))

	require.NoError(t, expectWearCount(t, page, "White Crew Tee", "Worn once"))
	require.NoError(t, expectWearCount(t, page, "Grey Everyday Tee", "Not worn yet"))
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
