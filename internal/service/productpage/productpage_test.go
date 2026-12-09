package productpage_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/productpage"
)

func TestUnitClient_Scrape(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		contentType string
		status      int
		body        string
		want        service.ProductDetails
		wantErr     error
	}{
		{
			name: "json-ld product",
			body: `<html><head><title>Ignored</title><script type="application/ld+json">
				{"@context":"https://schema.org","@type":"Product","name":"Oxford Shirt","brand":{"@type":"Brand","name":"Uniqlo"},
				 "offers":{"@type":"Offer","price":"29.90","priceCurrency":"GBP"}}</script></head></html>`,
			want: service.ProductDetails{Title: "Oxford Shirt", Brand: "Uniqlo", Price: &service.Money{Minor: 2990, Currency: "GBP"}},
		},
		{
			name: "json-ld in @graph with numeric price and offer list",
			body: `<script type="application/ld+json">{"@graph":[{"@type":"WebPage"},{"@type":["Product"],"name":"Chinos","brand":"Gap",
				"offers":[{"price":45,"priceCurrency":"usd"}]}]}</script>`,
			want: service.ProductDetails{Title: "Chinos", Brand: "Gap", Price: &service.Money{Minor: 4500, Currency: "USD"}},
		},
		{
			name: "open graph and product meta tags",
			body: `<head><meta property="og:title" content="Linen Blazer &amp; Co"><meta property="product:brand" content="Zara">
				<meta property="product:price:amount" content="1.299,95"><meta property="product:price:currency" content="EUR"></head>`,
			want: service.ProductDetails{Title: "Linen Blazer & Co", Brand: "Zara", Price: &service.Money{Minor: 129995, Currency: "EUR"}},
		},
		{
			name: "json-ld fills gaps from meta",
			body: `<meta property="og:title" content="OG name"><meta property="product:price:amount" content="£79">
				<meta property="product:price:currency" content="GBP"><script type="application/ld+json">{"@type":"Product","name":"LD name"}</script>`,
			want: service.ProductDetails{Title: "LD name", Price: &service.Money{Minor: 7900, Currency: "GBP"}},
		},
		{
			name: "only a title",
			body: `<html><head><title> Plain Tee | Shop </title></head></html>`,
			want: service.ProductDetails{Title: "Plain Tee | Shop"},
		},
		{
			name: "broken json-ld and price without currency",
			body: `<script type="application/ld+json">{nope</script><meta name="product:price:amount" content="10">`,
			want: service.ProductDetails{},
		},
		{name: "not found", status: http.StatusNotFound, wantErr: service.ErrProductPageUnavailable},
		{name: "not html", contentType: "application/pdf", body: "%PDF", wantErr: service.ErrProductPageUnavailable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Contains(t, r.Header.Get("User-Agent"), "gothreads")
				ct := tt.contentType
				if ct == "" {
					ct = "text/html; charset=utf-8"
				}
				w.Header().Set("Content-Type", ct)
				if tt.status != 0 {
					w.WriteHeader(tt.status)
				}
				_, _ = w.Write([]byte(tt.body))
			}))
			t.Cleanup(srv.Close)

			client := productpage.NewClient(productpage.NewClientInput{Timeout: 5 * time.Second, AllowPrivate: true})
			got, err := client.Scrape(t.Context(), srv.URL+"/p/1")

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitClient_ScrapeRejects(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<title>internal</title>`))
	}))
	t.Cleanup(srv.Close)
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
	}))
	t.Cleanup(redirect.Close)

	tests := []struct {
		name         string
		url          string
		allowPrivate bool
		wantErr      error
	}{
		{name: "not a url", url: "::nope", wantErr: service.ErrInvalidProductURL},
		{name: "ftp scheme", url: "ftp://example.com/x", wantErr: service.ErrInvalidProductURL},
		{name: "no host", url: "https:///x", wantErr: service.ErrInvalidProductURL},
		{name: "loopback blocked", url: srv.URL, wantErr: service.ErrProductPageUnavailable},
		{name: "private ip blocked", url: "http://10.0.0.1/", wantErr: service.ErrProductPageUnavailable},
		{name: "cgnat ip blocked", url: "http://100.64.1.2/", wantErr: service.ErrProductPageUnavailable},
		{name: "localhost name blocked", url: strings.Replace(srv.URL, "127.0.0.1", "localhost", 1), wantErr: service.ErrProductPageUnavailable},
		{name: "redirect to another scheme", url: redirect.URL, allowPrivate: true, wantErr: service.ErrProductPageUnavailable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := productpage.NewClient(productpage.NewClientInput{Timeout: 2 * time.Second, AllowPrivate: tt.allowPrivate})
			_, err := client.Scrape(t.Context(), tt.url)
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}
