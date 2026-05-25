package e2e

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/playwright-community/playwright-go"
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

func interactiveLogin(t *testing.T, page playwright.Page, email string) {
	t.Helper()

	gotoAndWait(t, page, webappURL)

	signIn := page.Locator("a[href='/auth/login']")
	require.NoError(t, expect.Locator(signIn).ToBeVisible())
	require.NoError(t, signIn.Click())

	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/**", oauthURL), playwright.PageWaitForURLOptions{
		Timeout: playwright.Float(30000),
	}))

	usernameInput := page.Locator("input[name='username']")
	require.NoError(t, expect.Locator(usernameInput).ToBeVisible())
	require.NoError(t, usernameInput.Fill(email))

	claimsInput := page.Locator("textarea[name='claims']")
	require.NoError(t, expect.Locator(claimsInput).ToBeVisible())
	require.NoError(t, claimsInput.Fill(mockOAuthClaimsJSON(t, email)))

	signInSubmit := page.Locator("input[type='submit'][value='Sign-in']")
	require.NoError(t, signInSubmit.Click())

	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/**", webappURL), playwright.PageWaitForURLOptions{
		Timeout: playwright.Float(15000),
	}))

	_, err := page.WaitForFunction("() => window.htmx && window.Alpine", nil, playwright.PageWaitForFunctionOptions{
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
		RecordVideo:       &playwright.RecordVideo{Dir: tempVideoDir},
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
		RecordVideo:       &playwright.RecordVideo{Dir: tempVideoDir},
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
