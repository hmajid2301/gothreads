package e2e

import (
	"testing"
	"time"

	"github.com/playwright-community/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EAuth_UnauthRedirectsToLogin(t *testing.T) {
	page, err := setupTest(t)
	require.NoError(t, err)

	_, err = page.Goto(webappURL+"/wardrobe", playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateDomcontentloaded,
	})
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		return page.URL() == webappURL+"/login"
	}, 5*time.Second, 500*time.Millisecond, "expected redirect to login page")
}

func TestE2EHome_ShowsGreeting(t *testing.T) {
	t.Skip("requires auth setup")

	page := setupTestWithLogin(t)

	_, err := page.Goto(webappURL+"/", playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateDomcontentloaded,
	})
	require.NoError(t, err)

	content, err := page.Content()
	require.NoError(t, err)
	require.Contains(t, content, "Good morning")
}

func TestE2EWardrobe_ShowsEmptyState(t *testing.T) {
	t.Skip("requires auth setup")

	page := setupTestWithLogin(t)

	_, err := page.Goto(webappURL+"/wardrobe", playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateDomcontentloaded,
	})
	require.NoError(t, err)

	content, err := page.Content()
	require.NoError(t, err)
	require.Contains(t, content, "Your wardrobe is empty")
}
