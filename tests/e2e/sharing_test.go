package e2e

import (
	"bytes"
	"fmt"
	"image/png"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ESharing_CreateAndRevokeLink(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("sharing-links@example.com"))
	page.On("dialog", func(d playwright.Dialog) { _ = d.Accept() })
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	itemName, outfitName := "Link Shirt "+suffix, "Link Outfit "+suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)

	gotoAndWait(t, page, fmt.Sprintf("%s/sharing", webappURL))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.GetByText("Share an outfit or a collection from its page.")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("button:has-text('Create link')")).ToHaveCount(0))

	shareURL := createOutfitShareLink(t, page, outfitName)
	require.Regexp(t, `/s/[A-Za-z0-9_-]{43}$`, shareURL)

	gotoAndWait(t, page, fmt.Sprintf("%s/sharing", webappURL))
	row := page.Locator(fmt.Sprintf("#share-links li:has-text('%s')", outfitName))
	require.NoError(t, expect.Locator(row).ToBeVisible())
	require.NoError(t, expect.Locator(row).ToContainText("Expires"))
	require.NoError(t, expect.Locator(row.GetByRole("textbox", playwright.LocatorGetByRoleOptions{Name: "Share link"})).ToHaveValue(shareURL))

	require.NoError(t, row.Locator("button:has-text('Revoke')").Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Link revoked"))
	require.NoError(t, expect.Locator(row).ToHaveCount(0))
}

func TestE2ESharing_OutfitLinkIsReadOnly(t *testing.T) {
	t.Parallel()

	owner := setupTestWithLogin(t, uniqueEmail("sharing-owner@example.com"))
	owner.On("dialog", func(d playwright.Dialog) { _ = d.Accept() })
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	itemName, outfitName := "Shared Shirt "+suffix, "Shared Weekend "+suffix
	createItemViaAPI(t, owner, itemName, "Tops")
	createOutfitViaUI(t, owner, outfitName, itemName)
	shareURL := createOutfitShareLink(t, owner, outfitName)

	viewer := newAnonymousPage(t)
	gotoAndWait(t, viewer, shareURL)
	require.NoError(t, expect.Page(viewer).ToHaveURL(regexp.MustCompile(`/s/[^/]+/outfits/[0-9a-f-]+$`)))
	main := viewer.Locator("main")
	require.NoError(t, expect.Locator(viewer.Locator("body")).ToContainText("read-only"))
	require.NoError(t, expect.Locator(main.Locator("h1")).ToHaveText(outfitName))
	require.NoError(t, expect.Locator(main).ToContainText(itemName))
	require.NoError(t, expect.Locator(main.Locator("a")).ToHaveCount(0))
	require.NoError(t, expect.Locator(viewer.Locator("button:has-text('Delete')")).ToHaveCount(0))

	token := strings.TrimPrefix(regexp.MustCompile(`/s/[^/]+`).FindString(shareURL), "/s/")
	for _, path := range []string{"/wardrobe", "/outfits", "/items/" + suffix} {
		resp, err := viewer.Goto(fmt.Sprintf("%s/s/%s%s", webappURL, token, path))
		require.NoError(t, err)
		require.Equal(t, 404, resp.Status(), path)
		require.NoError(t, expect.Locator(viewer.Locator("h1")).ToHaveText("This link isn't available"))
	}

	gotoAndWait(t, owner, fmt.Sprintf("%s/sharing", webappURL))
	require.NoError(t, owner.Locator("#share-links li button:has-text('Revoke')").First().Click())
	require.NoError(t, expect.Locator(owner.Locator("#toast-container")).ToContainText("Link revoked"))

	resp, err := viewer.Goto(shareURL)
	require.NoError(t, err)
	require.Equal(t, 404, resp.Status())
	require.NoError(t, expect.Locator(viewer.Locator("h1")).ToHaveText("This link isn't available"))
}

