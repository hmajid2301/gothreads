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
	productFields        = `title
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
        altText
      }
    }
    options(first: 10) {
      name
      values
    }`
)

var (
	productQuery = fmt.Sprintf(`query Product($handle: String!) {
  product(handle: $handle) {
    %s
  }
}`, productFields)
	productVariantQuery = fmt.Sprintf(`query Product($handle: String!, $variantId: ID!) {
  product(handle: $handle) {
    %s
  }
  variant: node(id: $variantId) {
    ... on ProductVariant {
      image {
        url
        altText
      }
      selectedOptions {
        name
        value
      }
      price {
        amount
        currencyCode
      }
      product {
        handle
      }
    }
  }
}`, productFields)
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
	Variant *graphQLVariant `json:"variant"`
}

type graphQLVariant struct {
	Image           *graphQLImage           `json:"image"`
	SelectedOptions []graphQLSelectedOption `json:"selectedOptions"`
	Price           *graphQLMoney           `json:"price"`
	Product         *struct {
		Handle string `json:"handle"`
	} `json:"product"`
}

type graphQLSelectedOption struct {
	Name  string `json:"name"`
	Value string `json:"value"`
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
	URL     string `json:"url"`
	AltText string `json:"altText"`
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
	request := graphQLRequest{Query: productQuery, Variables: map[string]any{"handle": handle}}
	if id := variantID(u); id != "" {
		request.Query = productVariantQuery
		request.Variables["variantId"] = fmt.Sprintf("gid://shopify/ProductVariant/%s", id)
	}
	body, err := json.Marshal(request)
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
	details := result.Data.Product.toDetails()
	if v := result.Data.Variant; v.belongsTo(handle) {
		result.Data.Product.applyVariant(&details, v)
	}
	return details, nil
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
		if isColourOption(opt.Name) {
			if len(opt.Values) > 0 {
				d.Color = strings.TrimSpace(opt.Values[0])
			}
			break
		}
	}
	return d
}

func (v *graphQLVariant) belongsTo(handle string) bool {
	return v != nil && v.Product != nil && v.Product.Handle == handle
}

func (p *graphQLProduct) applyVariant(d *service.ProductDetails, v *graphQLVariant) {
	if v.Price != nil {
		if price := parseMoney(v.Price.Amount, v.Price.CurrencyCode); price != nil {
			d.Price = price
		}
	}

	var ranking imageRanking
	if v.Image != nil {
		ranking.variantImage = v.Image.URL
	}
	for _, opt := range v.SelectedOptions {
		if isColourOption(opt.Name) && strings.TrimSpace(opt.Value) != "" {
			ranking.colour = strings.TrimSpace(opt.Value)
			d.Color = ranking.colour
			break
		}
	}
	if ranking.colour != "" {
		for _, opt := range p.Options {
			if isColourOption(opt.Name) {
				ranking.otherColours = otherValues(opt.Values, ranking.colour)
				break
			}
		}
	}

	images := make([]productImage, 0, len(p.Images.Nodes))
	for _, img := range p.Images.Nodes {
		images = append(images, productImage{URL: img.URL, Alt: img.AltText})
	}
	d.ImageURLs = ranking.rank(images)
}
