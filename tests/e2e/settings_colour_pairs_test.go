package e2e

import (
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ESettings_ColourPairs(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, uniqueEmail("settings-colour-pairs@example.com"))

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	waitForAlpine(t, page)
	expandSettingsRow(t, page, "colour-pairs")

	pairs := page.Locator("#colour-pairs-settings")
	value := page.Locator("#colour-pairs-value")
	toasts := page.Locator("#toast-container")
	require.NoError(t, expect.Locator(pairs).ToContainText("No custom pairs. The built-in rules apply."))
	require.NoError(t, expect.Locator(value).ToHaveText("Built-in rules"))

	matrix := page.Locator("#colour-matrix")
	cell := matrix.Locator(`[data-pair="Navy+Black"]`)
	require.NoError(t, expect.Locator(matrix).ToBeHidden())
	require.NoError(t, pairs.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Show full matrix"}).Click())
	require.NoError(t, expect.Locator(matrix).ToBeVisible())
	require.NoError(t, expect.Locator(cell).ToHaveAttribute("data-level", "ok"))
	require.NoError(t, expect.Locator(cell).ToHaveAttribute("title", "Navy + Black: OK"))
	require.NoError(t, expect.Locator(cell).Not().ToHaveAttribute("data-override", "true"))

	addPair(t, page, addPairInput{A: "Pattern", B: "Stripes", Verdict: "Fine"})
	require.NoError(t, expect.Locator(page.Locator("#colour-pair-errors")).ToContainText("Two patterns are handled by the pattern rule."))

	addPair(t, page, addPairInput{A: "Navy", B: "Black", Verdict: "Fine"})
	row := pairs.Locator("li", playwright.LocatorLocatorOptions{HasText: "Black + Navy"})
	require.NoError(t, expect.Locator(row).ToContainText("Fine"))
	require.NoError(t, expect.Locator(row).ToContainText("Built-in: OK"))
	require.NoError(t, expect.Locator(value).ToHaveText("1 custom pair"))
	require.NoError(t, expect.Locator(toasts).ToContainText("Colour pair saved"))
	require.NoError(t, expect.Locator(matrix).ToBeVisible())
	require.NoError(t, expect.Locator(cell).ToHaveAttribute("data-level", "good"))
	require.NoError(t, expect.Locator(cell).ToHaveAttribute("data-override", "true"))
	require.NoError(t, expect.Locator(cell).ToHaveAttribute("title", "Navy + Black: Good. Your override (built-in: OK)"))
	require.NoError(t, expect.Locator(matrix.Locator(`[data-pair="Black+Navy"]`)).ToHaveAttribute("data-level", "good"))

	addPair(t, page, addPairInput{A: "Black", B: "Navy", Verdict: "Clash"})
	require.NoError(t, expect.Locator(row).ToContainText("Clash"))
	require.NoError(t, expect.Locator(cell).ToHaveAttribute("data-level", "clash"))
	require.NoError(t, expect.Locator(pairs.Locator("li")).ToHaveCount(1))
	require.NoError(t, expect.Locator(value).ToHaveText("1 custom pair"))

	require.NoError(t, row.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove Black + Navy"}).Click())
	require.NoError(t, expect.Locator(pairs).ToContainText("No custom pairs. The built-in rules apply."))
	require.NoError(t, expect.Locator(value).ToHaveText("Built-in rules"))
	require.NoError(t, expect.Locator(toasts).ToContainText("Colour pair removed"))
	require.NoError(t, expect.Locator(cell).ToHaveAttribute("data-level", "ok"))
	require.NoError(t, expect.Locator(cell).Not().ToHaveAttribute("data-override", "true"))
}

type addPairInput struct {
	A, B, Verdict string
}

func addPair(t *testing.T, page playwright.Page, in addPairInput) {
	t.Helper()

	pairs := page.Locator("#colour-pairs-settings")
	_, err := pairs.GetByLabel("First colour").SelectOption(playwright.SelectOptionValues{Values: &[]string{in.A}})
	require.NoError(t, err)
	_, err = pairs.GetByLabel("Second colour").SelectOption(playwright.SelectOptionValues{Values: &[]string{in.B}})
	require.NoError(t, err)
	require.NoError(t, pairs.Locator("label", playwright.LocatorLocatorOptions{HasText: in.Verdict}).Click())
	_, err = page.WaitForFunction(`() => !document.querySelector('#colour-pairs-settings .htmx-request, #colour-pairs-settings.htmx-request')`, nil)
	require.NoError(t, err)
	_, err = page.ExpectResponse("**/settings/colour-pairs", func() error {
		return pairs.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Add"}).Click()
	})
	require.NoError(t, err)
}
