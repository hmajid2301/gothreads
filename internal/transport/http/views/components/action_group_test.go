package components_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitActionGroup(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		c       templ.Component
		want    []string
		notWant []string
	}{
		{
			name: "one joined pill split by dividers",
			c:    components.ActionGroup("Outfit actions"),
			want: []string{
				`<div role="group" aria-label="Outfit actions" class="border-border rounded-btn shadow-btn bg-card flex overflow-hidden border-3">`,
			},
		},
		{
			name: "link cell shows its label from md up and keeps an aria-label",
			c:    components.ActionCell(components.Action{Label: "Edit", AriaLabel: "Edit outfit", Icon: "edit", Href: "/outfits/1/edit"}),
			want: []string{
				`<a href="/outfits/1/edit" aria-label="Edit outfit" class="border-border text-foreground hover:bg-surface flex h-11 min-w-11 cursor-pointer items-center justify-center gap-2 border-l-2 text-sm font-semibold first:border-l-0 md:px-4">`,
				`<svg class="h-5 w-5 shrink-0" aria-hidden="true"`,
				`<span class="hidden md:inline">Edit</span>`,
			},
			notWant: []string{"<button"},
		},
		{
			name: "button cell passes attrs through and uses the label as its name",
			c:    components.ActionCell(components.Action{Label: "Share", Icon: "share", Attrs: templ.Attributes{"@click": "shareOpen = true", "aria-haspopup": "dialog"}}),
			want: []string{
				`<button type="button" aria-label="Share"`,
				`@click="shareOpen = true"`,
				`aria-haspopup="dialog"`,
				`<span class="hidden md:inline">Share</span>`,
			},
			notWant: []string{"<a "},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := renderComponent(t, tt.c)

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitFavouriteAction(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		favourite bool
		want      []string
	}{
		{
			name: "not saved stars with PUT",
			want: []string{
				`hx-put="/outfits/1/favourite"`,
				`aria-pressed="false"`,
				`title="Add to favourites"`,
				`<span class="hidden md:inline">Favourite</span>`,
			},
		},
		{
			name:      "saved unstars with DELETE and reads Saved",
			favourite: true,
			want: []string{
				`hx-delete="/outfits/1/favourite"`,
				`aria-pressed="true"`,
				`title="Remove from favourites"`,
				`<span class="hidden md:inline">Saved</span>`,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := renderComponent(t, components.FavouriteAction("outfit-favourite", "/outfits/1/favourite", tt.favourite))

			assert.Contains(t, html, `<button type="button" id="outfit-favourite"`)
			assert.Contains(t, html, `hx-target="#outfit-favourite" hx-swap="outerHTML"`)
			assert.Contains(t, html, `aria-label="Favourite"`)
			assert.Contains(t, html, "aria-pressed:bg-highlight aria-pressed:text-ink", "state colour comes from aria-pressed")
			assert.Contains(t, html, `group-aria-pressed:fill-current`, "the star fills when pressed")
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
		})
	}
}

func renderComponent(t *testing.T, c templ.Component) string {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, c.Render(t.Context(), &buf))
	return strings.TrimSpace(buf.String())
}
