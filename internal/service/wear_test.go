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

	itemID := uuid.Must(uuid.NewV7())
	today := time.Now()
	valid := service.CreateWearEventInput{ItemID: itemID, WornOn: today, Source: service.WearSourceManual}

	tests := []struct {
		name      string
		input     service.CreateWearEventInput
		storeErr  error
		callStore bool
		wantErr   error
	}{
		{name: "logs manual wear", input: valid, callStore: true},
		{
			name:      "logs calendar wear",
			input:     service.CreateWearEventInput{ItemID: itemID, WornOn: today, Source: service.WearSourceCalendar},
			callStore: true,
		},
		{
			name:      "allows today in a timezone ahead of the server",
			input:     service.CreateWearEventInput{ItemID: itemID, WornOn: today.Add(13 * time.Hour), Source: service.WearSourceManual},
			callStore: true,
		},
		{name: "maps store not found to item not found", input: valid, callStore: true, storeErr: service.ErrNotFound, wantErr: service.ErrItemNotFound},
		{name: "wraps other store errors", input: valid, callStore: true, storeErr: errors.New("boom"), wantErr: errBoom},
		{
			name:    "rejects missing item",
			input:   service.CreateWearEventInput{WornOn: today, Source: service.WearSourceManual},
			wantErr: service.ErrInvalidWear,
		},
		{
			name:    "rejects unknown source",
			input:   service.CreateWearEventInput{ItemID: itemID, WornOn: today, Source: "laundry"},
			wantErr: service.ErrInvalidWear,
		},
		{
			name:    "rejects missing date",
			input:   service.CreateWearEventInput{ItemID: itemID, Source: service.WearSourceManual},
			wantErr: service.ErrInvalidWear,
		},
		{
			name:    "rejects future date",
			input:   service.CreateWearEventInput{ItemID: itemID, WornOn: today.AddDate(0, 0, 3), Source: service.WearSourceManual},
			wantErr: service.ErrInvalidWear,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockWearStore(t)
			svc := service.NewWearService(store)

			want := service.WearEvent{ID: uuid.Must(uuid.NewV7()), ItemID: tt.input.ItemID, Source: tt.input.Source}
			if tt.callStore {
				store.EXPECT().CreateWearEvent(mock.Anything, tt.input).Return(want, tt.storeErr)
			}

			got, err := svc.LogWear(t.Context(), tt.input)

			switch {
			case tt.wantErr == errBoom:
				require.ErrorContains(t, err, "failed to log wear: boom")
			case tt.wantErr != nil:
				require.ErrorIs(t, err, tt.wantErr)
			default:
				require.NoError(t, err)
				assert.Equal(t, want, got)
			}
		})
	}
}

// errBoom marks cases expecting an unmapped, wrapped store error.
var errBoom = errors.New("wrapped store error")
