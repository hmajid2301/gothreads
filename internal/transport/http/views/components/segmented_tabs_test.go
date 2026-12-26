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

func TestUnitSegmentedTabs(t *testing.T) {
	t.Parallel()

	twoLinks := []components.Tab{{Label: "Month", Href: "/calendar", Active: true}, {Label: "Week", Href: "/calendar?view=week"}}

	tests := []struct {
		name    string
		in      components.SegmentedTabsInput
		want    []string
		notWant []string
	}{
		{
			name: "underline links mark the active one with aria-current",
			in:   components.SegmentedTabsInput{Label: "Item sections", Tabs: twoLinks},
			want: []string{
				`<nav aria-label="Item sections" class="border-border flex max-w-full gap-5 overflow-x-auto border-b-2 text-sm font-semibold whitespace-nowrap">`,
				`<a href="/calendar" aria-current="page" class="border-primary text-foreground -mb-0.5 shrink-0 cursor-pointer border-b-3 px-1 py-2 transition-colors">Month</a>`,
				`<a href="/calendar?view=week" class="text-muted-foreground hover:text-foreground -mb-0.5 shrink-0 cursor-pointer border-b-3 border-transparent px-1 py-2 transition-colors">Week</a>`,
			},
			notWant: []string{"role=", "hx-swap-oob", " id="},
		},
		{
			name: "pill links use the mint active fill",
			in:   components.SegmentedTabsInput{Label: "Calendar view", Variant: components.TabsPill, Tabs: twoLinks},
			want: []string{
				`<nav aria-label="Calendar view" class="border-border bg-card inline-flex max-w-full gap-1 self-start overflow-x-auto rounded-full border-2 p-1 text-sm font-semibold whitespace-nowrap">`,
				`aria-current="page" class="bg-secondary text-ink shrink-0 cursor-pointer rounded-full px-4 py-2.5 transition-colors md:py-1.5">Month</a>`,
				`class="text-muted-foreground hover:bg-surface hover:text-foreground shrink-0 cursor-pointer rounded-full px-4 py-2.5 transition-colors md:py-1.5">Week</a>`,
			},
		},
		{
			name: "count, id, oob and attrs pass through",
			in: components.SegmentedTabsInput{
				Label: "Item sections", ID: "item-tabs", OOB: true, Attrs: templ.Attributes{"tabindex": "-1"},
				Tabs: []components.Tab{{Label: "History", Href: "/items/1?tab=history", Count: "12", Attrs: templ.Attributes{"hx-get": "/items/1?tab=history", "hx-target": "#item-tab"}}},
			},
			want: []string{
				`<nav id="item-tabs" hx-swap-oob="true" aria-label="Item sections" tabindex="-1"`,
				`hx-get="/items/1?tab=history"`, `hx-target="#item-tab"`,
				`History <span class="tabular-nums opacity-70">12</span></a>`,
			},
		},
		{
			name: "alpine model renders a keyboard tablist",
			in: components.SegmentedTabsInput{
				Label: "Outfit views", ID: "outfit", Model: "view",
				Tabs: []components.Tab{{Label: "Flat lay", Key: "lay", Active: true}, {Label: "Card", Key: "card"}, {Label: "Receipt", Key: "receipt"}},
			},
			want: []string{
				`<div id="outfit" role="tablist" aria-label="Outfit views"`,
				`<button type="button" role="tab" id="outfit-tab-lay" x-ref="tab_lay" aria-controls="outfit-panel-lay" aria-selected="true" tabindex="0"`,
				`id="outfit-tab-card" x-ref="tab_card" aria-controls="outfit-panel-card" aria-selected="false" tabindex="-1"`,
				`@click="view = &#39;lay&#39;"`,
				`:aria-selected="(view === &#39;lay&#39;).toString()"`,
				`:tabindex="view === &#39;lay&#39; ? 0 : -1"`,
				`@keydown.right.prevent="view = &#39;card&#39;; $refs.tab_card.focus()"`,
				`@keydown.left.prevent="view = &#39;receipt&#39;; $refs.tab_receipt.focus()"`,
				`@keydown.home.prevent="view = &#39;lay&#39;; $refs.tab_lay.focus()"`,
				`@keydown.end.prevent="view = &#39;receipt&#39;; $refs.tab_receipt.focus()"`,
				`class="-mb-0.5 shrink-0 cursor-pointer border-b-3 px-1 py-2 transition-colors">Card</button>`,
				`:class="view === &#39;card&#39; ? &#39;border-primary text-foreground&#39; : &#39;text-muted-foreground hover:text-foreground border-transparent&#39;"`,
			},
			notWant: []string{"<nav", "<a ", "aria-current", `class="border-primary`},
		},
		{
			name:    "escapes labels",
			in:      components.SegmentedTabsInput{Label: "x", Tabs: []components.Tab{{Label: "<b>", Href: "/"}}},
			want:    []string{"&lt;b&gt;</a>"},
			notWant: []string{"<b>"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.SegmentedTabs(tt.in).Render(t.Context(), &buf))
			html := buf.String()

			for _, w := range tt.want {
				assert.Contains(t, html, w)
			}
			for _, nw := range tt.notWant {
				assert.NotContains(t, html, nw)
			}
		})
	}
}

func TestUnitSegmentedTabsOneActive(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		variant components.TabsVariant
		active  string
	}{
		{name: "underline", variant: components.TabsUnderline, active: "border-primary"},
		{name: "pill", variant: components.TabsPill, active: "bg-secondary"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			in := components.SegmentedTabsInput{Label: "x", Variant: tt.variant, Tabs: []components.Tab{{Label: "A", Href: "/a"}, {Label: "B", Href: "/b", Active: true}, {Label: "C", Href: "/c"}}}
			require.NoError(t, components.SegmentedTabs(in).Render(t.Context(), &buf))

			assert.Equal(t, 1, strings.Count(buf.String(), tt.active))
			assert.Equal(t, 1, strings.Count(buf.String(), `aria-current="page"`))
		})
	}
}
