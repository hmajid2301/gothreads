package pages

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitItemArticle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		want string
	}{
		{name: "White Tee", want: "a"},
		{name: "Orange Bomber", want: "an"},
		{name: "Dark Jeans", want: ""},
		{name: "Tan Sneakers", want: ""},
		{name: "Sunglasses", want: ""},
		{name: "Slip Dress", want: "a"},
		{name: "Levi's 501", want: "a"},
		{name: "Uniform Blazer", want: "a"},
		{name: "Heirloom Watch", want: "an"},
		{name: "Ivory Cardigan", want: "an"},
		{name: "Canvas Tote", want: "a"},
		{name: "  ", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, itemArticle(tt.name))
		})
	}
}

func TestUnitSharedSentence(t *testing.T) {
	t.Parallel()

	jacket := service.Item{Name: "Rust Bomber Jacket", Category: "Outerwear"}
	tee := service.Item{Name: "White Tee", Category: "Tops"}
	jeans := service.Item{Name: "Dark Jeans", Category: "Bottoms"}
	sneakers := service.Item{Name: "Tan Sneakers", Category: "Shoes"}

	tests := []struct {
		name  string
		items []service.Item
		want  string
	}{
		{name: "no items", items: nil, want: ""},
		{name: "one item", items: []service.Item{tee}, want: "Wearing a [White Tee]."},
		{name: "two items", items: []service.Item{jeans, tee}, want: "Wearing a [White Tee] and [Dark Jeans]."},
		{
			name:  "Oxford comma, head-to-toe order",
			items: []service.Item{sneakers, jeans, tee, jacket},
			want:  "Wearing a [Rust Bomber Jacket], a [White Tee], [Dark Jeans], and [Tan Sneakers].",
		},
		{
			name:  "uncategorised items come last",
			items: []service.Item{{Name: "Umbrella", Category: "Other"}, tee},
			want:  "Wearing a [White Tee] and an [Umbrella].",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var b strings.Builder
			for _, p := range sharedSentence(tt.items) {
				if p.Item < 0 {
					b.WriteString(p.Text)
					continue
				}
				fmt.Fprintf(&b, "[%s]", tt.items[p.Item].Name)
			}
			assert.Equal(t, tt.want, b.String())
		})
	}
}
