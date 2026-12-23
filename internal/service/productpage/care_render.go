package productpage

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mxschmitt/playwright-go"

	"gothreads/internal/webbotauth"
)

const careRenderTimeout = 12 * time.Second

type careRenderer func(context.Context, *url.URL, careEvidence) (careEvidence, error)

type CareBrowserConfig struct {
	Chromium string
	Bwrap    string
}

func newCareRenderer(config CareBrowserConfig, signer *webbotauth.Signer) careRenderer {
	// All browser HTTP is brokered through the same public-address checks as the direct scraper.
	broker := NewClient(NewClientInput{Timeout: 4 * time.Second, Signer: signer}).httpClient
	slot := make(chan struct{}, 1)
	return func(ctx context.Context, u *url.URL, evidence careEvidence) (careEvidence, error) {
		select {
		case slot <- struct{}{}:
		case <-ctx.Done():
			return careEvidence{}, ctx.Err()
		}
		type result struct {
			evidence careEvidence
			err      error
		}
		done := make(chan result, 1)
		go func() {
			defer func() { <-slot }()
			data, err := renderCarePage(ctx, careRenderInput{config: config, broker: broker, url: u, missing: evidence})
			done <- result{data, err}
		}()
		select {
		case r := <-done:
			return r.evidence, r.err
		case <-ctx.Done():
			return careEvidence{}, ctx.Err()
		}
	}
}

type careRenderInput struct {
	config  CareBrowserConfig
	broker  *http.Client
	url     *url.URL
	missing careEvidence
}

func renderCarePage(ctx context.Context, in careRenderInput) (careEvidence, error) {
	launcher, cleanup, err := isolatedChromium(in.config)
	if err != nil {
		return careEvidence{}, err
	}
	defer cleanup()
	driver, err := playwright.Run()
	if err != nil {
		return careEvidence{}, fmt.Errorf("failed to start care browser driver: %w", err)
	}
	stopDriver := sync.OnceFunc(func() { _ = driver.Stop() })
	defer stopDriver()
	stop := context.AfterFunc(ctx, stopDriver)
	defer stop()
	browser, err := driver.Chromium.Launch(playwright.BrowserTypeLaunchOptions{ExecutablePath: playwright.String(launcher), ChromiumSandbox: playwright.Bool(true), Timeout: playwright.Float(3000)})
	if err != nil {
		return careEvidence{}, fmt.Errorf("failed to launch isolated Chromium: %w", err)
	}
	defer func() { _ = browser.Close() }()
	session, err := browser.NewContext(playwright.BrowserNewContextOptions{ServiceWorkers: playwright.ServiceWorkerPolicyBlock, AcceptDownloads: playwright.Bool(false)})
	if err != nil {
		return careEvidence{}, fmt.Errorf("failed to create care browser context: %w", err)
	}
	defer func() { _ = session.Close() }()
	session.SetDefaultTimeout(1600)
	session.SetDefaultNavigationTimeout(4000)
	if err := session.RouteWebSocket("**/*", func(route playwright.WebSocketRoute) { route.Close() }); err != nil {
		return careEvidence{}, fmt.Errorf("failed to disable care browser websockets: %w", err)
	}
	permits := newCareRoutes(in.url)
	if err := session.Route("**/*", func(route playwright.Route) { permits.serve(ctx, in.broker, route) }); err != nil {
		return careEvidence{}, fmt.Errorf("failed to intercept care browser requests: %w", err)
	}
	page, err := session.NewPage()
	if err != nil {
		return careEvidence{}, fmt.Errorf("failed to create care browser page: %w", err)
	}
	if _, err := page.Goto(in.url.String(), playwright.PageGotoOptions{WaitUntil: playwright.WaitUntilStateDomcontentloaded}); err != nil {
		return careEvidence{}, fmt.Errorf("failed to open care browser page: %w", err)
	}
	found := openCarePanels(page, in.missing)
	if len(found.care) == 0 && len(in.missing.care) == 0 {
		if found.guideLink == "" {
			found.guideLink = in.missing.guideLink
		}
		found.care = readMatchedGuide(page, guideInput{base: in.url, path: found.guideLink, product: in.missing.productName, routes: permits})
	}
	return found, nil
}

var materialsControl = regexp.MustCompile(`(?i)^\s*(materials?|fabric(?:\s+(?:&\s+)?composition)?|composition|material composition|materials & sustainability)\s*$`)
var washingControl = regexp.MustCompile(`(?i)^\s*(care|care instructions|washing instructions|washing & care|product care|wash care)\s*$`)

func openCarePanels(page playwright.Page, missing careEvidence) careEvidence {
	var found careEvidence
	for _, target := range []struct {
		needed    bool
		title     *regexp.Regexp
		materials bool
	}{
		{missing.materialControl && len(missing.materials) == 0, materialsControl, true},
		{missing.careControl && len(missing.care) == 0, washingControl, false},
	} {
		if !target.needed {
			continue
		}
		controls := page.Locator(`main :is(button, summary, [role="tab"]), [role="main"] :is(button, summary, [role="tab"])`).Filter(playwright.LocatorFilterOptions{HasText: target.title})
		if count, err := controls.Count(); err != nil || count != 1 {
			continue
		}
		if err := controls.Click(); err != nil {
			continue
		}
		region := controls.Locator(`xpath=ancestor::details[1]`)
		if id, err := controls.GetAttribute("aria-controls"); err == nil && id != "" {
			region = page.Locator("[id=" + cssQuoted(id) + "]")
		}
		if count, err := region.Count(); err == nil && count == 1 {
			_ = region.Filter(playwright.LocatorFilterOptions{HasText: regexp.MustCompile(`\S`)}).WaitFor(playwright.LocatorWaitForOptions{State: playwright.WaitForSelectorStateVisible})
		}
		data := renderedPageEvidence(page)
		if target.materials {
			found.materials = data.materials
		} else {
			found.care = data.care
			found.guideLink = data.guideLink
		}
	}
	return found
}

