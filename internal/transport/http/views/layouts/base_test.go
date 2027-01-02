package layouts_test

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/buildversion"
	"gothreads/internal/transport/http/views/layouts"
)

func TestUnitLayoutsSelfHostScripts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		component templ.Component
	}{
		{name: "base", component: layouts.Base("Home", "home")},
		{name: "shared", component: layouts.Shared("Outfit", layouts.ShareView{}, layouts.OG{})},
		{name: "bare", component: layouts.Bare("Bare", layouts.OG{})},
	}

	scriptSrc := regexp.MustCompile(`<script[^>]*\ssrc="([^"]+)"`)

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, tc.component.Render(t.Context(), &buf))
			html := buf.String()

			assert.Contains(t, html, `<html lang="en"`)
			assert.Contains(t, html, `<meta name="description"`)
			assert.NotContains(t, html, "unpkg.com")
			assert.NotContains(t, html, "fonts.googleapis.com")

			srcs := scriptSrc.FindAllStringSubmatch(html, -1)
			require.NotEmpty(t, srcs)
			for _, m := range srcs {
				src := m[1]
				assert.True(t, strings.HasPrefix(src, "/static/vendor/"), src)
				_, err := os.Stat(repoPath(t, src))
				assert.NoError(t, err, "vendored file missing, run task vendor:js: %s", src)
			}
		})
	}
}

func TestUnitBaseSetsTimezoneCookie(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	require.NoError(t, layouts.Base("Home", "home").Render(t.Context(), &buf))

	assert.Contains(t, buf.String(), "document.cookie = `tz=${Intl.DateTimeFormat().resolvedOptions().timeZone}; path=/; max-age=31536000; SameSite=Lax`")
}

func TestUnitBaseThemeToggleHasAccessibleName(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	require.NoError(t, layouts.Base("Home", "home").Render(t.Context(), &buf))
	assert.Contains(t, buf.String(), `aria-label="Toggle theme"`)
}

func TestUnitBaseNavProgress(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	require.NoError(t, layouts.Base("Home", "home").Render(t.Context(), &buf))
	html := buf.String()

	assert.Contains(t, html, `role="progressbar" aria-label="Page loading"`)
	assert.Contains(t, html, `@htmx:before-request.window="navLoading = $event.detail.requestConfig.headers['HX-Boosted'] === 'true'"`)
	assert.Contains(t, html, `@htmx:after-swap.window="navLoading = false"`)
	assert.Contains(t, html, `@htmx:response-error.window="navLoading = false"`)
	assert.Contains(t, html, `src="/static/img/gopher/happy.svg"`)
	assert.Contains(t, html, `:data-nav-loading="navLoading"`)
	assert.Contains(t, html, `data-nav-loading:opacity-60`)
	assert.NotContains(t, html, `'opacity-60': navLoading`, "htmx settles class back from the history snapshot on Back")
}

func TestUnitBasePageContainer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		page    string
		want    string
		notWant string
	}{
		{page: "wishlist", want: "max-w-6xl", notWant: "max-w-7xl"},
		{page: "repairs", want: "max-w-6xl", notWant: "max-w-calendar"},
		{page: "insights", want: "max-w-6xl", notWant: "max-w-calendar"},
		{page: "calendar", want: "max-w-calendar", notWant: "max-w-6xl"},
	}

	mainClass := regexp.MustCompile(`<main id="main"[^>]*class="([^"]*)"`)

	for _, tt := range tests {
		t.Run(tt.page, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, layouts.Base("Page", tt.page).Render(t.Context(), &buf))

			m := mainClass.FindStringSubmatch(buf.String())
			require.NotNil(t, m)
			classes := strings.Fields(m[1])
			assert.Contains(t, classes, tt.want)
			assert.Contains(t, classes, "px-safe-4")
			assert.NotContains(t, classes, tt.notWant)
		})
	}
}

