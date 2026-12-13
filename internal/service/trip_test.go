package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestUnitTripSettings(t *testing.T) {
	t.Parallel()

	depart := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
	base := TripSettings{Destination: "Lisbon", Depart: depart, Return: depart.AddDate(0, 0, 13), Bag: TripBagPersonalItem}
	zero, three := 0, 3
	for _, tt := range []struct {
		name   string
		change func(*TripSettings)
		cap    int
	}{
		{name: "14 days and personal item", cap: 1},
		{name: "15 days", change: func(s *TripSettings) { s.Return = s.Return.AddDate(0, 0, 1) }},
		{name: "reversed dates", change: func(s *TripSettings) { s.Return = s.Depart.AddDate(0, 0, -1) }},
		{name: "missing departure", change: func(s *TripSettings) { s.Depart = time.Time{} }},
		{name: "missing destination", change: func(s *TripSettings) { s.Destination = " \t\n" }},
		{name: "unknown bag", change: func(s *TripSettings) { s.Bag = "duffel" }},
		{name: "zero cap", change: func(s *TripSettings) { s.ShoeCap = &zero }},
		{name: "carry-on", change: func(s *TripSettings) { s.Bag = TripBagCarryOn }, cap: 2},
		{name: "checked bag", change: func(s *TripSettings) { s.Bag = TripBagChecked }, cap: 2},
		{name: "override", change: func(s *TripSettings) { s.ShoeCap = &three }, cap: 3},
		{name: "same-day local dates", change: func(s *TripSettings) {
			s.Depart = time.Date(2027, time.June, 12, 23, 0, 0, 0, time.FixedZone("west", -7*60*60))
			s.Return = depart
		}, cap: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			settings := base
			if tt.change != nil {
				tt.change(&settings)
			}
			normalized, err := normalizeTripSettings(settings)
			if tt.cap == 0 {
				require.ErrorIs(t, err, ErrInvalidTripSettings)
				return
			}
			require.NoError(t, err)
			require.Equal(t, depart, normalized.Depart)
			require.Equal(t, tt.cap, normalized.EffectiveShoeCap())
		})
	}
}
