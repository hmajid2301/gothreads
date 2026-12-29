package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EPWA_ManifestInstallable(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("pwa-manifest@example.com"))
	gotoAndWait(t, page, webappURL)

	href, err := page.Locator(`link[rel="manifest"]`).GetAttribute("href")
	require.NoError(t, err)
	require.Equal(t, "/static/manifest.webmanifest", href)

	res, err := page.Request().Get(fmt.Sprintf("%s%s", webappURL, href))
	require.NoError(t, err)
	require.Equal(t, 200, res.Status())
	require.Contains(t, res.Headers()["content-type"], "application/manifest+json")

	var manifest struct {
		Icons []struct {
			Src string `json:"src"`
		} `json:"icons"`
	}
	body, err := res.Body()
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(body, &manifest))
	require.NotEmpty(t, manifest.Icons)

	for _, icon := range manifest.Icons {
		iconRes, err := page.Request().Get(fmt.Sprintf("%s%s", webappURL, icon.Src), playwright.APIRequestContextGetOptions{})
		require.NoError(t, err)
		require.Equal(t, 200, iconRes.Status(), icon.Src)
		require.Equal(t, "image/png", iconRes.Headers()["content-type"], icon.Src)
	}

	html, err := page.Content()
	require.NoError(t, err)
	require.Contains(t, html, "serviceWorker.register('/service-worker.js')")
}

func TestE2EPWA_ServiceWorkerAndOfflinePage(t *testing.T) {
	t.Parallel()

	page := setupBrowserPage(t, "pwa-service-worker")

	swRes, err := page.Request().Get(fmt.Sprintf("%s/service-worker.js", webappURL))
	require.NoError(t, err)
	require.Equal(t, 200, swRes.Status())
	require.Contains(t, swRes.Headers()["content-type"], "application/javascript")
	swBody, err := swRes.Text()
	require.NoError(t, err)
	require.Contains(t, swBody, `self.addEventListener("install"`)

	offlineRes, err := page.Request().Get(fmt.Sprintf("%s/static/offline.html", webappURL))
	require.NoError(t, err)
	require.Equal(t, 200, offlineRes.Status())
	require.Contains(t, offlineRes.Headers()["content-type"], "text/html")
	offlineBody, err := offlineRes.Text()
	require.NoError(t, err)
	require.Contains(t, offlineBody, "You're offline")
}

func TestE2EPWA_OfflineFallback(t *testing.T) {
	t.Parallel()
	skipFirefoxOffline(t)

	page := setupTestWithLoginServiceWorker(t, uniqueEmail("pwa-offline@example.com"))
	gotoAndWait(t, page, webappURL+"/")

	waitForTrue(t, page, trueWait{
		Expression: `() => 'serviceWorker' in navigator && navigator.serviceWorker.ready.then(() => true)`,
		Timeout:    15000,
		Message:    "service worker did not become ready",
	})

	gotoAndWait(t, page, webappURL+"/")

	require.NoError(t, page.Context().SetOffline(true))

	_, err := page.Goto(webappURL+"/settings", playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateDomcontentloaded,
	})
	require.NoError(t, err, "offline navigation should be served by the service worker")

	html, err := page.Content()
	require.NoError(t, err)
	require.Contains(t, html, "You're offline")

	bg, err := page.Locator("body").Evaluate(`(el) => getComputedStyle(el).backgroundColor`, nil)
	require.NoError(t, err)
	require.Equal(t, "rgb(255, 244, 236)", bg, "offline page should load its stylesheet and use bg-background")

	cssOK, err := page.Evaluate(`() => fetch("/static/css/output.css", { cache: "no-store" }).then((r) => r.ok, () => false)`, nil)
	require.NoError(t, err)
	require.Equal(t, true, cssOK, "service worker should serve the precached stylesheet offline")

	require.NoError(t, page.Context().SetOffline(false))
}

