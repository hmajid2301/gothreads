package e2e

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EOutfits(t *testing.T) {
	t.Parallel()

	t.Run("EmptyState", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "outfits-empty@example.com")

		gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))

		err := expect.Locator(page.Locator("body")).ToContainText("No outfits yet")
		require.NoError(t, err)

		buildBtn := page.Locator("a:has-text('Build First Outfit')")
		count, err := buildBtn.Count()
		require.NoError(t, err)
		require.Equal(t, 1, count)
	})

	t.Run("OutfitBuilderPageWithItems", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "outfits-builder@example.com")

		gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))

		require.NoError(t, expect.Locator(page.Locator("body")).ToContainText("Build Outfit"))
	})

	t.Run("OutfitsListShowsNav", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "outfits-nav@example.com")

		gotoAndWait(t, page, webappURL)

		require.NoError(t, page.Locator("header").GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Outfits", Exact: playwright.Bool(true)}).Click())

		require.NoError(t, expect.Page(page).ToHaveURL(fmt.Sprintf("%s/outfits", webappURL)))
	})

	t.Run("MobileMenuNavigates", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "outfits-mobile-nav@example.com")
		require.NoError(t, page.SetViewportSize(390, 844))
		gotoAndWait(t, page, webappURL)
		waitForAlpine(t, page)

		menu := page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Main"})
		require.NoError(t, expect.Locator(menu).ToBeHidden())
		require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Open menu"}).Click())
		require.NoError(t, menu.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Outfits"}).Click())

		require.NoError(t, expect.Page(page).ToHaveURL(fmt.Sprintf("%s/outfits", webappURL)))
		require.NoError(t, expect.Locator(menu).ToBeHidden())
		require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Open menu"}).Click())
		require.NoError(t, expect.Locator(menu.Locator("a[aria-current='page']")).ToHaveText("👗 Outfits"))
		require.NoError(t, page.Keyboard().Press("Escape"))
		require.NoError(t, expect.Locator(menu).ToBeHidden())
	})
}

