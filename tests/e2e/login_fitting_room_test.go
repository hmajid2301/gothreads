package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2ELogin_HookChangesOutfit(t *testing.T) {
	t.Parallel()

	page := openLoginPage(t, 1440, 900)
	hooks := page.Locator("[role='group'][aria-label=\"Pick the gopher's outfit\"] button")
	gopher := page.Locator("img[alt^='The gopher stepping out of fitting room 3']")
	variants := []string{"blazer", "hoodie", "beanie", "bucket-hat", "tailor"}

	require.NoError(t, expect.Locator(hooks).ToHaveCount(len(variants)))
	picked := pressedHook(t, page)
	next := (picked + 1) % len(variants)

	require.NoError(t, hooks.Nth(next).Click())

	require.NoError(t, expect.Locator(gopher).ToHaveAttribute("src", fmt.Sprintf("/static/img/gopher/%s.svg", variants[next])))
	require.NoError(t, expect.Locator(hooks.Nth(next)).ToHaveAttribute("aria-pressed", "true"))
	require.NoError(t, expect.Locator(hooks.Nth(picked)).ToHaveAttribute("aria-pressed", "false"))
}

func TestE2ELogin_SignsIn(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("login-fitting-room@example.com"))

	assert.False(t, strings.HasSuffix(strings.TrimRight(page.URL(), "/"), "/login"), "still on login: %s", page.URL())
	require.NoError(t, expect.Locator(page.Locator("a[href='/auth/login']")).ToHaveCount(0))
}

func TestE2ELogin_ButtonOnFirstScreen(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		width  int
		height int
	}{
		{name: "phone", width: 390, height: 844},
		{name: "desktop", width: 1440, height: 900},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			page := openLoginPage(t, tt.width, tt.height)

			box, err := page.Locator("a[href='/auth/login']").BoundingBox()
			require.NoError(t, err)
			require.NotNil(t, box)
			assert.LessOrEqual(t, box.Y+box.Height, float64(tt.height))
		})
	}
}

func openLoginPage(t *testing.T, width, height int) playwright.Page {
	t.Helper()

	page := setupBrowserPage(t, t.Name())
	require.NoError(t, page.SetViewportSize(width, height))
	_, err := page.Goto(fmt.Sprintf("%s/login", webappURL), playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateDomcontentloaded,
	})
	require.NoError(t, err)
	_, err = page.WaitForFunction("() => window.Alpine", nil)
	require.NoError(t, err)
	return page
}

func pressedHook(t *testing.T, page playwright.Page) int {
	t.Helper()

	i, err := page.Evaluate(`() => [...document.querySelectorAll("[role='group'] button")].findIndex((b) => b.getAttribute("aria-pressed") === "true")`, nil)
	require.NoError(t, err)
	n, ok := i.(int)
	require.True(t, ok, "unexpected index type %T", i)
	require.GreaterOrEqual(t, n, 0)
	return n
}
