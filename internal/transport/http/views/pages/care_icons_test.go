package pages_test

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/service/carelabel"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitEditItemCareIconsAI(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	button := fmt.Sprintf(`hx-post="/items/%s/care-icons"`, itemID)

	tests := []struct {
		name    string
		item    service.Item
		want    []string
		missing []string
	}{
		{
			name: "offers the button and seeds the notes",
			item: service.Item{ID: itemID, Name: "Tee", WashingDetails: "Hand wash"},
			want: []string{button, "Fill care icons with AI", `hx-include="#care-field, [name='care_notes'], [name='care_photo']:checked"`, `:disabled="!careNotes.trim() && !carePhoto"`, `careNotes: &#34;Hand wash&#34;`, `x-model="careNotes"`},
			missing: []string{`name="care_photo"`},
		},
		{
			name: "lists stored photos as label sources",
			item: service.Item{ID: itemID, Name: "Tee", ImageURL: "/images/items/u/cover.png", Photos: []service.ItemPhoto{{ImageURL: "/images/items/u/photos/i/label.png"}}},
			want: []string{`name="care_photo" value="" x-model="carePhoto" checked`, `value="/images/items/u/photos/i/label.png"`, "Care label photo 2"},
		},
		{
			name:    "skips photos that are not in the image store",
			item:    service.Item{ID: itemID, Name: "Tee", ImageURL: "https://shop.test/tee.png"},
			missing: []string{`name="care_photo"`},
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

func TestUnitCareFieldSuggestion(t *testing.T) {
	t.Parallel()

	rows := []carelabel.Instruction{{Kind: carelabel.HandWash, Text: "Hand wash"}}

	tests := []struct {
		name    string
		in      pages.CareFieldInput
		want    []string
		missing []string
	}{
		{name: "plain editor has no banner", in: pages.CareFieldInput{Rows: rows}, missing: []string{`role="status"`, "data-previous", "Undo"}},
		{name: "photo suggestion with undo", in: pages.CareFieldInput{Rows: rows, Previous: []carelabel.Instruction{{Kind: carelabel.DryClean, Text: "Dry clean"}}, Source: pages.CareSourcePhoto}, want: []string{"Filled from the care label photo", "data-previous=", "Dry clean", "Undo"}},
		{name: "notes suggestion over an empty editor", in: pages.CareFieldInput{Rows: rows, Source: pages.CareSourceNotes}, want: []string{"Filled from your care notes"}, missing: []string{"data-previous", "Undo"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.CareField(tt.in))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}
