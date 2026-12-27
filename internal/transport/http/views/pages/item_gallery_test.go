package pages_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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

	coverOnly := service.Item{ID: itemID, Name: "Navy Oxford Shirt", ImageURL: "/images/front.png"}

	tests := []struct {
		name      string
		input     pages.ItemGalleryInput
		withAdd   bool
		want      []string
		missing   []string
		wantCount map[string]int
	}{
		{
			name:  "one make cover control under the carousel follows the shown photo",
			input: pages.ItemGalleryInput{Item: item, Editable: true},
			want: []string{
				fmt.Sprintf(`hx-post="/items/%s/photos/%s/cover"`, itemID, back), `aria-label="Make photo 2 the cover"`, `x-show="active === 1"`,
				fmt.Sprintf(`hx-post="/items/%s/photos/%s/cover"`, itemID, detail), `aria-label="Make photo 3 the cover"`, `x-show="active === 2"`,
				`aria-disabled="true" x-show="active === 0" x-cloak`, "Cover photo</button>",
			},
			missing:   []string{`aria-label="Make photo 1 the cover"`, "Make cover, photo"},
			wantCount: map[string]int{"Make cover</button>": 2},
		},
		{
			name:  "delete is an icon button on each extra thumbnail",
			input: pages.ItemGalleryInput{Item: item, Editable: true},
			want: []string{
				fmt.Sprintf(`hx-delete="/items/%s/photos/%s"`, itemID, detail), `aria-label="Delete photo 3"`, `hx-confirm="Delete photo 3?"`,
				`aria-label="Delete photo 2"`, "h-8 w-8", "focus-visible:ring-3", ">✕</span>", ">Cover</span>",
			},
			missing: []string{`aria-label="Delete photo 1"`, ">Delete</button>", "group-hover:opacity"},
		},
		{
			name:    "a cover without extra photos has no cover control",
			input:   pages.ItemGalleryInput{Item: coverOnly, Editable: true},
			missing: []string{"Make cover", "Cover photo</button>"},
		},
		{
			name:    "the gallery alone has no add-photos form",
			input:   pages.ItemGalleryInput{Item: item, Editable: true, Pending: true},
			missing: []string{`id="add-photos"`, "Add photos"},
		},
		{
			name:    "add photos group offers choose, take and keep background",
			input:   pages.ItemGalleryInput{Item: item, Editable: true},
			withAdd: true,
			want: []string{
				`id="add-photos"`, `aria-labelledby="add-photos-label"`, ">Add photos</p>", fmt.Sprintf(`hx-post="/items/%s/photos"`, itemID), `hx-target="#item-gallery"`,
				`aria-label="Choose photos"`, " multiple ", `aria-label="Take a photo"`, `capture="environment"`,
				`role="switch"`, `aria-checked="false"`, `:aria-checked="keep.toString()"`, `name="remove_background"`,
				`x-show="!keep" x-cloak`, `x-show="keep" x-cloak`, "the background is removed automatically", "exactly as taken",
				"bg-background group-aria-checked:bg-secondary", "bg-muted-foreground group-aria-checked:bg-card",
			},
			missing: []string{"Replace photo", ":class", "＋", `hx-swap-oob`},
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
			withAdd: true,
			want:    []string{`<p id="add-photos"`, "maximum of 8 extra photos"},
			missing: []string{`name="remove_background"`},
		},
		{
			name:    "read-only gallery has no owner controls",
			input:   pages.ItemGalleryInput{Item: item},
			withAdd: true,
			want:    []string{`aria-label="Show photo 2"`},
			missing: []string{"Make cover", "Delete photo", "Add photos"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			component := pages.ItemGallery(tt.input)
			if tt.withAdd {
				component = pages.ItemPhotos(tt.input)
			}
			html := render(t, component)

			for _, w := range tt.want {
				assert.Contains(t, html, w)
			}
			for _, m := range tt.missing {
				assert.NotContains(t, html, m)
			}
			for sub, n := range tt.wantCount {
				assert.Equal(t, n, strings.Count(html, sub), sub)
			}
		})
	}
}

func TestUnitItemPhotosKeepsAddFormOutsidePolledGallery(t *testing.T) {
	t.Parallel()

	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Oxford Shirt", ImageURL: "/images/front.png", Photos: []service.ItemPhoto{{ID: uuid.Must(uuid.NewV7()), ImageURL: "/images/back.png"}}}
	input := pages.ItemGalleryInput{Item: item, Editable: true, Pending: true}

	gallery := render(t, pages.ItemGallery(input))
	page := render(t, pages.ItemPhotos(input))

	require.True(t, strings.HasPrefix(page, gallery), "the polled gallery comes first and stands alone")
	assert.Contains(t, page[len(gallery):], `<form id="add-photos"`)
}
