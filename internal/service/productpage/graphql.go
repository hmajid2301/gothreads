package productpage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"gothreads/internal/service"
)

const (
	storefrontAPIVersion = "2026-10"
	productQuery         = `query Product($handle: String!) {
  product(handle: $handle) {
    title
    vendor
    productType
    description
    priceRange {
      minVariantPrice {
        amount
        currencyCode
      }
    }
    images(first: 10) {
      nodes {
        url
      }
    }
    options(first: 10) {
      name
      values
    }
  }
}`
)

type graphQLRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

type graphQLResponse struct {
	Data   graphQLData `json:"data"`
	Errors []any       `json:"errors"`
}

type graphQLData struct {
	Product *graphQLProduct `json:"product"`
}

type graphQLProduct struct {
	Title       string            `json:"title"`
	Vendor      string            `json:"vendor"`
	ProductType string            `json:"productType"`
	Description string            `json:"description"`
	PriceRange  graphQLPriceRange `json:"priceRange"`
	Images      graphQLImages     `json:"images"`
	Options     []graphQLOption   `json:"options"`
}

type graphQLPriceRange struct {
	MinVariantPrice graphQLMoney `json:"minVariantPrice"`
}

type graphQLMoney struct {
	Amount       string `json:"amount"`
	CurrencyCode string `json:"currencyCode"`
}

type graphQLImages struct {
	Nodes []graphQLImage `json:"nodes"`
}

type graphQLImage struct {
	URL string `json:"url"`
}

type graphQLOption struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

func productHandle(u *url.URL) (string, bool) {
	handle, ok := strings.CutPrefix(u.Path, "/products/")
	if !ok || handle == "" || strings.Contains(handle, "/") {
		return "", false
	}
	return handle, true
}

func (c *Client) fetchProductGraphQL(ctx context.Context, u *url.URL, handle string) (service.ProductDetails, error) {
	body, err := json.Marshal(graphQLRequest{Query: productQuery, Variables: map[string]any{"handle": handle}})
	if err != nil {
		return service.ProductDetails{}, fmt.Errorf("failed to encode graphql request: %w", err)
	}
	endpoint := &url.URL{Scheme: u.Scheme, Host: u.Host, Path: fmt.Sprintf("/api/%s/graphql.json", storefrontAPIVersion)}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return service.ProductDetails{}, fmt.Errorf("failed to build graphql request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return service.ProductDetails{}, fmt.Errorf("failed to fetch product graphql: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return service.ProductDetails{}, fmt.Errorf("failed to fetch product graphql: status %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.Contains(ct, "json") {
		return service.ProductDetails{}, fmt.Errorf("failed to fetch product graphql: content type %q", ct)
	}

	var result graphQLResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxPageBytes)).Decode(&result); err != nil {
		return service.ProductDetails{}, fmt.Errorf("failed to decode product graphql: %w", err)
	}
	if len(result.Errors) > 0 || result.Data.Product == nil {
		return service.ProductDetails{}, errors.New("product not found via graphql")
	}
	return result.Data.Product.toDetails(), nil
}

func (p *graphQLProduct) toDetails() service.ProductDetails {
	d := service.ProductDetails{
		Title:       strings.TrimSpace(p.Title),
		Brand:       strings.TrimSpace(p.Vendor),
		Description: strings.TrimSpace(p.Description),
		Category:    itemCategory(p.ProductType),
		Price:       parseMoney(p.PriceRange.MinVariantPrice.Amount, p.PriceRange.MinVariantPrice.CurrencyCode),
	}
	for _, img := range p.Images.Nodes {
		if u := strings.TrimSpace(img.URL); u != "" {
			d.ImageURLs = append(d.ImageURLs, u)
		}
	}
	for _, opt := range p.Options {
		if strings.EqualFold(opt.Name, "color") || strings.EqualFold(opt.Name, "colour") {
			if len(opt.Values) > 0 {
				d.Color = strings.TrimSpace(opt.Values[0])
			}
			break
		}
	}
	return d
}
