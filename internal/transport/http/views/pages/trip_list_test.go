package pages_test

import (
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

func TestUnitTripListEmpty(t *testing.T) {
	t.Parallel()

	html := render(t, pages.TripList(pages.TripListView{Today: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)}))

	assert.Contains(t, html, "No trips yet")
	assert.Contains(t, html, "New trip")
	assert.NotContains(t, html, "Past trips")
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
		"Edit trip", "✨ Fill the rest",
		"Travel day", "items", "shoes", "packed", "Wear 13 Jun",
	} {
		assert.Contains(t, html, want)
	}
	assert.NotContains(t, html, "Generate AI draft")
	assert.NotContains(t, html, "Fill from calendar")
	assert.NotContains(t, html, "+ Add extra")
	assert.NotContains(t, html, `id="trip-draft"`)
}
