package pages_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitOutfitPhotosGopher(t *testing.T) {
	t.Parallel()

	items := []service.Item{
		{ID: uuid.Must(uuid.NewV7()), Name: "Navy Overshirt", Category: "Outerwear"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Grey Crew Tee", Category: "Tops"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Dark Straight Jeans", Category: "Bottoms"},
	}
	photo := service.OutfitPhoto{ID: uuid.Must(uuid.NewV7()), ImageURL: "/images/outfits/me.jpg"}
	gopher := []string{
		`id="outfit-gopher"`,
		`aria-label="Gopher wearing Grey Crew Tee, Dark Straight Jeans, and Navy Overshirt"`,
		"No photo yet, here’s the gopher in it.",
	}

	for _, tt := range []struct {
		name   string
		outfit service.Outfit
		gopher bool
	}{
		{name: "no photo shows the gopher", outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Weekend", Items: items}, gopher: true},
		{name: "a photo hides the gopher", outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Weekend", Items: items, Photos: []service.OutfitPhoto{photo}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body := render(t, pages.OutfitPhotos(tt.outfit))

			assert.Contains(t, body, `id="outfit-photos"`)
			assert.Contains(t, body, `name="image"`)
			for _, want := range gopher {
				if tt.gopher {
					assert.Contains(t, body, want)
				} else {
					assert.NotContains(t, body, want)
				}
			}
			if !tt.gopher {
				assert.Contains(t, body, `src="/images/outfits/me.jpg?w=480"`)
			}
		})
	}
}
