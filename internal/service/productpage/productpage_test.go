package productpage_test

import (
	"bytes"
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
		{name: "not found is classified", status: http.StatusNotFound, wantErr: service.ErrProductPageNotFound},
		{name: "forbidden is blocked", status: http.StatusForbidden, wantErr: service.ErrProductPageBlocked},
		{name: "rate limited is blocked", status: http.StatusTooManyRequests, wantErr: service.ErrProductPageBlocked},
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

func TestUnitClient_ScrapeTimeout(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		<-release
	}))
	t.Cleanup(func() {
		close(release)
		srv.Close()
	})

	client := productpage.NewClient(productpage.NewClientInput{Timeout: 50 * time.Millisecond, AllowPrivate: true})
	_, err := client.Scrape(t.Context(), srv.URL)
	require.ErrorIs(t, err, service.ErrProductPageTimeout)
	require.ErrorIs(t, err, service.ErrProductPageUnavailable)
}

func TestUnitClient_ScrapeExtractsRichFields(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<head>
			<meta property="og:title" content="Navy Chinos">
			<meta property="og:description" content="Slim-fit navy chinos.">
			<meta property="og:image" content="https://cdn.example.com/chinos.jpg">
			<script type="application/ld+json">{"@type":"Product","name":"Chinos","color":"Navy","material":["98% cotton","2% elastane"],"image":["https://cdn.example.com/chinos.jpg","https://cdn.example.com/chinos-2.jpg"]}</script>
		</head>`))
	}))
	t.Cleanup(srv.Close)

	client := productpage.NewClient(productpage.NewClientInput{Timeout: 5 * time.Second, AllowPrivate: true})
	got, err := client.Scrape(t.Context(), srv.URL+"/p/1")
	require.NoError(t, err)
	assert.Equal(t, service.ProductDetails{
		Title:       "Chinos",
		Description: "Slim-fit navy chinos.",
		Color:       "Navy",
		Materials:   []service.Material{{Name: "Cotton", Percent: ptr(98)}, {Name: "Elastane", Percent: ptr(2)}},
		ImageURLs:   []string{"https://cdn.example.com/chinos.jpg", "https://cdn.example.com/chinos-2.jpg"},
	}, got)
}

func TestUnitClient_ScrapePageIncludesText(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<title> Wool Overcoat </title><meta property="product:brand" content="Cos">`))
	}))
	t.Cleanup(srv.Close)

	client := productpage.NewClient(productpage.NewClientInput{Timeout: 5 * time.Second, AllowPrivate: true})
	page, err := client.ScrapePage(t.Context(), srv.URL+"/p/1")
	require.NoError(t, err)
	assert.Equal(t, "Wool Overcoat", page.Details.Title)
	assert.Equal(t, "Cos", page.Details.Brand)
	assert.Contains(t, page.Text, "Title: Wool Overcoat")
	assert.Contains(t, page.Text, "Brand: Cos")
}

