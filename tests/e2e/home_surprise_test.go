package e2e

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EHomeSurpriseMeCyclesAndUndoes(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("home-surprise@example.com"))
	suffix := uuid.Must(uuid.NewV7()).String()[:8]
	for _, name := range []string{"First", "Second"} {
		item := fmt.Sprintf("Surprise %s Tee %s", name, suffix)
		createItemViaAPI(t, page, item, "Tops")
		createOutfitViaUI(t, page, fmt.Sprintf("Surprise %s Fit %s", name, suffix), item)
	}

	gotoAndWait(t, page, webappURL+"/")
	todayCard := page.Locator("#today-card")
	heading := todayCard.Locator("p.text-2xl")
	surprise := func(previous string) string {
		t.Helper()
		resp, err := page.ExpectResponse("**/surprise", func() error {
			return todayCard.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Surprise me"}).Click()
		})
		require.NoError(t, err)
		require.Equal(t, 200, resp.Status())
		if previous != "" {
			require.NoError(t, expect.Locator(heading).Not().ToHaveText(previous), "a repeat tap must move to the next outfit")
		}
		require.NoError(t, expect.Locator(heading).ToContainText(suffix))
		name, err := heading.TextContent()
		require.NoError(t, err)
		require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText(fmt.Sprintf("Logged %s as worn", name)))
		return name
	}

	first := surprise("")
	surprise(first)

	require.NoError(t, page.Locator("#toast-container").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Undo"}).Click())
	require.NoError(t, expect.Locator(heading).ToHaveText(first))
}
