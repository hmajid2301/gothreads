package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ESharing_CreateAndRevokeLink(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "sharing-links@example.com")
	page.On("dialog", func(d playwright.Dialog) { _ = d.Accept() })

	gotoAndWait(t, page, fmt.Sprintf("%s/sharing", webappURL))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.Locator("#share-links-empty")).ToBeVisible())

	require.NoError(t, page.Locator("input[name='label']").Fill("For Sam"))
	require.NoError(t, page.Locator("button:has-text('Create link')").Click())

	row := page.Locator("#share-links li:has-text('For Sam')")
	require.NoError(t, expect.Locator(row).ToContainText("Expires"))
	require.NoError(t, expect.Locator(row.Locator("input[aria-label='Share link']")).ToHaveValue(regexp.MustCompile(`/s/[A-Za-z0-9_-]{43}$`)))
	require.NoError(t, expect.Locator(page.Locator("#share-links-empty")).ToHaveCount(0))

	// The token is shown once: after a reload the link is listed without it.
	gotoAndWait(t, page, fmt.Sprintf("%s/sharing", webappURL))
	require.NoError(t, expect.Locator(row).ToBeVisible())
	require.NoError(t, expect.Locator(row.Locator("input[aria-label='Share link']")).ToHaveCount(0))

	require.NoError(t, row.Locator("button:has-text('Revoke')").Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Link revoked"))
	require.NoError(t, expect.Locator(row).ToHaveCount(0))
}
