package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/store"
)

func TestE2EHomeSentenceLogsAndUndoes(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("home-sentence-log@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	seedOutfitWithItems(t, email, "Market Run", "bomber", "white-tee", "dark-jeans")
	planPastDay(t, email, "Market Run", utcDay(0))

	gotoAndWait(t, page, webappURL+"/")
	card := page.Locator("#today-card")
	button := func(name string) playwright.Locator {
		return card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: name, Exact: playwright.Bool(true)})
	}
	require.NoError(t, expect.Locator(card).ToContainText("Today you've planned your"))
	for _, name := range []string{"Rust Bomber Jacket", "White Crew Tee", "Dark Straight Jeans"} {
		require.NoError(t, expect.Locator(button(fmt.Sprintf("Swap %s", name))).ToBeVisible())
	}
	require.NoError(t, expect.Locator(button("Undo log")).ToHaveCount(0))

	require.NoError(t, button("✓ Log as worn").Click())
	require.NoError(t, expect.Locator(card).ToContainText("Today you're wearing your"))
	require.NoError(t, expect.Locator(button("✓ Log as worn")).ToHaveCount(0))

	require.NoError(t, button("Undo log").Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Back to planned"))
	require.NoError(t, expect.Locator(card).ToContainText("Today you've planned your"))
	require.NoError(t, expect.Locator(button("Swap White Crew Tee")).ToBeVisible())
	require.NoError(t, expect.Locator(button("✓ Log as worn")).ToBeVisible())
	require.NoError(t, expect.Locator(button("Undo log")).ToHaveCount(0))
}

func TestE2EHomeSentenceUndoRemovesAnUnplannedWear(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("home-sentence-unplanned@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	seedOutfitWithItems(t, email, "Market Run", "bomber", "white-tee", "dark-jeans")
	logWornDay(t, email, "Market Run", utcDay(0))

	gotoAndWait(t, page, webappURL+"/")
	card := page.Locator("#today-card")
	require.NoError(t, expect.Locator(card).ToContainText("Today you're wearing your"))

	require.NoError(t, card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo log"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Log removed"))
	require.NoError(t, expect.Locator(card).ToContainText("Nothing's planned for today yet."))
}

func TestE2EHomeSentenceSurpriseMePlansAndUndoes(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("home-sentence-surprise@example.com"))
	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	item := fmt.Sprintf("Sentence Surprise Tee %s", suffix)
	createItemViaAPI(t, page, item, "Tops")
	createOutfitViaUI(t, page, fmt.Sprintf("Sentence Surprise Fit %s", suffix), item)

	gotoAndWait(t, page, webappURL+"/")
	card := page.Locator("#today-card")
	toast := page.Locator("#toast-container")
	require.NoError(t, expect.Locator(card).ToContainText("Nothing's planned for today yet."))

	resp, err := page.ExpectResponse("**/surprise", func() error {
		return card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Surprise me"}).Click()
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())
	require.NoError(t, expect.Locator(toast).ToContainText(fmt.Sprintf("Planned Sentence Surprise Fit %s", suffix)))
	require.NoError(t, expect.Locator(card).ToContainText("Today you've planned your"))
	require.NoError(t, expect.Locator(card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Swap %s", item)})).ToBeVisible())

	require.NoError(t, toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(card).ToContainText("Nothing's planned for today yet."))
}

func TestE2EHomeSaysItOnceOnMobile(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("home-once-mobile@example.com")
	page := setupTestWithLogin(t, email)
	seedYear(t, email)
	backdateItems(t, email, 60)
	planOccasionDay(t, occasionDayInput{Email: email, Outfit: "Office Tuesday", Day: utcDay(1), Occasion: "Sarah & Tom's wedding reception"})
	require.NoError(t, page.SetViewportSize(390, 844))

	gotoAndWait(t, page, webappURL+"/")
	waitForAlpine(t, page)
	main := page.Locator("#main")
	require.NoError(t, expect.Locator(main.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Swap White Crew Tee", Exact: playwright.Bool(true)})).ToHaveCount(1))
	require.NoError(t, expect.Locator(main.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Change outfit"})).ToHaveCount(1))
	require.NoError(t, expect.Locator(main.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Surprise me"})).ToHaveCount(1))
	require.NoError(t, expect.Locator(main.GetByRole("textbox", playwright.LocatorGetByRoleOptions{Name: "Ask threads question"})).ToHaveCount(1))
	require.NoError(t, expect.Locator(main.Locator("[data-prompt]")).ToHaveCount(1))
	require.NoError(t, expect.Locator(main.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "What should I wear for Sarah & Tom's wedding reception tomorrow?"})).ToBeVisible())
	require.NoError(t, expect.Locator(main.GetByText("left the wardrobe in a month")).ToHaveCount(1))
	require.NoError(t, expect.Locator(main.GetByText("need a wash")).ToHaveCount(1))
	require.NoError(t, expect.Locator(main.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Collected"})).ToHaveCount(1))
	today, err := main.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Today, "}).BoundingBox()
	require.NoError(t, err)
	assert.True(t, today.X >= 0 && today.X+today.Width <= 390, "today's tile is scrolled off the week strip: %+v", today)

	result, err := page.Evaluate(`async () => {
		await document.fonts.ready;
		const { scrollHeight, scrollWidth, clientWidth } = document.documentElement;
		return { height: scrollHeight, short: scrollHeight < 1900, fits: scrollWidth <= clientWidth };
	}`)
	require.NoError(t, err)
	layout, ok := result.(map[string]any)
	require.True(t, ok, "unexpected layout result: %v", result)
	assert.Equal(t, true, layout["fits"], "page overflows sideways: %v", layout)
	assert.Equal(t, true, layout["short"], "Home is too tall at 390px: %v", layout)
}

type occasionDayInput struct {
	Email    string
	Outfit   string
	Day      time.Time
	Occasion string
}

func planOccasionDay(t *testing.T, in occasionDayInput) {
	t.Helper()

	planPastDay(t, in.Email, in.Outfit, in.Day)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: resolveUser(t, in.Email).ID, IsAuthenticated: true})
	occasion, err := store.NewOccasionStore(seedPool).EnsureOccasion(ctx, in.Occasion)
	require.NoError(t, err)
	require.NoError(t, store.NewWearStore(seedPool).SetOutfitDayOccasions(ctx, in.Day, []uuid.UUID{occasion.ID}))
}

func logWornDay(t *testing.T, email, outfitName string, day time.Time) {
	t.Helper()

	user := resolveUser(t, email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	var outfitID uuid.UUID
	require.NoError(t, seedPool.QueryRow(ctx, "SELECT id FROM outfits WHERE user_id = $1 AND name = $2", user.ID, outfitName).Scan(&outfitID))
	_, err := store.NewWearStore(seedPool).SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: outfitID, Status: service.OutfitDayWorn})
	require.NoError(t, err)
}
