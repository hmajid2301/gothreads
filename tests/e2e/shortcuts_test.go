package e2e

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EShortcuts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		start string
		run   func(t *testing.T, page playwright.Page)
	}{
		{
			name:  "GoToWardrobe",
			start: "/",
			run: func(t *testing.T, page playwright.Page) {
				typeKeys(t, page, "gw")
				require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/wardrobe", webappURL)))
			},
		},
		{
			name:  "NewOutfit",
			start: "/",
			run: func(t *testing.T, page playwright.Page) {
				typeKeys(t, page, "no")
				require.NoError(t, page.WaitForURL("**/outfits/new"))
			},
		},
		{
			name:  "HelpListsShortcuts",
			start: "/outfits",
			run: func(t *testing.T, page playwright.Page) {
				typeKeys(t, page, "g?")
				help := page.Locator("#shortcut-help")
				require.NoError(t, expect.Locator(help).ToBeVisible())
				require.NoError(t, expect.Locator(help).ToContainText("Go to calendar"))
				pressKeys(t, page, "Escape")
				require.NoError(t, expect.Locator(help).ToBeHidden())
				pressKeys(t, page, "/")
				require.NoError(t, expect.Locator(page.Locator("#global-search")).ToBeVisible())
				pressKeys(t, page, "Escape", "?")
				require.NoError(t, expect.Locator(help).ToBeVisible())
			},
		},
		{
			name:  "ExactMatchOpensItem",
			start: "/",
			run: func(t *testing.T, page playwright.Page) {
				pressKeys(t, page, "Control+k")
				search := page.GetByRole("combobox", playwright.PageGetByRoleOptions{Name: "Search items and outfits"})
				require.NoError(t, expect.Locator(search).ToBeFocused())
				require.NoError(t, search.Fill("rust bomber jacket"))
				require.NoError(t, expect.Locator(page.Locator("#global-search [data-exact]")).ToHaveCount(1))
				pressKeys(t, page, "Escape")
				require.NoError(t, expect.Locator(page.Locator("#global-search")).ToBeHidden())
				pressKeys(t, page, "Control+k")
				require.NoError(t, expect.Locator(search).ToHaveValue("rust bomber jacket"))
				pressKeys(t, page, "Enter")
				require.NoError(t, page.WaitForURL(regexp.MustCompile(`/items/[0-9a-f-]+$`)))
				require.NoError(t, expect.Locator(page.Locator("h1")).ToContainText("Rust Bomber Jacket"))
			},
		},
		{
			name:  "ResultNavigationLogsNoErrors",
			start: "/",
			run: func(t *testing.T, page playwright.Page) {
				pageErrors := collectPageErrors(page)
				require.NoError(t, expect.Locator(page.Locator(".htmx-request")).ToHaveCount(0))

				pressKeys(t, page, "/")
				require.NoError(t, page.Keyboard().Type("rust bomber jacket"))
				require.NoError(t, expect.Locator(page.Locator("#global-search [data-exact]")).ToHaveCount(1))
				require.NoError(t, expect.Locator(page.Locator("#global-search .htmx-request, #global-search .htmx-settling")).ToHaveCount(0))
				// Firefox can run zero-delay timers after a boosted swap; hold them until the swap settles,
				// and slow the item page so the dialog's close event always fires first.
				_, err := page.Evaluate(`() => {
					const setTimeout = window.setTimeout;
					const held = [];
					window.setTimeout = (fn, ms, ...args) => ms ? setTimeout(fn, ms, ...args) : held.push(() => fn(...args));
					document.addEventListener('htmx:afterSettle', (event) => {
						if (event.target !== document.body) return;
						window.setTimeout = setTimeout;
						held.splice(0).forEach((fn) => setTimeout(fn, 200));
						setTimeout(() => { window.heldTimersRan = true }, 200);
					});
				}`)
				require.NoError(t, err)
				itemPage := regexp.MustCompile(`/items/[0-9a-f-]+$`)
				require.NoError(t, page.Route(itemPage, func(route playwright.Route) {
					time.Sleep(300 * time.Millisecond)
					_ = route.Continue()
				}))
				pressKeys(t, page, "Enter")
				require.NoError(t, page.WaitForURL(itemPage))
				require.NoError(t, expect.Locator(page.Locator("h1")).ToContainText("Rust Bomber Jacket"))

				search := page.Locator("#global-search")
				pressKeys(t, page, "/")
				require.NoError(t, expect.Locator(search).ToBeVisible())
				pressKeys(t, page, "Escape")
				require.NoError(t, expect.Locator(search).ToBeHidden())
				pressKeys(t, page, "?")
				require.NoError(t, expect.Locator(page.Locator("#shortcut-help")).ToBeVisible())
				pressKeys(t, page, "Escape")
				require.NoError(t, expect.Locator(page.Locator("#shortcut-help")).ToBeHidden())

				_, err = page.WaitForFunction(`() => window.heldTimersRan`, nil)
				require.NoError(t, err)
				require.Empty(t, pageErrors())
			},
		},
		{
			name:  "JumpToRepairs",
			start: "/outfits",
			run: func(t *testing.T, page playwright.Page) {
				pressKeys(t, page, "/")
				require.NoError(t, page.Keyboard().Type("rep"))
				jump := page.Locator("#search-results[data-query=rep] [data-search-result]").First()
				require.NoError(t, expect.Locator(jump).ToContainText("Repairs"))
				require.NoError(t, expect.Locator(jump).ToHaveAttribute("aria-selected", "true"))
				pressKeys(t, page, "Enter")
				require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/repairs", webappURL)))
			},
		},
		{
			name:  "EnterBeforeResultsLoadStillOpensMatch",
			start: "/calendar",
			run: func(t *testing.T, page playwright.Page) {
				pressKeys(t, page, "/")
				_, err := page.Evaluate(`() => { htmx.config.defaultSettleDelay = 1500; }`)
				require.NoError(t, err)
				entered := make(chan struct{})
				releaseSearch := sync.OnceFunc(func() { close(entered) })
				t.Cleanup(releaseSearch)
				require.NoError(t, page.Route("**/search?*", func(route playwright.Route) {
					if route.Request().URL() != fmt.Sprintf("%s/search?q=zzznomatch", webappURL) {
						<-entered
					}
					_ = route.Continue()
				}))
				search := page.GetByRole("combobox")
				require.NoError(t, search.Fill("zzznomatch"))
				require.NoError(t, expect.Locator(page.Locator("#search-results[data-query=zzznomatch]")).ToBeVisible())
				require.NoError(t, search.Fill("gig night"))
				pressKeys(t, page, "Enter")
				releaseSearch()
				require.NoError(t, page.WaitForURL(regexp.MustCompile(`/outfits/[0-9a-f-]+$`)))
				require.NoError(t, expect.Locator(page.Locator("h1")).ToContainText("Gig Night"))
			},
		},
		{
			name:  "ArrowsMoveThroughResults",
			start: "/",
			run: func(t *testing.T, page playwright.Page) {
				pressKeys(t, page, "/")
				require.NoError(t, page.Keyboard().Type("weekend"))
				require.NoError(t, expect.Locator(page.Locator("#search-results[data-query=weekend]")).ToBeAttached())
				require.NoError(t, expect.Locator(page.Locator("#global-search .htmx-request, #global-search .htmx-settling")).ToHaveCount(0))
				results := page.Locator("#global-search [data-search-result]")
				require.NoError(t, expect.Locator(results.Nth(1)).ToBeVisible())
				require.NoError(t, expect.Locator(results.Nth(0)).ToHaveAttribute("aria-selected", "true"))
				pressKeys(t, page, "ArrowDown")
				require.NoError(t, expect.Locator(results.Nth(1)).ToHaveAttribute("aria-selected", "true"))
				pressKeys(t, page, "Control+p")
				require.NoError(t, expect.Locator(results.Nth(0)).ToHaveAttribute("aria-selected", "true"))
				pressKeys(t, page, "Control+n")
				href, err := results.Nth(1).GetAttribute("href")
				require.NoError(t, err)
				pressKeys(t, page, "Enter")
				require.NoError(t, page.WaitForURL(fmt.Sprintf("%s%s", webappURL, href)))
			},
		},
		{
			name:  "TypingInFieldsIsSafe",
			start: "/wardrobe",
			run: func(t *testing.T, page playwright.Page) {
				pressKeys(t, page, "/")
				filter := page.Locator("#wardrobe-search")
				require.NoError(t, expect.Locator(filter).ToBeFocused())
				require.NoError(t, expect.Locator(page.Locator("#global-search")).ToBeHidden())
				require.NoError(t, page.Keyboard().Type("gw?"))
				require.NoError(t, expect.Locator(filter).ToHaveValue("gw?"))
				require.NoError(t, expect.Locator(page.Locator("#shortcut-help")).ToBeHidden())
				require.Contains(t, page.URL(), "/wardrobe")
			},
		},
		{
			name:  "JMovesThroughWardrobeCards",
			start: "/wardrobe",
			run: func(t *testing.T, page playwright.Page) {
				cards := page.Locator("#wardrobe-grid [data-nav-card]")
				pressKeys(t, page, "j")
				require.NoError(t, expect.Locator(cards.Nth(0)).ToBeFocused())
				require.NoError(t, expect.Locator(cards.Nth(0)).ToHaveCSS("outline-width", "4px"))
				pressKeys(t, page, "j", "j", "k")
				require.NoError(t, expect.Locator(cards.Nth(1)).ToBeFocused())
				href, err := cards.Nth(1).GetAttribute("href")
				require.NoError(t, err)
				pressKeys(t, page, "Enter")
				require.NoError(t, page.WaitForURL(fmt.Sprintf("%s%s", webappURL, href)))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			email := uniqueEmail("shortcuts@example.com")
			page := setupTestWithLogin(t, email)
			seedUser(t, email)
			gotoAndWait(t, page, fmt.Sprintf("%s%s", webappURL, tt.start))
			tt.run(t, page)
		})
	}
}

func pressKeys(t *testing.T, page playwright.Page, keys ...string) {
	t.Helper()
	for _, key := range keys {
		require.NoError(t, page.Keyboard().Press(key))
	}
}

func collectPageErrors(page playwright.Page) func() []string {
	var mu sync.Mutex
	errs := []string{}
	page.OnPageError(func(err error) {
		mu.Lock()
		defer mu.Unlock()
		errs = append(errs, err.Error())
	})
	page.OnConsole(func(msg playwright.ConsoleMessage) {
		if msg.Type() != "error" || abortedRequest(msg.Text()) {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		errs = append(errs, msg.Text())
	})
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), errs...)
	}
}

// htmx logs an aborted request as htmx:afterRequest plus htmx:sendAbort errors. Navigating away aborts
// fragments still loading, which is expected; real failures still log sendError, timeout or responseError.
func abortedRequest(text string) bool {
	return strings.Contains(text, "htmx:sendAbort") || strings.Contains(text, "htmx:afterRequest")
}

// Prefix shortcuts expire after 1s, so a sequence goes to the browser in one call.
func typeKeys(t *testing.T, page playwright.Page, keys string) {
	t.Helper()
	require.NoError(t, page.Keyboard().Type(keys))
}
