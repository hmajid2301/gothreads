package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EAuth_UnauthRedirectsToLogin(t *testing.T) {
	t.Parallel()

	testName := sanitizeTestName(t.Name())
	tempVideoDir := "videos/temp/" + testName
	require.NoError(t, mkdirAll(tempVideoDir))

	ctx, err := browser.NewContext(playwright.BrowserNewContextOptions{
		RecordVideo:       &playwright.RecordVideo{Dir: playwright.String(tempVideoDir)},
		IgnoreHttpsErrors: playwright.Bool(true),
	})
	require.NoError(t, err)

	page, err := ctx.NewPage()
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = ctx.Close()
	})

	_, err = page.Goto(webappURL+"/wardrobe", playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateDomcontentloaded,
	})
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		return page.URL() == webappURL+"/login"
	}, 5*time.Second, 500*time.Millisecond, "expected redirect to login page")
}

func TestE2EHome_ShowsGreeting(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "home-greeting@example.com")

	gotoAndWait(t, page, fmt.Sprintf("%s/", webappURL))

	err := expect.Locator(page.Locator("body")).ToContainText("Wardrobe")
	require.NoError(t, err)
}
