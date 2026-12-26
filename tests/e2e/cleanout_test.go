package e2e

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2ECleanoutSession(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("cleanout@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	card := page.Locator("[data-cleanout-card]")
	progress := page.Locator("[data-cleanout-progress]")
	tally := page.Locator("[data-cleanout-tally]")

	gotoAndWait(t, page, webappURL+"/wardrobe/clean-out")
	waitForAlpine(t, page)
	require.NoError(t, page.Locator(`[data-scope="All"]`).Click())
	require.NoError(t, expect.Locator(progress).ToHaveText(regexp.MustCompile(`^1 of \d+$`)))
	total := cleanoutTotal(t, progress)
	require.Greater(t, total, 4)

	waitForCleanoutSettled(t, page)
	for _, key := range []string{"k", "s", "d"} {
		id := cardID(t, card)
		require.NoError(t, page.Keyboard().Press(key))
		require.NoError(t, expect.Locator(page.Locator(fmt.Sprintf("[data-cleanout-card=%q]", id))).ToHaveCount(0))
		waitForCleanoutSettled(t, page)
	}
	require.NoError(t, expect.Locator(tally).ToHaveText("Keep 1 · Sell 1 · Donate 1 · Repair 0"))
	require.NoError(t, expect.Locator(progress).ToHaveText(fmt.Sprintf("4 of %d", total)))
	fourth := cardID(t, card)

	_, err := page.Reload()
	require.NoError(t, err)
	waitForAlpine(t, page)
	waitForCleanoutSettled(t, page)
	require.NoError(t, expect.Locator(progress).ToHaveText(fmt.Sprintf("4 of %d", total)))
	require.NoError(t, expect.Locator(tally).ToHaveText("Keep 1 · Sell 1 · Donate 1 · Repair 0"))
	require.Equal(t, fourth, cardID(t, card))

	box, err := card.BoundingBox()
	require.NoError(t, err)
	x, y := box.X+box.Width/2, box.Y+box.Height/2
	pointer(t, card, "pointerdown", x, y)
	pointer(t, card, "pointermove", x, y+80)
	require.NoError(t, expect.Locator(card.Locator(`[data-drag-label="repair"]`)).ToBeVisible())
	pointer(t, card, "pointermove", x, y+160)
	pointer(t, card, "pointerup", x, y+160)
	require.NoError(t, expect.Locator(tally).ToHaveText("Keep 1 · Sell 1 · Donate 1 · Repair 1"))
	require.NoError(t, expect.Locator(progress).ToHaveText(fmt.Sprintf("5 of %d", total)))

	waitForCleanoutSettled(t, page)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Undo last"}).Click())
	require.NoError(t, expect.Locator(progress).ToHaveText(fmt.Sprintf("4 of %d", total)))
	require.NoError(t, expect.Locator(tally).ToHaveText("Keep 1 · Sell 1 · Donate 1 · Repair 0"))
	require.Equal(t, fourth, cardID(t, card))
}

func TestE2ECleanoutPhoneFits(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("cleanout-phone@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)
	require.NoError(t, page.SetViewportSize(390, 844))
	card := page.Locator("[data-cleanout-card]")
	progress := page.Locator("[data-cleanout-progress]")
	tally := page.Locator("[data-cleanout-tally]")

	gotoAndWait(t, page, webappURL+"/wardrobe/clean-out")
	waitForAlpine(t, page)
	require.NoError(t, page.Locator(`[data-scope="All"]`).Click())
	require.NoError(t, expect.Locator(progress).ToHaveText(regexp.MustCompile(`^1 of \d+$`)))
	waitForCleanoutSettled(t, page)

	result, err := page.Evaluate(`async () => {
		await document.fonts.ready;
		const tabs = [...document.querySelectorAll('nav[aria-label="Main"]')].find(n => n.getBoundingClientRect().bottom >= innerHeight - 1);
		const tabTop = tabs ? tabs.getBoundingClientRect().top : innerHeight;
		const hidden = ['#cleanout-keep', '#cleanout-repair', '#cleanout-undo', '#cleanout-skip', '#cleanout button[hx-delete]']
			.filter(sel => {
				const el = [...document.querySelectorAll(sel)].find(e => e.offsetParent !== null);
				return !el || el.getBoundingClientRect().bottom > tabTop;
			});
		return { scrolls: document.documentElement.scrollHeight > innerHeight, hidden: hidden.join(',') };
	}`)
	require.NoError(t, err)
	layout, ok := result.(map[string]any)
	require.True(t, ok, "unexpected layout result: %v", result)
	assert.Equal(t, false, layout["scrolls"], "the deck should fit above the tab bar")
	assert.Empty(t, layout["hidden"], "controls under the tab bar")

	require.NoError(t, page.SetViewportSize(390, 560))
	require.NoError(t, expect.Locator(card).ToHaveAttribute("data-scrolls", regexp.MustCompile(".*")))
	box, err := card.BoundingBox()
	require.NoError(t, err)
	x, y := box.X+box.Width/2, box.Y+box.Height/2
	touch(t, card, "pointerdown", x, y)
	touch(t, card, "pointermove", x, y-160)
	touch(t, card, "pointerup", x, y-160)
	require.NoError(t, expect.Locator(progress).ToHaveText(regexp.MustCompile(`^1 of \d+$`)))
	require.NoError(t, expect.Locator(card.Locator(`[data-drag-label="donate"]`)).ToBeHidden())

	touch(t, card, "pointerdown", x, y)
	touch(t, card, "pointermove", x-160, y+10)
	touch(t, card, "pointerup", x-160, y+10)
	require.NoError(t, expect.Locator(tally).ToHaveText("Keep 1 · Sell 0 · Donate 0 · Repair 0"))
}

func waitForCleanoutSettled(t *testing.T, page playwright.Page) {
	t.Helper()

	require.NoError(t, expect.Locator(page.Locator("#cleanout.htmx-swapping, #cleanout.htmx-settling, #cleanout .htmx-request")).ToHaveCount(0))
}

// Dispatched rather than page.Mouse(): held page.Mouse() drags flaked under parallel Firefox runs.
func pointer(t *testing.T, card playwright.Locator, event string, x, y float64) {
	t.Helper()

	dispatchPointer(t, card, pointerEvent{Type: event, PointerType: "mouse", X: x, Y: y})
}

func touch(t *testing.T, card playwright.Locator, event string, x, y float64) {
	t.Helper()

	dispatchPointer(t, card, pointerEvent{Type: event, PointerType: "touch", X: x, Y: y})
}

type pointerEvent struct {
	Type        string
	PointerType string
	X, Y        float64
}

func dispatchPointer(t *testing.T, card playwright.Locator, ev pointerEvent) {
	t.Helper()

	require.NoError(t, card.DispatchEvent(ev.Type, map[string]any{
		"pointerId": 1, "pointerType": ev.PointerType, "isPrimary": true, "button": 0, "clientX": ev.X, "clientY": ev.Y, "bubbles": true,
	}))
}

func cardID(t *testing.T, card playwright.Locator) string {
	t.Helper()

	id, err := card.GetAttribute("data-cleanout-card")
	require.NoError(t, err)
	return id
}

func cleanoutTotal(t *testing.T, progress playwright.Locator) int {
	t.Helper()

	text, err := progress.TextContent()
	require.NoError(t, err)
	_, total, ok := strings.Cut(text, " of ")
	require.True(t, ok, text)
	n, err := strconv.Atoi(strings.TrimSpace(total))
	require.NoError(t, err)
	return n
}
