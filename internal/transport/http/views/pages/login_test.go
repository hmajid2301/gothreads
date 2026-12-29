package pages_test

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/buildversion"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/layouts"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitThemeInitRendersOnce(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		component templ.Component
	}{
		{name: "login", component: pages.Login(pages.LoginInput{})},
		{name: "base layout", component: layouts.Base("Wardrobe", "wardrobe")},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, tc.component.Render(t.Context(), &buf))
			html := buf.String()
			script := strings.Index(html, themeInitMarker)

			assert.Equal(t, 1, strings.Count(html, themeInitMarker))
			assert.Greater(t, script, strings.Index(html, "/static/css/output.css"))
			assert.Less(t, script, strings.Index(html, "</head>"))
		})
	}
}

func TestUnitLoginVersionsAssets(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	ctx := buildversion.WithContext(t.Context(), "abc123def456")
	require.NoError(t, pages.Login(pages.LoginInput{}).Render(ctx, &buf))

	assert.Contains(t, buf.String(), `<link rel="stylesheet" href="/static/css/output.css?v=abc123def456">`)
	assert.Contains(t, buf.String(), `<script defer src="/static/vendor/alpinejs@3.17.6/dist/cdn.min.js?v=abc123def456"></script>`)
}

func TestUnitLoginHeadline(t *testing.T) {
	t.Parallel()

	html := renderLogin(t, pages.LoginInput{})

	assert.Regexp(t, `<h1[^>]*>your wardrobe,<br>your <mark class="[^"]*mark-highlight[^"]*">rules</mark>.</h1>`, html)
}

func TestUnitLoginReasons(t *testing.T) {
	t.Parallel()

	html := renderLogin(t, pages.LoginInput{})

	tests := []struct {
		title string
		body  string
	}{
		{title: "Runs on your server", body: "Photos never leave this machine."},
		{title: "Dresses for the weather", body: "Suggestions use today&#39;s forecast."},
		{title: "Plans what to wear", body: "Outfits, a wear calendar and a stylist that only picks from your closet."},
	}
	for _, tt := range tests {
		t.Run(tt.title, func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, html, tt.title)
			assert.Contains(t, html, tt.body)
		})
	}

	assert.Equal(t, 3, strings.Count(html, "<li "))
	assert.NotContains(t, strings.ToLower(html), "wash")
	assert.NotContains(t, strings.ToLower(html), "laundr")
}

func TestUnitLoginButton(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		in       pages.LoginInput
		wantText string
		wantHost string
	}{
		{name: "provider and host", in: pages.LoginInput{Provider: "Authentik", Host: "wardrobe.ahmed.home"}, wantText: "Continue with Authentik", wantHost: "wardrobe.ahmed.home"},
		{name: "no provider", in: pages.LoginInput{Host: "localhost:9045"}, wantText: "Continue <", wantHost: "localhost:9045"},
		{name: "escapes host", in: pages.LoginInput{Provider: "Authentik", Host: "a<b"}, wantText: "Continue with Authentik", wantHost: "a&lt;b"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := renderLogin(t, tt.in)
			button := regexp.MustCompile(`(?s)<a href="/auth/login"[^>]*>(.*?)</a>`).FindStringSubmatch(html)

			require.NotNil(t, button)
			assert.Contains(t, strings.Join(strings.Fields(button[1]), " "), tt.wantText)
			assert.Contains(t, html, tt.wantHost)
		})
	}
}

func TestUnitLoginHooks(t *testing.T) {
	t.Parallel()

	names := []string{"blazer", "hoodie", "beanie and scarf", "bucket hat", "tape measure"}

	tests := []struct {
		index int
		want  int
	}{
		{index: 0, want: 0},
		{index: 1, want: 1},
		{index: 2, want: 2},
		{index: 3, want: 3},
		{index: 4, want: 4},
		{index: -1, want: 0},
		{index: 9, want: 0},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("index %d", tt.index), func(t *testing.T) {
			t.Parallel()

			html := renderLogin(t, pages.LoginInput{GopherIndex: tt.index})
			pressed := regexp.MustCompile(`\saria-pressed="(true|false)"`).FindAllStringSubmatch(html, -1)
			variant := components.LoginGophers()[tt.want]

			require.Len(t, pressed, 5)
			for i, m := range pressed {
				assert.Equal(t, fmt.Sprintf("%t", i == tt.want), m[1], "hook %d", i)
			}
			assert.Contains(t, html, `role="group" aria-label="Pick the gopher's outfit"`)
			assert.Regexp(t, fmt.Sprintf(`<img src="/static/img/gopher/%s.svg" alt="The gopher stepping out of fitting room 3 in a %s"`, variant, names[tt.want]), html)
			assert.Regexp(t, `<script defer src="/static/vendor/alpinejs@[^"]+/dist/cdn.min.js"></script>`, html)
		})
	}
}

func TestUnitLoginNoStickers(t *testing.T) {
	t.Parallel()

	html := renderLogin(t, pages.LoginInput{Provider: "Authentik"})

	for _, s := range []string{"👗", "👟", "👕", "🧦", "🧢", "✨", "sticker-float", "Enter your wardrobe", "Privacy-first"} {
		assert.NotContains(t, html, s)
	}
}

func renderLogin(t *testing.T, in pages.LoginInput) string {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, pages.Login(in).Render(t.Context(), &buf))
	return buf.String()
}

const themeInitMarker = "document.documentElement.dataset.theme = 'dark'"