func TestE2EPWA_OfflineReadOnly(t *testing.T) {
	t.Parallel()
	skipFirefoxOffline(t)

	page := setupTestWithLoginServiceWorker(t, uniqueEmail("pwa-readonly@example.com"))
	gotoAndWait(t, page, webappURL+"/")

	waitForTrue(t, page, trueWait{
		Expression: `() => 'serviceWorker' in navigator && navigator.serviceWorker.ready.then(() => true)`,
		Timeout:    15000,
		Message:    "service worker did not become ready",
	})

	gotoAndWait(t, page, webappURL+"/wardrobe")
	gotoAndWait(t, page, webappURL+"/calendar")
	gotoAndWait(t, page, webappURL+"/wardrobe")

	waitForTrue(t, page, trueWait{
		Expression: fmt.Sprintf(`() => %s.then((c) => c.keys()).then((keys) =>
			keys.some((k) => k.url.includes("/wardrobe")) && keys.some((k) => k.url.includes("/calendar")))`, openPagesCache),
		Timeout: 10000,
		Message: "pages should be cached before going offline",
	})

	require.NoError(t, page.Context().SetOffline(true))

	_, err := page.Goto(webappURL+"/wardrobe", playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateDomcontentloaded,
	})
	require.NoError(t, err, "offline reload should be served from cache")

	html, err := page.Content()
	require.NoError(t, err)
	require.Contains(t, html, "Wardrobe")
	require.NotContains(t, html, "You're offline")

	require.NoError(t, page.Locator("header a[href='/calendar']").Click())

	waitForTrue(t, page, trueWait{
		Expression: `() => document.title.includes("Calendar")`,
		Timeout:    15000,
		Message:    "hx-boost navigation should be served from cache",
	})

	html, err = page.Content()
	require.NoError(t, err)
	require.Contains(t, html, "Calendar")
	require.NotContains(t, html, "You're offline")

	require.NoError(t, page.Context().SetOffline(false))
}

func TestE2EPWA_LogoutClearsCache(t *testing.T) {
	t.Parallel()

	page := setupTestWithLoginServiceWorker(t, uniqueEmail("pwa-logout@example.com"))
	gotoAndWait(t, page, webappURL+"/")

	waitForTrue(t, page, trueWait{
		Expression: `() => 'serviceWorker' in navigator && navigator.serviceWorker.ready.then(() => true)`,
		Timeout:    15000,
		Message:    "service worker did not become ready",
	})

	gotoAndWait(t, page, webappURL+"/wardrobe")

	waitForTrue(t, page, trueWait{
		Expression: fmt.Sprintf(`() => %s.then((c) => c.keys()).then((keys) => keys.some((k) => k.url.includes("/wardrobe")))`, openPagesCache),
		Timeout:    10000,
		Message:    "wardrobe page should be cached",
	})

	_, err := page.Evaluate(`() => fetch("/logout", { redirect: "manual" }).then(() => true)`, nil)
	require.NoError(t, err)

	waitForTrue(t, page, trueWait{
		Expression: fmt.Sprintf(`() => %s.then((c) => c.keys()).then((keys) => keys.length === 0)`, openPagesCache),
		Timeout:    10000,
		Message:    "pages cache should be cleared after logout",
	})
}

// The service worker names its caches after the build version.
const openPagesCache = `caches.keys().then((keys) => caches.open(keys.find((k) => k.startsWith("gothreads-pages-")) || "gothreads-missing"))`

type trueWait struct {
	Expression string
	Timeout    float64
	Message    string
}

// WaitForFunction treats a returned Promise as truthy and stops after one check, so this re-runs the
// async check each frame until it resolves true.
func waitForTrue(t *testing.T, page playwright.Page, w trueWait) {
	t.Helper()
	poll := fmt.Sprintf(`(() => {
		const check = %s;
		let done = false;
		let pending = false;
		return () => {
			if (!done && !pending) {
				pending = true;
				Promise.resolve(check()).then((v) => { done = v === true; }, () => {}).finally(() => { pending = false; });
			}
			return done;
		};
	})()`, w.Expression)
	_, err := page.WaitForFunction(poll, nil, playwright.PageWaitForFunctionOptions{Timeout: playwright.Float(w.Timeout)})
	require.NoError(t, err, w.Message)
}

func skipFirefoxOffline(t *testing.T) {
	t.Helper()
	if os.Getenv("BROWSER") == "firefox" {
		t.Skip("Firefox offline emulation does not affect service worker fetches; offline behaviour is covered under Chromium")
	}
}
