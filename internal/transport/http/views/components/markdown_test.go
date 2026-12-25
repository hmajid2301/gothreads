package components_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitMarkdown(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		text    string
		want    string
		notWant []string
	}{
		{
			name: "plain text becomes a paragraph",
			text: "Wear the blue shirt.",
			want: "<p>Wear the blue shirt.</p>",
		},
		{
			name: "bold and italic",
			text: "Go **bold** or *soft*.",
			want: "<p>Go <strong>bold</strong> or <em>soft</em>.</p>",
		},
		{
			name: "unordered list after a sentence",
			text: "Pack:\n- tee\n- jeans",
			want: "<p>Pack:</p>\n<ul>\n<li>tee</li>\n<li>jeans</li>\n</ul>",
		},
		{
			name: "ordered list",
			text: "1. tee\n2. jeans",
			want: "<ol>\n<li>tee</li>\n<li>jeans</li>\n</ol>",
		},
		{
			name: "inline code and a line break",
			text: "Use `navy`\nwith white.",
			want: "<p>Use <code>navy</code><br>\nwith white.</p>",
		},
		{
			name:    "raw script block is omitted",
			text:    "<script>alert(1)</script>\n\nHi",
			want:    "<p>Hi</p>",
			notWant: []string{"<script", "alert", "raw HTML"},
		},
		{
			name:    "inline html is omitted",
			text:    `Hi <img src=x onerror="alert(1)"> there`,
			want:    "<p>Hi  there</p>",
			notWant: []string{"<img", "onerror"},
		},
		{
			name:    "javascript link keeps only its text",
			text:    "[click](javascript:alert(1))",
			want:    "<p>click</p>",
			notWant: []string{"<a", "javascript"},
		},
		{
			name:    "regular link keeps only its text",
			text:    "See [this](https://example.com).",
			want:    "<p>See this.</p>",
			notWant: []string{"<a", "href"},
		},
		{
			name: "bold item mention links to the item",
			text: "Try your **Chambray Shirt** [[7f7cda96-d5cd-4460-bbeb-78cd41a23acc]].",
			want: `<p>Try your <a href="/items/7f7cda96-d5cd-4460-bbeb-78cd41a23acc"><strong>Chambray Shirt</strong></a>.</p>`,
		},
		{
			name: "item mention with the outfit prefix links to the item",
			text: "**Grey Tee** [[outfit: 4dae7b31-304f-4249-b2ed-706c96b33e15]]",
			want: `<p><a href="/items/4dae7b31-304f-4249-b2ed-706c96b33e15"><strong>Grey Tee</strong></a></p>`,
		},
		{
			name:    "item mention without a bold name is dropped",
			text:    "Wear it [[7f7cda96-d5cd-4460-bbeb-78cd41a23acc]] today.",
			want:    "<p>Wear it today.</p>",
			notWant: []string{"[[", "<a"},
		},
		{
			name:    "heading becomes a bold paragraph",
			text:    "### Outfit",
			want:    "<p><strong>Outfit</strong></p>",
			notWant: []string{"<h3"},
		},
		{
			name:    "fenced code becomes an escaped paragraph",
			text:    "```\n<b>x</b>\ny\n```",
			want:    "<p>&lt;b&gt;x&lt;/b&gt;<br>\ny</p>",
			notWant: []string{"<pre"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var b strings.Builder
			require.NoError(t, components.Markdown(tt.text).Render(t.Context(), &b))

			got := strings.TrimSpace(b.String())
			assert.Equal(t, tt.want, got)
			for _, s := range tt.notWant {
				assert.NotContains(t, got, s)
			}
		})
	}
}
