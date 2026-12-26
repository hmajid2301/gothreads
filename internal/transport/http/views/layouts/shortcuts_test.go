package layouts_test

import (
	"bytes"
	"encoding/json"
	"html"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/layouts"
)

func TestUnitBaseShortcuts(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	require.NoError(t, layouts.Base("Home", "home").Render(t.Context(), &buf))
	page := buf.String()

	t.Run("search dialog", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, page, `id="global-search"`)
		assert.Contains(t, page, `hx-get="/search"`)
		assert.Contains(t, page, `Type to search clothes and outfits, or jump to a page`)
		assert.Contains(t, page, `aria-keyshortcuts="Control+K"`)
	})

	t.Run("routes", func(t *testing.T) {
		t.Parallel()
		m := regexp.MustCompile(`data-routes="([^"]+)"`).FindStringSubmatch(page)
		require.Len(t, m, 2)
		var routes map[string]string
		require.NoError(t, json.Unmarshal([]byte(html.UnescapeString(m[1])), &routes))
		assert.Equal(t, map[string]string{
			"gh": "/",
			"gw": "/wardrobe",
			"go": "/outfits",
			"gc": "/calendar",
			"ga": "/ask",
			"gl": "/wardrobe?due=1",
			"gr": "/repairs",
			"gt": "/trips",
			"gs": "/settings",
			"ni": "/items/new",
			"no": "/outfits/new",
		}, routes)
	})

	t.Run("help lists every shortcut", func(t *testing.T) {
		t.Parallel()
		start := strings.Index(page, `id="shortcut-help"`)
		require.GreaterOrEqual(t, start, 0)
		help := page[start:]
		for _, label := range []string{
			"Search items and outfits", "Go to home", "Go to wardrobe", "Go to outfits", "Go to calendar",
			"Go to ask threads", "Go to laundry", "Go to repairs", "Go to trips", "Go to settings", "New item", "New outfit",
			"Next card", "Previous card", "Show shortcuts",
		} {
			assert.Contains(t, help, label)
		}
	})

	t.Run("overlays start hidden", func(t *testing.T) {
		t.Parallel()
		for _, id := range []string{"global-search", "shortcut-help"} {
			tag := regexp.MustCompile(`<dialog id="` + id + `"[^>]*>`).FindString(page)
			require.NotEmpty(t, tag, id)
			assert.NotRegexp(t, `\sopen[\s>=]`, tag, id)
		}
		assert.Contains(t, page, `x-show="prefix" x-cloak`)
	})

	t.Run("skip link and nav hints", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, page, `href="#main"`)
		assert.Contains(t, page, `<main id="main" tabindex="-1"`)
		assert.Contains(t, page, `title="Wardrobe (g w)" aria-keyshortcuts="g w"`)
		assert.Contains(t, page, `aria-keyshortcuts="n i"`)
	})
}
