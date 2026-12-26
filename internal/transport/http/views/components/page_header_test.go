package components_test

import (
	"bytes"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitPageHeader(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		in       components.PageHeaderInput
		children templ.Component
		want     []string
		notWant  []string
	}{
		{
			name:    "title only",
			in:      components.PageHeaderInput{Title: "Repairs"},
			want:    []string{`<header data-page-header`, `<h1 class="text-foreground text-3xl leading-tight font-bold break-words md:text-4xl">Repairs</h1>`, `empty:hidden"></div>`},
			notWant: []string{"<p", "←", "tabular-nums", " id="},
		},
		{
			name: "subtitle, count and title id",
			in:   components.PageHeaderInput{Title: "Wardrobe", Count: "· 18", Subtitle: "Everything you own.", TitleID: "wardrobe-heading"},
			want: []string{`id="wardrobe-heading"`, `tabular-nums md:text-2xl">· 18</span>`, `<p class="text-muted-foreground mt-1.5 text-sm md:text-base">Everything you own.</p>`},
		},
		{
			name: "back link, eyebrow and marked title",
			in:   components.PageHeaderInput{Title: "2026", Mark: "so far", Eyebrow: "You", Back: components.PageHeaderLink{Label: "Insights", Href: "/insights"}},
			want: []string{`href="/insights"`, ">← Insights</a>", "uppercase text-muted-foreground\">You</p>", `md:text-4xl">2026 <mark`, ">so far</mark></h1>"},
		},
		{
			name:     "lede, tabs and actions",
			in:       components.PageHeaderInput{Title: "Insights", Subtitle: "ignored", Lede: templ.Raw(`<p id="lede">3 things</p>`), Tabs: templ.Raw(`<nav aria-label="Range"></nav>`)},
			children: templ.Raw(`<a href="/new">+ New</a>`),
			want:     []string{`<p id="lede">3 things</p>`, `<nav aria-label="Range"></nav></header>`, `empty:hidden"><a href="/new">+ New</a></div>`},
			notWant:  []string{"ignored"},
		},
		{
			name:    "escapes text",
			in:      components.PageHeaderInput{Title: "<b>", Subtitle: "<i>"},
			want:    []string{"&lt;b&gt;</h1>", "&lt;i&gt;</p>"},
			notWant: []string{"<b>", "<i>"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			if tt.children != nil {
				ctx = templ.WithChildren(ctx, tt.children)
			}
			var buf bytes.Buffer
			require.NoError(t, components.PageHeader(tt.in).Render(ctx, &buf))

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