func TestE2ESharing_OutfitLinkUnfurlsWithCardImageUntilRevoked(t *testing.T) {
	t.Parallel()

	owner := setupTestWithLogin(t, uniqueEmail("sharing-og@example.com"))
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	itemName, outfitName := fmt.Sprintf("OG Shirt %s", suffix), fmt.Sprintf("OG Friday %s", suffix)
	createItemViaAPI(t, owner, itemName, "Tops")
	createOutfitViaUI(t, owner, outfitName, itemName)
	shareURL := createOutfitShareLink(t, owner, outfitName)

	viewer := newAnonymousPage(t)
	gotoAndWait(t, viewer, shareURL)
	content, err := viewer.Locator(`meta[property="og:image"]`).GetAttribute("content")
	require.NoError(t, err)
	imageURL, err := url.Parse(content)
	require.NoError(t, err)
	require.True(t, imageURL.IsAbs(), "og:image must be absolute: %s", content)
	require.Regexp(t, `^/s/[A-Za-z0-9_-]+/og\.png$`, imageURL.Path)

	resp, err := viewer.Request().Get(fmt.Sprintf("%s%s?%s", webappURL, imageURL.Path, imageURL.RawQuery))
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())
	require.Equal(t, "image/png", resp.Headers()["content-type"])
	require.Equal(t, "public, max-age=86400", resp.Headers()["cache-control"])
	require.NotEmpty(t, resp.Headers()["etag"])
	body, err := resp.Body()
	require.NoError(t, err)
	cfg, err := png.DecodeConfig(bytes.NewReader(body))
	require.NoError(t, err)
	require.Equal(t, [2]int{1200, 630}, [2]int{cfg.Width, cfg.Height})

	owner.On("dialog", func(d playwright.Dialog) { _ = d.Accept() })
	gotoAndWait(t, owner, fmt.Sprintf("%s/sharing", webappURL))
	require.NoError(t, owner.Locator("#share-links li button:has-text('Revoke')").First().Click())
	require.NoError(t, expect.Locator(owner.Locator("#toast-container")).ToContainText("Link revoked"))

	resp, err = viewer.Request().Get(fmt.Sprintf("%s%s?%s", webappURL, imageURL.Path, imageURL.RawQuery))
	require.NoError(t, err)
	require.Equal(t, 404, resp.Status())
}

func TestE2ESharing_OutfitPageListsLinks(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, fmt.Sprintf("sharing-page-%d@example.com", time.Now().UnixNano()))
	page.On("dialog", func(d playwright.Dialog) { _ = d.Accept() })
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	itemName, outfitName := "Page Link Shirt "+suffix, "Page Link Outfit "+suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)

	openOutfit(t, page, outfitName)
	section := page.GetByRole("region", playwright.PageGetByRoleOptions{Name: "Shared links"})
	require.NoError(t, expect.Locator(section).ToBeHidden())
	shareButton := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Share", Exact: playwright.Bool(true)})
	dialog := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Share this outfit"})
	hint := dialog.GetByText("Your links are listed at the bottom of this page.")
	require.NoError(t, shareButton.Click())
	require.NoError(t, expect.Locator(hint).ToBeHidden())
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Close"}).Click())
	_, err := page.Evaluate(`() => {
		window.noReload = true
		Object.defineProperty(navigator.clipboard, "writeText", { value: (text) => { window.copiedText = text; return Promise.resolve() } })
	}`)
	require.NoError(t, err)

	shareURL := createShareLinkOnOutfitPage(t, page)
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Share link created"))
	require.NoError(t, expect.Locator(section).ToBeVisible())
	rows := section.Locator("li")
	require.NoError(t, expect.Locator(rows).ToHaveCount(1))
	require.NoError(t, expect.Locator(rows.First()).ToContainText("Expires"))
	clipboard, err := page.Evaluate(`() => window.copiedText`)
	require.NoError(t, err)
	require.Equal(t, shareURL, clipboard)

	require.NoError(t, shareButton.Click())
	require.NoError(t, expect.Locator(hint).ToBeVisible())
	require.NoError(t, expect.Locator(dialog.GetByRole("textbox", playwright.LocatorGetByRoleOptions{Name: "Share link"})).ToHaveCount(0))
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Close"}).Click())

	require.NoError(t, rows.First().GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Revoke"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Link revoked"))
	require.NoError(t, expect.Locator(rows).ToHaveCount(0))
	require.NoError(t, expect.Locator(section).ToBeHidden())
	noReload, err := page.Evaluate(`() => window.noReload === true`)
	require.NoError(t, err)
	require.Equal(t, true, noReload)

	createShareLinkOnOutfitPage(t, page)
	_, err = page.Reload()
	require.NoError(t, err)
	require.NoError(t, expect.Locator(section).ToBeVisible())
	require.NoError(t, expect.Locator(rows).ToHaveCount(1))
}

