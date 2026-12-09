// Package productpage fetches a retailer's product page and pulls out the
// title, brand and price from its metadata (JSON-LD Product, then OpenGraph
// and product meta tags, then <title>). It is best-effort: missing fields are
// left empty rather than failing.
package productpage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"gothreads/internal/service"
)

const (
	// maxPageBytes caps how much of a page is read; product metadata sits in <head>.
	maxPageBytes = 2 << 20
	maxRedirects = 5
	userAgent    = "Mozilla/5.0 (compatible; gothreads/1.0; +https://gothreads.haseebmajid.dev)"
)

// errBlockedAddress is returned when a URL resolves to a non-public address.
var errBlockedAddress = errors.New("address is not public")

type Client struct {
	httpClient *http.Client
}

type NewClientInput struct {
	// Timeout bounds the whole fetch, redirects included.
	Timeout time.Duration
	// AllowPrivate lets tests fetch from httptest servers on loopback. Never set
	// it in production: it re-opens SSRF to internal services.
	AllowPrivate bool
}

func NewClient(input NewClientInput) *Client {
	dialer := &net.Dialer{Timeout: input.Timeout}
	if !input.AllowPrivate {
		// Checking the dialled IP (not the hostname) also covers redirects and
		// DNS rebinding.
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("failed to parse dial address %q: %w", address, err)
			}
			ip := net.ParseIP(host)
			if ip == nil || !isPublic(ip) {
				return fmt.Errorf("failed to dial %s: %w", host, errBlockedAddress)
			}
			return nil
		}
	}

	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   input.Timeout,
		ResponseHeaderTimeout: input.Timeout,
	}
	return &Client{httpClient: &http.Client{
		Timeout:   input.Timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("failed to follow redirects: more than %d", maxRedirects)
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("failed to follow redirect to %q scheme", req.URL.Scheme)
			}
			return nil
		},
	}}
}

// Scrape fetches rawURL and returns whatever product details its metadata has.
// It returns service.ErrInvalidProductURL when the URL itself can't be used
// and service.ErrProductPageUnavailable when the page can't be fetched.
func (c *Client) Scrape(ctx context.Context, rawURL string) (service.ProductDetails, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return service.ProductDetails{}, service.ErrInvalidProductURL
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return service.ProductDetails{}, fmt.Errorf("failed to build product page request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "en-GB,en;q=0.9")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return service.ProductDetails{}, fmt.Errorf("failed to fetch product page: %w: %w", service.ErrProductPageUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return service.ProductDetails{}, fmt.Errorf("failed to fetch product page: %w: status %d", service.ErrProductPageUnavailable, resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.Contains(ct, "html") {
		return service.ProductDetails{}, fmt.Errorf("failed to fetch product page: %w: content type %q", service.ErrProductPageUnavailable, ct)
	}

	details, err := parse(io.LimitReader(resp.Body, maxPageBytes))
	if err != nil {
		return service.ProductDetails{}, fmt.Errorf("failed to parse product page: %w: %w", service.ErrProductPageUnavailable, err)
	}
	return details, nil
}

func isPublic(ip net.IP) bool {
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() &&
		!ip.IsUnspecified() && !isSharedAddressSpace(ip)
}

// isSharedAddressSpace reports 100.64.0.0/10 (carrier-grade NAT, also Tailscale).
func isSharedAddressSpace(ip net.IP) bool {
	ip4 := ip.To4()
	return ip4 != nil && ip4[0] == 100 && ip4[1]&0xC0 == 64
}