func TestUnitClient_ScrapePageCapturesCareText(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<title> Wool Overcoat </title><body><h1>Wool Overcoat</h1><p>Machine wash cold. Do not tumble dry.</p></body>`))
	}))
	t.Cleanup(srv.Close)

	client := productpage.NewClient(productpage.NewClientInput{Timeout: 5 * time.Second, AllowPrivate: true})
	page, err := client.ScrapePage(t.Context(), srv.URL+"/p/1")
	require.NoError(t, err)
	assert.Contains(t, page.Text, "Page text:")
	assert.Contains(t, page.Text, "Machine wash cold.")
	assert.Contains(t, page.Text, "Do not tumble dry.")
}

func TestUnitClient_FetchImage(t *testing.T) {
	t.Parallel()

	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 1, 2, 3}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	}))
	t.Cleanup(srv.Close)

	client := productpage.NewClient(productpage.NewClientInput{Timeout: 5 * time.Second, AllowPrivate: true})
	data, ct, err := client.FetchImage(t.Context(), srv.URL+"/img.png")
	require.NoError(t, err)
	assert.Equal(t, png, data)
	assert.Equal(t, "image/png", ct)
}

func TestUnitClient_FetchImageErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		status     int
		wantErr    error
		wantStatus int
	}{
		{name: "not found keeps its status", status: http.StatusNotFound, wantErr: service.ErrProductPageNotFound, wantStatus: http.StatusNotFound},
		{name: "forbidden is blocked", status: http.StatusForbidden, wantErr: service.ErrProductPageBlocked, wantStatus: http.StatusForbidden},
		{name: "server error keeps its status", status: http.StatusInternalServerError, wantErr: service.ErrProductPageUnavailable, wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
			}))
			t.Cleanup(srv.Close)
			client := productpage.NewClient(productpage.NewClientInput{Timeout: 5 * time.Second, AllowPrivate: true})

			_, _, err := client.FetchImage(t.Context(), srv.URL+"/gone.png")

			require.ErrorIs(t, err, tt.wantErr)
			require.ErrorIs(t, err, service.ErrProductPageUnavailable)
			var status service.HTTPStatusError
			require.ErrorAs(t, err, &status)
			assert.Equal(t, tt.wantStatus, int(status))
		})
	}
}

func TestUnitClient_FetchImageSizeLimit(t *testing.T) {
	t.Parallel()

	const limit = 10 << 20
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	tests := []struct {
		name    string
		size    int
		wantErr bool
	}{
		{name: "exactly the limit is kept whole", size: limit},
		{name: "one byte over is too large", size: limit + 1, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body := append(bytes.Clone(png), make([]byte, tt.size-len(png))...)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write(body)
			}))
			t.Cleanup(srv.Close)
			client := productpage.NewClient(productpage.NewClientInput{Timeout: 5 * time.Second, AllowPrivate: true})

			data, _, err := client.FetchImage(t.Context(), srv.URL+"/big.png")

			if tt.wantErr {
				require.ErrorIs(t, err, service.ErrProductImageTooLarge)
				require.ErrorIs(t, err, service.ErrProductPageUnavailable)
				return
			}
			require.NoError(t, err)
			assert.Len(t, data, tt.size)
		})
	}
}

func TestUnitClient_FetchImageConvertsAVIF(t *testing.T) {
	t.Parallel()

	avifData, err := os.ReadFile("testdata/avif.jpg")
	require.NoError(t, err)
	tests := []struct {
		name   string
		header string
	}{
		{name: "labelled avif", header: "image/avif"},
		{name: "avif mislabelled as jpeg", header: "image/jpeg"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tt.header)
				_, _ = w.Write(avifData)
			}))
			t.Cleanup(srv.Close)
			client := productpage.NewClient(productpage.NewClientInput{Timeout: 5 * time.Second, AllowPrivate: true})

			data, ct, err := client.FetchImage(t.Context(), srv.URL+"/chino.jpg")

			require.NoError(t, err)
			assert.Equal(t, "image/jpeg", ct)
			assert.Equal(t, "image/jpeg", http.DetectContentType(data))
		})
	}
}

func TestUnitClient_ScrapeOEmbedFallback(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		pageStatus int
		oembed     string
		want       service.ProductDetails
		wantErr    error
	}{
		{
			name:       "blocked page falls back to shopify oembed",
			pageStatus: http.StatusTooManyRequests,
			oembed: `{"title":"Alnö Monochrome II – Dark Brown Suede","brand":"Myrqvist","description":"<p>Soft suede\nsneaker.</p><p>Slip-on.</p>",
				"offers":[{"price":249.0,"currency_code":"EUR"}],"thumbnail_url":"//cdn.shopify.com/files/alno.jpg?v=1"}`,
			want: service.ProductDetails{
				Title:       "Alnö Monochrome II – Dark Brown Suede",
				Brand:       "Myrqvist",
				Description: "Soft suede sneaker. Slip-on.",
				Price:       &service.Money{Minor: 24900, Currency: "EUR"},
				ImageURLs:   []string{"http://cdn.shopify.com/files/alno.jpg?v=1"},
			},
		},
		{name: "no oembed keeps page error", pageStatus: http.StatusForbidden, wantErr: service.ErrProductPageUnavailable},
		{name: "empty oembed keeps page error", pageStatus: http.StatusForbidden, oembed: `{}`, wantErr: service.ErrProductPageUnavailable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/products/alno.oembed" && tt.oembed != "" {
					w.Header().Set("Content-Type", "text/plain")
					_, _ = w.Write([]byte(tt.oembed))
					return
				}
				w.WriteHeader(tt.pageStatus)
			}))
			t.Cleanup(srv.Close)

			client := productpage.NewClient(productpage.NewClientInput{Timeout: 5 * time.Second, AllowPrivate: true})
			got, err := client.ScrapePage(t.Context(), srv.URL+"/products/alno?variant=1")

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.Details)
			assert.Contains(t, got.Text, "Brand: Myrqvist")
		})
	}
}

func TestUnitClient_ScrapePageGraphQLFallback(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		path       string
		graphQL    string
		oembed     string
		want       service.ProductDetails
		wantText   string
		wantErr    error
		wantGQLHit bool
	}{
		{
			name:    "blocked page uses graphql variant",
			path:    "/products/graphic-tee?variant=2",
			graphQL: `{"data":{"product":{"title":"Graphic Tee","vendor":"Yes Friends","priceRange":{"minVariantPrice":{"amount":"30.0","currencyCode":"GBP"}},"images":{"nodes":[{"url":"https://cdn.example.com/black-1.jpg"},{"url":"https://cdn.example.com/ecru-1.jpg"}]},"options":[{"name":"Colour","values":["Washed Black","Washed Ecru"]}]},"variant":{"image":{"url":"https://cdn.example.com/ecru-1.jpg"},"selectedOptions":[{"name":"Colour","value":"Washed Ecru"}],"price":{"amount":"35.0","currencyCode":"GBP"},"product":{"handle":"graphic-tee"}}}}`,
			oembed:  `{"title":"From oEmbed"}`,
			want: service.ProductDetails{
				Title:     "Graphic Tee",
				Brand:     "Yes Friends",
				Color:     "Washed Ecru",
				Price:     &service.Money{Minor: 3500, Currency: "GBP"},
				ImageURLs: []string{"https://cdn.example.com/ecru-1.jpg"},
			},
			wantText:   "Colour: Washed Ecru",
			wantGQLHit: true,
		},
		{
			name:       "graphql failing falls back to oembed",
			path:       "/products/graphic-tee?variant=2",
			graphQL:    `{"data":{"product":null}}`,
			oembed:     `{"title":"From oEmbed","brand":"Yes Friends"}`,
			want:       service.ProductDetails{Title: "From oEmbed", Brand: "Yes Friends"},
			wantText:   "Title: From oEmbed",
			wantGQLHit: true,
		},
		{
			name:    "non shopify link skips graphql",
			path:    "/p/graphic-tee",
			graphQL: `{"data":{"product":{"title":"Graphic Tee"}}}`,
			wantErr: service.ErrProductPageBlocked,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var gqlHits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/api/2026-10/graphql.json":
					gqlHits.Add(1)
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(tt.graphQL))
				case strings.HasSuffix(r.URL.Path, ".oembed") && tt.oembed != "":
					_, _ = w.Write([]byte(tt.oembed))
				default:
					w.WriteHeader(http.StatusTooManyRequests)
				}
			}))
			t.Cleanup(srv.Close)

			client := productpage.NewClient(productpage.NewClientInput{Timeout: 5 * time.Second, AllowPrivate: true})
			got, err := client.ScrapePage(t.Context(), srv.URL+tt.path)

			assert.Equal(t, tt.wantGQLHit, gqlHits.Load() > 0)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.Details)
			assert.Contains(t, got.Text, tt.wantText)
		})
	}
}

func TestUnitClient_ParsePage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		sourceURL string
		html      string
		want      service.ProductDetails
		wantErr   error
	}{
		{
			name:      "pasted json-ld with relative images",
			sourceURL: "https://shop.example/en/products/alno",
			html: `<head><meta property="og:image" content="//cdn.example.com/a.jpg"><script type="application/ld+json">
				{"@type":"Product","name":"Alnö","brand":"Myrqvist","image":"/files/b.jpg","offers":{"price":"249.00","priceCurrency":"EUR"}}</script></head>`,
			want: service.ProductDetails{
				Title:     "Alnö",
				Brand:     "Myrqvist",
				Price:     &service.Money{Minor: 24900, Currency: "EUR"},
				ImageURLs: []string{"https://shop.example/files/b.jpg", "https://cdn.example.com/a.jpg"},
			},
		},
		{
			name:      "shopify product group takes offer and image from first variant",
			sourceURL: "https://shop.example/p",
			html: `<script type="application/ld+json">{"@type":"ProductGroup","name":"Alnö","brand":{"@type":"Brand","name":"Myrqvist"},"category":"shoes",
				"hasVariant":[{"@type":"Product","name":"Alnö - UK 6","image":"https://shop.example/a.jpg","offers":{"price":"249.00","priceCurrency":"EUR"}}]}</script>`,
			want: service.ProductDetails{
				Title:     "Alnö",
				Brand:     "Myrqvist",
				Category:  "Shoes",
				Price:     &service.Money{Minor: 24900, Currency: "EUR"},
				ImageURLs: []string{"https://shop.example/a.jpg"},
			},
		},
		{
			name:      "variant link picks hasVariant by url",
			sourceURL: "https://shop.example/products/tee?variant=2",
			html:      teeProductGroup(`"url":"https://shop.example/products/tee?variant=1"`, `"url":"https://shop.example/products/tee?variant=2"`),
			want:      teeEcru(),
		},
		{
			name:      "variant link picks hasVariant by @id",
			sourceURL: "https://shop.example/products/tee?variant=2",
			html:      teeProductGroup(`"@id":"/products/tee?variant=1#variant"`, `"@id":"/products/tee?variant=2#variant"`),
			want:      teeEcru(),
		},
		{
			name:      "variant link picks hasVariant by offer url",
			sourceURL: "https://shop.example/products/tee?variant=2",
			html:      teeProductGroup(`"sku":"TEE-B"`, `"sku":"TEE-E","offers":{"url":"https://shop.example/products/tee?variant=2","price":"35.00","priceCurrency":"GBP"}`),
			want:      teeEcru(),
		},
		{
			name:      "variant link picks hasVariant by sku",
			sourceURL: "https://shop.example/products/tee?variant=2",
			html:      teeProductGroup(`"sku":"1"`, `"sku":"2"`),
			want:      teeEcru(),
		},
		{
			name:      "unknown variant falls back to the first hasVariant",
			sourceURL: "https://shop.example/products/tee?variant=9",
			html:      teeProductGroup(`"sku":"1"`, `"sku":"2"`),
			want:      teeDefaults(),
		},
		{
			name:      "no variant param takes the first hasVariant",
			sourceURL: "https://shop.example/products/tee",
			html:      teeProductGroup(`"sku":"1"`, `"sku":"2"`),
			want:      teeDefaults(),
		},
		{
			name:      "unknown json-ld category is dropped",
			sourceURL: "https://shop.example/p",
			html:      `<script type="application/ld+json">{"@type":"Product","name":"Mug","category":"Kitchen"}</script>`,
			want:      service.ProductDetails{Title: "Mug"},
		},
		{
			name:      "http and https copies of an image keep https",
			sourceURL: "https://shop.example/p",
			html:      `<title>Tee</title><meta property="og:image" content="http://shop.example/a.jpg"><meta name="twitter:image" content="https://shop.example/a.jpg">`,
			want:      service.ProductDetails{Title: "Tee", ImageURLs: []string{"https://shop.example/a.jpg"}},
		},
		{name: "bad source url", sourceURL: "::nope", html: "<title>x</title>", wantErr: service.ErrInvalidProductURL},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := productpage.NewClient(productpage.NewClientInput{Timeout: time.Second})
			got, err := client.ParsePage(tt.sourceURL, tt.html)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.Details)
		})
	}
}

func ptr(n int) *int {
	return &n
}

func TestUnitFindSizeChart(t *testing.T) {
	t.Parallel()

	const chartTable = `<h2>Size guide</h2><table><tr><td>S</td><td>88-92 cm</td></tr><tr><td>M</td><td>96-100 cm</td></tr></table>`
	product := func(body string) string {
		return `<html><head><title>Tee</title><meta property="og:title" content="Plain Tee"></head><body>` + body + `</body></html>`
	}

	tests := []struct {
		name      string
		pages     map[string]string
		wantChart string
		wantHits  int
	}{
		{
			name:      "chart on the page needs no extra fetch",
			pages:     map[string]string{"/p": product(chartTable)},
			wantChart: "S | 88-92 cm\nM | 96-100 cm",
			wantHits:  1,
		},
		{
			name: "chart on linked size guide",
			pages: map[string]string{
				"/p":          product(`<a href="/size-guide">Size guide</a>`),
				"/size-guide": product(chartTable),
			},
			wantChart: "S | 88-92 cm\nM | 96-100 cm",
			wantHits:  2,
		},
		{
			name: "at most two guide pages are fetched",
			pages: map[string]string{
				"/p": product(`<a href="/a-size-guide">Size guide</a><a href="/b-size-chart">Size chart</a><a href="/c-sizing">Sizing</a>`),
			},
			wantHits: 3,
		},
		{
			name:     "offsite guide is never requested",
			pages:    map[string]string{"/p": product(`<a href="https://evil.example/size-guide">Size guide</a>`)},
			wantHits: 1,
		},
		{
			name:     "no chart anywhere",
			pages:    map[string]string{"/p": product(`<p>Nice tee</p>`)},
			wantHits: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				body, ok := tt.pages[r.URL.Path]
				if !ok {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "text/html")
				_, _ = w.Write([]byte(body))
			}))
			t.Cleanup(srv.Close)
			client := productpage.NewClient(productpage.NewClientInput{Timeout: 5 * time.Second, AllowPrivate: true})

			page, chart, err := client.FindSizeChart(t.Context(), srv.URL+"/p")

			require.NoError(t, err)
			assert.Equal(t, "Plain Tee", page.Details.Title)
			assert.Equal(t, tt.wantChart, chart)
			assert.Equal(t, int32(tt.wantHits), hits.Load())
		})
	}
}

func teeProductGroup(black, ecru string) string {
	return fmt.Sprintf(`<script type="application/ld+json">{"@type":"ProductGroup","name":"Graphic Tee","brand":"Yes Friends",
		"image":["https://shop.example/black-1.jpg",{"url":"https://shop.example/tee-2.jpg","name":"Tee in washed black"},
			"https://shop.example/ecru-1.jpg","https://shop.example/washed-ecru-2.jpg","https://shop.example/back.jpg"],
		"hasVariant":[
			{"@type":"Product",%s,"color":"Washed Black","image":"https://shop.example/black-1.jpg","offers":{"price":"30.00","priceCurrency":"GBP"}},
			{"@type":"Product","color":"Washed Ecru","image":"https://shop.example/ecru-1.jpg","offers":{"price":"35.00","priceCurrency":"GBP"},%s}
		]}</script>`, black, ecru)
}

func teeEcru() service.ProductDetails {
	return service.ProductDetails{
		Title:     "Graphic Tee",
		Brand:     "Yes Friends",
		Color:     "Washed Ecru",
		Price:     &service.Money{Minor: 3500, Currency: "GBP"},
		ImageURLs: []string{"https://shop.example/ecru-1.jpg", "https://shop.example/washed-ecru-2.jpg", "https://shop.example/back.jpg"},
	}
}

func teeDefaults() service.ProductDetails {
	return service.ProductDetails{
		Title: "Graphic Tee",
		Brand: "Yes Friends",
		Color: "Washed Black",
		Price: &service.Money{Minor: 3000, Currency: "GBP"},
		ImageURLs: []string{
			"https://shop.example/black-1.jpg", "https://shop.example/tee-2.jpg", "https://shop.example/ecru-1.jpg",
			"https://shop.example/washed-ecru-2.jpg", "https://shop.example/back.jpg",
		},
	}
}
