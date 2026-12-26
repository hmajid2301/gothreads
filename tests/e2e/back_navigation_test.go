package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/seed"
)

func TestE2EOutfitEditBackShowsOnePage(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("back-outfit@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfit(t, email, "market")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))
	href, err := page.Locator("a[data-nav-card]", playwright.PageLocatorOptions{HasText: "Saturday Market Run"}).GetAttribute("href")
	require.NoError(t, err)

	gotoAndWait(t, page, fmt.Sprintf("%s%s", webappURL, href))
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Edit outfit", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/outfits/*/edit", webappURL)))
	waitForAlpine(t, page)

	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Editing outfit", Exact: playwright.Bool(false)})).ToBeVisible())

	_, err = page.GoBack()
	require.NoError(t, err)
	waitForAlpine(t, page)

	// Back restores exactly the outfit page: no builder, no leftover modal backdrop.
	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Saturday Market Run"})).ToBeVisible())
	require.NoError(t, expect.Locator(page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save Changes"})).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.GetByRole("alertdialog")).ToHaveCount(0))
	assertNoVisibleBackdrop(t, page)

	_, err = page.GoForward()
	require.NoError(t, err)
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save Changes"})).ToBeVisible())
}

func TestE2EItemEditBackShowsOnePage(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("back-item@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfit(t, email, "market")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Rust Bomber Jacket')").First().GetAttribute("href")
	require.NoError(t, err)

	gotoAndWait(t, page, fmt.Sprintf("%s%s", webappURL, href))
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Edit", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/items/*/edit", webappURL)))
	waitForAlpine(t, page)

	_, err = page.GoBack()
	require.NoError(t, err)
	waitForAlpine(t, page)

	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Rust Bomber Jacket"})).ToBeVisible())
	assertNoVisibleBackdrop(t, page)
}

