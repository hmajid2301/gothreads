package e2e

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/playwright-community/playwright-go"
)

var (
	browser   playwright.Browser
	pw        *playwright.Playwright
	webappURL = os.Getenv("GOTHREADS_PLAYWRIGHT_URL")
)

func TestMain(m *testing.M) {
	code := 1
	defer func() {
		afterAll()
		os.Exit(code)
	}()

	if err := beforeAll(); err != nil {
		log.Fatalf("could not start server: %v", err)
	}

	code = m.Run()
}

func beforeAll() error {
	var err error

	if err = initTestDB(); err != nil {
		log.Printf("Warning: could not initialize test DB: %v", err)
	}

	pw, err = playwright.Run()
	if err != nil {
		return fmt.Errorf("could not start Playwright: %v", err)
	}

	browserName := os.Getenv("BROWSER")
	if browserName == "" {
		browserName = "chromium"
	}

	var browserType playwright.BrowserType
	switch browserName {
	case "chromium":
		browserType = pw.Chromium
	case "firefox":
		browserType = pw.Firefox
	case "webkit":
		browserType = pw.WebKit
	default:
		browserType = pw.Chromium
	}

	if webappURL == "" {
		webappURL = "http://localhost:9090"
	}

	browser, err = browserType.Launch()
	if err != nil {
		return fmt.Errorf("could not launch browser: %v", err)
	}

	return nil
}

func afterAll() {
	if browser != nil {
		_ = browser.Close()
	}
	if pw != nil {
		_ = pw.Stop()
	}
}

func setupTest(t *testing.T) (playwright.Page, error) {
	t.Helper()

	ctx, err := browser.NewContext()
	if err != nil {
		return nil, err
	}

	page, err := ctx.NewPage()
	if err != nil {
		return nil, err
	}

	return page, nil
}

func setupTestWithLogin(t *testing.T) playwright.Page {
	t.Helper()

	page, err := setupTest(t)
	if err != nil {
		t.Fatal(err)
	}

	_, err = page.Goto(webappURL+"/login", playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateDomcontentloaded,
	})
	if err != nil {
		t.Fatal(err)
	}

	err = page.Locator("text=Login").Click()
	if err != nil {
		t.Fatal(err)
	}

	time.Sleep(500 * time.Millisecond)

	return page
}

func initTestDB() error {
	if os.Getenv("SKIP_DB_INIT") == "true" {
		return nil
	}

	return nil
}

func init() {
	dir, _ := os.Getwd()
	dir, _ = filepath.EvalSymlinks(dir)
	projectRoot = dir
}

var projectRoot string
