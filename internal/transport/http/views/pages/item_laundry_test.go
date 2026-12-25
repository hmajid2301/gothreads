package pages_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitWashButton(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		in      pages.LaundryInput
		oob     bool
		want    []string
		missing []string
	}{
		{
			name:    "in the wash marks it washed",
			in:      pages.LaundryInput{ItemID: itemID, InWash: true, Laundry: service.Laundry{WearsSinceWash: 4, Threshold: 5}},
			want:    []string{`id="item-wash"`, fmt.Sprintf(`hx-post="/items/%s/wash"`, itemID), `hx-swap="none"`, ">Mark washed<"},
			missing: []string{"Put in wash", "hx-swap-oob", "hx-put"},
		},
		{
			name:    "clean puts it in the wash",
			in:      pages.LaundryInput{ItemID: itemID, Laundry: service.Laundry{WearsSinceWash: 2, Threshold: 5}},
			oob:     true,
			want:    []string{`id="item-wash"`, fmt.Sprintf(`hx-put="/items/%s/in-wash"`, itemID), ">Put in wash<", `hx-swap-oob="true"`},
			missing: []string{"Mark washed", "/wash\""},
		},
		{
			name:    "never-wash items in the wash can still be marked washed",
			in:      pages.LaundryInput{ItemID: itemID, InWash: true, Laundry: service.Laundry{Threshold: service.NeverWashThreshold}},
			want:    []string{">Mark washed<"},
			missing: []string{"Put in wash"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.WashButton(tt.in, tt.oob))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}

	t.Run("never-wash items out of the wash have no button", func(t *testing.T) {
		t.Parallel()

		html := render(t, pages.WashButton(pages.LaundryInput{ItemID: itemID, Laundry: service.Laundry{WearsSinceWash: 3, Threshold: service.NeverWashThreshold}}, true))

		assert.Contains(t, html, `<span id="item-wash" hx-swap-oob="true" hidden>`)
		assert.NotContains(t, html, "<button")
	})
}

func TestUnitLaundryCard(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	washed := fmt.Sprintf(`hx-post="/items/%s/wash"`, itemID)

	tests := []struct {
		name    string
		in      pages.LaundryInput
		filled  int
		pips    int
		want    []string
		missing []string
	}{
		{
			name:   "clean with wears left offers already washed",
			in:     pages.LaundryInput{ItemID: itemID, Laundry: service.Laundry{WearsSinceWash: 3, Threshold: 5}},
			filled: 3, pips: 5,
			want: []string{`id="laundry-status"`, `aria-label="Laundry"`, "Clean · 2 wears left", washed, ">Already washed it<"},
		},
		{
			name:   "one wear left",
			in:     pages.LaundryInput{ItemID: itemID, Laundry: service.Laundry{WearsSinceWash: 4, Threshold: 5}},
			filled: 4, pips: 5,
			want: []string{"Clean · 1 wear left"},
		},
		{
			name:    "just washed has nothing to reset",
			in:      pages.LaundryInput{ItemID: itemID, Laundry: service.Laundry{Threshold: 5}},
			pips:    5,
			want:    []string{"Clean · 5 wears left"},
			missing: []string{"Already washed it"},
		},
		{
			name:   "due a wash",
			in:     pages.LaundryInput{ItemID: itemID, Laundry: service.Laundry{WearsSinceWash: 7, Threshold: 5}},
			filled: 5, pips: 5,
			want:    []string{">Due a wash<", "Already washed it"},
			missing: []string{"wears left"},
		},
		{
			name:   "in the wash can be taken out",
			in:     pages.LaundryInput{ItemID: itemID, InWash: true, Laundry: service.Laundry{WearsSinceWash: 5, Threshold: 5}},
			filled: 5, pips: 5,
			want:    []string{">In the wash<", fmt.Sprintf(`hx-delete="/items/%s/in-wash"`, itemID), ">Take it out<"},
			missing: []string{"Already washed it", "Due a wash"},
		},
		{
			name:    "long thresholds skip the pips",
			in:      pages.LaundryInput{ItemID: itemID, Laundry: service.Laundry{WearsSinceWash: 2, Threshold: 20}},
			want:    []string{"Clean · 18 wears left"},
			missing: []string{"data-pip"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.LaundryCard(tt.in, false))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			assert.Equal(t, tt.pips, strings.Count(html, "data-pip"))
			assert.Equal(t, tt.filled, strings.Count(html, `data-pip="worn"`))
		})
	}

	t.Run("never-wash items have no card", func(t *testing.T) {
		t.Parallel()

		html := render(t, pages.LaundryCard(pages.LaundryInput{ItemID: itemID, Laundry: service.Laundry{WearsSinceWash: 2, Threshold: service.NeverWashThreshold}}, true))

		assert.Empty(t, strings.TrimSpace(html))
	})
}
