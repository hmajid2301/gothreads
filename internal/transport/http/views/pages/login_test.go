package pages_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
		{name: "login", component: pages.Login(components.LoginGophers()[0])},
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

const themeInitMarker = "document.documentElement.dataset.theme = 'dark'"
