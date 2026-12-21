package pages

import (
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitTripLaundrySection(t *testing.T) {
	depart := time.Date(2027, 6, 10, 0, 0, 0, 0, time.UTC)
	chinos := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy chinos", Category: "Bottoms", Laundry: service.Laundry{WearsSinceWash: 3, Threshold: 3}}
	knit := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Grey knit", Category: "Tops", Laundry: service.Laundry{WearsSinceWash: 5, Threshold: 5}}
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White tee", Category: "Tops", Laundry: service.Laundry{Threshold: 2}}
	trip := service.Trip{
		ID: uuid.Must(uuid.NewV7()), PlanVersion: 7,
		Settings: service.TripSettings{Destination: "Lisbon", Depart: depart, Return: depart.AddDate(0, 0, 2)},
		Pieces:   []service.TripPiece{{Item: chinos}, {Item: knit}, {Item: tee}},
	}
	laundry := service.TripLaundry{
		WashFirst: []service.TripWashFirst{{Item: chinos, Wears: 3}, {Item: knit, Wears: 6}},
		OverLimit: []service.TripOverLimit{{Item: tee, Day: depart.AddDate(0, 0, 2), Wears: 3, Limit: 2}},
	}
	for _, tc := range []struct {
		name    string
		view    TripView
		want    []string
		missing []string
	}{
		{
			name: "plan mode shows the forecast and fixes",
			view: TripView{Trip: trip, Laundry: laundry},
			want: []string{
				"🧺 2 to wash first", `href="#trip-laundry"`,
				"Wash before you go", "by Wed 9 Jun", "3 / limit 3<", "5 / limit 5 · 6 by departure", "Mark all washed",
				`hx-post="/trips/` + trip.ID.String() + `/laundry/wash"`, `name="item_ids" value="` + chinos.ID.String() + `"`,
				"White tee over limit on Sat 12 Jun", "3 wears, limit 2",
				"+ Pack a second one", `/trips/` + trip.ID.String() + `?extra=Tops#trip-packing`,
				"Swap on that day", `href="/calendar?view=week&amp;date=2027-06-12"`,
				`hx-post="/trips/` + trip.ID.String() + `/laundry/ignore"`, `name="version" value="7"`, "Ignore",
			},
		},
		{
			name:    "nothing to wash hides the chip and section",
			view:    TripView{Trip: trip},
			missing: []string{"to wash first", `id="trip-laundry"`},
		},
		{
			name:    "packing mode notes what to wash",
			view:    TripView{Trip: trip, Laundry: laundry, Mode: "packing"},
			want:    []string{"🧺 Wash before Thu: Navy chinos, Grey knit"},
			missing: []string{"Mark all washed"},
		},
		{
			name:    "one item to wash has no wash-all button",
			view:    TripView{Trip: trip, Laundry: service.TripLaundry{WashFirst: []service.TripWashFirst{{Item: chinos, Wears: 3}}}},
			want:    []string{"🧺 1 to wash first", "Mark washed"},
			missing: []string{"Mark all washed", "During the trip"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var html strings.Builder
			require.NoError(t, TripWorkspace(tc.view).Render(t.Context(), &html))
			for _, text := range tc.want {
				require.Contains(t, html.String(), text)
			}
			for _, text := range tc.missing {
				require.NotContains(t, html.String(), text)
			}
		})
	}
}

func TestUnitTripExtraPickerCategory(t *testing.T) {
	day := time.Date(2027, 6, 10, 0, 0, 0, 0, time.UTC)
	trip := service.Trip{ID: uuid.Must(uuid.NewV7()), Settings: service.TripSettings{Depart: day, Return: day}}
	items := []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Linen shirt", Category: "Tops"}}
	var html strings.Builder
	require.NoError(t, TripWorkspace(TripView{Trip: trip, Items: items, ExtraCategory: "Tops"}).Render(t.Context(), &html))
	require.Contains(t, html.String(), `data-category="Tops"`)
	require.Contains(t, html.String(), `cat: &#34;Tops&#34;`)
	require.Regexp(t, `<details[^>]* open[^>]*>\s*<summary[^>]*>\+ Add extra`, html.String())
}
