package components_test

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitGopher(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		variant components.GopherVariant
		class   string
		wantSrc string
	}{
		{name: "blazer", variant: components.GopherBlazer, class: "h-32", wantSrc: `src="/static/img/gopher/blazer.svg"`},
		{name: "empty wardrobe", variant: components.GopherEmptyWardrobe, class: "h-24", wantSrc: `src="/static/img/gopher/empty-wardrobe.svg"`},
		{name: "not found", variant: components.GopherNotFound, class: "h-40", wantSrc: `src="/static/img/gopher/not-found.svg"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.Gopher(tt.variant, tt.class).Render(t.Context(), &buf))

			html := buf.String()
			assert.Contains(t, html, tt.wantSrc)
			assert.Contains(t, html, tt.class)
			assert.Contains(t, html, `alt=""`, "gopher art is decorative")
		})
	}
}

func TestUnitGopherVariantsHaveArt(t *testing.T) {
	t.Parallel()

	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	root := filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "..")

	for _, v := range components.GopherVariants() {
		t.Run(string(v), func(t *testing.T) {
			t.Parallel()

			_, err := os.Stat(filepath.Join(root, "static", "img", "gopher", string(v)+".svg"))
			assert.NoError(t, err, "missing art; run python3 assets/art/gopher.py")
		})
	}
}

func TestUnitLoginGophers(t *testing.T) {
	t.Parallel()

	got := components.LoginGophers()
	assert.Len(t, got, 5)
	assert.Contains(t, got, components.GopherBlazer)
	assert.NotContains(t, got, components.GopherNotFound, "page-state art must not appear on login")
}
