package pages_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitOutfitDetailHeadToToe(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	items := []service.Item{
		{ID: uuid.Must(uuid.NewV7()), Name: "Bomber", Category: "Outerwear"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Flannel", Category: "Tops"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Slip Dress", Category: "Dresses"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Jeans", Category: "Bottoms"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Sneakers", Category: "Shoes"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Beanie", Category: "Accessories"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Scarf", Category: "Accessories"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Watch", Category: "Accessories"},
	}

	tests := []struct {
		name    string
		outfit  service.Outfit
		want    []string
		missing []string
	}{
		{
			name:   "every item renders in the layout with no +N tile",
			outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Layers", Items: items},
			want: []string{
				`href="/items/` + items[0].ID.String() + `"`,
				`href="/items/` + items[7].ID.String() + `"`,
				">Bomber<", ">Flannel<", ">Slip Dress<", ">Jeans<", ">Sneakers<", ">Beanie<", ">Scarf<", ">Watch<",
			},
			missing: []string{"+5"},
		},
		{
			name:   "cover photo and layout both render with plan a day",
			outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Cover Fit", Cover: "/images/cover.jpg", Items: items[:3]},
			want: []string{
				`src="/images/cover.jpg?w=480"`,
				`href="/items/` + items[0].ID.String() + `"`,
				">Plan a day</button>",
				`type="date"`,
				`x-model="planDate"`,
				`hx-post="/calendar/entries"`,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitDetail(tt.outfit, today, nil))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitDetailWearCalendar(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		outfit  service.Outfit
		want    []string
		missing []string
	}{
		{
			name: "worn outfit links each day to the calendar",
			outfit: service.Outfit{
				ID: uuid.Must(uuid.NewV7()), Name: "Work", WornCount: 2, LastWorn: today,
				WornDates: []time.Time{today, today},
			},
			want: []string{
				"Wear history",
				`href="/calendar?date=` + today.Format(time.DateOnly) + `"`,
				`title="` + today.Format("2 Jan 2006") + ` · worn 2×"`,
				"Last 12 months · worn 2× · last worn " + today.Format("2 Jan 2006"),
			},
			missing: []string{"Not worn yet"},
		},
		{
			name:   "ratings section offers both sources",
			outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Rated", ManualRating: new(8)},
			want:   []string{"Ratings", "Your rating: ", "Rate it yourself", `id="manual-outfit-rating"`, `<span class="text-lg font-bold">8</span>`, `id="outfit-rating-panel"`},
		},
		{
			name:    "never worn outfit",
			outfit:  service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "New"},
			want:    []string{"Wear history", "Not worn yet"},
			missing: []string{"ring-1 ring-ink"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitDetail(tt.outfit, today, nil))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}
