package e2e

import (
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/playwright-community/playwright-go"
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
	oauthURL  = os.Getenv("GOTHREADS_OAUTH_ISSUER_URL")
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

func sanitizeTestName(name string) string {
	reg := regexp.MustCompile(`[<>:"/\\|?*]`)
	s := reg.ReplaceAllString(name, "_")
	s = strings.ReplaceAll(s, " ", "_")
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func afterAll() {
	if browser != nil {
		_ = browser.Close()
	}
	if pw != nil {
		_ = pw.Stop()
	}
}
