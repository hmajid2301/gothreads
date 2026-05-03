package e2e

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	_ "github.com/lib/pq"
	"github.com/playwright-community/playwright-go"
	"github.com/stretchr/testify/require"
)

const (
	statusPassed = "passed"
	statusFailed = "failed"
)

var (
	expect    playwright.PlaywrightAssertions
	browser   playwright.Browser
	pw        *playwright.Playwright
	webappURL = os.Getenv("GOTHREADS_PLAYWRIGHT_URL")
	dbTest    *sql.DB
)

func TestMain(m *testing.M) {
	if err := beforeAll(); err != nil {
		log.Printf("could not start: %v", err)
		os.Exit(1)
	}

	code := m.Run()
	afterAll()
	os.Exit(code)
}

func beforeAll() error {
	if err := initTestDB(); err != nil {
		log.Printf("Warning: could not initialize test DB: %v", err)
	}

	var err error
	pw, err = playwright.Run()
	if err != nil {
		return fmt.Errorf("could not start Playwright: %w", err)
	}

	browserName := os.Getenv("BROWSER")
	if browserName == "" {
		browserName = "chromium"
	}

	var browserType playwright.BrowserType
	switch browserName {
	case "firefox":
		browserType = pw.Firefox
	case "webkit":
		browserType = pw.WebKit
	default:
		browserType = pw.Chromium
	}

	headless := os.Getenv("GOTHREADS_PLAYWRIGHT_SHOW_BROWSER") == ""

	browser, err = browserType.Launch(playwright.BrowserTypeLaunchOptions{
		Headless: playwright.Bool(headless),
		Args: []string{
			"--no-sandbox",
			"--disable-setuid-sandbox",
			"--disable-dev-shm-usage",
		},
		Timeout: playwright.Float(5000),
	})
	if err != nil {
		return fmt.Errorf("could not launch browser: %w", err)
	}

	expect = playwright.NewPlaywrightAssertions(10000)

	if webappURL == "" {
		webappURL = "http://localhost:9090"
	}

	return nil
}

func afterAll() {
	if dbTest != nil {
		_ = dbTest.Close()
	}
	if browser != nil {
		_ = browser.Close()
	}
	if pw != nil {
		_ = pw.Stop()
	}
}

func initTestDB() error {
	host := os.Getenv("GOTHREADS_DB_HOST")
	if host == "" {
		host = "localhost"
	}
	port := os.Getenv("GOTHREADS_DB_PORT")
	if port == "" {
		port = "5434"
	}
	user := os.Getenv("GOTHREADS_DB_USER")
	if user == "" {
		user = "postgres"
	}
	password := os.Getenv("GOTHREADS_DB_PASSWORD")
	if password == "" {
		password = "postgres"
	}
	dbname := os.Getenv("GOTHREADS_DB_NAME")
	if dbname == "" {
		dbname = "gothreads"
	}
	sslmode := os.Getenv("GOTHREADS_DB_SSL_MODE")
	if sslmode == "" {
		sslmode = "disable"
	}

	dsn := fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=%s", user, password, host, port, dbname, sslmode)
	var err error
	dbTest, err = sql.Open("postgres", dsn)
	if err != nil {
		return fmt.Errorf("failed to open db: %w", err)
	}
	return nil
}

func truncateItems() error {
	if dbTest == nil {
		return nil
	}
	_, err := dbTest.ExecContext(context.Background(), `TRUNCATE items CASCADE;`)
	return err
}

func truncateUsers() error {
	if dbTest == nil {
		return nil
	}
	_, err := dbTest.ExecContext(context.Background(), `TRUNCATE users CASCADE;`)
	return err
}

func sanitizeTestName(name string) string {
	reg := regexp.MustCompile(`[<>:"/\\|?*]`)
	s := reg.ReplaceAllString(name, "_")
	s = strings.ReplaceAll(s, " ", "_")
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func waitForAlpine(t *testing.T, page playwright.Page) {
	t.Helper()
	_, err := page.WaitForFunction(
		"() => window.Alpine && document.querySelectorAll('[x-cloak]').length === 0",
		playwright.PageWaitForFunctionOptions{Timeout: playwright.Float(10000)},
	)
	if err != nil {
		t.Logf("Warning: waitForAlpine: %v", err)
	}
}

func gotoAndWait(t *testing.T, page playwright.Page, url string) {
	t.Helper()
	_, err := page.Goto(url, playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateDomcontentloaded,
	})
	require.NoError(t, err)
	waitForAlpine(t, page)
}

// newBrowserContext creates an isolated browser context with video recording.
func newBrowserContext(t *testing.T, label string) (playwright.BrowserContext, playwright.Page) {
	t.Helper()

	testName := sanitizeTestName(t.Name() + "_" + label)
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
		_ = os.RemoveAll(tempVideoDir)
		_ = ctx.Close()
	})

	return ctx, page
}

// setupTestWithLogin truncates test data and logs in as the default OAuth user.
func setupTestWithLogin(t *testing.T) playwright.Page {
	t.Helper()

	if err := truncateUsers(); err != nil {
		log.Printf("Warning: failed to truncate users: %v", err)
	}
	if err := truncateItems(); err != nil {
		log.Printf("Warning: failed to truncate items: %v", err)
	}

	_, page := newBrowserContext(t, "user1")
	return loginPage(t, page)
}

// setupSecondUser creates a fresh isolated browser context and logs in as a second user.
// Call this AFTER setupTestWithLogin so the first user's truncate doesn't wipe user 2's data.
func setupSecondUser(t *testing.T) playwright.Page {
	t.Helper()
	_, page := newBrowserContext(t, "user2")
	return loginPage(t, page)
}

func loginPage(t *testing.T, page playwright.Page) playwright.Page {
	t.Helper()

	_, err := page.Goto(webappURL, playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateDomcontentloaded,
		Timeout:   playwright.Float(10000),
	})
	require.NoError(t, err)

	signInButton := page.Locator("a:has-text('Sign in'), a:has-text('Login'), button:has-text('Login')")
	require.NoError(t, signInButton.First().Click())

	_, err = page.WaitForFunction(
		"() => window.htmx && window.Alpine",
		playwright.PageWaitForFunctionOptions{Timeout: playwright.Float(15000)},
	)
	require.NoError(t, err, "expected redirect to dashboard after OAuth login")

	waitForAlpine(t, page)
	return page
}
