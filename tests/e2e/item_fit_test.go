package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EItemFit(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, fmt.Sprintf("item-fit-%s@example.com", uuid.Must(uuid.NewV7())))
	setupSmockerMocks(t, "docker/smocker/item_fit.yaml")
	name := fmt.Sprintf("Fit Bomber %s", uuid.Must(uuid.NewV4()).String()[:8])
	createItemViaAPI(t, page, name, "Outerwear")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", name)).First().GetAttribute("href")
	require.NoError(t, err)

	gotoAndWait(t, page, fmt.Sprintf("%s%s#fit", webappURL, href))
	waitForAlpine(t, page)
	tab := openFitDetails(t, page)
	require.NoError(t, expect.Locator(tab).ToContainText("Not checked yet"))
	require.NoError(t, expect.Locator(tab).ToContainText("5 Outerwear fit rules"))

	require.NoError(t, tab.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Fits well", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(tab).ToContainText("Set by you"))
	require.NoError(t, expect.Locator(tab.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Fits well", Exact: playwright.Bool(true)})).ToHaveAttribute("aria-pressed", "true"))
	require.NoError(t, expect.Locator(page.Locator("#item-fit-row")).ToContainText("Fits well"))

	require.NoError(t, tab.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Add fit photos"}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/fit/photos$`)))
	waitForAlpine(t, page)
	require.NoError(t, page.GetByLabel("Front photo").SetInputFiles([]playwright.InputFile{
		{Name: "front.png", MimeType: "image/png", Buffer: largeNoisyPNG(300, 400)},
	}))
	photos := page.Locator("#fit-photos")
	require.NoError(t, expect.Locator(photos).ToContainText("1 of 5 poses"))

	require.NoError(t, photos.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Check fit with 1 photos"}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/fit/checks/[0-9a-f-]+$`)))
	check := page.Locator("#fit-check")
	require.NoError(t, expect.Locator(check).ToContainText("Too tight to layer", playwright.LocatorAssertionsToContainTextOptions{Timeout: playwright.Float(20000)}))
	require.NoError(t, expect.Locator(check).ToContainText("Was: Fits well"))
	require.NoError(t, expect.Locator(check.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Fits badly", Exact: playwright.Bool(true)})).ToHaveAttribute("aria-pressed", "true"))

	waitForAlpine(t, page)
	require.NoError(t, check.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wearable", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, check.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save fit"}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`#fit$`)))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.Locator("#item-fit-row")).ToContainText("Wearable"))
	require.NoError(t, expect.Locator(page.Locator("#item-fit-row")).ToContainText("checked "))
	require.NoError(t, expect.Locator(page.Locator("#item-fit-row").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Re-check"})).ToBeVisible())
	tab = openFitDetails(t, page)
	require.NoError(t, expect.Locator(tab).ToContainText("Wearable"))
	require.NoError(t, expect.Locator(tab).ToContainText("Set by you"))
	require.NoError(t, expect.Locator(tab).ToContainText("Room to layer"))
	require.NoError(t, expect.Locator(tab).ToContainText("too tight"))
	require.NoError(t, expect.Locator(tab).ToContainText("History"))

	require.NoError(t, tab.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "5 Outerwear fit rules"}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/fit/rules/Outerwear`)))
	rules := page.Locator("#fit-rules")
	require.NoError(t, expect.Locator(rules.GetByText("built-in")).ToHaveCount(5))
	require.NoError(t, rules.GetByPlaceholder("Name, e.g. Collar").Fill("Collar"))
	require.NoError(t, rules.GetByPlaceholder("How it should sit").Fill("Sits flat on the neck"))
	addRule := rules.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "+ Add rule", Exact: playwright.Bool(true)})
	resp, err := page.ExpectResponse("**/fit/rules/Outerwear", func() error { return addRule.Click() })
	require.NoError(t, err)
	require.True(t, resp.Ok(), "add rule returned HTTP %d", resp.Status())
	savedRules := rules.Locator("ol").GetByLabel("Rule name")
	require.NoError(t, expect.Locator(savedRules).ToHaveCount(6))
	require.NoError(t, expect.Locator(savedRules.Last()).ToHaveValue("Collar"))
	require.NoError(t, expect.Locator(rules.GetByText("built-in")).ToHaveCount(0))

	require.NoError(t, rules.GetByLabel("Guide link").Fill(smockerURL("/guides/jacket-fit")))
	require.NoError(t, rules.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Add link"}).Click())
	require.NoError(t, expect.Locator(rules).ToContainText("How a jacket should fit"))
	require.NoError(t, rules.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "✨ Suggest rules"}).Click())
	suggestion := rules.Locator("[id^=guide-suggest-] li", playwright.LocatorLocatorOptions{HasText: "Hugs the back of the neck"})
	require.NoError(t, expect.Locator(suggestion).ToBeVisible(playwright.LocatorAssertionsToBeVisibleOptions{Timeout: playwright.Float(20000)}))
	require.NoError(t, suggestion.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Add", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(rules.Locator("ol input[name=name]").Last()).ToHaveValue("Neckline"))
	require.NoError(t, expect.Locator(rules).ToContainText("from How a jacket should fit"))
}

func openFitDetails(t *testing.T, page playwright.Page) playwright.Locator {
	t.Helper()

	require.NoError(t, page.Locator("#fit summary").Click())
	panel := page.Locator("#item-fit-details")
	require.NoError(t, expect.Locator(panel.GetByRole("group", playwright.LocatorGetByRoleOptions{Name: "Fit on you"})).ToBeVisible())
	return panel
}
