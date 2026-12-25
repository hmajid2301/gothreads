package productpage_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/productpage"
)

const graphQLProductResponse = `{"data":{"product":{"title":"Unisex Logo T-shirt","vendor":"Yes Friends","productType":"Tops","description":"A tee.","priceRange":{"minVariantPrice":{"amount":"8.0","currencyCode":"GBP"}},"images":{"nodes":[{"url":"https://cdn.example.com/a.jpg"},{"url":"https://cdn.example.com/b.jpg"}]},"options":[{"name":"Colour","values":["Orange Logo"]},{"name":"Size","values":["M"]}]}}}`

func TestUnitClient_ScrapeGraphQLFastPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		url         string
		graphQL     string
		graphQLErr  bool
		productNull bool
		want        service.ProductDetails
		wantHTMLHit bool
	}{
		{
			name:    "shopify product uses graphql and skips html",
			url:     "/products/womens-fairtrade-organic-orange-logo-t-shirt",
			graphQL: graphQLProductResponse,
			want: service.ProductDetails{
				Title:       "Unisex Logo T-shirt",
				Brand:       "Yes Friends",
				Description: "A tee.",
				Category:    "Tops",
				Color:       "Orange Logo",
				Price:       &service.Money{Minor: 800, Currency: "GBP"},
				ImageURLs:   []string{"https://cdn.example.com/a.jpg", "https://cdn.example.com/b.jpg"},
			},
			wantHTMLHit: false,
		},
		{
			name:        "graphql product null falls back to html",
			url:         "/products/missing",
			productNull: true,
			want:        service.ProductDetails{Title: "HTML Title"},
			wantHTMLHit: true,
		},
		{
			name:        "graphql errors fall back to html",
			url:         "/products/broken",
			graphQLErr:  true,
			want:        service.ProductDetails{Title: "HTML Title"},
			wantHTMLHit: true,
		},
		{
			name:        "non shopify url skips graphql",
			url:         "/p/1",
			want:        service.ProductDetails{Title: "HTML Title"},
			wantHTMLHit: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var htmlHits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost && r.URL.Path == "/api/2026-10/graphql.json" {
					w.Header().Set("Content-Type", "application/json")
					switch {
					case tt.graphQLErr:
						_, _ = w.Write([]byte(`{"data":null,"errors":[{"message":"boom"}]}`))
					case tt.productNull:
						_, _ = w.Write([]byte(`{"data":{"product":null}}`))
					default:
						_, _ = w.Write([]byte(tt.graphQL))
					}
					return
				}
				htmlHits.Add(1)
				w.Header().Set("Content-Type", "text/html")
				_, _ = w.Write([]byte(`<html><head><title>HTML Title</title></head></html>`))
			}))
			t.Cleanup(srv.Close)

			client := productpage.NewClient(productpage.NewClientInput{Timeout: 5 * time.Second, AllowPrivate: true})
			got, err := client.Scrape(t.Context(), srv.URL+tt.url)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			if tt.wantHTMLHit {
				assert.NotZero(t, htmlHits.Load())
			} else {
				assert.Zero(t, htmlHits.Load())
			}
		})
	}
}

