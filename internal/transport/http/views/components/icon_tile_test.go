package components_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitIconTile(t *testing.T) {
	t.Parallel()

	const md = "h-10 w-10 text-lg"

	tests := []struct {
		name      string
		in        components.IconTileInput
		fill      string
		size      string
		wantNoInk bool
	}{
		{name: "primary", in: components.IconTileInput{Fill: components.IconTilePrimary, Size: components.IconTileMedium, Glyph: "⌂"}, fill: "bg-primary text-ink", size: md},
		{name: "primary light", in: components.IconTileInput{Fill: components.IconTilePrimaryLight, Size: components.IconTileMedium, Glyph: "⌂"}, fill: "bg-primary-light text-ink", size: md},
		{name: "accent", in: components.IconTileInput{Fill: components.IconTileAccent, Size: components.IconTileMedium, Glyph: "✦"}, fill: "bg-accent text-ink", size: md},
		{name: "accent light", in: components.IconTileInput{Fill: components.IconTileAccentLight, Size: components.IconTileMedium, Glyph: "✦"}, fill: "bg-accent-light text-ink", size: md},
		{name: "secondary", in: components.IconTileInput{Fill: components.IconTileSecondary, Size: components.IconTileMedium, Glyph: "☁"}, fill: "bg-secondary text-ink", size: md},
		{name: "info", in: components.IconTileInput{Fill: components.IconTileInfo, Size: components.IconTileMedium, Glyph: "☁"}, fill: "bg-info text-ink", size: md},
		{name: "highlight", in: components.IconTileInput{Fill: components.IconTileHighlight, Size: components.IconTileMedium, Glyph: "☁"}, fill: "bg-highlight text-ink", size: md},
		{name: "small", in: components.IconTileInput{Fill: components.IconTileInfo, Size: components.IconTileSmall, Glyph: "☁"}, fill: "bg-info text-ink", size: "h-8 w-8 text-sm"},
		{name: "unknown fill", in: components.IconTileInput{Fill: components.IconTileFill("chartreuse"), Size: components.IconTileMedium, Glyph: "⌂"}, fill: "bg-surface text-foreground", size: md, wantNoInk: true},
		{name: "empty fill", in: components.IconTileInput{Size: components.IconTileMedium, Glyph: "⌂"}, fill: "bg-surface text-foreground", size: md, wantNoInk: true},
		{name: "unknown size", in: components.IconTileInput{Fill: components.IconTilePrimary, Size: components.IconTileSize("xl"), Glyph: "⌂"}, fill: "bg-primary text-ink", size: md},
		{name: "escapes glyph", in: components.IconTileInput{Fill: components.IconTilePrimary, Size: components.IconTileMedium, Glyph: "<b>"}, fill: "bg-primary text-ink", size: md},
	}

	base := []string{"border-2", "border-border", "rounded-btn", "inline-flex", "items-center", "justify-center"}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			el := renderElement(t, components.IconTile(tt.in), "span")

			assert.Contains(t, el.attrs, `aria-hidden="true"`)
			assert.Subset(t, el.classes, base)
			assert.Subset(t, el.classes, strings.Fields(tt.fill))
			assert.Subset(t, el.classes, strings.Fields(tt.size))
			if tt.wantNoInk {
				assert.NotContains(t, el.classes, "text-ink")
			}
			assert.Equal(t, templEscape(tt.in.Glyph), el.inner)
		})
	}
}

func templEscape(s string) string {
	return strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(s)
}
