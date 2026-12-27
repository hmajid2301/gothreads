package productpage_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/productpage"
)

func TestUnitClient_ScrapePageShopifyVariant(t *testing.T) {
	t.Parallel()

	product, err := os.ReadFile("testdata/shopify-crew.json")
	require.NoError(t, err)

	tests := []struct {
		name         string
		query        string
		redirect     bool
		nonShopify   bool
		matchedHTML  bool
		stall        bool
		jsonStatus   int
		jsonReplacer *strings.Replacer
		wantColour   string
		wantImage    string
	}{
		{name: "second variant", query: "?variant=48730045123452", wantColour: "Black", wantImage: "crew-black.jpg"},
		{name: "redirect drops variant query", query: "?variant=48730045123453", redirect: true, wantColour: "Charcoal", wantImage: "crew-charcoal.jpg"},
		{name: "variant without image uses product gallery", query: "?variant=48730045123454", wantColour: "Navy", wantImage: "crew-white.jpg"},
		{name: "unknown variant keeps page defaults", query: "?variant=999", wantColour: "White", wantImage: "page-white.jpg"},
		{name: "no variant keeps page defaults", wantColour: "White", wantImage: "page-white.jpg"},
		{name: "unavailable JSON keeps page defaults", query: "?variant=48730045123452", jsonStatus: http.StatusNotFound, wantColour: "White", wantImage: "page-white.jpg"},
		{name: "stalled JSON keeps page defaults", query: "?variant=48730045123452", stall: true, wantColour: "White", wantImage: "page-white.jpg"},
		{name: "non-Shopify product is not probed", query: "?variant=48730045123452", nonShopify: true, wantColour: "White", wantImage: "page-white.jpg"},
		{name: "variant without featured image keeps matched HTML image", query: "?variant=48730045123454", matchedHTML: true, wantColour: "Navy", wantImage: "/products/images/navy.jpg"},
		{name: "unusable featured image keeps matched HTML image", query: "?variant=48730045123454", matchedHTML: true, jsonReplacer: strings.NewReplacer(`"featured_image": null`, `"featured_image": {"src": "data:image/png,invalid"}`), wantColour: "Navy", wantImage: "/products/images/navy.jpg"},
		{name: "failed Ajax after redirect keeps matched HTML variant", query: "?variant=48730045123454", redirect: true, matchedHTML: true, jsonStatus: http.StatusNotFound, wantColour: "Navy", wantImage: "/en-gb/products/images/navy.jpg"},
		{name: "Color option is recognized", query: "?variant=48730045123452", jsonReplacer: strings.NewReplacer(`"Colour"`, `"Color"`), wantColour: "Black", wantImage: "crew-black.jpg"},
		{name: "absent colour option keeps HTML colour", query: "?variant=48730045123452", jsonReplacer: strings.NewReplacer(shopifyColourOption, ""), wantColour: "White", wantImage: "crew-black.jpg"},
		{name: "renamed colour option keeps HTML colour", query: "?variant=48730045123452", jsonReplacer: strings.NewReplacer(`"Colour"`, `"Shade"`), wantColour: "White", wantImage: "crew-black.jpg"},
		{name: "malformed JSON keeps page defaults", query: "?variant=48730045123452", jsonReplacer: strings.NewReplacer(`"variants": [`, `"variants": [!`), wantColour: "White", wantImage: "page-white.jpg"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			const productPath = "/products/standard-crew"
			finalPath := productPath
			if tt.redirect {
				finalPath = "/en-gb/products/standard-crew"
			}
			ajaxPath := fmt.Sprintf("%s.js", finalPath)
			var storefrontScript string
			if !tt.nonShopify {
				storefrontScript = `<script>Shopify.shop = "threads.myshopify.com";</script>`
			}
			body := fmt.Sprintf(shopifyCrewPage, storefrontScript)
			if tt.matchedHTML {
				body = strings.Replace(body, `"sku": "CREW-BLACK-L"`, shopifyNavyVariant, 1)
			}
			jsonBody := string(product)
			if tt.jsonReplacer != nil {
				jsonBody = tt.jsonReplacer.Replace(jsonBody)
			}

			var requestedAjax atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == ajaxPath:
					requestedAjax.Store(true)
					if tt.jsonStatus != 0 {
						w.WriteHeader(tt.jsonStatus)
						return
					}
					w.Header().Set("Content-Type", "application/json")
					if tt.stall {
						_, _ = fmt.Fprint(w, "{")
						_ = http.NewResponseController(w).Flush()
						<-r.Context().Done()
						return
					}
					_, _ = fmt.Fprint(w, jsonBody)
				case tt.redirect && r.URL.Path == productPath:
					http.Redirect(w, r, finalPath, http.StatusFound)
				case r.URL.Path == finalPath:
					w.Header().Set("Content-Type", "text/html")
					if tt.stall {
						_ = http.NewResponseController(w).Flush()
						// Keep the full HTML out of the transport's initial read buffer.
						_, _ = fmt.Fprint(w, strings.Repeat(" ", 8<<10))
					}
					_, _ = fmt.Fprint(w, body)
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(srv.Close)
			client := productpage.NewClient(productpage.NewClientInput{Timeout: 3 * time.Second, AllowPrivate: true})

			page, err := client.ScrapePage(t.Context(), fmt.Sprintf("%s%s%s", srv.URL, productPath, tt.query))
			require.NoError(t, err)

			assert.Equal(t, tt.query != "" && !tt.nonShopify, requestedAjax.Load())
			imageURL := fmt.Sprintf("http://cdn.shopify.com/files/%s", tt.wantImage)
			if tt.wantImage == "page-white.jpg" {
				imageURL = "http://images.example.test/page-white.jpg"
			} else if strings.HasPrefix(tt.wantImage, "/") {
				imageURL = fmt.Sprintf("%s%s", srv.URL, tt.wantImage)
			}
			assert.Equal(t, "Standard Crew", page.Details.Title)
			assert.Equal(t, tt.wantColour, page.Details.Color)
			require.NotEmpty(t, page.Details.ImageURLs)
			assert.Equal(t, imageURL, page.Details.ImageURLs[0])
			assert.Contains(t, page.Text, fmt.Sprintf("Colour: %s\nImage: %s", tt.wantColour, imageURL))
		})
	}
}

const (
	shopifyColourOption = `,
    {"name": "Colour", "position": 2, "values": ["White", "Black", "Charcoal", "Navy"]}`
	shopifyNavyVariant = `"productID": "48730045123454", "color": "Navy", "image": "images/navy.jpg"`
)

const shopifyCrewPage = `<html><head>%s<script type="application/ld+json">
{
  "@type": "ProductGroup",
  "name": "Standard Crew",
  "hasVariant": [
    {"@type": "Product", "sku": "CREW-WHITE-M", "color": "White", "image": "//images.example.test/page-white.jpg"},
    {"@type": "Product", "sku": "CREW-BLACK-L"}
  ]
}
</script></head></html>`