func TestE2ESharing_SharedOutfitShowsItemColour(t *testing.T) {
	t.Parallel()

	owner := setupTestWithLogin(t, fmt.Sprintf("sharing-colour-%d@example.com", time.Now().UnixNano()))
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	itemName, outfitName := "Colour Jumper "+suffix, "Colour Outfit "+suffix
	createItemWithBrandViaAPI(t, owner, itemSeed{Name: itemName, Category: "Tops", Color: "Burgundy cable knit"})
	createOutfitViaUI(t, owner, outfitName, itemName)
	shareURL := createOutfitShareLink(t, owner, outfitName)

	viewer := newAnonymousPage(t)
	gotoAndWait(t, viewer, shareURL)
	lay := viewer.GetByRole("region", playwright.PageGetByRoleOptions{Name: "Outfit flat lay"})
	item := lay.Locator(fmt.Sprintf("button:has-text('%s')", itemName))
	require.NoError(t, expect.Locator(item).ToContainText("Burgundy cable knit"))
	require.NoError(t, expect.Locator(item.Locator(".bg-swatch-burgundy")).ToBeVisible())

	require.NoError(t, item.Click())
	detail := viewer.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: itemName})
	require.NoError(t, expect.Locator(detail).ToContainText("Burgundy cable knit"))
	require.NoError(t, expect.Locator(detail.Locator(".bg-swatch-burgundy")).ToBeVisible())
}

func TestE2ESharing_SharedOutfitPhotoFullSizeOnClick(t *testing.T) {
	t.Parallel()

	owner := setupTestWithLogin(t, fmt.Sprintf("sharing-photo-%d@example.com", time.Now().UnixNano()))
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	itemName, outfitName := "Photo Shirt "+suffix, "Photo Outfit "+suffix
	createItemViaAPI(t, owner, itemName, "Tops")
	createOutfitViaUI(t, owner, outfitName, itemName)
	openOutfit(t, owner, outfitName)
	require.NoError(t, owner.Locator("#outfit-photos input[type='file'][name='image']").SetInputFiles([]playwright.InputFile{
		{Name: "me.png", MimeType: "image/png", Buffer: largeNoisyPNG(1200, 1500)},
	}))
	ownerPhoto := owner.Locator(fmt.Sprintf("#outfit-photos img[alt='%s']", outfitName))
	require.NoError(t, expect.Locator(ownerPhoto).ToHaveAttribute("src", regexp.MustCompile(`\?w=480$`)))
	thumb, err := ownerPhoto.GetAttribute("src")
	require.NoError(t, err)
	original := strings.TrimSuffix(thumb, "?w=480")
	shareURL := createShareLinkOnOutfitPage(t, owner)

	viewer := newAnonymousPage(t)
	fullSizeRequested := trackRequestSuffix(viewer, original)
	gotoAndWait(t, viewer, shareURL)
	photo := viewer.GetByRole("button", playwright.PageGetByRoleOptions{Name: "View full size photo"})
	require.NoError(t, expect.Locator(photo.Locator("img")).ToHaveAttribute("src", thumb))
	require.NoError(t, viewer.WaitForLoadState(playwright.PageWaitForLoadStateOptions{State: playwright.LoadStateNetworkidle}))
	require.False(t, fullSizeRequested(), "full-size photo must not load before the click")

	require.NoError(t, photo.Click())
	lightbox := viewer.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Outfit photo"})
	require.NoError(t, expect.Locator(lightbox.Locator("img")).ToHaveAttribute("src", original))
	require.Eventually(t, fullSizeRequested, 5*time.Second, 50*time.Millisecond)

	require.NoError(t, viewer.Keyboard().Press("Escape"))
	require.NoError(t, expect.Locator(lightbox).ToBeHidden())
}

