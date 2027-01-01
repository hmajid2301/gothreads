package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

const quickQueueLength = `() => new Promise((resolve, reject) => {
	const open = indexedDB.open("gothreads-offline");
	open.onerror = () => reject(open.error);
	open.onsuccess = () => {
		const db = open.result;
		if (!db.objectStoreNames.contains("quick-wear")) { db.close(); resolve(0); return; }
		const count = db.transaction("quick-wear").objectStore("quick-wear").count();
		count.onsuccess = () => { db.close(); resolve(count.result); };
		count.onerror = () => reject(count.error);
	};
})`

func TestE2EPWAOfflineQuickLogSyncsOnce(t *testing.T) {
	t.Parallel()

	page := setupTestWithLoginServiceWorker(t, uniqueEmail("pwa-offline-queue@example.com"))
	outfitName := createQuickOutfit(t, page, "Offline")
	proxy := newDropProxy(t, webappURL)
	warmQuickOffline(t, page, proxy)

	proxy.mode.Store(proxyOffline)
	gotoAndWait(t, page, proxy.URL+"/quick")
	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Log today"})).ToBeVisible(), "quick log opens offline")
	tapQueued(t, page, outfitName)

	proxy.mode.Store(proxyOnline)
	drainQueue(t, page)

	gotoAndWait(t, page, proxy.URL+"/quick")
	logged := page.GetByText(fmt.Sprintf("Logged today: %s", outfitName), playwright.PageGetByTextOptions{Exact: playwright.Bool(true)})
	require.NoError(t, expect.Locator(logged).ToBeVisible())
	openCalendarDay(t, page, browserToday(t, page))
	require.NoError(t, expect.Locator(dayEntries(dayPanel(page))).ToHaveCount(1), "the replay logs exactly one entry")
	require.NoError(t, expect.Locator(dayEntries(dayPanel(page))).ToContainText(outfitName))
}

