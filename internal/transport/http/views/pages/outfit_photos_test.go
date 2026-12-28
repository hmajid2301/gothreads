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
	unfit := []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Leather Belt", Category: "Accessories"}}
	bigTiles := []string{
		`class="bg-surface flex h-40 w-32 items-end justify-center rounded-lg px-1 pb-1.5 sm:h-48 sm:w-40"`,
		`class="border-border bg-surface hover:bg-card focus-within:ring-primary-strong flex h-43 w-20 cursor-pointer`,
	}
	dressed := []string{
		`id="outfit-gopher"`,
		`aria-label="Gopher wearing Grey Crew Tee, Dark Straight Jeans, and Navy Overshirt"`,
		"No photo yet, here’s the gopher in it.",
	}
	hanger := []string{
		`id="outfit-gopher"`,
		`aria-label="Gopher holding an empty hanger"`,
		"No photo yet.",
	}

	for _, tt := range []struct {
		name    string
		outfit  service.Outfit
		want    []string
		notWant []string
	}{
		{
			name:    "no photo shows the gopher",
			outfit:  service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Weekend", Items: items},
			want:    append(dressed, bigTiles...),
			notWant: []string{`aria-label="View full size photo"`},
		},
		{
			name:    "no photo and nothing the gopher can wear shows the hanger without claiming it is dressed",
			outfit:  service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Belted", Items: unfit},
			want:    hanger,
			notWant: []string{"here’s the gopher in it"},
		},
		{
			name:    "a photo hides the gopher",
			outfit:  service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Weekend", Items: items, Photos: []service.OutfitPhoto{photo}},
			want:    []string{`aria-label="View full size photo"`, `flex h-24 w-20 cursor-pointer`},
			notWant: append(append(dressed, "No photo yet"), bigTiles...),
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body := render(t, pages.OutfitPhotos(tt.outfit))

			assert.Contains(t, body, `id="outfit-photos"`)
			assert.Contains(t, body, `name="image"`)
			for _, want := range tt.want {
				assert.Contains(t, body, want)
			}
			for _, notWant := range tt.notWant {
				assert.NotContains(t, body, notWant)
			}
		})
	}
}
