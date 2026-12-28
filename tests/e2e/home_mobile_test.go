package e2e

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2EHomeNoHorizontalOverflowOnMobile(t *testing.T) {
	t.Parallel()

	email := fmt.Sprintf("home-mobile-%s@example.com", uuid.Must(uuid.NewV7()))
	page := setupTestWithLogin(t, email)
	const dueName = "Waterproof insulated winter parka with detachable storm hood"
	const neverWornName = "Oversized brushed cotton flannel shirt with contrast pockets"
	createItemViaAPI(t, page, dueName, "Outerwear")
	createItemViaAPI(t, page, neverWornName, "Tops")
	backdateItems(t, email, 60)

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	item := page.Locator("#wardrobe-grid").GetByRole("link", playwright.LocatorGetByRoleOptions{
		Name: dueName,
	})
	href, err := item.GetAttribute("href")
	require.NoError(t, err)
	require.NotEmpty(t, href)
	for i := range 5 {
		resp, err := page.Request().Post(fmt.Sprintf("%s%s/wear", webappURL, href), playwright.APIRequestContextPostOptions{
			Data: map[string]string{"worn_on": time.Now().UTC().AddDate(0, 0, -i-1).Format(time.DateOnly)},
		})
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.Status())
	}

	require.NoError(t, page.SetViewportSize(390, 844))
	gotoAndWait(t, page, fmt.Sprintf("%s/", webappURL))
	needs := page.Locator("#needs-you")
	require.NoError(t, expect.Locator(needs.GetByText("needs a wash")).ToBeVisible())
	require.NoError(t, expect.Locator(needs.GetByText("left the wardrobe in a month")).ToBeVisible())

	result, err := page.Evaluate(`async () => {
		await document.fonts.ready;
		const { scrollWidth, clientWidth } = document.documentElement;
		const overflowingSections = [...document.querySelectorAll('main section')]
			.filter(section => section.getBoundingClientRect().right > innerWidth)
			.map(section => section.querySelector('h2')?.textContent);
		return { fitsViewport: scrollWidth <= clientWidth, scrollWidth, clientWidth, overflowingSections };
	}`)
	require.NoError(t, err)
	layout, ok := result.(map[string]any)
	require.True(t, ok, "unexpected layout result: %v", result)
	assert.Equal(t, true, layout["fitsViewport"], "page widths: %v", layout)
	assert.Empty(t, layout["overflowingSections"], "sections extend past the viewport")
}
