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
	"gothreads/internal/service/imageprocessing"
	"gothreads/internal/webbotauth"
)

const (
	maxPageBytes  = 2 << 20
	maxImageBytes = service.MaxProductImageBytes
	maxRedirects  = 5
	userAgent     = "Mozilla/5.0 (compatible; gothreads/1.0; +https://gothreads.haseebmajid.dev)"
)

var errBlockedAddress = errors.New("address is not public")

type Client struct {
	httpClient *http.Client
	renderCare careRenderer
}

type NewClientInput struct {
	Timeout      time.Duration
	AllowPrivate bool
	CareBrowser  CareBrowserConfig
	Signer       *webbotauth.Signer
}

func NewClient(input NewClientInput) *Client {
	dialer := &net.Dialer{Timeout: input.Timeout}
	if !input.AllowPrivate {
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
	var rt http.RoundTripper = transport
	if input.Signer != nil {
		rt = input.Signer.Wrap(rt)
	}
	client := &Client{httpClient: &http.Client{
		Timeout:   input.Timeout,
		Transport: rt,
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
	if input.CareBrowser.Chromium != "" && input.CareBrowser.Bwrap != "" {
		client.renderCare = newCareRenderer(input.CareBrowser, input.Signer)
	}
	return client
}

func (c *Client) Scrape(ctx context.Context, rawURL string) (service.ProductDetails, error) {
	u, err := parseURL(rawURL)
	if err != nil {
		return service.ProductDetails{}, err
	}
	if handle, ok := productHandle(u); ok {
		if details, gerr := c.fetchProductGraphQL(ctx, u, handle); gerr == nil {
			return details, nil
		}
	}
	page, err := c.scrapePage(ctx, rawURL, scrapeOptions{})
	if err != nil {
		return service.ProductDetails{}, err
	}
	return page.Details, nil
}

func (c *Client) ScrapePage(ctx context.Context, rawURL string) (service.ProductPage, error) {
	return c.scrapePage(ctx, rawURL, scrapeOptions{render: true, graphQLFallback: true})
}

type scrapeOptions struct {
	render          bool
	graphQLFallback bool
}

func (c *Client) scrapePage(ctx context.Context, rawURL string, opts scrapeOptions) (service.ProductPage, error) {
	u, err := parseURL(rawURL)
	if err != nil {
		return service.ProductPage{}, err
	}

	result, err := c.fetchPage(ctx, u, opts.render)
	var status statusError
	if errors.As(err, &status) {
		if handle, ok := productHandle(u); ok && opts.graphQLFallback {
			if d, gerr := c.fetchProductGraphQL(ctx, u, handle); gerr == nil {
				return service.ProductPage{Details: d, Text: summary(page{}, d, careEvidence{})}, nil
			}
		}
		if fallback, oerr := c.fetchOEmbed(ctx, u); oerr == nil {
			return fallback, nil
		}
	}
	return result, err
}

func (c *Client) ParsePage(sourceURL, rawHTML string) (service.ProductPage, error) {
	u, err := parseURL(sourceURL)
	if err != nil {
		return service.ProductPage{}, err
	}
	details, text, err := parse(io.LimitReader(strings.NewReader(rawHTML), maxPageBytes), u)
	if err != nil {
		return service.ProductPage{}, fmt.Errorf("failed to parse pasted page: %w: %w", service.ErrProductPageUnavailable, err)
	}
	return service.ProductPage{Details: details, Text: text}, nil
}

type statusError = service.HTTPStatusError

var errProductPageStatus = errors.New("product page returned an error status")

func statusReason(code int) error {
	switch code {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return service.ErrProductPageBlocked
	case http.StatusNotFound, http.StatusGone:
		return service.ErrProductPageNotFound
	default:
		return errProductPageStatus
	}
}

func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func parseURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, service.ErrInvalidProductURL
	}
	return u, nil
}

func (c *Client) fetchPage(ctx context.Context, u *url.URL, render bool) (service.ProductPage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return service.ProductPage{}, fmt.Errorf("failed to build product page request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "en-GB,en;q=0.9")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
			return service.ProductPage{}, fmt.Errorf("failed to fetch product page: %w: %w: %w", service.ErrProductPageUnavailable, service.ErrProductPageTimeout, err)
		}
		return service.ProductPage{}, fmt.Errorf("failed to fetch product page: %w: %w", service.ErrProductPageUnavailable, err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return service.ProductPage{}, fmt.Errorf("failed to fetch product page: %w: %w: %w", service.ErrProductPageUnavailable, statusReason(resp.StatusCode), statusError(resp.StatusCode))
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.Contains(ct, "html") {
		_ = resp.Body.Close()
		return service.ProductPage{}, fmt.Errorf("failed to fetch product page: %w: content type %q", service.ErrProductPageUnavailable, ct)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes))
	_ = resp.Body.Close()
	if err != nil {
		return service.ProductPage{}, fmt.Errorf("failed to read product HTML: %w: %w", service.ErrProductPageUnavailable, err)
	}

	base := resp.Request.URL
	source := documentSource{base: base, variantID: firstNonEmpty(variantID(base), variantID(u))}
	if source.variantID != "" && isShopifyPage(resp, raw) {
		source.variant = c.fetchShopifyVariant(ctx, shopifyVariantRequest{url: base, id: source.variantID})
	}
	page, evidence, err := parseDocument(raw, source)
	if err != nil {
		return service.ProductPage{}, fmt.Errorf("failed to parse product page: %w: %w", service.ErrProductPageUnavailable, err)
	}
	if render && c.renderCare != nil && evidence.missing() {
		ctx, cancel := context.WithTimeout(ctx, careRenderTimeout)
		defer cancel()
		if rendered, err := c.renderCare(ctx, resp.Request.URL, evidence); err == nil {
			var extra careEvidence
			if len(evidence.materials) == 0 {
				extra.materials = rendered.materials
			}
			if len(evidence.care) == 0 {
				extra.care = rendered.care
			}
			var prefix strings.Builder
			writeCareEvidence(&prefix, extra)
			page.Text = fmt.Sprintf("%s%s", prefix.String(), page.Text)
		}
	}
	return page, nil
}

func (c *Client) FetchImage(ctx context.Context, rawURL string) ([]byte, string, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, "", service.ErrInvalidProductURL
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", fmt.Errorf("failed to build image request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "image/avif,image/webp,image/jpeg,image/png")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
			return nil, "", fmt.Errorf("failed to fetch product image: %w: %w: %w", service.ErrProductPageUnavailable, service.ErrProductPageTimeout, err)
		}
		return nil, "", fmt.Errorf("failed to fetch product image: %w: %w", service.ErrProductPageUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("failed to fetch product image: %w: %w: %w", service.ErrProductPageUnavailable, statusReason(resp.StatusCode), statusError(resp.StatusCode))
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("failed to read product image: %w", err)
	}
	if len(data) > maxImageBytes {
		return nil, "", fmt.Errorf("failed to fetch product image: %w: %w: larger than %d bytes", service.ErrProductPageUnavailable, service.ErrProductImageTooLarge, maxImageBytes)
	}

	contentType := resp.Header.Get("Content-Type")
	if i := strings.IndexByte(contentType, ';'); i >= 0 {
		contentType = contentType[:i]
	}
	contentType = strings.TrimSpace(strings.ToLower(contentType))
	if imageprocessing.IsAVIF(data) {
		data, err = imageprocessing.NormalizeUpload(data)
		if err != nil {
			return nil, "", fmt.Errorf("failed to fetch product image: %w: %w", service.ErrProductPageUnavailable, err)
		}
		contentType = http.DetectContentType(data)
	}
	if !supportedImageType(contentType) {
		contentType = http.DetectContentType(data)
	}
	if !supportedImageType(contentType) {
		return nil, "", fmt.Errorf("failed to fetch product image: %w: unsupported content type %q", service.ErrProductPageUnavailable, contentType)
	}
	return data, contentType, nil
}

func supportedImageType(contentType string) bool {
	switch contentType {
	case "image/jpeg", "image/png", "image/webp":
		return true
	}
	return false
}

func isPublic(ip net.IP) bool {
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() &&
		!ip.IsUnspecified() && !isSharedAddressSpace(ip)
}

func isSharedAddressSpace(ip net.IP) bool {
	ip4 := ip.To4()
	return ip4 != nil && ip4[0] == 100 && ip4[1]&0xC0 == 64
}
