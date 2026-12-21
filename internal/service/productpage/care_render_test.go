package productpage

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestIntegrationIsolatedCareBrowser(t *testing.T) {
	config := CareBrowserConfig{Chromium: os.Getenv("GOTHREADS_PRODUCT_PAGE_CARE_CHROMIUM"), Bwrap: os.Getenv("GOTHREADS_PRODUCT_PAGE_CARE_BWRAP")}
	if config.Chromium == "" || config.Bwrap == "" {
		t.Skip("isolated care browser executable paths not configured")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "", r.Header.Get("Authorization"))
		require.Equal(t, "", r.Header.Get("Cookie"))
		_, _ = fmt.Fprint(w, `<!doctype html><main><h1>Trousers</h1><button aria-controls="materials" onclick="document.getElementById('materials').textContent='100% cotton'">Materials</button><div id="materials"></div><button aria-controls="care" onclick="document.getElementById('care').textContent='Dry flat'">Care instructions</button><div id="care"></div><button onclick="document.getElementById('care').textContent='Unrelated'">Shipping</button></main>`)
	}))
	defer server.Close()
	u, err := url.Parse(server.URL)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), careRenderTimeout)
	defer cancel()

	got, err := renderCarePage(ctx, careRenderInput{config: config, broker: server.Client(), url: u, missing: careEvidence{materialControl: true, careControl: true}})
	require.NoError(t, err)
	require.Equal(t, []string{"100% cotton"}, got.materials)
	require.Equal(t, []string{"Dry flat"}, got.care)
}

func TestIntegrationIsolatedCareGuide(t *testing.T) {
	config := CareBrowserConfig{Chromium: os.Getenv("GOTHREADS_PRODUCT_PAGE_CARE_CHROMIUM"), Bwrap: os.Getenv("GOTHREADS_PRODUCT_PAGE_CARE_BWRAP")}
	if config.Chromium == "" || config.Bwrap == "" {
		t.Skip("isolated care browser executable paths not configured")
	}
	for _, tt := range []struct {
		name, title, redirect string
		want                  []string
	}{
		{name: "matching product guide", title: "Care guide for Trousers", want: []string{"Dry flat"}},
		{name: "unrelated guide", title: "Care guide for Shirts"},
		{name: "document redirect is not followed", title: "Care guide for Trousers", redirect: "/other"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var guideVisits, otherVisits atomic.Int32
			mux := http.NewServeMux()
			mux.HandleFunc("/product", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprint(w, `<!doctype html><main><h1>Trousers</h1><details><summary>Care</summary><a href="/guide">Care guide for Trousers</a></details></main>`)
			})
			writeGuide := func(w http.ResponseWriter) {
				_, _ = fmt.Fprintf(w, `<!doctype html><main><h1>%s</h1><h2>Care instructions</h2><ul><li>Dry flat</li></ul></main>`, tt.title)
			}
			mux.HandleFunc("/guide", func(w http.ResponseWriter, r *http.Request) {
				guideVisits.Add(1)
				if tt.redirect != "" {
					http.Redirect(w, r, tt.redirect, http.StatusFound)
					return
				}
				writeGuide(w)
			})
			mux.HandleFunc("/other", func(w http.ResponseWriter, _ *http.Request) {
				otherVisits.Add(1)
				writeGuide(w)
			})
			server := httptest.NewServer(mux)
			defer server.Close()
			u, err := url.Parse(fmt.Sprintf("%s/product", server.URL))
			require.NoError(t, err)
			ctx, cancel := context.WithTimeout(t.Context(), careRenderTimeout)
			defer cancel()

			got, err := renderCarePage(ctx, careRenderInput{config: config, broker: server.Client(), url: u, missing: careEvidence{careControl: true, productName: "Trousers"}})
			require.NoError(t, err)
			require.Equal(t, tt.want, got.care)
			require.EqualValues(t, 1, guideVisits.Load())
			require.Zero(t, otherVisits.Load())
		})
	}
}

func TestUnitCareBrokerBlocksPrivateDestinations(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer server.Close()
	page, err := url.Parse("https://example.com/product")
	require.NoError(t, err)
	broker := NewClient(NewClientInput{Timeout: time.Second}).httpClient
	for _, tt := range []struct{ name, method, resource, url string }{
		{"private subresource", http.MethodGet, "script", server.URL},
		{"URL credentials", http.MethodGet, "fetch", strings.Replace(server.URL, "//", "//user:password@", 1)},
		{"different navigation", http.MethodGet, "document", "https://example.com/guide"},
		{"non-read operation", http.MethodPost, "fetch", page.String()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, ok := newCareRoutes(page).fetch(t.Context(), browserRequest{client: broker, method: tt.method, url: tt.url, resource: tt.resource})
			require.False(t, ok)
		})
	}
}

func TestUnitCareRenderFallback(t *testing.T) {
	for _, tt := range []struct {
		name        string
		inner       string
		rendererErr error
		wantCalls   int
		want        string
	}{
		{name: "opens missing panel", wantCalls: 1, want: "Dry flat"},
		{name: "keeps complete static details", inner: "Hand wash cold", want: "Hand wash cold"},
		{name: "browser timeout preserves original", rendererErr: context.DeadlineExceeded, wantCalls: 1, want: "Trousers"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprintf(w, `<title>Trousers</title><main><button aria-controls="care">Care</button><div id="care">%s</div></main>`, tt.inner)
			}))
			defer server.Close()
			client := NewClient(NewClientInput{AllowPrivate: true})
			var calls int
			client.renderCare = func(_ context.Context, _ *url.URL, _ careEvidence) (careEvidence, error) {
				calls++
				return careEvidence{care: []string{"Dry flat"}}, tt.rendererErr
			}

			got, err := client.ScrapePage(t.Context(), server.URL)
			require.NoError(t, err)
			require.Equal(t, tt.wantCalls, calls)
			require.Contains(t, got.Text, tt.want)

			_, err = client.Scrape(t.Context(), server.URL)
			require.NoError(t, err)
			require.Equal(t, tt.wantCalls, calls, "lightweight link fill should not render the page")
		})
	}
}
