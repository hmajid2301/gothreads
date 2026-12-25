package pages_test

import (
	"regexp"
	"testing"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitRetailerField(t *testing.T) {
	t.Parallel()

	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Overshirt", Category: "Tops", Retailer: "Selfridges"}
	retailers := []string{"Arket", "Selfridges"}

	tests := []struct {
		name string
		page templ.Component
		want []string
	}{
		{
			name: "edit form prefills and suggests",
			page: pages.EditItem(pages.EditItemInput{Item: item, Retailers: retailers}),
			want: []string{`value="Selfridges"`},
		},
		{
			name: "new by-hand form suggests",
			page: pages.NewItem(pages.NewItemInput{Retailers: retailers}),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, tt.page)

			assert.Regexp(t, regexp.MustCompile(`<input[^>]*name="retailer"[^>]*list="retailers"[^>]*maxlength="100"`), html)
			assert.Contains(t, html, `<label for="retailer"`)
			assert.Contains(t, html, `<datalist id="retailers"><option value="Arket"></option><option value="Selfridges"></option></datalist>`)
			for _, want := range tt.want {
				assert.Contains(t, html, want)
			}
		})
	}
}

func TestUnitRetailerFieldFollowsPrice(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		page templ.Component
	}{
		{name: "edit", page: pages.EditItem(pages.EditItemInput{Item: service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee"}})},
		{name: "new prefill", page: pages.NewItem(pages.NewItemInput{Prefill: true, Name: "Tee"})},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Regexp(t, regexp.MustCompile(`(?s)name="price".*name="retailer"`), render(t, tt.page))
		})
	}
}