type guideInput struct {
	base    *url.URL
	path    string
	product string
	routes  *careRoutes
}

func readMatchedGuide(page playwright.Page, in guideInput) []string {
	if in.path == "" {
		return nil
	}
	guide, err := in.base.Parse(in.path)
	if err != nil || guide.User != nil || guide.Scheme != in.base.Scheme || guide.Host != in.base.Host || guide.Path == in.base.Path {
		return nil
	}
	in.routes.allowDocument(guide)
	if _, err := page.Goto(guide.String(), playwright.PageGotoOptions{WaitUntil: playwright.WaitUntilStateDomcontentloaded}); err != nil {
		return nil
	}
	evidence := renderedPageEvidence(page)
	if guideTitleMatches(evidence.productName, in.product) {
		return evidence.care
	}
	return nil
}

func renderedPageEvidence(page playwright.Page) careEvidence {
	raw, err := page.Content()
	if err != nil || len(raw) > maxPageBytes {
		return careEvidence{}
	}
	return readCareEvidence([]byte(raw))
}

func cssQuoted(value string) string {
	return fmt.Sprintf("%q", value)
}

type careRoutes struct {
	document  atomic.Value
	remaining atomic.Int64
	requests  atomic.Int64
}

func newCareRoutes(document *url.URL) *careRoutes {
	r := &careRoutes{}
	r.allowDocument(document)
	r.remaining.Store(12 << 20)
	return r
}

func (r *careRoutes) allowDocument(document *url.URL) {
	copy := *document
	copy.Fragment = ""
	if copy.Path == "" {
		copy.Path = "/"
	}
	r.document.Store(copy.String())
}

func (r *careRoutes) serve(ctx context.Context, client *http.Client, route playwright.Route) {
	request := route.Request()
	response, ok := r.fetch(ctx, browserRequest{client: client, method: request.Method(), url: request.URL(), resource: request.ResourceType()})
	if !ok {
		_ = route.Abort()
		return
	}
	_ = route.Fulfill(response)
}

type browserRequest struct {
	client   *http.Client
	method   string
	url      string
	resource string
}

func (r *careRoutes) fetch(ctx context.Context, in browserRequest) (playwright.RouteFulfillOptions, bool) {
	empty := playwright.RouteFulfillOptions{}
	if in.method != http.MethodGet || r.requests.Add(1) > 120 || r.remaining.Load() <= 0 {
		return empty, false
	}
	switch in.resource {
	case "document":
		if in.url != r.document.Load() {
			return empty, false
		}
	case "script", "stylesheet", "xhr", "fetch":
	default:
		return empty, false
	}
	u, err := parseURL(in.url)
	if err != nil || u.User != nil {
		return empty, false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return empty, false
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept-Language", "en-GB,en;q=0.9")
	client := in.client
	if in.resource == "document" {
		withoutRedirects := *client
		withoutRedirects.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
		client = &withoutRedirects
	}
	resp, err := client.Do(req)
	if err != nil {
		return empty, false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return empty, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes+1))
	if err != nil || len(body) > maxPageBytes || r.remaining.Add(-int64(len(body))) < 0 {
		return empty, false
	}
	headers := map[string]string{}
	for _, key := range []string{"content-type", "content-security-policy", "access-control-allow-origin", "cross-origin-resource-policy"} {
		if val := resp.Header.Get(key); val != "" {
			headers[key] = val
		}
	}
	return playwright.RouteFulfillOptions{Status: playwright.Int(resp.StatusCode), Headers: headers, Body: body}, true
}

func isolatedChromium(in CareBrowserConfig) (string, func(), error) {
	if !filepath.IsAbs(in.Bwrap) || !filepath.IsAbs(in.Chromium) {
		return "", func() {}, fmt.Errorf("failed to configure care browser: absolute executable paths required")
	}
	dir, err := os.MkdirTemp("", "gothreads-care-browser-")
	if err != nil {
		return "", func() {}, fmt.Errorf("failed to create care browser workspace: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	launcher := filepath.Join(dir, "chromium")
	script := fmt.Sprintf(`#!/bin/sh
set -eu
profile=''
for arg do
 case "$arg" in --user-data-dir=*) profile=${arg#*=} ;; esac
done
case "$profile" in /*/playwright_chromiumdev_profile-*) ;; *) exit 1 ;; esac
exec %s --unshare-all --die-with-parent --new-session --cap-drop ALL --clearenv --setenv HOME /tmp --setenv PATH /usr/bin:/bin --proc /proc --dev /dev --tmpfs /tmp --ro-bind-try /nix/store /nix/store --ro-bind-try /usr /usr --ro-bind-try /lib /lib --ro-bind-try /lib64 /lib64 --ro-bind-try /etc/fonts /etc/fonts --ro-bind-try /etc/ld.so.cache /etc/ld.so.cache --ro-bind %s %s --bind "$profile" "$profile" -- %s "$@"
`, shellArg(in.Bwrap), shellArg(filepath.Dir(in.Chromium)), shellArg(filepath.Dir(in.Chromium)), shellArg(in.Chromium))
	if err := os.WriteFile(launcher, []byte(script), 0o700); err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("failed to write care browser launcher: %w", err)
	}
	return launcher, cleanup, nil
}

func shellArg(s string) string {
	return fmt.Sprintf("'%s'", strings.ReplaceAll(s, "'", `'\''`))
}
