package components_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitIcon(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		icon    string
		class   string
		want    []string
		notWant []string
	}{
		{
			name:  "inlines the svg and keeps it decorative",
			icon:  "search",
			class: "h-5 w-5",
			want:  []string{`<svg class="h-5 w-5" aria-hidden="true" focusable="false"`, `stroke="currentColor"`, `viewBox="0 0 24 24"`},
		},
		{
			name: "defaults to a small square",
			icon: "home",
			want: []string{`class="h-4 w-4 shrink-0"`},
		},
		{
			name:    "unknown icon renders nothing",
			icon:    "does-not-exist",
			notWant: []string{"<svg"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.Icon(tt.icon, tt.class).Render(t.Context(), &buf))
			for _, s := range tt.want {
				assert.Contains(t, buf.String(), s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, buf.String(), s)
			}
		})
	}
}

func TestUnitIconSetIsComplete(t *testing.T) {
	t.Parallel()

	for _, name := range []string{
		"home", "wardrobe", "outfits", "calendar", "ask", "insights", "laundry", "wishlist", "trips", "sharing", "sizes", "taste",
		"settings", "logout", "menu", "close", "search", "sun", "moon", "account", "add", "keyboard",
		"tops", "bottoms", "shoes", "outerwear", "accessories", "dresses", "basket", "edit", "star", "share", "more",
	} {
		assert.True(t, components.HasIcon(name), name)
	}
	for _, category := range []string{"Tops", "Bottoms", "Shoes", "Outerwear", "Accessories", "Dresses", "Unknown"} {
		assert.True(t, components.HasIcon(components.CategoryIcon(category)), category)
	}
}
