package e2e

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func waitForAlpine(t *testing.T, page playwright.Page) {
	t.Helper()
	_, err := page.WaitForFunction("() => window.__alpineInitialized === true", nil)
	if err != nil {
		state, _ := page.Evaluate("() => ({readyState: document.readyState, alpine: !!window.Alpine, body: document.body?.innerText.slice(0, 200)})")
		require.NoError(t, err, "failed to wait for Alpine to initialise on %s, page state: %v", page.URL(), state)
	}
}

func testdataPath(parts ...string) string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("failed to resolve test file path")
	}
	base := filepath.Dir(filepath.Dir(file))
	all := append([]string{base}, parts...)
	return filepath.Join(all...)
}

func gotoAndWait(t *testing.T, page playwright.Page, url string) {
	t.Helper()
	_, err := page.Goto(url, playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateDomcontentloaded,
	})
	require.NoError(t, err)
	waitForAlpine(t, page)
}

func dumpPageDebug(t *testing.T, page playwright.Page, dir, name string) {
	t.Helper()

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Logf("failed to create debug dir: %v", err)
		return
	}

	base := filepath.Join(dir, fmt.Sprintf("%s-%s", sanitizeTestName(t.Name()), name))
	if url := page.URL(); url != "" {
		if err := os.WriteFile(base+".url.txt", []byte(url), 0o644); err != nil {
			t.Logf("failed to write debug url: %v", err)
		}
	}
	if title, err := page.Title(); err == nil {
		if err := os.WriteFile(base+".title.txt", []byte(title), 0o644); err != nil {
			t.Logf("failed to write debug title: %v", err)
		}
	}
	if html, err := page.Content(); err == nil {
		if err := os.WriteFile(base+".html", []byte(html), 0o644); err != nil {
			t.Logf("failed to write debug html: %v", err)
		}
	}
	if _, err := page.Screenshot(playwright.PageScreenshotOptions{Path: playwright.String(base + ".png")}); err != nil {
		t.Logf("warning: failed to capture screenshot: %v", err)
	}
	t.Logf("debug page dump saved under %s", base)
}

func interactiveLogin(t *testing.T, page playwright.Page, email string) {
	t.Helper()
	interactiveLoginAt(t, page, webappURL, email)
}

