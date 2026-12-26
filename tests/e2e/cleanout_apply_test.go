package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
)

func TestE2ECleanoutApply(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("cleanout-apply@example.com")
	page := setupTestWithLogin(t, email)
	for _, key := range []string{"leather", "grey-tee", "chambray", "boots"} {
		seedItem(t, email, key)
	}
	require.NoError(t, page.SetViewportSize(1440, 1000))
	card := page.Locator("[data-cleanout-card]")
	tally := page.Locator("[data-cleanout-tally]")
	toast := page.Locator("#toast-container")

	gotoAndWait(t, page, webappURL+"/wardrobe/clean-out")
	waitForAlpine(t, page)
	require.NoError(t, page.Locator(`[data-scope="All"]`).Click())
	require.NoError(t, expect.Locator(page.Locator("[data-cleanout-progress]")).ToHaveText("1 of 4"))
	waitForCleanoutSettled(t, page)
	picked := map[string]string{}
	for _, key := range []string{"d", "s", "r", "k"} {
		id := cardID(t, card)
		picked[key] = id
		require.NoError(t, page.Keyboard().Press(key))
		require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("[data-cleanout-card=%q]", id))).ToHaveCount(0))
		waitForCleanoutSettled(t, page)
	}

	require.NoError(t, expect.Locator(page.Locator("[data-cleanout-done]")).ToBeVisible())
	require.NoError(t, expect.Locator(tally).ToHaveText("Keep 1 · Sell 1 · Donate 1 · Repair 1"))
	require.NoError(t, page.Locator(fmt.Sprintf(`[data-cleanout-row=%q] [data-decision="donate"]`, picked["k"])).Click())
	require.NoError(t, expect.Locator(tally).ToHaveText("Keep 0 · Sell 1 · Donate 2 · Repair 1"))
	require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf(`[data-cleanout-group="donate"] [data-cleanout-row=%q]`, picked["k"]))).ToBeVisible())
	waitForCleanoutSettled(t, page)

	require.NoError(t, page.GetByText("Doesn't fit", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.Locator("#cleanout-apply").Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Clean-out applied: 2 pieces donated"))
	followUp := page.Locator("[data-cleanout-followup]")
	require.NoError(t, expect.Locator(followUp).ToBeVisible())
	assert.Equal(t, archiveRow{Destination: "donated", Why: "doesnt_fit", LeftOn: true}, archiveState(t, email, picked["d"]))
	assert.Equal(t, archiveRow{Destination: "donated", Why: "doesnt_fit", LeftOn: true}, archiveState(t, email, picked["k"]))
	assert.Equal(t, archiveRow{}, archiveState(t, email, picked["s"]))

	require.NoError(t, toast.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(toast).ToContainText("Restored 2 items"))
	assert.Equal(t, archiveRow{}, archiveState(t, email, picked["d"]))

	repairRow := followUp.Locator(fmt.Sprintf("[data-followup-item=%q]", picked["r"]))
	require.NoError(t, repairRow.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Log a repair"}).Click())
	modal := page.Locator("#repair-modal")
	require.NoError(t, expect.Locator(modal.Locator(`input[name="description"]`)).ToBeVisible())
	require.NoError(t, expect.Locator(modal.Locator(`input[name="item_id"]`)).ToHaveValue(picked["r"]))
	require.NoError(t, page.Keyboard().Press("Escape"))

	sellRow := followUp.Locator(fmt.Sprintf("[data-followup-item=%q]", picked["s"]))
	require.NoError(t, sellRow.Locator(`input[name="amount"]`).Fill("120"))
	require.NoError(t, sellRow.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Mark sold"}).Click())
	require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("[data-cleanout-followup] [data-followup-item=%q]", picked["s"]))).ToContainText("Sold for £120"))
	assert.Equal(t, archiveRow{Destination: "sold", Why: "not_my_style", LeftOn: true}, archiveState(t, email, picked["s"]))
}

type archiveRow struct {
	Destination string
	Why         string
	LeftOn      bool
}

func archiveState(t *testing.T, email, itemID string) archiveRow {
	t.Helper()

	user := resolveUser(t, email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	var row archiveRow
	require.NoError(t, seedPool.QueryRow(ctx,
		`SELECT coalesce(archive_destination, ''), coalesce(archive_why, ''), left_on IS NOT NULL AND archived_at IS NOT NULL FROM items WHERE id = $1`, itemID,
	).Scan(&row.Destination, &row.Why, &row.LeftOn))
	return row
}
