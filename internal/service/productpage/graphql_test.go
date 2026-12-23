package productpage_test

import (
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
