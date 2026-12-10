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
		{name: "shared", component: layouts.Shared("Wardrobe", layouts.ShareView{}, "wardrobe")},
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

func TestUnitBaseThemeToggleHasAccessibleName(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	require.NoError(t, layouts.Base("Home", "home").Render(t.Context(), &buf))
	assert.Contains(t, buf.String(), `aria-label="Toggle theme"`)
}

func repoPath(t *testing.T, href string) string {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	root := filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "..")
	return filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(href, "/")))
}
