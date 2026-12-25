package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ELogin_FollowsStoredTheme(t *testing.T) {
	t.Parallel()

	tests := []struct {
		theme    string
		wantAttr string
		wantBg   string
	}{
		{theme: "dark", wantAttr: "dark", wantBg: "rgb(34, 23, 38)"},
		{theme: "light", wantAttr: "", wantBg: "rgb(255, 244, 236)"},
	}

	for _, tc := range tests {
		t.Run(tc.theme, func(t *testing.T) {
			t.Parallel()

			page := setupBrowserPage(t, t.Name())
			_, err := page.Goto(fmt.Sprintf("%s/login", webappURL), playwright.PageGotoOptions{
				WaitUntil: playwright.WaitUntilStateDomcontentloaded,
			})
			require.NoError(t, err)

			_, err = page.Evaluate(`(theme) => localStorage.setItem("theme", theme)`, tc.theme)
			require.NoError(t, err)
			_, err = page.Reload(playwright.PageReloadOptions{WaitUntil: playwright.WaitUntilStateDomcontentloaded})
			require.NoError(t, err)

			attr, err := page.Evaluate(`() => document.documentElement.dataset.theme || ""`, nil)
			require.NoError(t, err)
			require.Equal(t, tc.wantAttr, attr)

			bg, err := page.Locator("body").Evaluate(`(el) => getComputedStyle(el).backgroundColor`, nil)
			require.NoError(t, err)
			require.Equal(t, tc.wantBg, bg)
		})
	}
}