func TestE2EOutfits_BuilderKeyboardSelectAndCreate(t *testing.T) {
	page := setupTestWithLogin(t, "outfits-builder-a11y@example.com")
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Keyboard Tee %s", suffix)
	jeansName := fmt.Sprintf("Keyboard Jeans %s", suffix)
	outfitName := fmt.Sprintf("Keyboard Outfit %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	createItemViaAPI(t, page, jeansName, "Bottoms")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))

	wardrobe := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe items"})
	tee := wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: teeName})
	require.NoError(t, expect.Locator(tee).ToHaveAttribute("aria-pressed", "false"))

	require.NoError(t, tee.Focus())
	require.NoError(t, page.Keyboard().Press("Enter"))
	require.NoError(t, expect.Locator(tee).ToHaveAttribute("aria-pressed", "true"))

	jeans := wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: jeansName})
	require.NoError(t, jeans.Focus())
	require.NoError(t, page.Keyboard().Press("Space"))
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(2))

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: fmt.Sprintf("Remove %s", jeansName)}).Click())
	require.NoError(t, expect.Locator(jeans).ToHaveAttribute("aria-pressed", "false"))
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(1))

	require.NoError(t, page.GetByLabel("Name", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill(outfitName))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Create Outfit"}).Click())

	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/outfits/*", webappURL)))
	require.NoError(t, expect.Locator(page.Locator("body")).ToContainText(outfitName))
	require.NoError(t, expect.Locator(page.Locator("body")).ToContainText(teeName))
}

func TestE2EOutfits_BuilderSlotFilters(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "outfits-builder-slots@example.com")
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Slot Tee %s", suffix)
	jeansName := fmt.Sprintf("Slot Jeans %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	createItemViaAPI(t, page, jeansName, "Bottoms")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))

	wardrobe := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe items"})
	tee := wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: teeName})
	jeans := wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: jeansName})

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Pick Bottoms"}).Click())
	require.NoError(t, expect.Locator(jeans).ToBeVisible())
	require.NoError(t, expect.Locator(tee).ToBeHidden())

	require.NoError(t, jeans.Click())
	require.NoError(t, expect.Locator(page.Locator("#flatlay").GetByRole("img", playwright.LocatorGetByRoleOptions{Name: jeansName})).ToHaveCount(1))

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Order"}).Click())
	list := page.Locator("#selected-items-list")
	require.NoError(t, expect.Locator(list).ToBeVisible())
	require.NoError(t, expect.Locator(list).ToContainText(jeansName))
	require.NoError(t, expect.Locator(list.Locator("input[name='item_ids']")).ToHaveCount(1))
}

func TestE2EOutfits_EditOutfit(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "outfits-edit@example.com")
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Edit Tee %s", suffix)
	jeansName := fmt.Sprintf("Edit Jeans %s", suffix)
	outfitName := fmt.Sprintf("Edit Outfit %s", suffix)
	renamed := fmt.Sprintf("Edited Outfit %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	createItemViaAPI(t, page, jeansName, "Bottoms")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	wardrobe := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe items"})
	require.NoError(t, wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: teeName}).Click())
	require.NoError(t, page.GetByLabel("Name", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill(outfitName))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Create Outfit"}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/outfits/*", webappURL)))

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Edit", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/outfits/*/edit", webappURL)))
	waitForAlpine(t, page)

	wardrobe = page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe items"})
	tee := wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: teeName})
	require.NoError(t, expect.Locator(tee).ToHaveAttribute("aria-pressed", "true"))
	require.NoError(t, tee.Click())
	require.NoError(t, wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: jeansName}).Click())

	require.NoError(t, page.Locator("#outfit-details summary").Click())
	name := page.GetByLabel("Name", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})
	require.NoError(t, expect.Locator(name).ToHaveValue(outfitName))
	require.NoError(t, name.Fill(renamed))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save Changes"}).Click())

	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))
	body := page.Locator("body")
	require.NoError(t, expect.Locator(body).ToContainText(renamed))
	require.NoError(t, expect.Locator(body).ToContainText(jeansName))
	require.NoError(t, expect.Locator(body).Not().ToContainText(teeName))
}

func TestE2EOutfits_RateOutfitWithSmocker(t *testing.T) {
	page := setupTestWithLogin(t, "outfits-rate-smocker@example.com")
	setupSmockerMocks(t, "docker/smocker/outfit_rating_success.yaml")
	createItemViaAPI(t, page, "Rating Blue Shirt", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))

	itemButton := page.Locator("[data-name='Rating Blue Shirt']").First()
	require.NoError(t, expect.Locator(itemButton).ToBeVisible())
	require.NoError(t, itemButton.Click())
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list")).ToContainText("Rating Blue Shirt"))
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(1))

	rateButton := page.Locator("button:has-text('Rate This Outfit')")
	require.NoError(t, expect.Locator(rateButton).ToBeVisible())
	require.NoError(t, rateButton.Click())

	waitForText(t, page, "#rating-result", "AI Outfit Rating")
	waitForText(t, page, "#rating-result", "8")
	waitForText(t, page, "#rating-result", "Smocker says this is a balanced outfit.")
	waitForText(t, page, "#rating-result", "Strong color harmony")
	waitForText(t, page, "#rating-result", "Add a textured accessory")
	require.NoError(t, expect.Locator(rateButton.GetByText("Rating…")).ToBeHidden(), "rating event must reset the loading state inside the builder")
}

func TestE2EOutfits_RateOutfitSmockerError(t *testing.T) {
	page := setupTestWithLogin(t, "outfits-rate-error@example.com")
	setupSmockerMocks(t, "docker/smocker/outfit_rating_error.yaml")
	createItemViaAPI(t, page, "Rating Error Shirt", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))

	itemButton := page.Locator("[data-name='Rating Error Shirt']").First()
	require.NoError(t, expect.Locator(itemButton).ToBeVisible())
	require.NoError(t, itemButton.Click())
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list")).ToContainText("Rating Error Shirt"))
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(1))

	rateButton := page.Locator("button:has-text('Rate This Outfit')")
	require.NoError(t, expect.Locator(rateButton).ToBeVisible())
	require.NoError(t, rateButton.Click())

	waitForText(t, page, "#rating-result", "AI Outfit Rating")
	waitForText(t, page, "#rating-result", "AI couldn't rate this outfit right now.")
}

