package e2e

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EOutfitBuilderReuse(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		autosave  bool
		duplicate bool
	}{
		{name: "create reuses"},
		{name: "create a copy", duplicate: true},
		{name: "publish reuses", autosave: true},
		{name: "publish a copy", autosave: true, duplicate: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			page := setupTestWithLogin(t, uniqueEmail("outfit-reuse@example.com"))
			const shirt = "Oxford Shirt"
			createItemViaAPI(t, page, shirt, "Tops")
			itemID := strings.TrimPrefix(itemHref(t, page, shirt), "/items/")
			createOutfitViaUI(t, page, "Original Oxford", shirt)
			openOutfit(t, page, "Original Oxford")
			originalURL := page.URL()

			gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new?items=%s", webappURL, itemID))
			waitForAlpine(t, page)
			notice := page.Locator("#builder-reuse-notice")
			require.NoError(t, expect.Locator(notice).ToContainText("Original Oxford"))
			require.NoError(t, expect.Locator(notice.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Open it"})).ToHaveAttribute("href", strings.TrimPrefix(originalURL, webappURL)))

			if tc.autosave {
				remove := builderSlot(page, "Tops").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove Oxford Shirt"})
				require.NoError(t, remove.Click())
				require.NoError(t, expect.Locator(notice).ToBeHidden())
				_, err := page.ExpectResponse(isDraftSaveWith(itemID), func() error {
					pickBuilderItem(t, page, "Tops", shirt)
					return nil
				})
				require.NoError(t, err)
				require.NoError(t, expect.Locator(notice).ToBeVisible())
				require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/outfits/[0-9a-f-]+/edit$`)))
				if !tc.duplicate {
					_, err := page.Reload()
					require.NoError(t, err)
					waitForAlpine(t, page)
					require.NoError(t, expect.Locator(notice).ToBeVisible())
				}
			}

			if !tc.duplicate {
				submitNewOutfit(t, page)
				require.NoError(t, page.WaitForURL(originalURL))
				require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("opened it instead of making a copy"))
				return
			}

			require.NoError(t, page.Locator("#outfit-name").Fill("My Oxford Copy"))
			openBuilderDetails(t, page)
			require.NoError(t, page.Locator("#outfit-description").Fill("A lighter weekday look"))
			tags := page.Locator("#outfit-tags")
			require.NoError(t, tags.Fill("weekday"))
			require.NoError(t, tags.Press("Enter"))
			require.NoError(t, notice.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save as a new outfit anyway"}).Click())
			require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))
			require.NotEqual(t, originalURL, page.URL())
			require.NoError(t, expect.Locator(page.Locator("h1")).ToContainText("My Oxford Copy"))
			require.NoError(t, expect.Locator(page.Locator("body")).ToContainText("A lighter weekday look"))
			require.NoError(t, expect.Locator(page.Locator("body")).ToContainText("weekday"))
		})
	}
}

func TestE2EOutfitBuilderReuseWarnsOnEdit(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("outfit-reuse-edit@example.com"))
	createItemViaAPI(t, page, "Oxford Shirt", "Tops")
	createItemViaAPI(t, page, "Merino Sweater", "Tops")
	createOutfitViaUI(t, page, "Original Oxford", "Oxford Shirt")
	createOutfitViaUI(t, page, "Edited Look", "Merino Sweater")
	openOutfit(t, page, "Edited Look")
	editedURL := page.URL()

	gotoAndWait(t, page, fmt.Sprintf("%s/edit", editedURL))
	waitForAlpine(t, page)
	notice := page.Locator("#builder-reuse-notice")
	require.NoError(t, expect.Locator(notice).ToBeHidden())
	remove := builderSlot(page, "Tops").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove Merino Sweater"})
	require.NoError(t, remove.Click())
	pickBuilderItem(t, page, "Tops", "Oxford Shirt")
	require.NoError(t, expect.Locator(notice).ToContainText("Original Oxford"))
	require.NoError(t, expect.Locator(notice.GetByRole("button")).ToHaveCount(0))

	submitNewOutfit(t, page)
	require.NoError(t, page.WaitForURL(editedURL))
	require.NoError(t, expect.Locator(page.Locator("body")).ToContainText("Oxford Shirt"))
	require.NoError(t, expect.Locator(page.Locator("h1")).ToContainText("Edited Look"))
}

func isDraftSaveWith(itemID string) func(playwright.Response) bool {
	draft := regexp.MustCompile(`/outfits/(drafts|[0-9a-f-]+/draft)$`)
	return func(resp playwright.Response) bool {
		if !draft.MatchString(resp.URL()) {
			return false
		}
		body, err := resp.Request().PostData()
		return err == nil && strings.Contains(body, itemID)
	}
}
