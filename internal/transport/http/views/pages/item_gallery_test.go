package pages_test

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitItemGallery(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	back, detail := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	item := service.Item{ID: itemID, Name: "Navy Oxford Shirt", ImageURL: "/images/front.png", Photos: []service.ItemPhoto{
		{ID: back, ImageURL: "/images/back.png"}, {ID: detail, ImageURL: "/images/detail.png"},
	}}
	full := item
	full.Photos = make([]service.ItemPhoto, service.MaxItemPhotos)
	for i := range full.Photos {
		full.Photos[i] = service.ItemPhoto{ID: uuid.Must(uuid.NewV7()), ImageURL: fmt.Sprintf("/images/%d.png", i)}
	}

	tests := []struct {
		name    string
		input   pages.ItemGalleryInput
		want    []string
		missing []string
	}{
		{
			name:  "extra photos get labelled make cover and delete buttons",
			input: pages.ItemGalleryInput{Item: item, Editable: true},
			want: []string{
				fmt.Sprintf(`hx-post="/items/%s/photos/%s/cover"`, itemID, back), `aria-label="Make cover, photo 2"`, ">Make cover</button>",
				fmt.Sprintf(`hx-delete="/items/%s/photos/%s"`, itemID, detail), `aria-label="Delete photo 3"`, `hx-confirm="Delete photo 3?"`, ">Delete</button>",
				">Cover</span>",
			},
			missing: []string{"★", `title="Remove"`, `aria-label="Make cover, photo 1"`},
		},
		{
			name:  "add photos group offers choose, take and keep background",
			input: pages.ItemGalleryInput{Item: item, Editable: true},
			want: []string{
				`aria-labelledby="add-photos-label"`, ">Add photos</p>", fmt.Sprintf(`hx-post="/items/%s/photos"`, itemID),
				`aria-label="Choose photos"`, " multiple ", `aria-label="Take a photo"`, `capture="environment"`,
				`role="switch"`, `aria-checked="false"`, `:aria-checked="keep.toString()"`, `name="remove_background"`,
				"the background is removed automatically", "exactly as taken",
			},
			missing: []string{"Replace photo", ":class", "＋"},
		},
		{
			name:    "pending photos poll for the gallery",
			input:   pages.ItemGalleryInput{Item: item, Editable: true, Pending: true},
			want:    []string{fmt.Sprintf(`hx-get="/items/%s/photos?have=3"`, itemID), `hx-trigger="every 2s"`},
		},
		{
			name:    "no polling when nothing is pending",
			input:   pages.ItemGalleryInput{Item: item, Editable: true},
			missing: []string{`hx-trigger="every 2s"`},
		},
		{
			name:    "a full item explains the limit instead of offering uploads",
			input:   pages.ItemGalleryInput{Item: full, Editable: true},
			want:    []string{"maximum of 8 extra photos"},
			missing: []string{`name="remove_background"`},
		},
		{
			name:    "read-only gallery has no owner controls",
			input:   pages.ItemGalleryInput{Item: item},
			want:    []string{`aria-label="Show photo 2"`},
			missing: []string{"Make cover", ">Delete</button>", "Add photos"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.ItemGallery(tt.input))

			for _, w := range tt.want {
				assert.Contains(t, html, w)
			}
			for _, m := range tt.missing {
				assert.NotContains(t, html, m)
			}
		})
	}
}
