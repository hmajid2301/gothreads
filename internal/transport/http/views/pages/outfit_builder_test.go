package pages_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitOutfitBuilderNameButton(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		outfit *service.Outfit
		want   []string
	}{
		{
			name: "new outfit",
			want: []string{
				`hx-post="/outfits/name"`,
				`hx-include="#selected-items-list input[name='item_ids'], #outfit-description"`,
				`:disabled="selectedItems.length === 0 || naming"`,
				`aria-label="Name with AI"`,
				`id="outfit-name"`, `id="outfit-description"`,
			},
		},
		{
			name:   "editing keeps the saved name",
			outfit: &service.Outfit{Name: "Office Fit", Description: "Smart"},
			want:   []string{`value="Office Fit"`, ">Smart</textarea>", `aria-label="Name with AI"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitBuilder(nil, tt.outfit))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
		})
	}
}
