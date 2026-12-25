package service_test

import (
	"errors"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitTripServicePieceFlags(t *testing.T) {
	t.Parallel()

	owner, trip, item := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	flags := []service.TripPieceFlag{{TripID: trip, ItemID: item, Packed: true}}
	dbErr := errors.New("db down")

	tests := []struct {
		name    string
		ids     []uuid.UUID
		setup   func(m *mocks.MockTripWashStore)
		want    []service.TripPieceFlag
		wantErr error
	}{
		{
			name: "loads the flags for the trips",
			ids:  []uuid.UUID{trip},
			setup: func(m *mocks.MockTripWashStore) {
				m.EXPECT().TripPieceFlags(mock.Anything, service.TripPieceFlagsQuery{Owner: owner, TripIDs: []uuid.UUID{trip}}).Return(flags, nil)
			},
			want: flags,
		},
		{name: "no trips skips the store", setup: func(*mocks.MockTripWashStore) {}},
		{
			name: "store errors pass through",
			ids:  []uuid.UUID{trip},
			setup: func(m *mocks.MockTripWashStore) {
				m.EXPECT().TripPieceFlags(mock.Anything, service.TripPieceFlagsQuery{Owner: owner, TripIDs: []uuid.UUID{trip}}).Return(nil, dbErr)
			},
			wantErr: dbErr,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wash := mocks.NewMockTripWashStore(t)
			tt.setup(wash)
			svc := service.NewTripService(mocks.NewMockTripStore(t)).WithWash(wash)

			got, err := svc.PieceFlags(t.Context(), owner, tt.ids)

			require.ErrorIs(t, err, tt.wantErr)
			assert.Equal(t, tt.want, got)
		})
	}
}