func TestUnitLayoutsVersionAssets(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		component templ.Component
	}{
		{name: "base", component: layouts.Base("Home", "home")},
		{name: "shared", component: layouts.Shared("Outfit", layouts.ShareView{}, layouts.OG{})},
		{name: "bare", component: layouts.Bare("Bare", layouts.OG{})},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx := buildversion.WithContext(t.Context(), "abc123def456")
			var buf bytes.Buffer
			require.NoError(t, tc.component.Render(ctx, &buf))
			html := buf.String()

			for _, want := range []string{
				`<link rel="stylesheet" href="/static/css/output.css?v=abc123def456">`,
				`<script src="/static/vendor/htmx.org@2.0.11/dist/htmx.min.js?v=abc123def456"></script>`,
				`<script src="/static/vendor/htmx-ext-json-enc@2.0.3/json-enc.js?v=abc123def456"></script>`,
				`<script src="/static/vendor/htmx-ext-sse@2.2.4/sse.js?v=abc123def456"></script>`,
				`<script defer src="/static/vendor/alpinejs@3.17.6/dist/cdn.min.js?v=abc123def456"></script>`,
				`<link rel="preload" href="/static/vendor/fredoka@v17/fredoka-latin.woff2" as="font"`,
				`<link rel="preload" href="/static/vendor/nunito@v6/nunito-latin.woff2" as="font"`,
			} {
				assert.Contains(t, html, want)
			}
			assert.NotContains(t, html, `href="/static/css/output.css"`)
		})
	}
}

func TestUnitBaseUpdateCheck(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		version string
		want    []string
		notWant []string
	}{
		{
			name:    "sends the page version on htmx requests",
			version: "abc123def456",
			want: []string{
				`hx-headers="{&#34;X-Gothreads-Version&#34;:&#34;abc123def456&#34;}"`,
				`data-version-headers="{&#34;X-Gothreads-Version&#34;:&#34;abc123def456&#34;}"`,
				`:hx-headers="updateShown ? '{}' : $el.dataset.versionHeaders"`,
				`updateShown: false`,
				`<div id="update-toast-slot" hx-preserve="true"`,
				`hx-get="/version" hx-trigger="visibilitychange[document.visibilityState=='visible'] from:document" hx-swap="none"`,
			},
		},
		{
			name:    "no version sends no header",
			notWant: []string{"X-Gothreads-Version", `hx-get="/version"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			if tt.version != "" {
				ctx = buildversion.WithContext(ctx, tt.version)
			}
			var buf bytes.Buffer
			require.NoError(t, layouts.Base("Home", "home").Render(ctx, &buf))
			html := buf.String()

			for _, w := range tt.want {
				assert.Contains(t, html, w)
			}
			for _, w := range tt.notWant {
				assert.NotContains(t, html, w)
			}
		})
	}
}

func TestUnitSharedSkipsUpdateCheck(t *testing.T) {
	t.Parallel()

	ctx := buildversion.WithContext(t.Context(), "abc123def456")
	var buf bytes.Buffer
	require.NoError(t, layouts.Shared("Outfit", layouts.ShareView{}, layouts.OG{}).Render(ctx, &buf))

	assert.NotContains(t, buf.String(), "X-Gothreads-Version")
	assert.NotContains(t, buf.String(), `hx-get="/version"`)
}

func repoPath(t *testing.T, href string) string {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	root := filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "..")
	return filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(href, "/")))
}

func TestUnitBaseUploadDock(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		page string
		want bool
	}{
		{name: "shown on wardrobe", page: "wardrobe", want: true},
		{name: "shown on outfits", page: "outfits", want: true},
		{name: "hidden on add page with inline queue", page: "add", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			require.NoError(t, layouts.Base("T", tt.page).Render(t.Context(), &buf))
			assert.Equal(t, tt.want, strings.Contains(buf.String(), `id="item-upload-queue-panel"`))
		})
	}
}
