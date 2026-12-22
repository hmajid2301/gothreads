package pages_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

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
			want:   []string{"Ratings", "Your rating", "Rate it yourself", "AI rating", `id="manual-outfit-rating"`, ">8/10<", `id="outfit-rating-panel"`},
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
