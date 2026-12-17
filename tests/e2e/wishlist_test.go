package e2e

import (
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EWishlist(t *testing.T) {
	quoteReady := make(chan struct{})
	releaseQuote := sync.OnceFunc(func() { close(quoteReady) })
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/items/2-olive-jacket":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, `<html><head><title>Olive twill jacket</title><meta property="og:image" content="/jacket.png"></head></html>`)
			return
		case "/jacket.png":
			w.Header().Set("Content-Type", "image/png")
			_ = png.Encode(w, image.NewGray(image.Rect(0, 0, 40, 30)))
			return
		case "/items/1-cotton-jacket", "/items/3-work-jacket":
			w.WriteHeader(http.StatusForbidden)
			return
		}
		select {
		case <-quoteReady:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<html><head><script type="application/ld+json">{"@type":"Product","name":"Brown suede loafers","offers":{"@type":"Offer","price":"75.00","priceCurrency":"GBP"}}</script></head></html>`)
	}))
	t.Cleanup(shop.Close)
	t.Cleanup(releaseQuote)

	email := fmt.Sprintf("wishlist-%s@example.com", uuid.Must(uuid.NewV4()))
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	gotoAndWait(t, page, fmt.Sprintf("%s/wishlist", webappURL))

	add := page.Locator(`form[action="/wishlist"]`)
	empty := page.GetByText("Save a style or product you’d like to add to your wardrobe.")
	require.NoError(t, expect.Locator(empty).ToBeVisible())
	for _, item := range []struct{ kind, name, notes, link, candidates string }{
		{kind: "style", name: "Olive chore jacket", notes: "Boxy fit, cotton twill, size M.", candidates: fmt.Sprintf("%s/items/2-olive-jacket\n%s/items/1-cotton-jacket", shop.URL, shop.URL)},
		{kind: "style", name: "Cream cable-knit jumper", notes: "Wool, not too chunky."},
		{kind: "product", name: "Brown suede loafers", notes: "Try on with thicker socks.", link: shop.URL},
	} {
		require.NoError(t, page.GetByText("+ Add a want", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)}).Click())
		_, err := add.Locator(`select[name="kind"]`).SelectOption(playwright.SelectOptionValues{Values: &[]string{item.kind}})
		require.NoError(t, err)
		require.NoError(t, add.Locator(`input[name="name"]`).Fill(item.name))
		require.NoError(t, add.Locator(`textarea[name="notes"]`).Fill(item.notes))
		if item.link != "" {
			require.NoError(t, add.Locator(`input[name="url"]`).Fill(item.link))
		}
		if item.candidates != "" {
			require.NoError(t, add.Locator(`textarea[name="urls"]`).Fill(item.candidates))
		}
		require.NoError(t, add.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save to Wishlist"}).Click())
		require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: item.name, Exact: playwright.Bool(true)})).ToBeVisible())
	}

	require.NoError(t, page.GetByText("+ Add a want", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	_, err := add.Locator(`select[name="category"]`).SelectOption(playwright.SelectOptionValues{Values: &[]string{"Shoes"}})
	require.NoError(t, err)
	_, err = add.Locator(`select[name="size_system"]`).SelectOption(playwright.SelectOptionValues{Values: &[]string{"uk"}})
	require.NoError(t, err)
	require.NoError(t, add.Locator(`input[name="size_value"]`).Fill("9"))
	require.NoError(t, add.Locator(`input[name="name"]`).Fill("Chelsea boots"))
	require.NoError(t, add.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save to Wishlist"}).Click())
	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Chelsea boots", Exact: playwright.Bool(true)})).ToBeVisible())
	require.NoError(t, page.GetByText("+ Add a want", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	require.NoError(t, add.Locator(`input[name="name"]`).Fill("Second name-only want"))
	require.NoError(t, add.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save to Wishlist"}).Click())
	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Second name-only want", Exact: playwright.Bool(true)})).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator(`#wishlist-errors [role="alert"]`)).ToHaveCount(0))

	style := page.Locator(`article`, playwright.PageLocatorOptions{HasText: "Olive chore jacket"})
	require.NoError(t, expect.Locator(empty).ToBeHidden())
	require.NoError(t, expect.Locator(style.GetByText("Olive twill jacket")).ToBeVisible())
	require.NoError(t, expect.Locator(style.Locator(`img[src$="/image"]`)).ToBeVisible())
	require.NoError(t, expect.Locator(style.GetByText("cotton jacket")).ToBeVisible())
	layout, err := style.BoundingBox()
	require.NoError(t, err)
	require.NotNil(t, layout)
	require.Greater(t, layout.Width, 1100.0)
	require.NoError(t, style.GetByText("Add candidates", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	require.NoError(t, style.GetByLabel("Candidate links").Fill(fmt.Sprintf("%s/items/3-work-jacket\n%s/items/1-cotton-jacket", shop.URL, shop.URL)))
	require.NoError(t, style.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save candidates"}).Click())
	require.NoError(t, expect.Locator(style.GetByText("work jacket")).ToBeVisible())
	require.NoError(t, expect.Locator(style.GetByText("cotton jacket")).ToHaveCount(1))
	sibling := page.Locator(`article`, playwright.PageLocatorOptions{HasText: "Cream cable-knit jumper"})
	before, err := sibling.BoundingBox()
	require.NoError(t, err)
	require.NotNil(t, before)
	require.NoError(t, style.GetByText("Edit", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	after, err := sibling.BoundingBox()
	require.NoError(t, err)
	require.NotNil(t, after)
	require.InDelta(t, before.Height, after.Height, 1, "opening a form must not stretch neighboring cards")
	require.NoError(t, style.GetByLabel("Notes (optional)").Fill("Boxy fit, cotton twill, size M. Try on first."))
	require.NoError(t, style.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save changes"}).Click())
	require.NoError(t, expect.Locator(style.Locator("p", playwright.LocatorLocatorOptions{HasText: "Try on first."})).ToBeVisible())

	product := page.Locator(`article`, playwright.PageLocatorOptions{HasText: "Brown suede loafers"})
	checkPrice := product.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Check price"})
	require.NoError(t, checkPrice.Click())
	require.NoError(t, expect.Locator(checkPrice).ToBeDisabled())
	require.NoError(t, sibling.GetByText("Edit", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	require.NoError(t, sibling.GetByLabel("Notes (optional)").Fill("Unsaved draft"))
	require.NoError(t, style.GetByText("Edit", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	require.NoError(t, style.GetByLabel("Notes (optional)").Fill("Size M or L."))
	require.NoError(t, style.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save changes"}).Click())
	require.NoError(t, expect.Locator(style.Locator("p", playwright.LocatorLocatorOptions{HasText: "Size M or L."})).ToBeVisible())
	releaseQuote()
	require.NoError(t, expect.Locator(product.GetByText("75.00 GBP", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(false)})).ToBeVisible())
	require.NoError(t, expect.Locator(sibling.GetByLabel("Notes (optional)")).ToHaveValue("Unsaved draft"))
	cacheable, err := page.Locator("#wishlist-content").GetAttribute("hx-history")
	require.NoError(t, err)
	require.Equal(t, "false", cacheable)

	require.NoError(t, page.SetViewportSize(390, 844))
	fits, err := page.Evaluate(`() => document.documentElement.scrollWidth <= innerWidth`)
	require.NoError(t, err)
	require.Equal(t, true, fits)
	workJacket := style.Locator("li", playwright.LocatorLocatorOptions{HasText: "work jacket"})
	require.NoError(t, workJacket.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove link"}).Click())
	require.NoError(t, expect.Locator(workJacket).ToHaveCount(0))
	page.OnDialog(func(dialog playwright.Dialog) { _ = dialog.Accept() })
	require.NoError(t, product.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(product).ToHaveCount(0))
	remove := page.Locator(`#wishlist-styles article`).GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove", Exact: playwright.Bool(true)})
	count, err := remove.Count()
	require.NoError(t, err)
	for i := count; i > 0; i-- {
		require.NoError(t, remove.First().Click())
		require.NoError(t, expect.Locator(remove).ToHaveCount(i-1))
	}
	require.NoError(t, expect.Locator(empty).ToBeVisible())
}

func TestE2EWishlistFitLine(t *testing.T) {
	page := setupTestWithLogin(t, fmt.Sprintf("wishlist-fit-%s@example.com", uuid.Must(uuid.NewV4())))
	require.NoError(t, page.SetViewportSize(1440, 900))
	createItemViaAPI(t, page, "Navy merino crewneck", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/wishlist", webappURL))

	add := page.Locator(`form[action="/wishlist"]`)
	require.NoError(t, page.GetByText("+ Add a want", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	_, err := add.Locator(`select[name="kind"]`).SelectOption(playwright.SelectOptionValues{Values: &[]string{"style"}})
	require.NoError(t, err)
	require.NoError(t, add.Locator(`input[name="name"]`).Fill("Camel overcoat"))
	require.NoError(t, add.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save to Wishlist"}).Click())
	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Camel overcoat", Exact: playwright.Bool(true)})).ToBeVisible())

	registerSmockerMocks(t, `
- request:
    method: POST
    path: /v1/chat/completions
    body:
      matcher: ShouldContainSubstring
      value: Given this wishlist item
  response:
    status: 200
    headers:
      Content-Type: application/json
    body: >
      {"id":"chatcmpl-fit","object":"chat.completion","model":"test-text","choices":[{"index":0,"message":{"role":"assistant","content":"{\"line\":\"Fills a gap: a warm neutral layer\"}"},"finish_reason":"stop"}]}
`)

	card := page.Locator(`article`, playwright.PageLocatorOptions{HasText: "Camel overcoat"})
	require.NoError(t, card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "✨ How does this fit?"}).Click())
	require.NoError(t, expect.Locator(card.GetByText("Fills a gap: a warm neutral layer")).ToBeVisible(playwright.LocatorAssertionsToBeVisibleOptions{Timeout: playwright.Float(20000)}))
}

func TestE2EWishlistBoughtItPrefill(t *testing.T) {
	page := setupTestWithLogin(t, fmt.Sprintf("wishlist-bought-%s@example.com", uuid.Must(uuid.NewV4())))
	require.NoError(t, page.SetViewportSize(1440, 900))
	gotoAndWait(t, page, fmt.Sprintf("%s/wishlist", webappURL))

	add := page.Locator(`form[action="/wishlist"]`)
	require.NoError(t, page.GetByText("+ Add a want", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	_, err := add.Locator(`select[name="kind"]`).SelectOption(playwright.SelectOptionValues{Values: &[]string{"style"}})
	require.NoError(t, err)
	require.NoError(t, add.Locator(`input[name="name"]`).Fill("Wool scarf"))
	require.NoError(t, add.Locator(`input[name="brand"]`).Fill("Johnstons of Elgin"))
	_, err = add.Locator(`select[name="category"]`).SelectOption(playwright.SelectOptionValues{Values: &[]string{"Accessories"}})
	require.NoError(t, err)
	require.NoError(t, add.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save to Wishlist"}).Click())

	card := page.Locator(`article`, playwright.PageLocatorOptions{HasText: "Wool scarf"})
	require.NoError(t, expect.Locator(card.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Bought it →"})).ToBeVisible())
	require.NoError(t, card.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Bought it →"}).Click())
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/items/new\?want=[0-9a-f-]+`)))
	require.NoError(t, expect.Locator(page.GetByLabel("Name")).ToHaveValue("Wool scarf"))
	require.NoError(t, expect.Locator(page.GetByLabel("Brand (optional)")).ToHaveValue("Johnstons of Elgin"))
}
