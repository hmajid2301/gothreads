package productpage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const shopifyAjaxTimeout = time.Second

type shopifyProduct struct {
	Images  []string `json:"images"`
	Options []struct {
		Name     string `json:"name"`
		Position int    `json:"position"`
	} `json:"options"`
	Variants []struct {
		ID            json.Number `json:"id"`
		Options       []string    `json:"options"`
		FeaturedImage struct {
			Src string `json:"src"`
		} `json:"featured_image"`
	} `json:"variants"`
}

type shopifySelection struct {
	colour        string
	featuredImage string
	gallery       []string
}

type shopifyVariantRequest struct {
	url *url.URL
	id  string
}

func isShopifyPage(resp *http.Response, raw []byte) bool {
	host := strings.TrimSuffix(strings.ToLower(resp.Request.URL.Hostname()), ".")
	return strings.HasSuffix(host, ".myshopify.com") ||
		resp.Header.Get("X-Shopify-Shop-ID") != "" ||
		bytes.Contains(raw, []byte("Shopify.shop =")) ||
		bytes.Contains(raw, []byte("Shopify.shop=")) ||
		bytes.Contains(raw, []byte("cdn.shopify.com/shopifycloud/"))
}

func (c *Client) fetchShopifyVariant(ctx context.Context, input shopifyVariantRequest) shopifySelection {
	path := strings.TrimSuffix(input.url.Path, "/")
	_, handle, ok := strings.Cut(path, "/products/")
	if input.id == "" || !ok || handle == "" || strings.Contains(handle, "/") {
		return shopifySelection{}
	}

	endpoint := url.URL{Scheme: input.url.Scheme, Host: input.url.Host, Path: fmt.Sprintf("%s.js", path)}
	ctx, cancel := context.WithTimeout(ctx, shopifyAjaxTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return shopifySelection{}
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return shopifySelection{}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return shopifySelection{}
	}

	var product shopifyProduct
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxPageBytes)).Decode(&product); err != nil {
		return shopifySelection{}
	}
	return product.selectVariant(input.id)
}

func (p shopifyProduct) selectVariant(id string) shopifySelection {
	for _, v := range p.Variants {
		if v.ID.String() != id {
			continue
		}
		selection := shopifySelection{featuredImage: v.FeaturedImage.Src, gallery: p.Images}
		for _, opt := range p.Options {
			if isColourOption(opt.Name) && opt.Position > 0 && opt.Position <= len(v.Options) {
				selection.colour = strings.TrimSpace(v.Options[opt.Position-1])
				break
			}
		}
		return selection
	}
	return shopifySelection{}
}
