package service_test

import (
	"errors"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitWearService_LogWear(t *testing.T) {
	t.Parallel()

	input := service.CreateWearEventInput{ItemID: uuid.Must(uuid.NewV7()), WornOn: time.Now(), Source: service.WearSourceManual}
	storeErr := errors.New("boom")

	tests := []struct {
		name     string
		storeErr error
		wantErr  error
	}{
		{name: "logs wear"},
		{name: "maps store not found to item not found", storeErr: service.ErrNotFound, wantErr: service.ErrItemNotFound},
		{name: "wraps other store errors", storeErr: storeErr, wantErr: storeErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockWearStore(t)
			want := service.WearEvent{ID: uuid.Must(uuid.NewV7()), ItemID: input.ItemID, Source: input.Source}
			store.EXPECT().CreateWearEvent(mock.Anything, input).Return(want, tt.storeErr)

			got, err := service.NewWearService(store).LogWear(t.Context(), input)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
}

func TestUnitWearService_MarkWashed(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	storeErr := errors.New("boom")

	tests := []struct {
		name     string
		storeErr error
		wantErr  error
	}{
		{name: "marks washed"},
		{name: "maps store not found to item not found", storeErr: service.ErrNotFound, wantErr: service.ErrItemNotFound},
		{name: "wraps other store errors", storeErr: storeErr, wantErr: storeErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockWearStore(t)
			want := service.Laundry{WearsSinceWash: 0, Threshold: 5}
			store.EXPECT().MarkItemWashed(mock.Anything, itemID).Return(want, tt.storeErr)

			got, err := service.NewWearService(store).MarkWashed(t.Context(), itemID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
}

func TestUnitLaundry_NeedsWash(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		laundry service.Laundry
		want    bool
	}{
		{name: "fresh", laundry: service.Laundry{WearsSinceWash: 0, Threshold: 5}},
		{name: "below threshold", laundry: service.Laundry{WearsSinceWash: 4, Threshold: 5}},
		{name: "at threshold", laundry: service.Laundry{WearsSinceWash: 5, Threshold: 5}, want: true},
		{name: "over threshold", laundry: service.Laundry{WearsSinceWash: 7, Threshold: 5}, want: true},
		{name: "no threshold", laundry: service.Laundry{WearsSinceWash: 7}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.laundry.NeedsWash())
		})
	}
}
