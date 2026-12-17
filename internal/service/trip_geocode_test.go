package service_test

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitTripServiceGeocodesDestination(t *testing.T) {
	t.Parallel()

	owner := uuid.Must(uuid.NewV4())
	depart := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
	lisbon := service.Location{Name: "Lisbon, Lisbon, Portugal", Latitude: 38.72, Longitude: -9.14}
	stored := &service.Location{Name: "Lisbon", Latitude: 38.72, Longitude: -9.14}

	tests := []struct {
		name     string
		geocoder func(*mocks.MockGeocoder)
		noCoder  bool
		want     *service.Location
	}{
		{
			name:     "found destination is stored",
			geocoder: func(g *mocks.MockGeocoder) { g.EXPECT().Geocode(mock.Anything, "Lisbon").Return(lisbon, nil) },
			want:     stored,
		},
		{
			name: "not found saves without location",
			geocoder: func(g *mocks.MockGeocoder) {
				g.EXPECT().Geocode(mock.Anything, "Lisbon").Return(service.Location{}, service.ErrLocationNotFound)
			},
		},
		{
			name: "geocoder failure saves without location",
			geocoder: func(g *mocks.MockGeocoder) {
				g.EXPECT().Geocode(mock.Anything, "Lisbon").Return(service.Location{}, assert.AnError)
			},
		},
		{name: "no geocoder configured", noCoder: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			settings := service.TripSettings{Destination: "  Lisbon ", Depart: depart, Return: depart.AddDate(0, 0, 2), Bag: service.TripBagCarryOn}

			for _, op := range []string{"create", "update"} {
				store := mocks.NewMockTripStore(t)
				trips := service.NewTripService(store)
				if !tt.noCoder {
					geocoder := mocks.NewMockGeocoder(t)
					tt.geocoder(geocoder)
					trips = trips.WithGeocoder(slog.New(slog.NewTextHandler(io.Discard, nil)), geocoder)
				}
				matches := mock.MatchedBy(func(s service.TripSettings) bool { return assert.ObjectsAreEqual(tt.want, s.Location) })

				var err error
				if op == "create" {
					store.EXPECT().CreateTrip(mock.Anything, owner, matches).Return(service.Trip{}, nil)
					_, err = trips.Create(t.Context(), owner, settings)
				} else {
					store.EXPECT().UpdateTripSettings(mock.Anything, mock.MatchedBy(func(in service.UpdateTripSettingsInput) bool {
						return assert.ObjectsAreEqual(tt.want, in.Settings.Location)
					})).Return(service.Trip{}, nil)
					_, err = trips.UpdateSettings(t.Context(), owner, uuid.Must(uuid.NewV4()), 1, settings, false)
				}
				require.NoError(t, err, op)
			}
		})
	}
}
