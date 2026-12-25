package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
)

func TestE2ECalendar_EditingOutfitKeepsPastWornDay(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("calendar-worn-snapshot@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	seedOutfitWithItems(t, email, "Office Classic", "white-tee", "dark-jeans")
	seedItem(t, email, "grey-tee")
	day := utcDay(-3)

	openCalendarDay(t, page, day)
	pane := page.Locator("#day-editor")
	tickOutfit(t, pane, "Office Classic")
	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wore it (1)", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Logged Office Classic as worn"))

	updateOutfitItems(t, page, outfitUpdate{email: email, outfit: "Office Classic", items: []string{"Grey Everyday Tee", "Dark Straight Jeans"}})

	cell := openCalendarDay(t, page, day)
	require.NoError(t, expect.Locator(cell.Locator(`img[alt="White Crew Tee"]:visible`)).ToHaveCount(1))
	require.NoError(t, expect.Locator(cell.Locator(`img[alt="Grey Everyday Tee"]`)).ToHaveCount(0))
	require.NoError(t, expectWearCount(t, page, "White Crew Tee", "Worn once"))
	require.NoError(t, expectWearCount(t, page, "Grey Everyday Tee", "Not worn yet"))
}

func utcDay(offset int) time.Time {
	y, m, d := time.Now().UTC().Date()
	return time.Date(y, m, d+offset, 0, 0, 0, 0, time.UTC)
}

type outfitUpdate struct {
	email  string
	outfit string
	items  []string
}

func updateOutfitItems(t *testing.T, page playwright.Page, in outfitUpdate) {
	t.Helper()

	user := resolveUser(t, in.email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	var outfitID uuid.UUID
	require.NoError(t, seedPool.QueryRow(ctx, "SELECT id FROM outfits WHERE user_id = $1 AND name = $2", user.ID, in.outfit).Scan(&outfitID))
	itemIDs := make([]string, len(in.items))
	for i, name := range in.items {
		var id uuid.UUID
		require.NoError(t, seedPool.QueryRow(ctx, "SELECT id FROM items WHERE user_id = $1 AND name = $2", user.ID, name).Scan(&id))
		itemIDs[i] = id.String()
	}

	status, err := page.Evaluate(fmt.Sprintf(`async (ids) => {
		const body = new URLSearchParams({ name: %q });
		ids.forEach(id => body.append('item_ids', id));
		const resp = await fetch('%s/outfits/%s', { method: 'PUT', body });
		return resp.status;
	}`, in.outfit, webappURL, outfitID), itemIDs)
	require.NoError(t, err)
	require.InDelta(t, 200, status, 0)
}