func TestUnitClient_ScrapeGraphQLVariant(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		url           string
		variant       string
		wantVariantID string
		want          service.ProductDetails
	}{
		{
			name:          "variant picks its colour price and photos",
			url:           "/products/graphic-tee?variant=222",
			variant:       `{"image":{"url":"https://cdn.example.com/ecru-1.jpg","altText":""},"selectedOptions":[{"name":"colour","value":"Washed Ecru"},{"name":"Size","value":"M"}],"price":{"amount":"35.0","currencyCode":"GBP"},"product":{"handle":"graphic-tee"}}`,
			wantVariantID: "gid://shopify/ProductVariant/222",
			want: service.ProductDetails{
				Title:     "Graphic Tee",
				Brand:     "Yes Friends",
				Category:  "Tops",
				Color:     "Washed Ecru",
				Price:     &service.Money{Minor: 3500, Currency: "GBP"},
				ImageURLs: []string{"https://cdn.example.com/ecru-1.jpg", "https://cdn.example.com/washed-ecru-2.jpg", "https://cdn.example.com/back.jpg", "https://cdn.example.com/size-guide.jpg"},
			},
		},
		{
			name:          "variant without image ranks its colour first",
			url:           "/products/graphic-tee?variant=333",
			variant:       `{"image":null,"selectedOptions":[{"name":"Color","value":"Washed Black"}],"price":{"amount":"30.0","currencyCode":"GBP"},"product":{"handle":"graphic-tee"}}`,
			wantVariantID: "gid://shopify/ProductVariant/333",
			want: service.ProductDetails{
				Title:     "Graphic Tee",
				Brand:     "Yes Friends",
				Category:  "Tops",
				Color:     "Washed Black",
				Price:     &service.Money{Minor: 3000, Currency: "GBP"},
				ImageURLs: []string{"https://cdn.example.com/black-1.jpg", "https://cdn.example.com/tee-alt.jpg", "https://cdn.example.com/back.jpg", "https://cdn.example.com/size-guide.jpg"},
			},
		},
		{
			name:          "variant without colour keeps product order behind its image",
			url:           "/products/graphic-tee?variant=444",
			variant:       `{"image":{"url":"https://cdn.example.com/back.jpg"},"selectedOptions":[{"name":"Size","value":"M"}],"price":{"amount":"32.0","currencyCode":"GBP"},"product":{"handle":"graphic-tee"}}`,
			wantVariantID: "gid://shopify/ProductVariant/444",
			want: service.ProductDetails{
				Title:     "Graphic Tee",
				Brand:     "Yes Friends",
				Category:  "Tops",
				Color:     "Washed Black",
				Price:     &service.Money{Minor: 3200, Currency: "GBP"},
				ImageURLs: []string{"https://cdn.example.com/back.jpg", "https://cdn.example.com/black-1.jpg", "https://cdn.example.com/tee-alt.jpg", "https://cdn.example.com/ecru-1.jpg", "https://cdn.example.com/washed-ecru-2.jpg", "https://cdn.example.com/size-guide.jpg"},
			},
		},
		{
			name:          "unknown variant keeps product defaults",
			url:           "/products/graphic-tee?variant=999",
			variant:       `null`,
			wantVariantID: "gid://shopify/ProductVariant/999",
			want:          graphicTeeDefaults(),
		},
		{
			name:          "node that is not a variant keeps product defaults",
			url:           "/products/graphic-tee?variant=555",
			variant:       `{}`,
			wantVariantID: "gid://shopify/ProductVariant/555",
			want:          graphicTeeDefaults(),
		},
		{
			name:          "variant from another product keeps product defaults",
			url:           "/products/graphic-tee?variant=666",
			variant:       `{"image":{"url":"https://cdn.example.com/other.jpg"},"selectedOptions":[{"name":"Colour","value":"Red"}],"price":{"amount":"9.0","currencyCode":"GBP"},"product":{"handle":"other"}}`,
			wantVariantID: "gid://shopify/ProductVariant/666",
			want:          graphicTeeDefaults(),
		},
		{
			name: "no variant param keeps product defaults",
			url:  "/products/graphic-tee",
			want: graphicTeeDefaults(),
		},
		{
			name: "non numeric variant is ignored",
			url:  "/products/graphic-tee?variant=abc",
			want: graphicTeeDefaults(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var gotVariantID atomic.Value
			gotVariantID.Store("")
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				var req struct {
					Variables map[string]string `json:"variables"`
				}
				_ = json.NewDecoder(r.Body).Decode(&req)
				gotVariantID.Store(req.Variables["variantId"])
				w.Header().Set("Content-Type", "application/json")
				variant := ""
				if tt.variant != "" {
					variant = fmt.Sprintf(`,"variant":%s`, tt.variant)
				}
				_, _ = fmt.Fprintf(w, `{"data":{"product":%s%s}}`, graphicTeeProduct, variant)
			}))
			t.Cleanup(srv.Close)

			client := productpage.NewClient(productpage.NewClientInput{Timeout: 5 * time.Second, AllowPrivate: true})
			got, err := client.Scrape(t.Context(), srv.URL+tt.url)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantVariantID, gotVariantID.Load())
		})
	}
}

const graphicTeeProduct = `{"title":"Graphic Tee","vendor":"Yes Friends","productType":"Tops","description":"",
	"priceRange":{"minVariantPrice":{"amount":"30.0","currencyCode":"GBP"}},
	"images":{"nodes":[
		{"url":"https://cdn.example.com/black-1.jpg","altText":""},
		{"url":"https://cdn.example.com/tee-alt.jpg","altText":"Graphic tee in washed black"},
		{"url":"https://cdn.example.com/ecru-1.jpg","altText":null},
		{"url":"https://cdn.example.com/washed-ecru-2.jpg"},
		{"url":"https://cdn.example.com/back.jpg","altText":"Back print"},
		{"url":"https://cdn.example.com/size-guide.jpg"}
	]},
	"options":[{"name":"Colour","values":["Washed Black","Washed Ecru"]},{"name":"Size","values":["S","M"]}]}`

func graphicTeeDefaults() service.ProductDetails {
	return service.ProductDetails{
		Title:    "Graphic Tee",
		Brand:    "Yes Friends",
		Category: "Tops",
		Color:    "Washed Black",
		Price:    &service.Money{Minor: 3000, Currency: "GBP"},
		ImageURLs: []string{
			"https://cdn.example.com/black-1.jpg", "https://cdn.example.com/tee-alt.jpg", "https://cdn.example.com/ecru-1.jpg",
			"https://cdn.example.com/washed-ecru-2.jpg", "https://cdn.example.com/back.jpg", "https://cdn.example.com/size-guide.jpg",
		},
	}
}
