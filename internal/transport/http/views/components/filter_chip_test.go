package components_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitFilterChipFill(t *testing.T) {
	t.Parallel()

	pastel := regexp.MustCompile(`^bg-(?:primary|accent|secondary|info|highlight)(?:-light)? text-ink$`)
	tests := []struct {
		kind components.FilterKind
		want string
	}{
		{kind: components.FilterKindIs, want: "bg-info text-ink"},
		{kind: components.FilterKindColour, want: "bg-highlight text-ink"},
		{kind: components.FilterKindCategory, want: "bg-secondary text-ink"},
		{kind: components.FilterKindBrand, want: "bg-accent text-ink"},
		{kind: components.FilterKindTag, want: "bg-accent text-ink"},
		{kind: components.FilterKindAttribute, want: "bg-primary-light text-ink"},
		{kind: components.FilterKindCollection, want: "bg-accent-light text-ink"},
		{kind: components.FilterKindSearch, want: "bg-card text-foreground"},
		{kind: components.FilterKind("unknown"), want: "bg-primary-light text-ink"},
	}
	for _, tt := range tests {
		t.Run(string(tt.kind), func(t *testing.T) {
			t.Parallel()

			got := components.FilterChipFill(tt.kind)

			assert.Equal(t, tt.want, got)
			if tt.kind != components.FilterKindSearch {
				assert.Regexp(t, pastel, got)
			}
		})
	}
}

func TestUnitFilterChip(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      components.FilterChipInput
		want    []string
		missing []string
	}{
		{
			name: "show-only chip",
			in:   components.FilterChipInput{Kind: components.FilterKindIs, Prefix: "is", Label: "Not worn lately", AriaLabel: "Not worn lately", RemoveURL: "/wardrobe"},
			want: []string{
				`href="/wardrobe"`, `aria-label="Remove filter: Not worn lately"`,
				"bg-info text-ink", "border-border", "rounded-full", "shadow-sm", "px-3 py-1", "text-xs font-semibold", "shrink-0",
				`<span class="opacity-70">is ·</span>`, "Not worn lately", "✕",
			},
			missing: []string{"bg-swatch-"},
		},
		{
			name: "colour chip shows a swatch dot",
			in:   components.FilterChipInput{Kind: components.FilterKindColour, Prefix: "colour", Label: "Navy", Swatch: "Navy", AriaLabel: "Colour: Navy", RemoveURL: "/wardrobe?brand=Uniqlo"},
			want: []string{"bg-highlight text-ink", "bg-swatch-navy", `aria-label="Remove filter: Colour: Navy"`, `href="/wardrobe?brand=Uniqlo"`},
		},
		{
			name: "extra attributes reach the link",
			in: components.FilterChipInput{
				Kind: components.FilterKindBrand, Prefix: "brand", Label: "H&M", AriaLabel: "Brand: H&M", RemoveURL: "/wardrobe",
				Attrs: templ.Attributes{"hx-target": "#wardrobe-content"},
			},
			want: []string{`hx-target="#wardrobe-content"`, "bg-accent text-ink", "H&amp;M", `aria-label="Remove filter: Brand: H&amp;M"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.FilterChip(tt.in).Render(t.Context(), &buf))
			html := buf.String()

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			assert.Equal(t, 1, strings.Count(html, "<a "))
		})
	}
}

func TestUnitFilterChipToggle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      components.FilterChipInput
		tag     string
		want    []string
		missing []string
	}{
		{
			name: "active link uses the kind fill",
			in:   components.FilterChipInput{Mode: components.ChipToggle, Kind: components.FilterKindTag, Label: "work", Count: "4", Href: "/outfits?tag=work", Active: true},
			tag:  "<a ",
			want: []string{
				`href="/outfits?tag=work"`, `aria-current="true"`, "bg-accent text-ink shadow-sm", "rounded-full", "border-2",
				`<span class="tabular-nums opacity-70">4</span>`, "work",
			},
			missing: []string{"aria-pressed", "bg-card", "Remove filter"},
		},
		{
			name:    "inactive link sits on the card",
			in:      components.FilterChipInput{Mode: components.ChipToggle, Kind: components.FilterKindTag, Label: "work", Href: "/outfits?tag=work"},
			tag:     "<a ",
			want:    []string{"bg-card text-foreground"},
			missing: []string{"aria-current", "bg-accent", "tabular-nums"},
		},
		{
			name: "active button is pressed",
			in: components.FilterChipInput{
				Mode: components.ChipToggle, Kind: components.FilterKindIs, Label: "Washes", Count: "2", Active: true,
				Attrs: templ.Attributes{"@click": "kind = 'wash'", ":aria-pressed": "(kind === 'wash').toString()"},
			},
			tag: "<button ",
			want: []string{
				`type="button"`, `aria-pressed="true"`, `@click="kind = &#39;wash&#39;"`, `:aria-pressed="(kind === &#39;wash&#39;).toString()"`,
				"not-aria-pressed:hover:bg-surface bg-card text-foreground aria-pressed:bg-info aria-pressed:text-ink aria-pressed:shadow-sm",
				`Washes <span class="tabular-nums opacity-70">2</span>`,
			},
			missing: []string{"href=", "aria-current"},
		},
		{
			name: "inactive button keeps the same classes",
			in:   components.FilterChipInput{Mode: components.ChipToggle, Kind: components.FilterKindCategory, Label: "Tops"},
			tag:  "<button ",
			want: []string{`aria-pressed="false"`, "bg-card text-foreground aria-pressed:bg-secondary aria-pressed:text-ink"},
		},
		{
			name: "search kind still marks the pressed chip",
			in:   components.FilterChipInput{Mode: components.ChipToggle, Kind: components.FilterKindSearch, Label: "linen"},
			tag:  "<button ",
			want: []string{"bg-card text-foreground aria-pressed:shadow-sm"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.FilterChip(tt.in).Render(t.Context(), &buf))
			html := buf.String()

			assert.Equal(t, 1, strings.Count(html, tt.tag))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range append(tt.missing, "✕", ":class") {
				assert.NotContains(t, html, s)
			}
		})
	}
}