func TestE2EBackAfterBoostedNavIsNotDimmed(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("back-dim@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfit(t, email, "market")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Rust Bomber Jacket')").First().Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/items/*", webappURL)))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Rust Bomber Jacket"})).ToBeVisible())

	_, err := page.GoBack()
	require.NoError(t, err)
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/wardrobe", webappURL)))
	waitForAlpine(t, page)

	assertNoVisibleBackdrop(t, page)
}

func TestE2ENavBackKeepsOneActiveItem(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		width  int
		height int
		scheme *playwright.ColorScheme
	}{
		{name: "desktop light", width: 1440, height: 900, scheme: playwright.ColorSchemeLight},
		{name: "desktop dark", width: 1440, height: 900, scheme: playwright.ColorSchemeDark},
		{name: "mobile light", width: 390, height: 844, scheme: playwright.ColorSchemeLight},
		{name: "mobile dark", width: 390, height: 844, scheme: playwright.ColorSchemeDark},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			page := setupTestWithLogin(t, uniqueEmail("nav-back@example.com"))
			require.NoError(t, page.SetViewportSize(tt.width, tt.height))
			require.NoError(t, page.EmulateMedia(playwright.PageEmulateMediaOptions{ColorScheme: tt.scheme}))
			gotoAndWait(t, page, webappURL)

			nav := page.Locator("header nav:visible, nav[aria-label='Main']:visible").First()
			require.NoError(t, nav.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Wardrobe", Exact: playwright.Bool(true)}).Click())
			require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/wardrobe", webappURL)))
			waitForAlpine(t, page)
			assertOnlyActive(t, page, activeGroup{Group: nav, Items: "a", State: "aria-current", Probe: "bg-secondary text-ink"}, "Wardrobe")

			_, err := page.GoBack()
			require.NoError(t, err)
			require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/", webappURL)))
			waitForAlpine(t, page)
			assertOnlyActive(t, page, activeGroup{Group: nav, Items: "a", State: "aria-current", Probe: "bg-secondary text-ink"}, "Home")

			_, err = page.GoForward()
			require.NoError(t, err)
			require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/wardrobe", webappURL)))
			waitForAlpine(t, page)
			assertOnlyActive(t, page, activeGroup{Group: nav, Items: "a", State: "aria-current", Probe: "bg-secondary text-ink"}, "Wardrobe")
		})
	}
}

func TestE2EInsightsTogglesSurviveBack(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		path  string
		width int
		group string
		probe string
	}{
		{name: "inbox chips", path: "/insights", width: 1440, group: "#insights-inbox [role=group][aria-label=Show]", probe: "bg-info text-ink shadow-sm"},
		{name: "cost per wear sort", path: "/insights/stats", width: 1440, group: "#cost-per-wear", probe: "bg-secondary text-ink"},
		{name: "closet ghosts", path: "/insights/stats?range=30d", width: 1440, group: "#closet-ghosts", probe: "bg-accent text-ink"},
		{name: "season favourites", path: "/insights/stats", width: 390, group: "#season-favourites", probe: "bg-secondary text-ink"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			email := uniqueEmail("insights-back@example.com")
			page := setupTestWithLogin(t, email)
			user := resolveUser(t, email)
			require.NoError(t, seed.Load(t.Context(), seedPool, seedS3, user.ID))
			require.NoError(t, seed.LoadInbox(t.Context(), seed.LoadInboxInput{Pool: seedPool, Photos: seedS3, UserID: user.ID}))
			require.NoError(t, page.SetViewportSize(tt.width, 900))
			gotoAndWait(t, page, fmt.Sprintf("%s%s", webappURL, tt.path))
			assertToggleSurvivesBack(t, page, activeGroup{Group: page.Locator(tt.group), Items: "button[aria-pressed]", State: "aria-pressed", Probe: tt.probe})
		})
	}
}

func TestE2EItemGalleryThumbSurvivesBack(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("gallery-back@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfit(t, email, "market")
	user := resolveUser(t, email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	_, err := seedPool.Exec(ctx, `INSERT INTO item_photos (user_id, item_id, image_url) SELECT user_id, id, image_url FROM items WHERE user_id = $1 AND name = 'Rust Bomber Jacket'`, user.ID)
	require.NoError(t, err)
	require.NoError(t, page.SetViewportSize(1440, 900))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator("#wardrobe-grid a[href*='/items/']:has-text('Rust Bomber Jacket')").First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, fmt.Sprintf("%s%s", webappURL, href))

	thumbs := page.GetByRole("list", playwright.PageGetByRoleOptions{Name: "Item photos"})
	assertToggleSurvivesBack(t, page, activeGroup{Group: thumbs, Items: "button[aria-pressed]", State: "aria-pressed", Probe: "border-2 border-primary"})
}

func TestE2EHomeSwapModeEndsOnBack(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("home-swap-back@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfitWithItems(t, email, "Boxing Day", "white-tee", "dark-jeans")
	require.NoError(t, page.SetViewportSize(1440, 900))

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))
	outfitHref, err := page.Locator("a[href^='/outfits/']:has-text('Boxing Day')").First().GetAttribute("href")
	require.NoError(t, err)
	resp, err := page.Request().Put(fmt.Sprintf("%s/calendar/days/%s", webappURL, time.Now().UTC().Format(time.DateOnly)), playwright.APIRequestContextPutOptions{
		Data: map[string]string{"outfit_id": strings.TrimPrefix(outfitHref, "/outfits/")},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())

	gotoAndWait(t, page, fmt.Sprintf("%s/", webappURL))
	card := page.Locator("#today-card")
	swapping := activeGroup{Group: card, Items: "button", State: "aria-pressed", Probe: "ring-3 ring-primary"}
	require.NoError(t, card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "↻ Swap a piece"}).Click())
	require.NoError(t, expect.Locator(card.GetByText("Tap a piece to swap it for today.")).ToBeVisible())

	require.NoError(t, page.Locator("header nav").GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Wardrobe", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/wardrobe", webappURL)))
	_, err = page.GoBack()
	require.NoError(t, err)
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/", webappURL)))
	waitForAlpine(t, page)

	require.NoError(t, expect.Locator(card.GetByText("Tap a piece to swap it for today.")).ToBeHidden())
	assertOnlyActive(t, page, swapping, "")
}

func assertNoVisibleBackdrop(t *testing.T, page playwright.Page) {
	t.Helper()
	require.NoError(t, expect.Locator(page.Locator("#main")).ToHaveCSS("opacity", "1"), "page content is dimmed")
	require.NoError(t, expect.Locator(page.GetByRole("progressbar", playwright.PageGetByRoleOptions{Name: "Page loading"})).ToBeHidden())
	for _, sel := range []string{".bg-ink\\/40:visible", ".bg-black\\/50:visible", ".bg-ink\\/50:visible", ".backdrop-blur-sm:visible"} {
		require.NoError(t, expect.Locator(page.Locator(sel)).ToHaveCount(0), "visible backdrop %s", sel)
	}
}

func assertToggleSurvivesBack(t *testing.T, page playwright.Page, g activeGroup) {
	t.Helper()
	buttons := g.Group.Locator(g.Items)
	initial := toggleLabel(t, g.Group.Locator(g.Items+"[aria-pressed=true]"))
	other := buttons.And(page.Locator("[aria-pressed=false]")).First()
	otherLabel := toggleLabel(t, other)

	require.NoError(t, other.Click())
	assertOnlyActive(t, page, g, otherLabel)

	from := page.URL()
	require.NoError(t, page.Locator("header nav:visible, nav[aria-label='Main']:visible").First().GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Home", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/", webappURL)))
	_, err := page.GoBack()
	require.NoError(t, err)
	require.NoError(t, page.WaitForURL(from))
	waitForAlpine(t, page)
	assertOnlyActive(t, page, g, initial)

	require.NoError(t, g.Group.Locator(g.Items).Filter(playwright.LocatorFilterOptions{HasText: otherLabel}).Or(g.Group.Locator(fmt.Sprintf("%s[aria-label=%q]", g.Items, otherLabel))).First().Click())
	assertOnlyActive(t, page, g, otherLabel)
}

func toggleLabel(t *testing.T, button playwright.Locator) string {
	t.Helper()
	label, err := button.Evaluate(`(b) => (b.getAttribute('aria-label') || b.textContent).trim().replace(/\s+/g, ' ')`, nil)
	require.NoError(t, err)
	return label.(string)
}

type activeGroup struct {
	Group playwright.Locator
	Items string
	State string
	Probe string
}

// An item looks active when it, or a descendant, has the probe classes' fill (background,
// ring layer or border colour). A class list left behind by a restored htmx snapshot shows up as
// a second filled item; the wanted item must also match every other probe property.
func assertOnlyActive(t *testing.T, page playwright.Page, g activeGroup, want string) {
	t.Helper()
	require.NoError(t, page.Mouse().Move(1, 400))

	require.EventuallyWithT(t, func(c *assert.CollectT) {
		got, err := g.Group.Evaluate(`async (group, { items, state, probe }) => {
			await Promise.all(document.getAnimations().map((a) => a.finished.catch(() => {})));
			const plain = document.body.appendChild(document.createElement('span'));
			const el = document.body.appendChild(document.createElement('span'));
			el.className = probe;
			const base = getComputedStyle(plain);
			const wanted = getComputedStyle(el);
			const props = ['backgroundColor', 'boxShadow', 'borderTopColor', 'color'].filter((p) => wanted[p] !== base[p] && (p !== 'borderTopColor' || wanted.borderTopWidth !== '0px'));
			const layers = (value) => value.split(/,(?![^(]*\))/).map((layer) => layer.trim());
			const expected = Object.fromEntries(props.map((p) => [p, layers(wanted[p]).filter((layer) => !layers(base[p]).includes(layer))]));
			plain.remove();
			el.remove();
			const has = (node, p) => expected[p].every((layer) => layers(getComputedStyle(node)[p]).includes(layer));
			return [...group.querySelectorAll(items)].map((item) => {
				const nodes = [item, ...item.querySelectorAll('*')];
				return {
					label: (item.getAttribute('aria-label') || item.textContent).trim().replace(/\s+/g, ' '),
					filled: nodes.some((n) => has(n, props[0])),
					complete: nodes.some((n) => props.every((p) => has(n, p))),
					marked: ['page', 'true'].includes(item.getAttribute(state)),
				};
			});
		}`, map[string]any{"items": g.Items, "state": g.State, "probe": g.Probe})
		require.NoError(c, err)

		var filled, complete, marked []string
		for _, raw := range got.([]any) {
			item := raw.(map[string]any)
			label := item["label"].(string)
			if item["filled"] == true {
				filled = append(filled, label)
			}
			if item["complete"] == true {
				complete = append(complete, label)
			}
			if item["marked"] == true {
				marked = append(marked, label)
			}
		}
		var expected []string
		if want != "" {
			expected = []string{want}
		}
		assert.Equal(c, expected, filled, "items with the active fill")
		assert.Equal(c, expected, complete, "items with the full active style")
		assert.Equal(c, expected, marked, "items with %s", g.State)
	}, 5*time.Second, 200*time.Millisecond)
}
