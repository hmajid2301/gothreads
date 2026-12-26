package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/seed"
	"gothreads/internal/store"
)

func TestE2EHomeSentenceSwapsAPiece(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("home-sentence-swap@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfitWithItems(t, email, "Sentence Day", "white-tee", "dark-jeans")
	_, err := seed.LoadItems(t.Context(), seedPool, seedS3, resolveUser(t, email).ID, "grey-tee")
	require.NoError(t, err)
	require.NoError(t, page.SetViewportSize(1440, 1000))

	gotoAndWait(t, page, webappURL+"/outfits")
	outfitHref, err := page.Locator("a[href^='/outfits/']:has-text('Sentence Day')").First().GetAttribute("href")
	require.NoError(t, err)
	resp, err := page.Request().Put(fmt.Sprintf("%s/calendar/days/%s", webappURL, time.Now().UTC().Format(time.DateOnly)), playwright.APIRequestContextPutOptions{
		Data: map[string]string{"outfit_id": strings.TrimPrefix(outfitHref, "/outfits/")},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())

	gotoAndWait(t, page, webappURL+"/")
	waitForAlpine(t, page)
	sentence := page.Locator("#home-sentence")
	dialog := page.GetByRole("dialog")
	chip := func(name string) playwright.Locator {
		return sentence.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Swap %s", name), Exact: playwright.Bool(true)})
	}

	swap := sentence.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "↻ Swap a piece"})
	require.NoError(t, swap.Click())
	require.NoError(t, expect.Locator(swap).ToHaveAttribute("aria-pressed", "true"))
	require.NoError(t, expect.Locator(sentence.GetByText("Tap a piece to swap it for today.")).ToBeVisible())

	require.NoError(t, chip("White Crew Tee").Click())
	require.NoError(t, expect.Locator(dialog.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: "Swap your White Crew Tee"})).ToBeVisible())
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Grey Everyday Tee"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Swapped a piece for today"))
	require.NoError(t, expect.Locator(dialog).ToBeHidden())
	require.NoError(t, expect.Locator(chip("Grey Everyday Tee")).ToBeVisible())
	require.NoError(t, expect.Locator(chip("White Crew Tee")).ToBeHidden())
}

func TestE2EHomeSentenceSurpriseMePlansAndUndoes(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("home-sentence-surprise@example.com"))
	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	item := fmt.Sprintf("Sentence Surprise Tee %s", suffix)
	createItemViaAPI(t, page, item, "Tops")
	createOutfitViaUI(t, page, fmt.Sprintf("Sentence Surprise Fit %s", suffix), item)

	gotoAndWait(t, page, webappURL+"/")
	sentence := page.Locator("#home-sentence")
	toast := page.Locator("#toast-container")
	require.NoError(t, expect.Locator(sentence).ToContainText("Nothing's planned for today yet."))

	resp, err := page.ExpectResponse("**/surprise", func() error {
		return sentence.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Surprise me"}).Click()
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())
	require.NoError(t, expect.Locator(toast).ToContainText(fmt.Sprintf("Planned Sentence Surprise Fit %s", suffix)))
	require.NoError(t, expect.Locator(sentence).ToContainText("Today you've planned your"))
	require.NoError(t, expect.Locator(sentence.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Swap %s", item)})).ToBeVisible())

	require.NoError(t, toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(sentence).ToContainText("Nothing's planned for today yet."))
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