func TestE2ESharing_SharedItemGalleryFullSizeOnClick(t *testing.T) {
	t.Parallel()

	owner := setupTestWithLogin(t, fmt.Sprintf("sharing-gallery-%d@example.com", time.Now().UnixNano()))
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	itemName, outfitName := "Gallery Coat "+suffix, "Gallery Outfit "+suffix
	createItemViaAPI(t, owner, itemName, "Outerwear")
	gotoAndWait(t, owner, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := owner.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, owner, fmt.Sprintf("%s%s/edit", webappURL, href))
	waitForAlpine(t, owner)
	require.NoError(t, owner.Locator("#item-photo ~ form input[type='file'][name='image']:not([capture])").SetInputFiles([]playwright.InputFile{
		{Name: "coat.png", MimeType: "image/png", Buffer: largeNoisyPNG(1200, 1500)},
	}))
	editImg := owner.Locator("#item-photo img").First()
	require.NoError(t, expect.Locator(editImg).ToHaveAttribute("src", regexp.MustCompile(`^/images/items/[^?]+$`)))
	original, err := editImg.GetAttribute("src")
	require.NoError(t, err)
	createOutfitViaUI(t, owner, outfitName, itemName)
	shareURL := createOutfitShareLink(t, owner, outfitName)

	viewer := newAnonymousPage(t)
	fullSizeRequested := trackRequestSuffix(viewer, original)
	gotoAndWait(t, viewer, shareURL)
	lay := viewer.GetByRole("region", playwright.PageGetByRoleOptions{Name: "Outfit flat lay"})
	require.NoError(t, lay.Locator(fmt.Sprintf("button:has-text('%s')", itemName)).Click())
	detail := viewer.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: itemName})
	zoom := detail.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "View full size item photo"})
	require.NoError(t, expect.Locator(zoom.Locator("img")).ToHaveAttribute("src", original+"?w=480"))
	require.NoError(t, viewer.WaitForLoadState(playwright.PageWaitForLoadStateOptions{State: playwright.LoadStateNetworkidle}))
	require.False(t, fullSizeRequested(), "full-size item photo must not load before the click")

	require.NoError(t, zoom.Click())
	lightbox := viewer.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Item photo"})
	require.NoError(t, expect.Locator(lightbox.Locator("img")).ToHaveAttribute("src", original))
	require.Eventually(t, fullSizeRequested, 5*time.Second, 50*time.Millisecond)

	require.NoError(t, viewer.Keyboard().Press("Escape"))
	require.NoError(t, expect.Locator(lightbox).ToBeHidden())
	require.NoError(t, expect.Locator(detail).ToBeVisible())
	require.NoError(t, viewer.Keyboard().Press("Escape"))
	require.NoError(t, expect.Locator(detail).ToBeHidden())
}