func interactiveLoginAt(t *testing.T, page playwright.Page, baseURL, email string) {
	t.Helper()

	_, err := page.Goto(baseURL, playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateDomcontentloaded,
	})
	require.NoError(t, err)

	signIn := page.Locator("a[href='/auth/login']")
	require.NoError(t, expect.Locator(signIn).ToBeVisible())
	require.NoError(t, signIn.Click())

	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/**", oauthURL), playwright.PageWaitForURLOptions{
		Timeout: playwright.Float(30000),
	}))

	usernameInput := page.Locator("input[name='username']")
	require.NoError(t, expect.Locator(usernameInput).ToBeVisible())

	claimsInput := page.Locator("textarea[name='claims']")
	require.NoError(t, expect.Locator(claimsInput).ToBeVisible())

	_, err = page.Evaluate(`(args) => {
		const input = document.querySelector("input[name='username']");
		if (!input) {
			throw new Error("username input not found");
		}
		input.focus();
		input.value = args.username;
		input.dispatchEvent(new Event('input', { bubbles: true }));
		input.dispatchEvent(new Event('change', { bubbles: true }));

		const claims = document.querySelector("textarea[name='claims']");
		if (!claims) {
			throw new Error("claims textarea not found");
		}
		claims.value = args.claims;
		claims.dispatchEvent(new Event('input', { bubbles: true }));
		claims.dispatchEvent(new Event('change', { bubbles: true }));

		const form = input.form;
		if (!form) {
			throw new Error("login form not found");
		}
		if (form.requestSubmit) {
			form.requestSubmit();
			return;
		}
		form.submit();
	}`, map[string]any{
		"username": email,
		"claims":   mockOAuthClaimsJSON(t, email),
	})
	require.NoError(t, err, "failed to fill and submit login form")

	if err := page.WaitForURL(fmt.Sprintf("%s/**", baseURL), playwright.PageWaitForURLOptions{
		Timeout:   playwright.Float(30000),
		WaitUntil: playwright.WaitUntilStateDomcontentloaded,
	}); err != nil {
		dumpPageDebug(t, page, filepath.Join("videos", "debug"), "oauth-login-timeout")
		require.NoError(t, err, "failed to return to webapp after oauth login, page URL=%s", page.URL())
	}

	waitForAlpine(t, page)
}

func setupTestWithLogin(t *testing.T, email string) playwright.Page {
	t.Helper()
	page := setupBrowserPage(t, t.Name())
	interactiveLogin(t, page, email)
	return page
}

func setupTestWithLoginServiceWorker(t *testing.T, email string) playwright.Page {
	t.Helper()
	page := setupBrowserPageWithServiceWorker(t, t.Name())
	interactiveLogin(t, page, email)
	return page
}

func mockOAuthClaimsJSON(t *testing.T, email string) string {
	t.Helper()

	claimsJSON, err := json.Marshal(map[string]any{
		"sub":   email,
		"aud":   []string{"default"},
		"email": email,
		"name":  email,
	})
	require.NoError(t, err)

	return string(claimsJSON)
}

func setupSecondUser(t *testing.T, email string) playwright.Page {
	t.Helper()
	page := setupBrowserPage(t, fmt.Sprintf("%s_user2", t.Name()))
	interactiveLogin(t, page, email)
	return page
}

func setupBrowserPage(t *testing.T, name string) playwright.Page {
	t.Helper()
	return newBrowserPage(t, name, playwright.ServiceWorkerPolicyBlock)
}

func setupBrowserPageWithServiceWorker(t *testing.T, name string) playwright.Page {
	t.Helper()
	return newBrowserPage(t, name, playwright.ServiceWorkerPolicyAllow)
}

func newBrowserPage(t *testing.T, name string, serviceWorkers *playwright.ServiceWorkerPolicy) playwright.Page {
	t.Helper()

	opts := playwright.BrowserNewContextOptions{
		IgnoreHttpsErrors: playwright.Bool(true),
		ColorScheme:       playwright.ColorSchemeLight,
		ServiceWorkers:    serviceWorkers,
	}
	if os.Getenv("GOTHREADS_E2E_VIDEO") != "false" {
		opts.RecordVideo = &playwright.RecordVideo{Dir: playwright.String(t.TempDir())}
	}
	ctx, err := browser.NewContext(opts)
	require.NoError(t, err)
	trackAlpineInit(t, ctx)

	var page playwright.Page
	t.Cleanup(func() {
		if err := ctx.Close(); err != nil {
			log.Printf("failed to close browser context: %v", err)
		}
		if opts.RecordVideo == nil || page == nil {
			return
		}
		status := statusPassed
		if t.Failed() {
			status = statusFailed
		}
		path := filepath.Join("videos", status, fmt.Sprintf("%s.webm", sanitizeTestName(name)))
		if err := page.Video().SaveAs(path); err != nil {
			log.Printf("failed to save browser video: %v", err)
		}
	})

	page, err = ctx.NewPage()
	require.NoError(t, err)
	page.SetDefaultTimeout(30000)
	return page
}

func trackAlpineInit(t *testing.T, ctx playwright.BrowserContext) {
	t.Helper()
	require.NoError(t, ctx.AddInitScript(playwright.Script{
		Content: playwright.String("document.addEventListener('alpine:initialized', () => { window.__alpineInitialized = true })"),
	}))
}

func builderSlot(page playwright.Page, slot string) playwright.Locator {
	return page.Locator(fmt.Sprintf("section[data-slot='%s']", slot))
}

func builderPicker(page playwright.Page, slot string) playwright.Locator {
	return page.Locator(fmt.Sprintf("#builder-picker [data-picker-slot='%s']", slot))
}

func builderPickerItem(page playwright.Page, slot, name string) playwright.Locator {
	return builderPicker(page, slot).Locator(fmt.Sprintf("button[data-name=%q]", name))
}

func openBuilderSlot(t *testing.T, page playwright.Page, slot string) {
	t.Helper()
	require.NoError(t, page.Locator(fmt.Sprintf("button[data-open-slot='%s']:visible", slot)).First().Click())
	require.NoError(t, expect.Locator(builderPicker(page, slot)).ToBeVisible())
}

func pickBuilderItem(t *testing.T, page playwright.Page, slot, name string) {
	t.Helper()
	if visible, err := builderPicker(page, slot).IsVisible(); err != nil || !visible {
		openBuilderSlot(t, page, slot)
	}
	require.NoError(t, builderPickerItem(page, slot, name).First().Click())
}

func openBuilderDetails(t *testing.T, page playwright.Page) {
	t.Helper()
	details := page.Locator("details[data-builder-details]")
	open, err := details.Evaluate("el => el.open", nil)
	require.NoError(t, err)
	if open == true {
		return
	}
	require.NoError(t, details.Locator("summary").Click())
	require.NoError(t, expect.Locator(details).ToHaveAttribute("open", ""))
}

func uniqueEmail(base string) string {
	return strings.Replace(base, "@", fmt.Sprintf("-%s@", uuid.Must(uuid.NewV7())), 1)
}

// Autosave turns a new outfit into a draft after 1.5s, which relabels the button "Save Outfit".
func submitNewOutfit(t *testing.T, page playwright.Page) {
	t.Helper()
	require.NoError(t, page.Locator("#builder-submit").Click())
}

func openItemEditGroup(t *testing.T, page playwright.Page, title string) {
	t.Helper()
	require.NoError(t, page.Locator("details", playwright.PageLocatorOptions{HasText: title}).Locator("summary").Click())
}

func pickItemCategory(t *testing.T, page playwright.Page, category string) {
	t.Helper()
	require.NoError(t, page.Locator(fmt.Sprintf("label:has(input[name='category'][value='%s'])", category)).Click())
}

// GOTHREADS_E2E_NOW (RFC 3339) pins the dev server and the browser to that instant for this page, e.g. 00:05 UTC.
func pinNow(t *testing.T, page playwright.Page) time.Time {
	t.Helper()

	pinned := os.Getenv("GOTHREADS_E2E_NOW")
	if pinned == "" {
		return time.Now().UTC()
	}
	now, err := time.Parse(time.RFC3339, pinned)
	require.NoError(t, err)
	require.NoError(t, page.Context().AddCookies([]playwright.OptionalCookie{{
		Name:  "gothreads_dev_now",
		Value: now.Format(time.RFC3339),
		URL:   playwright.String(webappURL),
	}}))
	require.NoError(t, page.Clock().Install(playwright.ClockInstallOptions{Time: now}))
	return now.UTC()
}
