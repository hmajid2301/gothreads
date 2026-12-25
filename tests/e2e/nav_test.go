package e2e

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2EDesktopHeaderFits(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, fmt.Sprintf("nav-fit-%s@example.com", uuid.Must(uuid.NewV7())))

	for _, width := range []int{768, 1024, 1280, 1440} {
		t.Run(fmt.Sprintf("%dpx", width), func(t *testing.T) {
			require.NoError(t, page.SetViewportSize(width, 900))
			gotoAndWait(t, page, fmt.Sprintf("%s/ask", webappURL))

			header := page.Locator("header")
			require.NoError(t, expect.Locator(header.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Ask", Exact: playwright.Bool(true)})).ToBeVisible())
			require.NoError(t, expect.Locator(header.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Account menu"})).ToBeInViewport())

			result, err := page.Evaluate(`async () => {
				await document.fonts.ready;
				const header = document.querySelector('header');
				const more = header.querySelector('[aria-controls="more-links"]');
				const home = header.querySelector('nav a[href="/"]');
				return {
					fits: header.scrollWidth <= header.clientWidth,
					scrollWidth: header.scrollWidth,
					moreOneLine: more.getBoundingClientRect().height <= home.getBoundingClientRect().height,
				};
			}`)
			require.NoError(t, err)
			layout, ok := result.(map[string]any)
			require.True(t, ok, "unexpected layout result: %v", result)
			assert.Equal(t, true, layout["fits"], "header widths: %v", layout)
			assert.Equal(t, true, layout["moreOneLine"], "More wraps: %v", layout)
		})
	}
}
