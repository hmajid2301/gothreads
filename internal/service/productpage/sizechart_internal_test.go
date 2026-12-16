package productpage

import (
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

func TestUnitChartFromHTML(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		html string
		want string
	}{
		{
			name: "table under a size guide heading",
			html: `<h2>Size guide</h2><table><tr><th>Size</th><th>Chest (cm)</th></tr><tr><td>S</td><td>88-92</td></tr><tr><td>M</td><td>96-100</td></tr></table>`,
			want: "Size | Chest (cm)\nS | 88-92\nM | 96-100",
		},
		{
			name: "caption counts as heading",
			html: `<table><caption>Sizing</caption><tr><td>XS</td><td>32 in</td></tr></table>`,
			want: "Sizing\nXS | 32 in",
		},
		{
			name: "table without size tokens",
			html: `<h2>Size chart</h2><table><tr><td>Delivery</td><td>Free</td></tr></table>`,
			want: "",
		},
		{
			name: "size table with no guide wording",
			html: `<h2>Specs</h2><table><tr><td>S</td><td>M</td></tr></table>`,
			want: "",
		},
		{
			name: "no tables",
			html: `<p>Size guide coming soon</p>`,
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, chartFromHTML(strings.NewReader(tt.html)).chart)
		})
	}
}

func TestUnitChartFromHTMLCapped(t *testing.T) {
	t.Parallel()

	var b strings.Builder
	b.WriteString(`<h2>Size guide</h2><table>`)
	for range 2000 {
		b.WriteString(`<tr><td>M</td><td>96-100 cm</td></tr>`)
	}
	b.WriteString(`</table>`)

	got := chartFromHTML(strings.NewReader(b.String())).chart
	assert.Equal(t, maxChartRunes, utf8.RuneCountInString(got))
}

func TestUnitSizeGuideLinks(t *testing.T) {
	t.Parallel()

	base, _ := url.Parse("https://shop.example/products/tee")
	links := []anchor{
		{href: "/pages/size-guide", text: "Size guide"},
		{href: "/pages/size-guide", text: "Sizing"},
		{href: "https://evil.example/size-chart", text: "Size chart"},
		{href: "/help/delivery", text: "Delivery"},
		{href: "/fit?sizechart=1", text: "Find your fit"},
		{href: "/measurements", text: "How to measure"},
		{href: "javascript:void(0)", text: "Size guide"},
	}

	got := sizeGuideLinks(base, links)

	assert.Equal(t, []string{"https://shop.example/pages/size-guide", "https://shop.example/fit?sizechart=1"}, urlStrings(got))
}

func urlStrings(us []*url.URL) []string {
	out := make([]string, len(us))
	for i, u := range us {
		out[i] = u.String()
	}
	return out
}
