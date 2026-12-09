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

func TestUnitWearService_ListItemWear(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	storeErr := errors.New("boom")

	tests := []struct {
		name     string
		storeErr error
	}{
		{name: "lists events"},
		{name: "wraps store errors", storeErr: storeErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockWearStore(t)
			want := []service.WearEvent{{ID: uuid.Must(uuid.NewV7()), ItemID: itemID}}
			store.EXPECT().ListItemWearEvents(mock.Anything, itemID).Return(want, tt.storeErr)

			got, err := service.NewWearService(store).ListItemWear(t.Context(), itemID)

			if tt.storeErr != nil {
				require.ErrorIs(t, err, tt.storeErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
}

func TestUnitWearService_DeleteWear(t *testing.T) {
	t.Parallel()

	input := service.DeleteWearEventInput{ItemID: uuid.Must(uuid.NewV7()), WearID: uuid.Must(uuid.NewV7())}
	storeErr := errors.New("boom")

	tests := []struct {
		name     string
		storeErr error
		wantErr  error
	}{
		{name: "deletes wear"},
		{name: "maps store not found to wear not found", storeErr: service.ErrNotFound, wantErr: service.ErrWearNotFound},
		{name: "wraps other store errors", storeErr: storeErr, wantErr: storeErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockWearStore(t)
			want := service.WearTotals{WearCount: 1, Laundry: service.Laundry{WearsSinceWash: 1, Threshold: 5}}
			store.EXPECT().DeleteWearEvent(mock.Anything, input).Return(want, tt.storeErr)

			got, err := service.NewWearService(store).DeleteWear(t.Context(), input)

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

func TestUnitMoney_PerWear(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		price service.Money
		wears int
		want  service.Money
	}{
		{name: "unworn costs full price", price: service.Money{Minor: 7999, Currency: "GBP"}, wears: 0, want: service.Money{Minor: 7999, Currency: "GBP"}},
		{name: "even split", price: service.Money{Minor: 10000, Currency: "GBP"}, wears: 4, want: service.Money{Minor: 2500, Currency: "GBP"}},
		{name: "rounds down below half", price: service.Money{Minor: 1000, Currency: "EUR"}, wears: 3, want: service.Money{Minor: 333, Currency: "EUR"}},
		{name: "rounds up past half", price: service.Money{Minor: 200, Currency: "EUR"}, wears: 3, want: service.Money{Minor: 67, Currency: "EUR"}},
		{name: "free item", price: service.Money{Minor: 0, Currency: "USD"}, wears: 5, want: service.Money{Minor: 0, Currency: "USD"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.price.PerWear(tt.wears))
		})
	}
}
