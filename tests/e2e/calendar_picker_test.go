package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/seed"
	"gothreads/internal/store/db"
	"gothreads/internal/transport/http/views/pages"
)

func TestE2ECalendar_PickerFiltersByTagAndPicksOne(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-picker@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	for _, o := range []taggedOutfit{
		{Name: "Navy Office", Tags: []string{"work", "smart", "suit"}, ItemKeys: []string{"suit", "chambray", "boots"}},
		{Name: "Chambray Office", Tags: []string{"work", "casual"}, ItemKeys: []string{"chambray", "dark-jeans", "boots"}},
		{Name: "Leather Office", Tags: []string{"work", "rain"}, ItemKeys: []string{"leather", "chambray", "dark-jeans", "boots"}},
		{Name: "Grey Office", Tags: []string{"work", "comfy"}, ItemKeys: []string{"grey-tee", "levis", "boots"}},
		{Name: "Market Bomber", Tags: []string{"weekend", "casual"}, ItemKeys: []string{"bomber", "white-tee", "dark-jeans", "tan-sneakers"}},
	} {
		o.Email = email
		seedTaggedOutfit(t, o)
	}
	monday := pages.WeekGrid(time.Now().UTC().AddDate(0, 0, 14))[0]

	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?view=week&day=%s", webappURL, monday.Format(time.DateOnly)))
	panel := dayPanel(page)
	require.NoError(t, expect.Locator(panel).ToContainText(monday.Format("Monday 2 January")))
	count := panel.Locator("[data-picker-count]")
	require.NoError(t, expect.Locator(count).ToHaveText("5 outfits"))
	require.NoError(t, expect.Locator(panel.Locator("[data-pick-one]")).ToHaveCount(0))

	search := panel.GetByRole("searchbox", playwright.LocatorGetByRoleOptions{Name: "Search outfits"})
	require.NoError(t, search.Fill("#office"))
	hint := panel.Locator("[data-tag-hint]")
	require.NoError(t, expect.Locator(hint).ToContainText("#work"))
	require.NoError(t, expect.Locator(hint).ToContainText("4 outfits"))
	require.NoError(t, expect.Locator(panel.Locator(`li[data-name="Market Bomber"]`)).ToHaveCount(0))

	require.NoError(t, hint.Click())
	require.NoError(t, expect.Locator(search).ToHaveValue(""))
	work := panel.GetByRole("group", playwright.LocatorGetByRoleOptions{Name: "Filter outfits"}).GetByRole("checkbox", playwright.LocatorGetByRoleOptions{Name: "Work"})
	require.NoError(t, expect.Locator(work).ToBeChecked())
	require.NoError(t, expect.Locator(count).ToHaveText("4 outfits"))

	rain := panel.Locator("label", playwright.LocatorLocatorOptions{HasText: "Rain"})
	require.NoError(t, rain.Click())
	require.NoError(t, expect.Locator(count).ToHaveText("1 outfit"))
	require.NoError(t, expect.Locator(panel.Locator(`li[data-name="Leather Office"]`)).ToBeVisible())
	require.NoError(t, rain.Click())
	require.NoError(t, expect.Locator(count).ToHaveText("4 outfits"))

	pick := panel.Locator("[data-pick-one]")
	require.NoError(t, expect.Locator(pick).ToContainText("the least recently worn of these 4"))
	require.NoError(t, pick.Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Office"))
	require.NoError(t, expect.Locator(dayEntries(panel)).ToHaveCount(1))

	tuesday := monday.AddDate(0, 0, 1)
	stepTo(t, page, func() error { return panel.Locator(`[data-day-step="1"]`).Click() }, tuesday)
	require.NoError(t, expect.Locator(work).ToBeChecked())
	require.NoError(t, expect.Locator(count).ToHaveText("4 outfits"))

	require.NoError(t, panel.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Clear filters"}).Click())
	require.NoError(t, expect.Locator(count).ToHaveText("5 outfits"))
	require.NoError(t, expect.Locator(work).Not().ToBeChecked())
	more := panel.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "＋ 2 more"})
	require.NoError(t, expect.Locator(panel.Locator("[data-more-tags]")).ToBeHidden())
	require.NoError(t, more.Click())
	require.NoError(t, expect.Locator(panel.Locator("[data-more-tags]")).ToBeVisible())

	stepTo(t, page, func() error { return panel.Locator(`[data-day-step="1"]`).Click() }, tuesday.AddDate(0, 0, 1))
	require.NoError(t, expect.Locator(count).ToHaveText("5 outfits"))
}

type taggedOutfit struct {
	Email    string
	Name     string
	Tags     []string
	ItemKeys []string
}

func seedTaggedOutfit(t *testing.T, in taggedOutfit) {
	t.Helper()

	user := resolveUser(t, in.Email)
	ids, err := seed.LoadItems(t.Context(), seedPool, seedS3, user.ID, in.ItemKeys...)
	require.NoError(t, err)
	itemIDs := make([]uuid.UUID, len(in.ItemKeys))
	for i, key := range in.ItemKeys {
		itemIDs[i] = ids[key]
	}
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	_, err = db.New(seedPool).CreateOutfit(ctx, db.CreateOutfitParams{UserID: user.ID, Name: in.Name, ItemIds: itemIDs, Tags: in.Tags, Seasons: []string{}})
	require.NoError(t, err)
}
