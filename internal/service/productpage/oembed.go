package productpage

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"gothreads/internal/service"
)

const maxOEmbedBytes = 512 << 10

type oEmbed struct {
	Title        string        `json:"title"`
	Description  string        `json:"description"`
	Brand        string        `json:"brand"`
	ThumbnailURL string        `json:"thumbnail_url"`
	Offers       []oEmbedOffer `json:"offers"`
}

type oEmbedOffer struct {
	Price        float64 `json:"price"`
	CurrencyCode string  `json:"currency_code"`
}

// Shopify serves product data at <product url>.oembed, and bot protection on the HTML page often skips it.
func (c *Client) fetchOEmbed(ctx context.Context, u *url.URL) (service.ProductPage, error) {
	endpoint := *u
	endpoint.Path = fmt.Sprintf("%s.oembed", strings.TrimSuffix(u.Path, "/"))
	endpoint.RawPath = ""
	endpoint.Fragment = ""

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return service.ProductPage{}, fmt.Errorf("failed to build oembed request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return service.ProductPage{}, fmt.Errorf("failed to fetch oembed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return service.ProductPage{}, fmt.Errorf("failed to fetch oembed: %w", statusError(resp.StatusCode))
	}

	var o oEmbed
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxOEmbedBytes)).Decode(&o); err != nil {
		return service.ProductPage{}, fmt.Errorf("failed to decode oembed: %w", err)
	}

	d := service.ProductDetails{
		Title:       strings.TrimSpace(o.Title),
		Brand:       strings.TrimSpace(o.Brand),
		Description: htmlText(o.Description),
		ImageURLs:   cleanImageURLs([]string{o.ThumbnailURL}, u),
	}
	if len(o.Offers) > 0 {
		d.Price = parseMoney(strconv.FormatFloat(o.Offers[0].Price, 'f', -1, 64), o.Offers[0].CurrencyCode)
	}
	if d.Empty() {
		return service.ProductPage{}, fmt.Errorf("failed to read oembed: %w", service.ErrProductPageUnavailable)
	}
	return service.ProductPage{Details: d, Text: summary(page{}, d, careEvidence{})}, nil
}

func htmlText(s string) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	for {
		switch z.Next() {
		case html.ErrorToken:
			return strings.Join(strings.Fields(b.String()), " ")
		case html.TextToken:
			b.Write(z.Text())
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			b.WriteByte(' ')
		}
	}
}
