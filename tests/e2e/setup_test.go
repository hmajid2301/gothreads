package e2e

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mxschmitt/playwright-go"

	"gothreads/internal/config"
	"gothreads/internal/store/db"
	"gothreads/internal/store/s3"
)

const (
	statusPassed = "passed"
	statusFailed = "failed"
)

var (
	expect    playwright.PlaywrightAssertions
	browser   playwright.Browser
	pw        *playwright.Playwright
	seedPool  *pgxpool.Pool
	seedS3    *s3.S3Client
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

	ctx := context.Background()

	conf, err := config.LoadConfig(ctx)
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	seedPool, err = db.NewPool(ctx, conf.DB.DSN(), logger)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}

	seedS3, err = s3.NewS3Client(conf.S3, logger)
	if err != nil {
		return fmt.Errorf("failed to create S3 client: %w", err)
	}

	if err := seedS3.EnsureBucket(ctx); err != nil {
		return fmt.Errorf("failed to ensure S3 bucket exists: %w", err)
	}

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
		Timeout: playwright.Float(60000),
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
	if seedPool != nil {
		seedPool.Close()
	}
	if browser != nil {
		_ = browser.Close()
	}
	if pw != nil {
		_ = pw.Stop()
	}
}
