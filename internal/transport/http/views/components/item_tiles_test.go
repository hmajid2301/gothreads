package components_test

import (
	"bytes"
	"regexp"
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
		name  string
		items []service.Item
		want  []string
	}{
		{name: "one item", items: []service.Item{tee}, want: []string{`src="/img/tee.jpg"`, `class="grid grid-cols-2"`}},
		{name: "missing image shows category emoji", items: []service.Item{jeans}, want: []string{"👖"}},
		{name: "four items fit", items: []service.Item{tee, tee, tee, jeans}, want: []string{"👖"}},
		{name: "six items all render without a count", items: []service.Item{tee, tee, tee, jeans, jeans, jeans}, want: []string{`src="/img/tee.jpg"`, "👖"}},
	}

	plusCount := regexp.MustCompile(`\+\d`)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.ItemTiles(tt.items, "grid grid-cols-2").Render(t.Context(), &buf))
			for _, s := range tt.want {
				assert.Contains(t, buf.String(), s)
			}
			assert.NotRegexp(t, plusCount, buf.String())
		})
	}
}
