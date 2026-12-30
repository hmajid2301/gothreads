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

		email := uniqueEmail("outfits-empty@example.com")
		page := setupTestWithLogin(t, email)
		gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))

		list := page.Locator("#outfits-list")
		add := list.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Add an item"})
		require.NoError(t, expect.Locator(add).ToBeVisible())
		require.NoError(t, expect.Locator(list.Locator(`a[href="/outfits/new"]`)).ToHaveCount(0))
		require.NoError(t, add.Click())
		require.NoError(t, page.WaitForURL("**/items/new"))

		seedItem(t, email, "chambray")
		gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))
		build := list.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Create an outfit"})
		require.NoError(t, expect.Locator(build).ToBeVisible())
		require.NoError(t, expect.Locator(list.Locator(`a[href="/outfits/new"]`)).ToHaveCount(1))
		require.NoError(t, build.Click())
		require.NoError(t, page.WaitForURL("**/outfits/new"))
	})

	t.Run("OutfitBuilderPageWithItems", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, uniqueEmail("outfits-builder@example.com"))

		gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))

		require.NoError(t, expect.Locator(page.Locator("h1")).ToContainText("New outfit"))
	})

	t.Run("OutfitsListShowsNav", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, uniqueEmail("outfits-nav@example.com"))

		gotoAndWait(t, page, webappURL)

		require.NoError(t, page.Locator("header").GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Outfits", Exact: playwright.Bool(true)}).Click())

		require.NoError(t, expect.Page(page).ToHaveURL(fmt.Sprintf("%s/outfits", webappURL)))
	})

	t.Run("MobileMenuNavigates", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, uniqueEmail("outfits-mobile-nav@example.com"))
		require.NoError(t, page.SetViewportSize(390, 844))
		gotoAndWait(t, page, webappURL)
		waitForAlpine(t, page)

		tabs := page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Main"})
		require.NoError(t, expect.Locator(tabs).ToBeVisible())
		require.NoError(t, tabs.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Outfits"}).Click())

		require.NoError(t, expect.Page(page).ToHaveURL(fmt.Sprintf("%s/outfits", webappURL)))
		require.NoError(t, expect.Locator(tabs.Locator("a[aria-current='page']")).ToHaveText("Outfits"))
	})

	t.Run("MobileNewOutfit", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, uniqueEmail("outfits-mobile-new@example.com"))
		createItemViaAPI(t, page, "Navy oxford shirt", "Tops")
		createOutfitViaUI(t, page, "Office Monday", "Navy oxford shirt")
		require.NoError(t, page.SetViewportSize(390, 844))

		gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))
		newOutfit := page.Locator("[data-page-header]").GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "New outfit", Exact: playwright.Bool(true)}).Filter(playwright.LocatorFilterOptions{Visible: playwright.Bool(true)})
		require.NoError(t, expect.Locator(newOutfit).ToBeVisible())
		require.NoError(t, expect.Locator(newOutfit).ToBeInViewport())

		require.NoError(t, newOutfit.Click())
		require.NoError(t, page.WaitForURL("**/outfits/new"))
		require.NoError(t, expect.Locator(page.Locator("h1")).ToContainText("New outfit"))
	})
}