// The tap reaches the server but its response is lost, so only the Idempotency-Key stops the
// replay from logging the removed entry again; WearToday's same-day dedupe can't see it.
func TestE2EPWALostResponseReplayStaysRemoved(t *testing.T) {
	t.Parallel()

	page := setupTestWithLoginServiceWorker(t, uniqueEmail("pwa-lost-response@example.com"))
	outfitName := createQuickOutfit(t, page, "Lost")
	proxy := newDropProxy(t, webappURL)
	warmQuickOffline(t, page, proxy)

	proxy.mode.Store(proxyLoseResponse)
	tapQueued(t, page, outfitName)

	proxy.mode.Store(proxyOffline)
	day := browserToday(t, page)
	openCalendarDay(t, page, day)
	pane := dayPanel(page)
	require.NoError(t, expect.Locator(dayEntries(pane)).ToHaveCount(1), "the lost tap was logged")
	require.NoError(t, pane.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Remove %s from this day", outfitName)}).Click())
	require.NoError(t, expect.Locator(dayEntries(pane)).ToHaveCount(0))

	gotoAndWait(t, page, proxy.URL+"/quick")
	proxy.mode.Store(proxyOnline)
	drainQueue(t, page)

	openCalendarDay(t, page, day)
	require.NoError(t, expect.Locator(dayEntries(dayPanel(page))).ToHaveCount(0), "the replay must not log the removed entry again")
}

func TestE2EPWALogoutClearsOfflineQueue(t *testing.T) {
	t.Parallel()

	page := setupTestWithLoginServiceWorker(t, uniqueEmail("pwa-queue-logout@example.com"))
	gotoAndWait(t, page, webappURL+"/quick")
	waitForPromise(t, page, `() => navigator.serviceWorker.ready.then(() => true)`, "service worker did not become ready")
	gotoAndWait(t, page, webappURL+"/quick")
	controlled, err := page.Evaluate(`() => !!navigator.serviceWorker.controller`)
	require.NoError(t, err)
	require.Equal(t, true, controlled, "page is controlled before queueing")
	_, err = page.Evaluate(`() => new Promise((resolve, reject) => {
		const open = indexedDB.open("gothreads-offline", 1);
		open.onupgradeneeded = () => open.result.createObjectStore("quick-wear", { keyPath: "key" });
		open.onerror = () => reject(open.error);
		open.onsuccess = () => {
			const tx = open.result.transaction("quick-wear", "readwrite");
			tx.objectStore("quick-wear").put({ key: crypto.randomUUID(), body: "{}", queuedAt: Date.now() });
			tx.oncomplete = () => { open.result.close(); resolve(true); };
			tx.onerror = () => reject(tx.error);
		};
	})`)
	require.NoError(t, err)
	queued, err := page.Evaluate(quickQueueLength)
	require.NoError(t, err)
	require.InDelta(t, 1, queued, 0)

	_, err = page.Evaluate(`() => fetch("/logout", { redirect: "manual" }).then(() => true)`)
	require.NoError(t, err)

	waitForPromise(t, page, fmt.Sprintf(`() => (%s)().then((n) => n === 0)`, quickQueueLength), "logout should clear the offline queue")
}

// WaitForFunction waits for a returned promise to settle but does not re-poll on a falsy resolved value.
func waitForPromise(t *testing.T, page playwright.Page, js, msg string) {
	t.Helper()

	require.Eventually(t, func() bool {
		ok, err := page.Evaluate(js)
		return err == nil && ok == true
	}, 15*time.Second, 250*time.Millisecond, msg)
}

func createQuickOutfit(t *testing.T, page playwright.Page, prefix string) string {
	t.Helper()

	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	itemName := fmt.Sprintf("%s Oxford %s", prefix, suffix)
	outfitName := fmt.Sprintf("%s Fit %s", prefix, suffix)
	createItemViaAPI(t, page, itemName, "Tops")
	createOutfitViaUI(t, page, outfitName, itemName)
	return outfitName
}

func warmQuickOffline(t *testing.T, page playwright.Page, proxy *dropProxy) {
	t.Helper()

	gotoAndWait(t, page, proxy.URL+"/quick")
	waitForPromise(t, page, `() => navigator.serviceWorker.ready.then(() => !!navigator.serviceWorker.controller)`, "service worker did not take control")
	gotoAndWait(t, page, proxy.URL+"/quick")
	waitForPromise(t, page, fmt.Sprintf(`() => %s.then((c) => Promise.all([c.match("/quick"), c.match("/quick/queued")])).then(([page, queued]) => !!page && !!queued)`, openPagesCache),
		"quick log and its queued fragment should be cached")
}

func tapQueued(t *testing.T, page playwright.Page, outfitName string) {
	t.Helper()

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: fmt.Sprintf("Or try: %s", outfitName)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#quick-log")).ToContainText("Logged offline · will sync"))
	queued, err := page.Evaluate(quickQueueLength)
	require.NoError(t, err)
	require.InDelta(t, 1, queued, 0)
}

func drainQueue(t *testing.T, page playwright.Page) {
	t.Helper()

	// Re-sent each poll: a replay still failing from the offline navigation would swallow a single event.
	waitForPromise(t, page, fmt.Sprintf(`() => { window.dispatchEvent(new Event("online")); return (%s)().then((n) => n === 0); }`, quickQueueLength),
		"queue should drain once back online")
}

// The server resolves "today" in the browser's timezone via the tz cookie.
func browserToday(t *testing.T, page playwright.Page) time.Time {
	t.Helper()

	raw, err := page.Evaluate(`() => new Date().toLocaleDateString("en-CA")`)
	require.NoError(t, err)
	day, err := time.Parse(time.DateOnly, raw.(string))
	require.NoError(t, err)
	return day
}

const (
	proxyOnline int32 = iota
	proxyOffline
	proxyLoseResponse
)

// Firefox's offline emulation does not reach service worker fetches, so the test drops connections itself.
type dropProxy struct {
	URL  string
	mode atomic.Int32
}

func newDropProxy(t *testing.T, target string) *dropProxy {
	t.Helper()

	upstream, err := url.Parse(target)
	require.NoError(t, err)
	forward := httputil.NewSingleHostReverseProxy(upstream)
	p := &dropProxy{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch p.mode.Load() {
		case proxyOnline:
			forward.ServeHTTP(w, r)
			return
		case proxyLoseResponse:
			forward.ServeHTTP(httptest.NewRecorder(), r)
		}
		if conn, _, err := http.NewResponseController(w).Hijack(); err == nil {
			_ = conn.Close()
		}
	}))
	t.Cleanup(srv.Close)
	p.URL = strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	return p
}
