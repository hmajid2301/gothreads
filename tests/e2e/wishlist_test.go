package e2e

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sync"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EWishlist(t *testing.T) {
	t.Parallel()
	quoteReady := make(chan struct{})
	releaseQuote := sync.OnceFunc(func() { close(quoteReady) })
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/items/2-olive-jacket":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, `<html><head><title>Olive twill jacket</title><meta property="og:image" content="/jacket.png"></head></html>`)
		case "/jacket.png":
			w.Header().Set("Content-Type", "image/png")
			_ = png.Encode(w, image.NewGray(image.Rect(0, 0, 40, 30)))
		case "/items/1-cotton-jacket", "/items/3-work-jacket":
			w.WriteHeader(http.StatusForbidden)
		default:
			select {
			case <-quoteReady:
			case <-r.Context().Done():
				return
			}
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, `<html><head><script type="application/ld+json">{"@type":"Product","name":"Brown suede loafers","offers":{"@type":"Offer","price":"75.00","priceCurrency":"GBP"}}</script></head></html>`)
		}
	}))
	t.Cleanup(shop.Close)
	t.Cleanup(releaseQuote)

	page := setupTestWithLogin(t, fmt.Sprintf("wishlist-%s@example.com", uuid.Must(uuid.NewV4())))
	require.NoError(t, page.SetViewportSize(1440, 900))
	gotoAndWait(t, page, fmt.Sprintf("%s/wishlist", webappURL))
	empty := page.GetByText("Save a style or product you’d like to add to your wardrobe.")
	require.NoError(t, expect.Locator(empty).ToBeVisible())

	add := openWishlistAdd(t, page)
	require.NoError(t, add.GetByLabel("Name", playwright.LocatorGetByLabelOptions{Exact: playwright.Bool(true)}).Fill("Olive chore jacket"))
	require.NoError(t, add.GetByLabel("Shop links").Fill(fmt.Sprintf("%s/items/2-olive-jacket\n%s/items/1-cotton-jacket", shop.URL, shop.URL)))
	photo := wishlistPhotoFixture(t)
	require.NoError(t, add.GetByLabel("Reference photo (optional)").SetInputFiles(photo))
	saveWishlistForm(t, add)

	detail := page.Locator("article")
	require.NoError(t, expect.Locator(detail.GetByText("Olive twill jacket")).ToBeVisible())
	require.NoError(t, expect.Locator(detail.Locator(`img[src$="/image"]`)).ToBeVisible())
	require.NoError(t, expect.Locator(detail.GetByText("cotton jacket")).ToBeVisible())
	require.NoError(t, expect.Locator(detail.GetByAltText("reference photo 1")).ToBeVisible())
	require.NoError(t, expect.Locator(detail.GetByText("How does this fit?")).ToHaveCount(0))
	detailURL := page.URL()

	for _, listing := range []struct{ title, brand string }{{"Olive twill jacket", "Carhartt"}, {"cotton jacket", "Uniqlo"}} {
		row := shopRow(detail, listing.title)
		openShopOptions(t, row)
		require.NoError(t, row.GetByLabel("Listing brand").Fill(listing.brand))
		require.NoError(t, row.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save brand"}).Click())
		require.NoError(t, expect.Locator(row.GetByRole("link")).ToContainText(listing.brand+" · "))
	}

	candidate := shopRow(detail, "Olive twill jacket")
	listingThumb := candidate.Locator(`img[src*="/links/"][src*="/photos/"]`).First()
	openShopOptions(t, candidate)
	require.NoError(t, candidate.GetByLabel("Listing photo").SetInputFiles(photo))
	require.NoError(t, expect.Locator(listingThumb).ToBeVisible())
	openShopOptions(t, candidate)
	require.NoError(t, expect.Locator(candidate.GetByAltText("listing photo 1")).ToBeVisible())
	_, err := page.ExpectResponse("**/links/*/refresh", func() error {
		return candidate.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Refresh preview"}).Click()
	})
	require.NoError(t, err)
	require.NoError(t, expect.Locator(listingThumb).ToBeVisible())
	require.NoError(t, expect.Locator(candidate.GetByRole("link")).ToContainText("Carhartt · "))

	for _, link := range []string{"items/3-work-jacket", "items/1-cotton-jacket"} {
		addShopLink(t, detail, fmt.Sprintf("%s/%s", shop.URL, link))
	}
	require.NoError(t, expect.Locator(detail.GetByText("work jacket")).ToBeVisible())
	require.NoError(t, expect.Locator(detail.GetByText("cotton jacket")).ToHaveCount(1))

	require.NoError(t, detail.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Edit"}).Click())
	require.NoError(t, detail.GetByLabel("Notes (optional)").Fill("Boxy fit, cotton twill, size M. Try on first."))
	require.NoError(t, detail.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save changes"}).Click())
	require.NoError(t, expect.Locator(detail.GetByRole("paragraph").Filter(playwright.LocatorFilterOptions{HasText: "Boxy fit, cotton twill, size M. Try on first."})).ToBeVisible())

	page.OnDialog(func(dialog playwright.Dialog) { _ = dialog.Accept() })
	require.NoError(t, detail.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove reference photo 1"}).Click())
	require.NoError(t, expect.Locator(detail.GetByAltText("reference photo 1")).ToHaveCount(0))
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Back to Wishlist"}).Click())
	row := page.GetByRole("link", playwright.PageGetByRoleOptions{Name: regexp.MustCompile("Olive chore jacket")})
	require.NoError(t, expect.Locator(row.Locator(`img[src*="/links/"][src*="/photos/"]`)).ToBeVisible())
	require.NoError(t, expect.Locator(page.GetByText("Try on first.")).ToHaveCount(0))
	require.NoError(t, expect.Locator(empty).ToBeHidden())

	require.NoError(t, row.Press("Enter"))
	require.NoError(t, expect.Page(page).ToHaveURL(detailURL))
	_, err = page.GoBack()
	require.NoError(t, err)
	require.NoError(t, expect.Locator(row).ToBeVisible())

	add = openWishlistAdd(t, page)
	_, err = add.GetByLabel("Save as").SelectOption(playwright.SelectOptionValues{Values: &[]string{"product"}})
	require.NoError(t, err)
	require.NoError(t, add.Locator(`input[name="name"]`).Fill("Brown suede loafers"))
	require.NoError(t, add.GetByLabel("Shop links").Fill(shop.URL))
	saveWishlistForm(t, add)
	openShopOptions(t, detail.Locator(`section[aria-label="Where to buy"] > ul > li`))
	checkPrice := detail.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Check price"})
	require.NoError(t, checkPrice.Click())
	require.NoError(t, expect.Locator(checkPrice).ToBeDisabled())
	releaseQuote()
	require.NoError(t, expect.Locator(detail.GetByText("£75", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible())

	require.NoError(t, page.SetViewportSize(390, 844))
	fits, err := page.Evaluate(`() => document.documentElement.scrollWidth <= innerWidth`)
	require.NoError(t, err)
	require.Equal(t, true, fits)

	require.NoError(t, detail.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "More actions"}).Click())
	require.NoError(t, detail.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(row).ToBeVisible())
	require.NoError(t, expect.Locator(page.GetByText("Brown suede loafers")).ToHaveCount(0))
}

func TestE2EWishlistBoughtItPrefill(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, fmt.Sprintf("wishlist-bought-%s@example.com", uuid.Must(uuid.NewV4())))
	gotoAndWait(t, page, fmt.Sprintf("%s/wishlist", webappURL))
	add := openWishlistAdd(t, page)
	require.NoError(t, add.Locator(`input[name="name"]`).Fill("Wool scarf"))
	require.NoError(t, add.GetByText("Add notes, category or size").Click())
	require.NoError(t, add.GetByLabel("Brand (optional)").Fill("Johnstons of Elgin"))
	_, err := add.GetByLabel("Category (optional)").SelectOption(playwright.SelectOptionValues{Values: &[]string{"Accessories"}})
	require.NoError(t, err)
	saveWishlistForm(t, add)

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Bought it →"}).Click())
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/items/new\?want=[0-9a-f-]+`)))
	require.NoError(t, expect.Locator(page.GetByLabel("Name")).ToHaveValue("Wool scarf"))
	require.NoError(t, expect.Locator(page.GetByLabel("Brand (optional)")).ToHaveValue("Johnstons of Elgin"))
}

func TestE2EWishlistAVIFNamedJPG(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile("testdata/avif-named.jpg")
	require.NoError(t, err)
	page := setupTestWithLogin(t, uniqueEmail("wishlist-avif@example.com"))
	gotoAndWait(t, page, fmt.Sprintf("%s/wishlist", webappURL))

	add := openWishlistAdd(t, page)
	require.NoError(t, add.GetByLabel("Name", playwright.LocatorGetByLabelOptions{Exact: playwright.Bool(true)}).Fill("Olive chinos"))
	require.NoError(t, add.GetByLabel("Reference photo (optional)").SetInputFiles(playwright.InputFile{Name: "chinos.jpg", MimeType: "image/jpeg", Buffer: data}))
	saveWishlistForm(t, add)

	photo := page.Locator("article").GetByAltText("reference photo 1")
	require.NoError(t, expect.Locator(photo).ToBeVisible())
	loaded, err := photo.Evaluate(`img => img.decode().then(() => img.naturalWidth > 0)`, nil)
	require.NoError(t, err)
	require.Equal(t, true, loaded)
}

func TestE2EWishlistNoJavaScript(t *testing.T) {
	t.Parallel()
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<html><head><script type="application/ld+json">{"@type":"Product","name":"Selvedge denim jacket","offers":{"@type":"Offer","price":"120.00","priceCurrency":"GBP"}}</script></head></html>`)
	}))
	t.Cleanup(shop.Close)
	loggedIn := setupTestWithLogin(t, fmt.Sprintf("wishlist-plain-%s@example.com", uuid.Must(uuid.NewV4())))
	state, err := loggedIn.Context().StorageState()
	require.NoError(t, err)
	ctx, err := browser.NewContext(playwright.BrowserNewContextOptions{JavaScriptEnabled: playwright.Bool(false)})
	require.NoError(t, err)
	t.Cleanup(func() { _ = ctx.Close() })
	require.NoError(t, ctx.AddCookies(state.ToOptionalStorageState().Cookies))
	page, err := ctx.NewPage()
	require.NoError(t, err)

	_, err = page.Goto(fmt.Sprintf("%s/wishlist/new", webappURL))
	require.NoError(t, err)
	add := page.Locator(`form[action="/wishlist"]`)
	require.NoError(t, add.Locator(`input[name="name"]`).Fill("Indigo denim jacket"))
	require.NoError(t, add.GetByLabel("Reference photo (optional)").SetInputFiles(wishlistPhotoFixture(t)))
	saveWishlistForm(t, add)

	detail := page.Locator("article")
	photo := detail.GetByAltText("reference photo 1")
	require.NoError(t, expect.Locator(photo).ToBeVisible())
	require.NoError(t, detail.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove reference photo 1"}).Click())
	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Remove this photo?"})).ToBeVisible())
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Keep photo"}).Click())
	require.NoError(t, expect.Locator(photo).ToBeVisible())

	require.NoError(t, detail.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove reference photo 1"}).Click())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Remove photo"}).Click())
	require.NoError(t, expect.Locator(photo).ToHaveCount(0))

	require.NoError(t, detail.GetByLabel("Reference image file").SetInputFiles(wishlistPhotoFixture(t)))
	require.NoError(t, detail.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Upload photo"}).Click())
	require.NoError(t, expect.Locator(photo).ToBeVisible())

	addShopLink(t, detail, fmt.Sprintf("%s/jacket", shop.URL))
	more := shopRow(detail, "Selvedge denim jacket")
	require.NoError(t, more.GetByLabel("Listing brand").Fill("Levi's"))
	require.NoError(t, more.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save brand"}).Click())
	more = shopRow(detail, "Selvedge denim jacket")
	require.NoError(t, expect.Locator(more.GetByLabel("Listing brand")).ToHaveValue("Levi's"))

	require.NoError(t, more.GetByLabel("Listing image file").SetInputFiles(wishlistPhotoFixture(t)))
	require.NoError(t, more.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Upload photo"}).Click())
	require.NoError(t, expect.Locator(detail.GetByAltText("listing photo 1")).ToBeVisible())

	require.NoError(t, shopRow(detail, "Selvedge denim jacket").GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove link"}).Click())
	require.NoError(t, expect.Locator(shopRow(detail, "Selvedge denim jacket")).ToHaveCount(0))

	require.NoError(t, detail.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove want"}).Click())
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/wishlist$`)))
	require.NoError(t, expect.Locator(page.GetByText("Indigo denim jacket")).ToHaveCount(0))
}

func TestE2EWishlistWantPage(t *testing.T) {
	t.Parallel()
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<html><head><script type="application/ld+json">{"@type":"Product","name":"Linen-blend overshirt","offers":{"@type":"Offer","price":"39.90","priceCurrency":"GBP"}}</script></head></html>`)
	}))
	t.Cleanup(shop.Close)
	page := setupTestWithLogin(t, uniqueEmail("wishlist-want@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 900))
	gotoAndWait(t, page, fmt.Sprintf("%s/wishlist", webappURL))
	add := openWishlistAdd(t, page)
	require.NoError(t, add.Locator(`input[name="name"]`).Fill("Olive overshirt"))
	saveWishlistForm(t, add)
	detail := page.Locator("article")
	waitForAlpine(t, page)

	require.NoError(t, detail.GetByLabel("Photo or paste").SetInputFiles(wishlistPhotoFixture(t)))
	require.NoError(t, expect.Locator(detail.GetByAltText("reference photo 1")).ToBeVisible())

	photo := wishlistPhotoFixture(t)
	_, err := page.WaitForFunction(`() => !document.querySelector('.htmx-request, .htmx-swapping, .htmx-settling, .htmx-added') && document.querySelector('section[aria-label="Reference photos"] form[x-data]')?._x_dataStack`, nil)
	require.NoError(t, err)
	// Firefox's ClipboardEvent constructor drops files from clipboardData.
	_, err = page.Evaluate(`bytes => {
		const data = new DataTransfer();
		data.items.add(new File([new Uint8Array(bytes)], 'pasted.png', { type: 'image/png' }));
		const paste = new Event('paste', { bubbles: true, cancelable: true });
		Object.defineProperty(paste, 'clipboardData', { value: data });
		window.dispatchEvent(paste);
	}`, photo.Buffer)
	require.NoError(t, err)
	require.NoError(t, expect.Locator(detail.GetByAltText("reference photo 2")).ToBeVisible())

	addShopLink(t, detail, fmt.Sprintf("%s/overshirt", shop.URL))
	row := shopRow(detail, "Linen-blend overshirt")
	require.NoError(t, expect.Locator(row).ToContainText("£39.90"))
	require.NoError(t, expect.Locator(row).ToContainText("checked today"))
	require.NoError(t, expect.Locator(page.Locator("summary")).ToHaveCount(0))

	require.NoError(t, page.SetViewportSize(390, 844))
	fits, err := page.Evaluate(`() => document.documentElement.scrollWidth <= innerWidth`)
	require.NoError(t, err)
	require.Equal(t, true, fits)

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Bought it →"}).Click())
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/items/new\?want=[0-9a-f-]+`)))
	require.NoError(t, expect.Locator(page.GetByLabel("Name")).ToHaveValue("Olive overshirt"))
}

func shopRow(detail playwright.Locator, title string) playwright.Locator {
	return detail.Locator(`section[aria-label="Where to buy"] > ul > li`, playwright.LocatorLocatorOptions{HasText: title})
}

func openShopOptions(t *testing.T, row playwright.Locator) {
	t.Helper()
	require.NoError(t, row.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: regexp.MustCompile(`^Options for`)}).Click())
}

func addShopLink(t *testing.T, detail playwright.Locator, link string) {
	t.Helper()
	require.NoError(t, detail.GetByLabel("Add a shop link").Fill(link))
	require.NoError(t, detail.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Add link"}).Click())
	require.NoError(t, expect.Locator(detail.GetByLabel("Add a shop link")).ToHaveValue(""))
}

func openWishlistAdd(t *testing.T, page playwright.Page) playwright.Locator {
	t.Helper()
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "+ Add to wishlist"}).Press("Enter"))
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/wishlist/new$`)))
	return page.Locator(`form[action="/wishlist"]`)
}

func saveWishlistForm(t *testing.T, add playwright.Locator) {
	t.Helper()
	require.NoError(t, add.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save to Wishlist"}).Click())
}

func wishlistPhotoFixture(t *testing.T) playwright.InputFile {
	t.Helper()
	var imageBytes bytes.Buffer
	require.NoError(t, png.Encode(&imageBytes, image.NewGray(image.Rect(0, 0, 48, 36))))
	return playwright.InputFile{Name: "jacket.png", MimeType: "image/png", Buffer: imageBytes.Bytes()}
}