func setupSmockerMocks(t *testing.T, path string) {
	t.Helper()

	body, err := os.ReadFile(testdataPath("..", path))
	require.NoError(t, err)
	registerSmockerMocks(t, string(body))
}

func registerSmockerMocks(t *testing.T, yaml string) {
	t.Helper()

	url := fmt.Sprintf("%s/mocks?reset=true", smockerAdminURL())
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(yaml))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/x-yaml")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode, "smocker register response: %s", string(respBody))
}

func smockerAdminURL() string {
	host := os.Getenv("GOTHREADS_SMOCKER_HOST")
	if host == "" {
		host = "localhost"
	}
	return fmt.Sprintf("http://%s:9025", host)
}

func waitForText(t *testing.T, page playwright.Page, selector, text string) {
	t.Helper()

	_, err := page.WaitForFunction(
		`([selector, text]) => document.querySelector(selector)?.textContent?.includes(text) ?? false`,
		[]string{selector, text},
		playwright.PageWaitForFunctionOptions{Timeout: playwright.Float(90000)},
	)
	require.NoError(t, err)
}

func TestE2EOutfits_NamePrefill(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "outfits-name-prefill@example.com")
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Prefill Tee %s", suffix)
	jeansName := fmt.Sprintf("Prefill Jeans %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	createItemViaAPI(t, page, jeansName, "Bottoms")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	waitForAlpine(t, page)

	wardrobe := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe items"})
	require.NoError(t, wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: jeansName}).Click())
	require.NoError(t, wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: teeName}).Click())

	name := page.GetByLabel("Name", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})
	want := fmt.Sprintf("%s + %s", teeName, jeansName)
	require.NoError(t, expect.Locator(name).ToHaveValue(want))

	require.NoError(t, name.Fill(""))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Create Outfit"}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/outfits/*", webappURL)))
	require.NoError(t, expect.Locator(page.Locator("h1")).ToHaveText(want))
}

func TestE2EOutfits_ReorderPersists(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "outfits-reorder@example.com")
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Order Tee %s", suffix)
	jeansName := fmt.Sprintf("Order Jeans %s", suffix)
	shoesName := fmt.Sprintf("Order Shoes %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	createItemViaAPI(t, page, jeansName, "Bottoms")
	createItemViaAPI(t, page, shoesName, "Shoes")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	wardrobe := page.GetByRole("group", playwright.PageGetByRoleOptions{Name: "Wardrobe items"})
	require.NoError(t, wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: teeName}).Click())
	require.NoError(t, wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: jeansName}).Click())

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Order", Exact: playwright.Bool(true)}).Click())
	rows := page.Locator("#selected-items-list li[draggable='true']")
	require.NoError(t, expect.Locator(rows.Locator("p:first-child")).ToHaveText([]string{teeName, jeansName}))

	// Drag the jeans above the tee.
	require.NoError(t, rows.Nth(1).DragTo(rows.Nth(0)))
	require.NoError(t, expect.Locator(rows.Locator("p:first-child")).ToHaveText([]string{jeansName, teeName}))

	// Adding an item keeps the manual order and slots the new one in by layer.
	require.NoError(t, wardrobe.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: shoesName}).Click())
	require.NoError(t, expect.Locator(rows.Locator("p:first-child")).ToHaveText([]string{jeansName, teeName, shoesName}))

	require.NoError(t, page.GetByLabel("Name", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill("Order " + suffix))
	// Autosave can turn the new outfit into a draft mid-test, which relabels the button "Save Outfit".
	require.NoError(t, page.Locator("#builder-submit").Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))

	// The edit page shows the saved order, not the default layering.
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Edit", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+/edit$`)))
	waitForAlpine(t, page)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Order", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(rows.Locator("p:first-child")).ToHaveText([]string{jeansName, teeName, shoesName}))
}
