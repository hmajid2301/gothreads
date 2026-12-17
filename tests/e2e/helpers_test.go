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

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func waitForAlpine(t *testing.T, page playwright.Page) {
	t.Helper()
	_, err := page.WaitForFunction(
		`() => {
			if (!window.Alpine) return false;
			const cloaked = [...document.querySelectorAll('[x-cloak]')];
			return cloaked.every((el) => !el.isConnected || getComputedStyle(el).display === 'none');
		}`,
		nil,
		playwright.PageWaitForFunctionOptions{Timeout: playwright.Float(10000)},
	)
	if err != nil {
		t.Logf("Warning: waitForAlpine: %v", err)
	}
}

func openGridView(t *testing.T, page playwright.Page) {
	t.Helper()
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Grid"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-filters")).ToBeVisible())
}

func mkdirAll(path string) error {
	return os.MkdirAll(path, 0o755)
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

	_, err := page.Goto(webappURL, playwright.PageGotoOptions{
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

	if err := page.WaitForURL(fmt.Sprintf("%s/**", webappURL), playwright.PageWaitForURLOptions{
		Timeout: playwright.Float(15000),
	}); err != nil {
		dumpPageDebug(t, page, filepath.Join("videos", "debug"), "oauth-login-timeout")
		require.NoError(t, err, "failed to return to webapp after oauth login, page URL=%s", page.URL())
	}

	_, err = page.WaitForFunction("() => window.htmx && window.Alpine", nil, playwright.PageWaitForFunctionOptions{
		Timeout: playwright.Float(15000),
	})
	require.NoError(t, err, "failed to wait for htmx/alpine after login")
}

func setupTestWithLogin(t *testing.T, email string) playwright.Page {
	t.Helper()

	testName := sanitizeTestName(t.Name())

	tempVideoDir := filepath.Join("videos", "temp", testName)
	require.NoError(t, os.MkdirAll(tempVideoDir, 0o755))

	ctx, err := browser.NewContext(playwright.BrowserNewContextOptions{
		RecordVideo:       &playwright.RecordVideo{Dir: playwright.String(tempVideoDir)},
		IgnoreHttpsErrors: playwright.Bool(true),
		ColorScheme:       playwright.ColorSchemeLight,
	})
	require.NoError(t, err, "context creation failed")

	page, err := ctx.NewPage()
	require.NoError(t, err, "page creation failed")
	page.SetDefaultTimeout(30000)

	interactiveLogin(t, page, email)

	t.Cleanup(func() {
		statusDir := statusPassed
		if t.Failed() {
			statusDir = statusFailed
		}

		finalBaseDir := filepath.Join("videos", statusDir)
		finalVideoPath := filepath.Join(finalBaseDir, fmt.Sprintf("%s.webm", testName))

		files, err := filepath.Glob(filepath.Join(tempVideoDir, "*.webm"))
		if err != nil {
			log.Printf("Error finding video files: %v", err)
		} else if len(files) > 0 {
			if err := os.MkdirAll(finalBaseDir, 0o755); err != nil {
				log.Printf("Error creating final video directory: %v", err)
			} else if err := os.Rename(files[0], finalVideoPath); err != nil {
				log.Printf("Error renaming video file: %v", err)
			} else {
				log.Printf("Video saved as: %s", finalVideoPath)
			}
		}

		if err := os.RemoveAll(tempVideoDir); err != nil {
			log.Printf("Error removing temp video directory: %v", err)
		}

		if err := ctx.Close(); err != nil {
			log.Printf("Context close error: %v", err)
		}
	})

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
	return setupBrowserWithLogin(t, t.Name()+"_user2", email)
}

func setupBrowserWithLogin(t *testing.T, name, email string) playwright.Page {
	t.Helper()

	testName := sanitizeTestName(name)
	tempVideoDir := filepath.Join("videos", "temp", testName)
	require.NoError(t, os.MkdirAll(tempVideoDir, 0o755))

	ctx, err := browser.NewContext(playwright.BrowserNewContextOptions{
		RecordVideo:       &playwright.RecordVideo{Dir: playwright.String(tempVideoDir)},
		IgnoreHttpsErrors: playwright.Bool(true),
		ColorScheme:       playwright.ColorSchemeLight,
	})
	require.NoError(t, err)

	page, err := ctx.NewPage()
	require.NoError(t, err)
	page.SetDefaultTimeout(30000)

	interactiveLogin(t, page, email)

	t.Cleanup(func() {
		statusDir := statusPassed
		if t.Failed() {
			statusDir = statusFailed
		}
		finalBaseDir := filepath.Join("videos", statusDir)
		finalVideoPath := filepath.Join(finalBaseDir, fmt.Sprintf("%s.webm", testName))

		files, err := filepath.Glob(filepath.Join(tempVideoDir, "*.webm"))
		if err != nil {
			log.Printf("Error finding video files: %v", err)
		} else if len(files) > 0 {
			if err := os.MkdirAll(finalBaseDir, 0o755); err != nil {
				log.Printf("Error creating final video directory: %v", err)
			} else if err := os.Rename(files[0], finalVideoPath); err != nil {
				log.Printf("Error renaming video file: %v", err)
			} else {
				log.Printf("Video saved as: %s", finalVideoPath)
			}
		}

		if err := os.RemoveAll(tempVideoDir); err != nil {
			log.Printf("Error removing temp video directory: %v", err)
		}

		if err := ctx.Close(); err != nil {
			log.Printf("Context close error: %v", err)
		}
	})

	return page
}

func builderRow(page playwright.Page, row string) playwright.Locator {
	return page.Locator(fmt.Sprintf("section[data-row='%s']", row))
}

func builderPickerItem(page playwright.Page, row, name string) playwright.Locator {
	return builderRow(page, row).Locator(fmt.Sprintf("[data-picker] button[data-name=%q]", name))
}

func pickBuilderItem(t *testing.T, page playwright.Page, row, name string) {
	t.Helper()
	section := builderRow(page, row)
	if visible, err := section.Locator("[data-picker]").IsVisible(); err != nil || !visible {
		require.NoError(t, section.Locator("button[aria-expanded]").Click())
	}
	// Users with fixed emails keep items from earlier runs, so names can repeat.
	require.NoError(t, builderPickerItem(page, row, name).First().Click())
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