func TestE2EOutfits_BuilderKeyboardSelectAndCreate(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, uniqueEmail("outfits-builder-a11y@example.com"))
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Keyboard Tee %s", suffix)
	jeansName := fmt.Sprintf("Keyboard Jeans %s", suffix)
	outfitName := fmt.Sprintf("Keyboard Outfit %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	createItemViaAPI(t, page, jeansName, "Bottoms")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	waitForAlpine(t, page)

	chooseBottoms := builderSlot(page, "Bottoms").Locator("button[data-open-slot]:visible")
	require.NoError(t, expect.Locator(chooseBottoms).ToContainText("＋ Bottoms"))
	require.NoError(t, chooseBottoms.Focus())
	require.NoError(t, page.Keyboard().Press("Enter"))
	jeans := builderPickerItem(page, "Bottoms", jeansName)
	require.NoError(t, expect.Locator(jeans).ToBeVisible())
	require.NoError(t, expect.Locator(jeans).ToHaveAttribute("aria-pressed", "false"))
	require.NoError(t, expect.Locator(builderPickerItem(page, "Bottoms", teeName)).ToHaveCount(0))

	require.NoError(t, jeans.Focus())
	require.NoError(t, page.Keyboard().Press("Enter"))
	require.NoError(t, expect.Locator(builderSlot(page, "Bottoms")).ToContainText(jeansName))

	tee := builderPickerItem(page, "Tops", teeName)
	require.NoError(t, expect.Locator(tee).ToBeVisible())
	require.NoError(t, tee.Focus())
	require.NoError(t, page.Keyboard().Press("Space"))
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(2))

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: fmt.Sprintf("Remove %s", jeansName)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(1))
	require.NoError(t, expect.Locator(builderSlot(page, "Bottoms").GetByText("＋ Bottoms")).ToBeVisible())
	openBuilderSlot(t, page, "Bottoms")
	require.NoError(t, expect.Locator(jeans).ToHaveAttribute("aria-pressed", "false"))
	openBuilderSlot(t, page, "Tops")
	require.NoError(t, expect.Locator(tee).ToHaveAttribute("aria-pressed", "true"))

	require.NoError(t, page.GetByLabel("Name", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill(outfitName))
	submitNewOutfit(t, page)

	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/outfits/*", webappURL)))
	require.NoError(t, expect.Locator(page.Locator("body")).ToContainText(outfitName))
	require.NoError(t, expect.Locator(page.Locator("body")).ToContainText(teeName))
}

func TestE2EOutfits_BuilderSlots(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfits-builder-slots@example.com"))
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Slot Tee %s", suffix)
	otherTee := fmt.Sprintf("Slot Polo %s", suffix)
	overshirt := fmt.Sprintf("Slot Overshirt %s", suffix)
	jeansName := fmt.Sprintf("Slot Jeans %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	createItemViaAPI(t, page, otherTee, "Tops")
	createItemViaAPI(t, page, overshirt, "Tops")
	createItemViaAPI(t, page, jeansName, "Bottoms")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	waitForAlpine(t, page)
	items := page.Locator("#selected-items-list input[name='item_ids']")

	require.NoError(t, expect.Locator(builderPicker(page, "Tops")).ToBeVisible(), "desktop opens the first empty slot's picker")
	pickBuilderItem(t, page, "Tops", teeName)
	tops := builderSlot(page, "Tops")
	require.NoError(t, expect.Locator(tops).ToContainText(teeName))
	require.NoError(t, expect.Locator(builderPicker(page, "Bottoms")).ToBeVisible(), "picking moves on to the next empty slot")
	require.NoError(t, expect.Locator(builderPickerItem(page, "Bottoms", teeName)).ToHaveCount(0))

	pickBuilderItem(t, page, "Bottoms", jeansName)
	require.NoError(t, expect.Locator(builderSlot(page, "Bottoms")).ToContainText(jeansName))
	require.NoError(t, expect.Locator(items).ToHaveCount(2))

	require.NoError(t, tops.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Change %s", teeName)}).Click())
	require.NoError(t, expect.Locator(builderPickerItem(page, "Tops", teeName)).ToHaveAttribute("aria-pressed", "true"))
	require.NoError(t, builderPickerItem(page, "Tops", otherTee).Click())
	require.NoError(t, expect.Locator(tops).ToContainText(otherTee))
	require.NoError(t, expect.Locator(tops).Not().ToContainText(teeName))
	require.NoError(t, expect.Locator(items).ToHaveCount(2))

	require.NoError(t, tops.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Add a layer to top"}).Click())
	require.NoError(t, expect.Locator(builderPicker(page, "Tops")).ToContainText("Layer another top"))
	require.NoError(t, builderPickerItem(page, "Tops", overshirt).Click())
	require.NoError(t, expect.Locator(items).ToHaveCount(3))
	require.NoError(t, expect.Locator(tops.GetByText("+1")).ToBeVisible())
	require.NoError(t, expect.Locator(tops.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Change %s and %s", otherTee, overshirt)})).ToBeVisible())

	require.NoError(t, tops.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Remove %s", otherTee)}).Click())
	require.NoError(t, expect.Locator(tops).ToContainText(overshirt))
	require.NoError(t, expect.Locator(tops.GetByText("+1")).ToBeHidden())
	require.NoError(t, expect.Locator(items).ToHaveCount(2))
}

func TestE2EOutfits_OutdoorAccessories(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, uniqueEmail("outfits-outdoor@example.com"))
	for _, item := range []struct{ name, category, subtype string }{
		{"Winter coat", "Outerwear", ""},
		{"Trench coat", "Outerwear", ""},
		{"Wool beanie", "Accessories", "Hat"},
		{"Wool scarf", "Accessories", "Scarf"},
		{"Watch", "Accessories", "Watch"},
	} {
		createItemViaAPI(t, page, item.name, item.category)
		gotoAndWait(t, page, webappURL+"/wardrobe")
		href, err := page.Locator("#wardrobe-grid").GetByRole("link", playwright.LocatorGetByRoleOptions{Name: regexp.MustCompile(item.name)}).First().GetAttribute("href")
		require.NoError(t, err)
		gotoAndWait(t, page, webappURL+href+"/edit")
		waitForAlpine(t, page)
		if item.subtype == "" {
			openItemEditGroup(t, page, "Laundry & layering")
			require.NoError(t, page.GetByLabel("Outdoor layer — taken off indoors").Check())
		} else {
			_, err := page.GetByLabel("Accessory type").SelectOption(playwright.SelectOptionValues{Labels: &[]string{item.subtype}})
			require.NoError(t, err)
		}
		require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
		require.NoError(t, page.WaitForURL(webappURL+href))
	}

	createItemViaAPI(t, page, "Navy blazer", "Outerwear")

	gotoAndWait(t, page, webappURL+"/outfits/new")
	waitForAlpine(t, page)
	outdoor := builderSlot(page, "__outdoor")
	outdoorAccessories := builderSlot(page, "__outdoor_accessories")
	require.NoError(t, expect.Locator(outdoor).ToBeHidden(), "empty outdoor slots collapse to chips")
	require.NoError(t, expect.Locator(outdoorAccessories).ToBeHidden())

	openBuilderSlot(t, page, "Outerwear")
	require.NoError(t, builderPickerItem(page, "Outerwear", "Winter coat").Click())
	require.NoError(t, expect.Locator(outdoor).ToContainText("Winter coat"), "outdoor layers land in the outdoor slot")
	require.NoError(t, expect.Locator(builderSlot(page, "Outerwear")).Not().ToContainText("Winter coat"))

	pickBuilderItem(t, page, "Outerwear", "Navy blazer")
	require.NoError(t, expect.Locator(builderSlot(page, "Outerwear")).ToContainText("Navy blazer"))
	require.NoError(t, builderSlot(page, "Outerwear").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Change Navy blazer"}).Click())
	require.NoError(t, builderPickerItem(page, "Outerwear", "Trench coat").Click())
	require.NoError(t, expect.Locator(builderSlot(page, "Outerwear")).Not().ToContainText("Navy blazer"), "changing a slot replaces what was in it")
	require.NoError(t, expect.Locator(outdoor.Locator("button[data-open-slot][aria-label^='Change']")).ToHaveAttribute("aria-label", regexp.MustCompile(`Winter coat`)), "the outdoor slot keeps its coat")
	require.NoError(t, expect.Locator(outdoor.Locator("button[data-open-slot][aria-label^='Change']")).ToHaveAttribute("aria-label", regexp.MustCompile(`Trench coat`)))

	for _, item := range []struct{ slot, name string }{
		{"__outdoor_accessories", "Wool beanie"}, {"Accessories", "Watch"},
	} {
		pickBuilderItem(t, page, item.slot, item.name)
		require.NoError(t, expect.Locator(builderSlot(page, item.slot)).ToContainText(item.name))
	}
	require.NoError(t, outdoorAccessories.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Change Wool beanie"}).Click())
	require.NoError(t, expect.Locator(builderPickerItem(page, "__outdoor_accessories", "Watch")).ToHaveCount(0))
	require.NoError(t, builderPickerItem(page, "__outdoor_accessories", "Wool scarf").Click())
	require.NoError(t, expect.Locator(outdoorAccessories).ToContainText("Wool scarf"))
	require.NoError(t, expect.Locator(outdoorAccessories).Not().ToContainText("Wool beanie"))
	require.NoError(t, expect.Locator(outdoor).Not().ToContainText("Wool scarf"))

	openBuilderSlot(t, page, "__outdoor_accessories")
	require.NoError(t, builderPicker(page, "__outdoor_accessories").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "New from link or photo"}).Click())
	modal := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Add a missing item"})
	require.NoError(t, expect.Locator(modal.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Accessories", Exact: playwright.Bool(true)})).ToHaveAttribute("aria-pressed", "true"))
}

func TestE2EOutfits_EditOutfit(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfits-edit@example.com"))
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Edit Tee %s", suffix)
	jeansName := fmt.Sprintf("Edit Jeans %s", suffix)
	outfitName := fmt.Sprintf("Edit Outfit %s", suffix)
	renamed := fmt.Sprintf("Edited Outfit %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	createItemViaAPI(t, page, jeansName, "Bottoms")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	pickBuilderItem(t, page, "Tops", teeName)
	require.NoError(t, page.GetByLabel("Name", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill(outfitName))
	submitNewOutfit(t, page)
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/outfits/*", webappURL)))

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Edit outfit", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/outfits/*/edit", webappURL)))
	waitForAlpine(t, page)

	require.NoError(t, expect.Locator(builderSlot(page, "Tops")).ToContainText(teeName))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: fmt.Sprintf("Remove %s", teeName)}).Click())
	pickBuilderItem(t, page, "Bottoms", jeansName)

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
	t.Parallel()
	page := setupTestWithLogin(t, uniqueEmail("outfits-rate-smocker@example.com"))
	setupSmockerMocks(t, "docker/smocker/outfit_rating_success.yaml")
	createItemViaAPI(t, page, "Rating Blue Shirt", "Tops")
	createItemViaAPI(t, page, "Rating Dark Chinos", "Bottoms")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))

	pickBuilderItem(t, page, "Tops", "Rating Blue Shirt")
	require.NoError(t, expect.Locator(builderSlot(page, "Tops")).ToContainText("Rating Blue Shirt"))
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(1))

	rateButton := page.Locator("button:has-text('Get an AI rating')")
	require.NoError(t, expect.Locator(rateButton).ToBeVisible())
	require.NoError(t, rateButton.Click())

	panel := page.Locator("#outfit-rating-panel")
	pending := panel.Locator(`[aria-busy="true"]`)
	require.NoError(t, expect.Locator(pending).ToContainText("Rating…"))
	require.NoError(t, expect.Locator(panel.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Cancel", Exact: playwright.Bool(true)})).ToBeEnabled())
	draftURL := page.URL()
	gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))
	dock := page.Locator("#item-upload-queue-panel")
	require.NoError(t, expect.Locator(dock).ToContainText("Rating…"))
	openLink := dock.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Open outfit"})
	_, err := openLink.Evaluate("el => { el.dataset.beforePoll = '1' }", nil)
	require.NoError(t, err)
	_, err = page.Evaluate(`() => new Promise((resolve) => {
		document.body.addEventListener('htmx:afterSettle', (e) => {
			if (e.target.id === 'item-upload-queue-panel') resolve();
		});
	})`)
	require.NoError(t, err)
	marker, err := openLink.GetAttribute("data-before-poll")
	require.NoError(t, err)
	require.Equal(t, "1", marker, "the dock poll replaced the link a click may be landing on")
	require.NoError(t, openLink.Click())
	require.NoError(t, expect.Page(page).ToHaveURL(draftURL))

	waitForText(t, page, "#rating-result", "Smocker says this is a balanced outfit.")
	result := page.Locator("#rating-result")
	require.NoError(t, expect.Locator(result).ToContainText("AI rating: 8/10"))
	require.NoError(t, expect.Locator(result).ToContainText("Based on item details only."))
	require.NoError(t, expect.Locator(result.Locator("#rating-review")).ToBeVisible())
	expandRatingSection(t, result, "Strengths (2)")
	require.NoError(t, expect.Locator(result.Locator("#rating-strengths")).ToContainText("Strong color harmony"))
	expandRatingSection(t, result, "Improvements (1)")
	require.NoError(t, expect.Locator(result.Locator("#rating-improvements")).ToContainText("Add a textured accessory"))
	require.NoError(t, expect.Locator(dock).ToContainText("Rating ready"))
	rerateButton := panel.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Re-rate"})
	require.NoError(t, expect.Locator(rerateButton).ToBeEnabled())

	pickBuilderItem(t, page, "Bottoms", "Rating Dark Chinos")
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(2))
	require.NoError(t, expect.Locator(page.GetByText("Rated before your latest changes.")).ToBeVisible())
	setupSmockerMocks(t, "docker/smocker/outfit_rating_error.yaml")
	require.NoError(t, rerateButton.Click())
	waitForText(t, page, "#outfit-rating-panel", "AI couldn't rate this outfit right now.")
	waitForText(t, page, "#rating-result", "Strong color harmony")
	require.NoError(t, expect.Locator(page.GetByText("Rated before your latest changes.")).ToBeVisible())
}

