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

	"gothreads/internal/transport/http/views/layouts"
)

func TestUnitLayoutsSelfHostScripts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		component templ.Component
	}{
		{name: "base", component: layouts.Base("Home", "home")},
		{name: "shared", component: layouts.Shared("Outfit", layouts.ShareView{})},
		{name: "bare", component: layouts.Bare("Bare")},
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

func TestUnitBaseMobileNav(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	require.NoError(t, layouts.Base("Outfits", "outfits").Render(t.Context(), &buf))
	html := buf.String()

	tests := []struct {
		name    string
		want    []string
		missing []string
		match   []string
	}{
		{
			name:    "no bottom tab bar",
			missing: []string{"fixed right-0 bottom-0 left-0 z-40"},
		},
		{
			name: "menu button opens a drawer",
			want: []string{`aria-label="Open menu"`, `aria-controls="mobile-nav"`, `:aria-expanded="navOpen.toString()"`, `@keydown.escape.window="navOpen = false"`, `@htmx:before-request.window="navOpen = false"`, `aria-label="Close menu"`},
			match: []string{
				`<nav aria-label="Main"[^>]*x-show="navOpen"[^>]*x-cloak`,
				`<div x-show="navOpen" x-cloak[^>]*@click="navOpen = false"[^>]*class="[^"]*\bfixed inset-0\b`,
			},
		},
		{
			name:  "drawer marks the current page",
			want:  []string{`<a href="/outfits" :aria-current="page === &#39;outfits&#39; ? &#39;page&#39; : false"`, `href="/sizes"`, `href="/settings"`, `href="/logout"`, `href="/sharing"`},
		},
		{
			name:  "toasts sit at the top on phones",
			match: []string{`id="toast-container" class="[^"]*\btop-16\b[^"]*\bmd:top-auto\b[^"]*\bmd:bottom-4\b`},
		},
		{
			name: "logo text hides until there is room",
			want: []string{`<span class="hidden lg:inline">go threads</span>`},
		},
		{
			name:    "id sits on the wrapper so htmx settle never resets the drawer's x-show style",
			match:   []string{`<div id="mobile-nav" x-data="\{ navOpen: false,[^"]*"[^>]*class="md:hidden">`},
			missing: []string{`<body hx-boost="true" hx-ext="json-enc" x-data`},
		},
		{
			name:  "page never scrolls sideways",
			match: []string{`<body[^>]*class="[^"]*\boverflow-x-clip\b`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			for _, re := range tt.match {
				assert.Regexp(t, re, html)
			}
		})
	}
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

func TestUnitNavGroups(t *testing.T) {
	t.Parallel()

	render := func(t *testing.T, page string) string {
		t.Helper()
		var buf bytes.Buffer
		require.NoError(t, layouts.Base("T", page).Render(t.Context(), &buf))
		return buf.String()
	}
	hrefs := regexp.MustCompile(`href="([^"]+)"`)
	section := func(t *testing.T, html, start, end string) string {
		t.Helper()
		i := strings.Index(html, start)
		require.GreaterOrEqual(t, i, 0, start)
		j := strings.Index(html[i:], end)
		require.GreaterOrEqual(t, j, 0, end)
		return html[i : i+j]
	}
	list := func(s string) []string {
		var out []string
		for _, m := range hrefs.FindAllStringSubmatch(s, -1) {
			out = append(out, m[1])
		}
		return out
	}

	t.Run("desktop primary links", func(t *testing.T) {
		t.Parallel()
		nav := section(t, render(t, "home"), `<nav class="flex items-center gap-2">`, `</nav>`)
		assert.Equal(t, []string{"/", "/wardrobe", "/outfits", "/calendar", "/ask", "/insights", "/wardrobe?due=1", "/repairs", "/wishlist", "/trips", "/sharing", "/sizes"}, list(nav))
		assert.Contains(t, nav, `aria-controls="more-links"`)
		assert.Regexp(t, `<button[^>]*aria-controls="more-links"[^>]*class="[^"]*whitespace-nowrap`, nav)
	})

	t.Run("add link", func(t *testing.T) {
		t.Parallel()
		html := render(t, "home")
		add := section(t, html, `</nav>`, `data-menu="account"`)
		assert.Equal(t, 1, strings.Count(html, `href="/items/new"`))
		assert.Contains(t, add, `href="/items/new"`)
		assert.Contains(t, add, `<svg class="h-4 w-4" aria-hidden="true"`)
		assert.Contains(t, add, "Add")
		assert.NotContains(t, html, "from-link")
		assert.NotContains(t, html, "wardrobe?upload=1")
		assert.NotContains(t, add, `aria-haspopup="menu"`)
	})

	t.Run("account menu", func(t *testing.T) {
		t.Parallel()
		menu := section(t, render(t, "home"), `data-menu="account"`, `</header>`)
		assert.Contains(t, menu, `aria-haspopup="menu"`)
		assert.Equal(t, []string{"/settings", "/logout"}, list(menu))
		assert.Contains(t, menu, `:class="page === 'settings' ?`)
	})

	for _, tt := range []struct{ page, href string }{{"laundry", "/wardrobe?due=1"}, {"trips", "/trips"}} {
		t.Run("more active on "+tt.page, func(t *testing.T) {
			t.Parallel()
			html := render(t, tt.page)
			assert.Contains(t, html, `x-data="{ page: &#39;`+tt.page+`&#39;, morePages: [`)
			more := section(t, html, `data-menu="more"`, `</nav>`)
			assert.Contains(t, more, `:class="morePages.includes(page) ?`)
			assert.Contains(t, more, `href="`+tt.href+`" :aria-current="page === &#39;`+tt.page+`&#39; ? &#39;page&#39; : false"`)
			assert.Contains(t, section(t, html, `data-menu="account"`, `</header>`), `:class="page === 'settings' ?`)
		})
	}

	t.Run("x-show has x-cloak", func(t *testing.T) {
		t.Parallel()
		tag := regexp.MustCompile(`<[^>]*x-show=[^>]*>`)
		for _, m := range tag.FindAllString(render(t, "home"), -1) {
			assert.Contains(t, m, "x-cloak")
		}
	})

	t.Run("mobile drawer", func(t *testing.T) {
		t.Parallel()
		html := render(t, "home")
		drawer := section(t, html, `aria-label="Main"`, `</nav>`)
		hr := strings.Index(drawer, "<hr")
		require.GreaterOrEqual(t, hr, 0)
		assert.Equal(t, []string{"/", "/wardrobe", "/outfits", "/calendar", "/ask"}, list(drawer[:hr]))
		more := section(t, drawer[hr:], `aria-label="More"`, `</div>`)
		assert.Equal(t, []string{"/insights", "/wardrobe?due=1", "/repairs", "/wishlist", "/trips", "/sharing", "/sizes"}, list(more))
		assert.Equal(t, []string{"/settings", "/logout"}, list(drawer[strings.Index(drawer, `aria-label="Account"`):]))
	})
}