func TestE2ESharing_ReceiptCodes(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("sharing-receipt@example.com"))
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	itemName, outfitName := "Receipt Shirt "+suffix, "Receipt Outfit "+suffix
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)

	openOutfit(t, page, outfitName)
	outfitID := regexp.MustCompile(`[0-9a-f]{8}$`).FindString(page.URL())
	code := fmt.Sprintf("OUT-%s", strings.ToUpper(outfitID))
	barcode := playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Barcode %s", code)}
	qr := playwright.LocatorGetByRoleOptions{Name: "QR code to the shared outfit"}
	tab := page.GetByRole("tab", playwright.PageGetByRoleOptions{Name: "Receipt"})
	receipt := page.Locator("#outfit-receipt")
	require.NoError(t, tab.Click())
	require.NoError(t, expect.Locator(receipt.GetByRole("img", barcode)).ToBeVisible())
	require.NoError(t, expect.Locator(receipt).ToContainText(code))
	require.NoError(t, expect.Locator(receipt.GetByRole("img", qr)).ToHaveCount(0))

	shareURL := createShareLinkOnOutfitPage(t, page)
	_, err := page.Reload()
	require.NoError(t, err)
	waitForAlpine(t, page)
	require.NoError(t, tab.Click())
	require.NoError(t, expect.Locator(receipt.GetByRole("img", qr)).ToBeVisible())
	require.NoError(t, expect.Locator(receipt).ToContainText("scan me"))

	viewer := newAnonymousPage(t)
	gotoAndWait(t, viewer, shareURL)
	public := viewer.Locator("#shared-receipt")
	require.NoError(t, expect.Locator(public).ToContainText("GO THREADS"))
	require.NoError(t, expect.Locator(public).ToContainText(itemName))
	require.NoError(t, expect.Locator(public).ToContainText("Tops"))
	require.NoError(t, expect.Locator(public).Not().ToContainText("COST PER WEAR"))
	require.NoError(t, expect.Locator(public.GetByRole("img", barcode)).ToBeVisible())
	require.NoError(t, expect.Locator(public.GetByRole("img", qr)).ToBeVisible())
}

func newAnonymousPage(t *testing.T) playwright.Page {
	t.Helper()

	ctx, err := browser.NewContext(playwright.BrowserNewContextOptions{
		IgnoreHttpsErrors: playwright.Bool(true),
		ColorScheme:       playwright.ColorSchemeLight,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = ctx.Close() })
	trackAlpineInit(t, ctx)

	page, err := ctx.NewPage()
	require.NoError(t, err)
	page.SetDefaultTimeout(30000)
	return page
}

func createOutfitViaUI(t *testing.T, page playwright.Page, name, itemName string) {
	t.Helper()

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	itemID := strings.TrimPrefix(href, "/items/")

	result, err := page.Evaluate(fmt.Sprintf(`async () => {
		const resp = await fetch('%s/outfits', {
			method: 'POST',
			body: new URLSearchParams({ name: %q, item_ids: %q })
		});
		return resp.status;
	}`, webappURL, name, itemID))
	require.NoError(t, err)
	require.InDelta(t, 200, result, 0)
}

func openOutfit(t *testing.T, page playwright.Page, name string) {
	t.Helper()

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))
	require.NoError(t, page.Locator(fmt.Sprintf("a[href^='/outfits/']:has-text('%s')", name)).First().Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))
	waitForAlpine(t, page)
}

func createOutfitShareLink(t *testing.T, page playwright.Page, outfitName string) string {
	t.Helper()

	openOutfit(t, page, outfitName)
	return createShareLinkOnOutfitPage(t, page)
}

func createShareLinkOnOutfitPage(t *testing.T, page playwright.Page) string {
	t.Helper()

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Share", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "30 days"}).Click())
	dialog := page.GetByRole("dialog", playwright.PageGetByRoleOptions{Name: "Share this outfit"})
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Create link", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(dialog).ToBeHidden())
	link := page.Locator("#share-links li").First().GetByRole("textbox", playwright.LocatorGetByRoleOptions{Name: "Share link"})
	require.NoError(t, expect.Locator(link).ToHaveValue(regexp.MustCompile(`/s/`)))
	url, err := link.InputValue()
	require.NoError(t, err)
	return url
}

func trackRequestSuffix(page playwright.Page, suffix string) func() bool {
	var mu sync.Mutex
	var requested []string
	page.On("request", func(r playwright.Request) {
		mu.Lock()
		defer mu.Unlock()
		requested = append(requested, r.URL())
	})
	return func() bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.ContainsFunc(requested, func(u string) bool { return strings.HasSuffix(u, suffix) })
	}
}
