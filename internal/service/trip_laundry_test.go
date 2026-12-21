package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitBuildTripLaundry(t *testing.T) {
	t.Parallel()

	depart := time.Date(2027, time.January, 7, 0, 0, 0, 0, time.UTC)
	day := func(n int) time.Time { return depart.AddDate(0, 0, n) }
	tee := laundryPiece("White tee", 0, 2)
	chinos := laundryPiece("Navy chinos", 3, 3)
	coat := laundryPiece("Wool coat", 9, service.NeverWashThreshold)
	ignored := tee
	ignored.LaundryIgnored = true

	for _, tc := range []struct {
		name          string
		pieces        []service.TripPiece
		days          []service.TripDay
		today         time.Time
		plannedBefore map[uuid.UUID]int
		wantWash      map[string]int
		wantOver      []service.TripOverLimit
	}{
		{
			name:     "at limit today must be washed before leaving",
			pieces:   []service.TripPiece{chinos},
			days:     []service.TripDay{laundryDay(day(0), chinos)},
			today:    day(-3),
			wantWash: map[string]int{"Navy chinos": 3},
		},
		{
			name:          "planned calendar wear before the trip pushes it to the limit",
			pieces:        []service.TripPiece{laundryPiece("Grey knit", 1, 2)},
			days:          []service.TripDay{laundryDay(day(1), laundryPiece("Grey knit", 1, 2))},
			today:         day(-3),
			plannedBefore: map[uuid.UUID]int{laundryPiece("Grey knit", 1, 2).Item.ID: 1},
			wantWash:      map[string]int{"Grey knit": 2},
		},
		{
			name:     "third trip day goes over a limit of two",
			pieces:   []service.TripPiece{tee},
			days:     []service.TripDay{laundryDay(day(0), tee), laundryDay(day(1), tee), laundryDay(day(2), tee)},
			today:    day(-1),
			wantOver: []service.TripOverLimit{{Item: tee.Item, Day: day(2), Wears: 3, Limit: 2}},
		},
		{
			name:   "never wash items are never flagged",
			pieces: []service.TripPiece{coat},
			days:   []service.TripDay{laundryDay(day(0), coat), laundryDay(day(1), coat)},
			today:  day(-1),
		},
		{
			name:     "during the trip counting starts tomorrow",
			pieces:   []service.TripPiece{laundryPiece("White tee", 2, 2)},
			days:     []service.TripDay{laundryDay(day(0), tee), laundryDay(day(1), tee), laundryDay(day(2), tee)},
			today:    day(1),
			wantOver: []service.TripOverLimit{{Item: laundryPiece("White tee", 2, 2).Item, Day: day(2), Wears: 3, Limit: 2}},
		},
		{
			name:   "ignored items are left out",
			pieces: []service.TripPiece{ignored},
			days:   []service.TripDay{laundryDay(day(0), tee), laundryDay(day(1), tee), laundryDay(day(2), tee)},
			today:  day(-1),
		},
		{
			name:     "washing first resets the count for the trip",
			pieces:   []service.TripPiece{chinos},
			days:     []service.TripDay{laundryDay(day(0), chinos), laundryDay(day(1), chinos)},
			today:    day(-1),
			wantWash: map[string]int{"Navy chinos": 3},
		},
		{
			name:   "extras not worn on any day are not flagged",
			pieces: []service.TripPiece{{Item: chinos.Item, Extra: true}},
			today:  day(-1),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			trip := service.Trip{
				Settings: service.TripSettings{Depart: depart, Return: day(4)},
				Days:     tc.days, Pieces: tc.pieces,
			}
			got := service.BuildTripLaundry(service.TripLaundryInput{Trip: trip, Today: tc.today, PlannedBefore: tc.plannedBefore})
			var wash map[string]int
			for _, w := range got.WashFirst {
				if wash == nil {
					wash = map[string]int{}
				}
				wash[w.Item.Name] = w.Wears
			}
			require.Equal(t, tc.wantWash, wash)
			require.Equal(t, tc.wantOver, got.OverLimit)
		})
	}
}

func laundryPiece(name string, wears, threshold int) service.TripPiece {
	return service.TripPiece{Item: service.Item{
		ID: uuid.NewV5(uuid.NamespaceOID, name), Name: name, Category: "Tops",
		Laundry: service.Laundry{WearsSinceWash: wears, Threshold: threshold},
	}}
}

func laundryDay(date time.Time, pieces ...service.TripPiece) service.TripDay {
	day := service.TripDay{Date: date}
	for _, piece := range pieces {
		day.ItemIDs = append(day.ItemIDs, piece.Item.ID)
	}
	return day
}
