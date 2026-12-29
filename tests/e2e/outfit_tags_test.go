package e2e

import (
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EOutfits_TagFilter(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfits-tags@example.com"))
	suffix := time.Now().Format("150405.000")
	teeName := fmt.Sprintf("Tag Tee %s", suffix)
	dinner := fmt.Sprintf("Dinner %s", suffix)
	lazy := fmt.Sprintf("Lazy Day %s", suffix)
	createItemViaAPI(t, page, teeName, "Tops")
	lazyTee := fmt.Sprintf("Lazy Tee %s", suffix)
	createItemViaAPI(t, page, lazyTee, "Tops")

	startOutfit(t, page, dinner, teeName)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "+ #date night", Exact: playwright.Bool(true)}).Click())
	tagInput := page.GetByLabel("Tags", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})
	require.NoError(t, tagInput.Fill("Rainy"))
	require.NoError(t, tagInput.Press("Enter"))
	require.NoError(t, expect.Locator(page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Remove tag rainy"})).ToBeVisible())
	submitNewOutfit(t, page)
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))
	body := page.Locator("body")
	require.NoError(t, expect.Locator(body).ToContainText("#date night"))
	require.NoError(t, expect.Locator(body).ToContainText("#rainy"))
	detailURL := page.URL()

	startOutfit(t, page, lazy, lazyTee)
	submitNewOutfit(t, page)
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))
	list := page.Locator("#outfits-list")
	require.NoError(t, expect.Locator(list).ToContainText(dinner))
	require.NoError(t, expect.Locator(list).ToContainText(lazy))

	rail := page.Locator("#outfits-rail")
	dateNight := rail.GetByRole("checkbox", playwright.LocatorGetByRoleOptions{Name: "#date night"})
	require.NoError(t, rail.Locator("label").Filter(playwright.LocatorFilterOptions{HasText: "#date night"}).Click())
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/outfits\?tag=date(\+|%20)night$`)))
	require.NoError(t, expect.Locator(list).ToContainText(dinner))
	require.NoError(t, expect.Locator(list).Not().ToContainText(lazy))
	require.NoError(t, expect.Locator(dateNight).ToBeChecked())
	chip := page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Remove filter: Tag: #date night"})
	require.NoError(t, expect.Locator(chip).ToBeVisible())

	require.NoError(t, chip.Click())
	require.NoError(t, expect.Locator(list).ToContainText(lazy))

	gotoAndWait(t, page, detailURL)
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Edit outfit", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/outfits/*/edit", webappURL)))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Remove tag date night"})).ToBeVisible())
	removeRainy := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Remove tag rainy"})
	require.NoError(t, expect.Locator(removeRainy).ToBeVisible())
	require.NoError(t, removeRainy.Click())
	saveOutfit(t, page, "Save Changes")

	require.NoError(t, expect.Locator(body).ToContainText("#date night"))
	require.NoError(t, expect.Locator(body).Not().ToContainText("#rainy"))
}

func TestE2EOutfits_LookbookSearchAndTagPicker(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfits-lookbook@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 900))
	suffix := time.Now().Format("150405.000")
	shirt := fmt.Sprintf("Lookbook Chambray %s", suffix)
	outfit := fmt.Sprintf("Picnic %s", suffix)
	errand := fmt.Sprintf("Errand %s", suffix)
	createItemViaAPI(t, page, shirt, "Tops")
	errandShirt := fmt.Sprintf("Errand Oxford %s", suffix)
	createItemViaAPI(t, page, errandShirt, "Tops")

	startOutfit(t, page, outfit, shirt)
	tagInput := page.GetByLabel("Tags", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})
	for _, tag := range []string{"lb-a", "lb-b", "lb-c", "lb-d", "lb-e", "lb-f", "lb-g", "lb-h"} {
		require.NoError(t, tagInput.Fill(tag))
		require.NoError(t, tagInput.Press("Enter"))
	}
	submitNewOutfit(t, page)
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))

	startOutfit(t, page, errand, errandShirt)
	require.NoError(t, tagInput.Fill("lb-zed"))
	require.NoError(t, tagInput.Press("Enter"))
	submitNewOutfit(t, page)
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits?tab=all", webappURL))
	waitForAlpine(t, page)
	require.NoError(t, page.GetByRole("searchbox", playwright.PageGetByRoleOptions{Name: "Search outfits"}).Fill("chambray "+suffix))
	pieces := page.GetByRole("region", playwright.PageGetByRoleOptions{Name: "Matching pieces"})
	require.NoError(t, expect.Locator(pieces).ToContainText(shirt))
	require.NoError(t, expect.Locator(page.Locator("#outfits-results")).ToContainText("Has Lookbook Chambray"))
	require.NoError(t, expect.Locator(page.Locator("#outfits-results mark").First()).ToHaveText("Chambray "+suffix))
	require.NoError(t, expect.Locator(page.Locator("#outfit-sort")).ToHaveValue(""))

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits?tab=all", webappURL))
	waitForAlpine(t, page)
	more := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "+ 1 more tag"})
	require.NoError(t, more.Click())
	picker := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Tags"})
	require.NoError(t, picker.GetByRole("searchbox", playwright.LocatorGetByRoleOptions{Name: "Search tags"}).Fill("zed"))
	require.NoError(t, picker.Locator("label").Filter(playwright.LocatorFilterOptions{HasText: "#lb-zed"}).Click())
	require.NoError(t, picker.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Done"}).Click())

	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`tag=lb-zed`)))
	require.NoError(t, expect.Locator(page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Remove filter: Tag: #lb-zed"})).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#outfits-results")).ToContainText(errand))
	require.NoError(t, expect.Locator(page.Locator("#outfits-results")).Not().ToContainText(outfit))
}

func TestE2EOutfits_MobileActiveSegmentStaysVisible(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfits-segment-scroll@example.com"))
	require.NoError(t, page.SetViewportSize(320, 844))
	gotoAndWait(t, page, fmt.Sprintf("%s/outfits?q=chambray", webappURL))
	waitForAlpine(t, page)

	segments := page.Locator("#outfit-segments")
	archived := segments.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Archived"})
	require.NoError(t, archived.Click())
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/outfits\?archived=1&q=chambray$`)))
	require.NoError(t, expect.Locator(segments.Locator(`a[aria-current="page"]`)).ToHaveText("Archived"))
	require.NoError(t, expect.Locator(archived).ToBeInViewport(playwright.LocatorAssertionsToBeInViewportOptions{Ratio: playwright.Float(1)}))
	require.NoError(t, expect.Locator(page.Locator("#outfits-list")).Not().ToHaveClass(regexp.MustCompile(`\bhtmx-settling\b`)))

	require.NoError(t, page.SetViewportSize(320, 260))
	search := page.GetByRole("searchbox", playwright.PageGetByRoleOptions{Name: "Search outfits"})
	require.NoError(t, search.Focus())
	y, err := search.Evaluate(`input => { input.scrollIntoView({block: 'start'}); return window.scrollY; }`, nil)
	require.NoError(t, err)
	require.NoError(t, expect.Locator(segments).Not().ToBeInViewport())

	require.NoError(t, search.Fill("oxford"))
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/outfits\?archived=1&q=oxford$`)))
	require.NoError(t, expect.Locator(archived).ToHaveAttribute("hx-get", "/outfits?archived=1&q=oxford"))
	require.NoError(t, archived.WaitForFunction(`(tab, y) => {
		const nav = tab.parentElement;
		const left = nav.getBoundingClientRect().left + nav.clientLeft;
		const rect = tab.getBoundingClientRect();
		return rect.left >= left && rect.right <= left + nav.clientWidth && Math.abs(window.scrollY - y) <= 1;
	}`, y))
}

func TestE2EOutfits_TagRemoveFocusRing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		theme    string
		wantRing string
	}{
		{theme: "dark", wantRing: "rgb(255, 154, 77)"},
		{theme: "light", wantRing: "rgb(194, 84, 10)"},
	}

	for _, tc := range tests {
		t.Run(tc.theme, func(t *testing.T) {
			t.Parallel()

			page := setupTestWithLogin(t, uniqueEmail(fmt.Sprintf("outfits-tag-focus-%s@example.com", tc.theme)))
			teeName := fmt.Sprintf("Focus Tee %s", time.Now().Format("150405.000"))
			createItemViaAPI(t, page, teeName, "Tops")
			_, err := page.Evaluate(`(theme) => localStorage.setItem("theme", theme)`, tc.theme)
			require.NoError(t, err)

			startOutfit(t, page, "Focus check", teeName)
			tagInput := page.GetByLabel("Tags", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})
			for _, tag := range []string{"rainy", "smart"} {
				require.NoError(t, tagInput.Fill(tag))
				require.NoError(t, tagInput.Press("Enter"))
			}
			require.NoError(t, tagInput.Focus())

			for _, step := range []struct {
				key   string
				label string
			}{
				{key: "Shift+Tab", label: "Remove tag smart"},
				{key: "Shift+Tab", label: "Remove tag rainy"},
				{key: "Tab", label: "Remove tag smart"},
			} {
				require.NoError(t, page.Keyboard().Press(step.key))
				remove := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: step.label})
				require.NoError(t, expect.Locator(remove).ToBeFocused())
				style, err := remove.Evaluate(`el => {
					const s = getComputedStyle(el);
					return [s.outlineStyle, s.outlineOffset, s.outlineColor, getComputedStyle(el.closest('[data-tag-field]')).boxShadow.includes("3px")].join("|");
				}`, nil)
				require.NoError(t, err)
				require.Equal(t, "solid|-2px|rgb(58, 31, 61)|false", style, step.label)
			}

			require.NoError(t, page.Keyboard().Press("Tab"))
			require.NoError(t, expect.Locator(tagInput).ToBeFocused())
			ring, err := page.Locator("[data-tag-field]").Evaluate(`el => getComputedStyle(el).boxShadow`, nil)
			require.NoError(t, err)
			require.Contains(t, ring, fmt.Sprintf("%s 0px 0px 0px 3px", tc.wantRing))
		})
	}
}

func startOutfit(t *testing.T, page playwright.Page, name, itemName string) {
	t.Helper()

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))
	pickBuilderItem(t, page, "Tops", itemName)
	require.NoError(t, page.GetByLabel("Name", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill(name))
	openBuilderDetails(t, page)
}

func saveOutfit(t *testing.T, page playwright.Page, button string) {
	t.Helper()

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: button}).Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))
}
