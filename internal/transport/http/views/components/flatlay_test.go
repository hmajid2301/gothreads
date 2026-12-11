package components_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitFlatLay(t *testing.T) {
	t.Parallel()

	tee := service.Item{Name: "Tee", Category: "Tops", ImageURL: "/img/tee.jpg"}
	jeans := service.Item{Name: "Jeans", Category: "Bottoms"}
	shoes := service.Item{Name: "Shoes", Category: "Shoes", ImageURL: "/img/shoes.jpg"}

	tests := []struct {
		name      string
		component templ.Component
		want      []string
		notWant   []string
	}{
		{
			name:      "thumb with cover shows only the cover",
			component: components.FlatLayThumb(components.FlatLayInput{Items: []service.Item{tee}, Cover: "/img/cover.jpg"}),
			want:      []string{`src="/img/cover.jpg"`},
			notWant:   []string{"/img/tee.jpg", "return"},
		},
		{
			name:      "thumb without cover stacks items",
			component: components.FlatLayThumb(components.FlatLayInput{Items: []service.Item{tee, jeans}}),
			want:      []string{`src="/img/tee.jpg"`, "👖"},
			notWant:   []string{"return"},
		},
		{
			name:      "thumb caps items and shows overflow count",
			component: components.FlatLayThumb(components.FlatLayInput{Items: []service.Item{tee, jeans, shoes}, Max: 2}),
			want:      []string{"+1"},
			notWant:   []string{"/img/shoes.jpg"},
		},
		{
			name:      "preview with cover fills panel",
			component: components.OutfitPreview([]service.Item{tee}, "/img/cover.jpg"),
			want:      []string{`src="/img/cover.jpg"`, "object-cover"},
			notWant:   []string{"/img/tee.jpg", "return"},
		},
		{
			name:      "preview without cover renders flat lay",
			component: components.OutfitPreview([]service.Item{tee, jeans}, ""),
			want:      []string{`src="/img/tee.jpg"`, "👖"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, tt.component.Render(t.Context(), &buf))
			html := buf.String()

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.False(t, strings.Contains(html, s), "unexpected %q in %s", s, html)
			}
		})
	}
}
