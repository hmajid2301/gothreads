package pages_test

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitEditItemSwatchPicker(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	askButton := fmt.Sprintf(`hx-post="/items/%s/swatch"`, itemID)

	tests := []struct {
		name    string
		item    service.Item
		want    []string
		missing []string
	}{
		{
			name:    "saved swatch is selected",
			item:    service.Item{ID: itemID, Name: "Tee", Color: "Navy", ColorSwatch: "Stripes", ImageURL: "/images/x.png"},
			want:    []string{`name="color_swatch" value="Stripes" checked`, "swatch-stripes"},
			missing: []string{askButton, "Matched from the colour", `value="Navy" checked`},
		},
		{
			name:    "blank swatch is pre-filled from the colour text",
			item:    service.Item{ID: itemID, Name: "Tee", Color: "Charcoal marl", ImageURL: "/images/x.png"},
			want:    []string{`name="color_swatch" value="Grey" checked`, "Matched from the colour"},
			missing: []string{askButton},
		},
		{
			name:    "no match offers the photo suggestion",
			item:    service.Item{ID: itemID, Name: "Tee", Color: "Redwood", ImageURL: "/images/x.png"},
			want:    []string{`name="color_swatch" value="" checked`, askButton, "Suggest from photo"},
			missing: []string{"Matched from the colour"},
		},
		{
			name:    "no photo means no ai button",
			item:    service.Item{ID: itemID, Name: "Tee"},
			want:    []string{`name="color_swatch" value="" checked`},
			missing: []string{askButton},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.EditItem(pages.EditItemInput{Item: tt.item}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}
