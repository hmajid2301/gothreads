package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"

	"gothreads/internal/seed"
)

func TestE2EHomeSwapAPiece(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("home-swap@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfitWithItems(t, email, "Boxing Day", "white-tee", "dark-jeans")
	_, err := seed.LoadItems(t.Context(), seedPool, seedS3, resolveUser(t, email).ID, "grey-tee")
	require.NoError(t, err)
	require.NoError(t, page.SetViewportSize(1440, 1000))

	gotoAndWait(t, page, webappURL+"/outfits")
	outfitHref, err := page.Locator("a[href^='/outfits/']:has-text('Boxing Day')").First().GetAttribute("href")
	require.NoError(t, err)
	resp, err := page.Request().Put(fmt.Sprintf("%s/calendar/days/%s", webappURL, time.Now().UTC().Format(time.DateOnly)), playwright.APIRequestContextPutOptions{
		Data: map[string]string{"outfit_id": strings.TrimPrefix(outfitHref, "/outfits/")},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())

	gotoAndWait(t, page, webappURL+"/")
	waitForAlpine(t, page)
	card := page.Locator("#today-card")
	toast := page.Locator("#toast-container")
	dialog := page.GetByRole("dialog")
	require.NoError(t, expect.Locator(card).ToContainText("Today you're wearing your"))
	chip := func(name string) playwright.Locator {
		return card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Swap %s", name), Exact: playwright.Bool(true)})
	}

	require.NoError(t, chip("White Crew Tee").Click())
	require.NoError(t, expect.Locator(dialog.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: "Swap your White Crew Tee"})).ToBeVisible())
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Grey Everyday Tee"}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Swapped a piece for today"))
	require.NoError(t, expect.Locator(dialog).ToBeHidden())
	require.NoError(t, expect.Locator(chip("Grey Everyday Tee")).ToBeVisible())
	require.NoError(t, expect.Locator(card.GetByText("swapped", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible())

	require.NoError(t, card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Reset to outfit"}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Back to the outfit's own pieces"))
	require.NoError(t, expect.Locator(chip("White Crew Tee")).ToBeVisible())
	require.NoError(t, expect.Locator(card.GetByText("swapped", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})).ToBeHidden())

	require.NoError(t, toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(chip("Grey Everyday Tee")).ToBeVisible())
}

func TestE2EHomeSwapsPiecesPastTheFifth(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("home-swap-seven@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfitWithItems(t, email, "Seven Piece", "leather", "chambray", "white-tee", "dark-jeans", "boots", "briefcase", "cap")
	planPastDay(t, email, "Seven Piece", utcDay(0))
	require.NoError(t, page.SetViewportSize(390, 844))

	gotoAndWait(t, page, webappURL+"/")
	waitForAlpine(t, page)
	card := page.Locator("#today-card")
	more := card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "2 more", Exact: playwright.Bool(true)})
	cap := card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Swap White Trucker Cap", Exact: playwright.Bool(true)})
	require.NoError(t, expect.Locator(more).ToHaveAttribute("aria-expanded", "false"))
	require.NoError(t, expect.Locator(cap).ToBeHidden())

	require.NoError(t, more.Click())
	require.NoError(t, expect.Locator(more).ToHaveAttribute("aria-expanded", "true"))
	require.NoError(t, expect.Locator(card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Swap Navy Leather Briefcase", Exact: playwright.Bool(true)})).ToBeVisible())

	require.NoError(t, cap.Click())
	require.NoError(t, expect.Locator(page.GetByRole("dialog").GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: "Swap your White Trucker Cap"})).ToBeVisible())
}
