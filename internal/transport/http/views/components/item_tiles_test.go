package components_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitItemTiles(t *testing.T) {
	t.Parallel()

	tee := service.Item{Name: "Tee", Category: "Tops", ImageURL: "/img/tee.jpg"}
	jeans := service.Item{Name: "Jeans", Category: "Bottoms"}

	tests := []struct {
		name    string
		items   []service.Item
		want    []string
		notWant []string
	}{
		{name: "one item", items: []service.Item{tee}, want: []string{`src="/img/tee.jpg"`, `class="grid grid-cols-2"`}, notWant: []string{"+"}},
		{name: "missing image shows category emoji", items: []service.Item{jeans}, want: []string{"👖"}},
		{name: "four items fit", items: []service.Item{tee, tee, tee, jeans}, want: []string{"👖"}, notWant: []string{"+1"}},
		{name: "six items show three and a count", items: []service.Item{tee, tee, tee, jeans, jeans, jeans}, want: []string{"+3"}, notWant: []string{"👖"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.ItemTiles(tt.items, "grid grid-cols-2").Render(t.Context(), &buf))
			for _, s := range tt.want {
				assert.Contains(t, buf.String(), s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, buf.String(), s)
			}
		})
	}
}

func TestUnitCategoryCounts(t *testing.T) {
	t.Parallel()

	items := []service.Item{{Category: "Tops"}, {Category: "Accessories"}, {Category: "Accessories"}, {Category: "Shoes"}}
	assert.Equal(t, []components.CategoryCount{{Category: "Tops", N: 1}, {Category: "Accessories", N: 2}, {Category: "Shoes", N: 1}}, components.CategoryCounts(items))
	assert.Empty(t, components.CategoryCounts(nil))

	var buf bytes.Buffer
	require.NoError(t, components.ChipCategoryCount(components.CategoryCount{Category: "Accessories", N: 2}).Render(t.Context(), &buf))
	assert.Contains(t, buf.String(), "2× Accessories")
	assert.Contains(t, buf.String(), "bg-cat-accessories")
}
