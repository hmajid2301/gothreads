package pages_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitOutfitBuilderTripMode(t *testing.T) {
	t.Parallel()

	sat := time.Date(2027, 1, 9, 0, 0, 0, 0, time.UTC)
	fri, sun := sat.AddDate(0, 0, -1), sat.AddDate(0, 0, 1)
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White tee", Category: "Tops", Laundry: service.Laundry{WearsSinceWash: 2, Threshold: 2}}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Jeans", Category: "Bottoms"}
	tripID := uuid.Must(uuid.NewV7())
	trip := pages.BuilderTrip{
		TripID: tripID, Destination: "Lisbon", Day: sat, Version: 4,
		Weather: &service.Weather{Code: 61, TempMin: 11, TempMax: 14, PrecipChance: 70},
		Days: []service.TripDay{
			{Date: fri, OutfitID: uuid.Must(uuid.NewV7()), ItemIDs: []uuid.UUID{tee.ID}},
			{Date: sat},
			{Date: sun, Proposed: true, ItemIDs: []uuid.UUID{jeans.ID}},
		},
		BagItemIDs:   []uuid.UUID{tee.ID},
		WearForecast: map[uuid.UUID]int{tee.ID: 3},
		BagShoes:     1, ShoeCap: 2,
	}
	outfit := &service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Office", Items: []service.Item{tee}}
	build := fmt.Sprintf("/trips/%s/days/2027-01-09/build", tripID)

	tests := []struct {
		name    string
		input   pages.OutfitBuilderInput
		want    []string
		notWant []string
	}{
		{
			name:  "new day autosaves to the trip draft and saves to the plan",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee, jeans}, Trip: &trip},
			want: []string{
				fmt.Sprintf(`hx-post="/trips/%s/days/2027-01-09/draft"`, tripID),
				fmt.Sprintf(`hx-post="%s"`, build),
				"Save outfit &amp; plan Sat 9",
				fmt.Sprintf(`href="/trips/%s"`, tripID),
				fmt.Sprintf(`href="/trips/%s/days/2027-01-08/build"`, tripID),
				fmt.Sprintf(`href="/trips/%s/days/2027-01-10/build"`, tripID),
				`aria-current="page"`,
				`data-trip-day="proposed"`,
				"Lisbon · Sat 9 Jan",
				"70% rain",
				`name="version" value="4"`,
				"🧳 Bag",
				fmt.Sprintf(`data-in-bag="%t"`, true),
				"White tee: this makes 3 wears, over limit 2",
				fmt.Sprintf(`hx-post="/trips/%s/days/2027-01-09/suggest"`, tripID),
			},
			notWant: []string{`hx-post="/outfits/drafts"`, `hx-post="/outfits"`, `hx-get="/weather/today"`, `aria-label="Back to outfits"`},
		},
		{
			name:  "draft day keeps autosaving the linked draft",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}, Outfit: outfit, Draft: true, Trip: &trip},
			want: []string{
				fmt.Sprintf(`hx-post="/trips/%s/days/2027-01-09/draft"`, tripID),
				fmt.Sprintf(`hx-post="%s"`, build),
			},
			notWant: []string{fmt.Sprintf(`/outfits/%s/publish`, outfit.ID), fmt.Sprintf(`/outfits/%s/draft`, outfit.ID)},
		},
		{
			name:  "planned day edits the outfit everywhere",
			input: pages.OutfitBuilderInput{Items: []service.Item{tee}, Outfit: outfit, Trip: &trip},
			want: []string{
				fmt.Sprintf(`hx-post="%s"`, build),
				fmt.Sprintf(`name="edit_outfit_id" value="%s"`, outfit.ID),
				"Edits this outfit everywhere it is used",
			},
			notWant: []string{"draft-change", fmt.Sprintf(`hx-put="/outfits/%s"`, outfit.ID)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.OutfitBuilder(tt.input))

			for _, w := range tt.want {
				assert.Contains(t, html, w)
			}
			for _, w := range tt.notWant {
				assert.NotContains(t, html, w)
			}
			assertXShowCloaked(t, html)
		})
	}
}

func assertXShowCloaked(t *testing.T, html string) {
	t.Helper()
	for _, tag := range regexp.MustCompile(`<[a-z](?:[^>"]|"[^"]*")*\sx-show=(?:[^>"]|"[^"]*")*>`).FindAllString(html, -1) {
		assert.True(t, strings.Contains(tag, "x-cloak"), tag)
	}
}
