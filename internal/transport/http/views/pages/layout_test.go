package pages_test

import (
	"bytes"
	"regexp"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitMobileLayoutDoesNotOverflow(t *testing.T) {
	t.Parallel()

	items := []service.Item{{Name: "Tee", Category: "Tops"}}

	tests := []struct {
		name    string
		page    templ.Component
		want    []*regexp.Regexp
		missing []*regexp.Regexp
	}{
		{
			name:    "wardrobe chips keep hidden radios inside the chip",
			page:    pages.Wardrobe(pages.WardrobeView{Items: items}),
			want:    []*regexp.Regexp{regexp.MustCompile(`<label class="[^"]*\brelative\b[^"]*">\s*<input type="radio" name="category"`)},
			missing: []*regexp.Regexp{regexp.MustCompile(`<label class="flex-shrink-0 cursor-pointer">`)},
		},
		{
			name: "outfit builder columns can shrink",
			page: pages.OutfitBuilder(pages.OutfitBuilderInput{Items: items}),
			want: []*regexp.Regexp{
				regexp.MustCompile(`<div class="[^"]*\bmin-w-0\b[^"]*\blg:sticky\b`),
				regexp.MustCompile(`<div class="min-w-0"><div class="[^"]*\bflex-col\b`),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, tt.page.Render(t.Context(), &buf))
			html := buf.String()
			for _, re := range tt.want {
				assert.Regexp(t, re, html)
			}
			for _, re := range tt.missing {
				assert.NotRegexp(t, re, html)
			}
		})
	}
}