func TestE2EOutfits_RateOutfitSmockerError(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, uniqueEmail("outfits-rate-error@example.com"))
	setupSmockerMocks(t, "docker/smocker/outfit_rating_error.yaml")
	createItemViaAPI(t, page, "Rating Error Shirt", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))

	pickBuilderItem(t, page, "Tops", "Rating Error Shirt")
	require.NoError(t, expect.Locator(builderSlot(page, "Tops")).ToContainText("Rating Error Shirt"))
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list input[name='item_ids']")).ToHaveCount(1))

	rateButton := page.Locator("button:has-text('Get an AI rating')")
	require.NoError(t, expect.Locator(rateButton).ToBeVisible())
	require.NoError(t, rateButton.Click())

	waitForText(t, page, "#outfit-rating-panel", "AI couldn't rate this outfit right now.")
	retry := page.Locator("#outfit-rating-panel").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Try again", Exact: playwright.Bool(true)})
	require.NoError(t, expect.Locator(retry).ToBeEnabled())
}

func setupSmockerMocks(t *testing.T, path string) {
	t.Helper()

	body, err := os.ReadFile(testdataPath("..", path))
	require.NoError(t, err)
	registerSmockerMocks(t, string(body))
}

func registerSmockerMocks(t *testing.T, yaml string) {
	t.Helper()

	url := fmt.Sprintf("%s/mocks", smockerAdminURL())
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

	page := setupTestWithLogin(t, uniqueEmail("outfits-name-prefill@example.com"))
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Prefill Tee %s", suffix)
	jeansName := fmt.Sprintf("Prefill Jeans %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	createItemViaAPI(t, page, jeansName, "Bottoms")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	waitForAlpine(t, page)

	pickBuilderItem(t, page, "Bottoms", jeansName)
	pickBuilderItem(t, page, "Tops", teeName)

	name := page.GetByLabel("Name", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})
	want := fmt.Sprintf("%s + %s", teeName, jeansName)
	require.NoError(t, expect.Locator(name).ToHaveValue(want))

	require.NoError(t, name.Fill(""))
	submitNewOutfit(t, page)
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/outfits/*", webappURL)))
	require.NoError(t, expect.Locator(page.Locator("h1")).ToHaveText(want))
}

func TestE2EOutfits_SavedOrderFollowsRows(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfits-reorder@example.com"))
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Order Tee %s", suffix)
	jeansName := fmt.Sprintf("Order Jeans %s", suffix)
	shoesName := fmt.Sprintf("Order Shoes %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	createItemViaAPI(t, page, jeansName, "Bottoms")
	createItemViaAPI(t, page, shoesName, "Shoes")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	pickBuilderItem(t, page, "Shoes", shoesName)
	pickBuilderItem(t, page, "Bottoms", jeansName)
	pickBuilderItem(t, page, "Tops", teeName)

	require.NoError(t, page.GetByLabel("Name", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill("Order "+suffix))
	submitNewOutfit(t, page)
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))

	list, err := page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Items", Exact: playwright.Bool(true)}).Locator("xpath=..").InnerText()
	require.NoError(t, err)
	tee, jeans, shoes := strings.Index(list, teeName), strings.Index(list, jeansName), strings.Index(list, shoesName)
	require.True(t, tee >= 0 && tee < jeans && jeans < shoes, "saved order should follow the rows (Tops, Bottoms, Shoes), got %q", list)
}
