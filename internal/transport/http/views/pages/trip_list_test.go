package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitTripListNextAndPast(t *testing.T) {
	t.Parallel()

	today := time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)
	depart := time.Date(2027, 6, 20, 0, 0, 0, 0, time.UTC)
	next := service.Trip{
		ID: uuid.Must(uuid.NewV7()),
		Settings: service.TripSettings{
			Destination: "Lisbon", Depart: depart, Return: depart.AddDate(0, 0, 3), Bag: service.TripBagCarryOn,
		},
	}
	past := service.Trip{
		ID:       uuid.Must(uuid.NewV7()),
		Settings: service.TripSettings{Destination: "Berlin", Depart: today.AddDate(0, 0, -20), Return: today.AddDate(0, 0, -18), Bag: service.TripBagChecked},
	}

	html := render(t, pages.TripList(pages.TripListView{
		Next:     &next,
		Past:     []service.Trip{past},
		Today:    today,
		Forecast: map[string]service.Weather{depart.Format(time.DateOnly): {Code: 0, TempMin: 10, TempMax: 18}},
	}))

	for _, want := range []string{"Next trip", "Lisbon", "19 days to go", "Continue planning", "✨ Draft with AI", "New trip", `href="/trips/new"`, "Past trips", "Berlin", "☀️"} {
		assert.Contains(t, html, want)
	}
	assert.Contains(t, html, `action="/trips/`+next.ID.String()+`/fill"`)
}

func TestUnitTripListWithoutNextTrip(t *testing.T) {
	t.Parallel()

	today := time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)
	past := service.Trip{
		ID:       uuid.Must(uuid.NewV7()),
		Settings: service.TripSettings{Destination: "Berlin", Depart: today.AddDate(0, 0, -20), Return: today.AddDate(0, 0, -18), Bag: service.TripBagChecked},
	}
	tests := []struct {
		name    string
		past    []service.Trip
		want    []string
		notWant []string
	}{
		{
			name:    "no trips at all",
			want:    []string{"No trips yet", "Plan your first trip", "New trip"},
			notWant: []string{"Past trips", "No upcoming trip"},
		},
		{
			name:    "only past trips",
			past:    []service.Trip{past},
			want:    []string{"No upcoming trip", "Plan one", "Past trips", "Berlin"},
			notWant: []string{"No trips yet", "Plan your first trip"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.TripList(pages.TripListView{Past: tt.past, Today: today}))

			for _, want := range tt.want {
				assert.Contains(t, html, want)
			}
			for _, notWant := range tt.notWant {
				assert.NotContains(t, html, notWant)
			}
		})
	}
}

func TestUnitTripNewPage(t *testing.T) {
	t.Parallel()

	html := render(t, pages.TripNewPage(pages.TripNewView{Form: nil}))

	for _, want := range []string{
		`action="/trips/new"`,
		"Personal item", "1 pair of shoes",
		"Carry-on", "2 pairs of shoes",
		"Checked bag", "2 pairs of shoes",
		"More", `name="shoe_cap"`, `name="prompt"`,
		"Create trip",
	} {
		assert.Contains(t, html, want)
	}
}

func TestUnitTripDetailAgendaAndPacking(t *testing.T) {
	t.Parallel()

	depart := time.Date(2027, 6, 12, 0, 0, 0, 0, time.UTC)
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"}
	trip := service.Trip{
		ID:       uuid.Must(uuid.NewV7()),
		Settings: service.TripSettings{Destination: "Lisbon", Depart: depart, Return: depart.AddDate(0, 0, 2), Bag: service.TripBagCarryOn},
		Days:     []service.TripDay{{Date: depart.AddDate(0, 0, 1), Title: "Beach", ItemIDs: []uuid.UUID{tee.ID}}},
		Pieces:   []service.TripPiece{{Item: tee}},
	}
	view := pages.TripView{
		Trip:     trip,
		Today:    depart,
		Packing:  service.BuildPacking(trip),
		Items:    []service.Item{tee},
		Forecast: map[string]service.Weather{depart.Format(time.DateOnly): {Code: 1, TempMin: 8, TempMax: 16}},
	}

	html := render(t, pages.TripPage(view))

	for _, want := range []string{
		"Edit trip", "✨ Fill",
		"Travel day", "items", "shoes", "packed", "Wear 13 Jun",
	} {
		assert.Contains(t, html, want)
	}
	assert.NotContains(t, html, "Generate AI draft")
	assert.NotContains(t, html, "Fill from calendar")
	assert.NotContains(t, html, "+ Add extra")
	assert.NotContains(t, html, `id="trip-draft"`)
}

func TestUnitTripDetailPackingStatsOverShoeLimit(t *testing.T) {
	t.Parallel()

	depart := time.Date(2027, 6, 12, 0, 0, 0, 0, time.UTC)
	shoeCap := 1
	var pieces []service.TripPiece
	for _, name := range []string{"Loafers", "Trainers"} {
		pieces = append(pieces, service.TripPiece{Item: service.Item{ID: uuid.Must(uuid.NewV7()), Name: name, Category: "Shoes"}, Extra: true})
	}
	trip := service.Trip{
		ID:       uuid.Must(uuid.NewV7()),
		Settings: service.TripSettings{Destination: "Lisbon", Depart: depart, Return: depart.AddDate(0, 0, 2), Bag: service.TripBagCarryOn, ShoeCap: &shoeCap},
		Pieces:   pieces,
	}
	packing := service.BuildPacking(trip)

	html := render(t, pages.TripPage(pages.TripView{Trip: trip, Today: depart, Packing: packing, Bag: pages.TripBag(packing)}))

	assert.Equal(t, 1, strings.Count(html, `aria-label="Shoes"`))
	assert.Contains(t, html, `shoes · <span class="whitespace-nowrap">limit 1</span>`)
	assert.Contains(t, html, `class="border-warning text-warning bg-card`)
	assert.Contains(t, html, "Over shoe limit")
	assert.Equal(t, 2, strings.Count(html, `aria-label="Wear on departure"`))
}
