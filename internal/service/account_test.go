package service_test

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitAccountService_Delete(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name      string
		confirm   string
		wantStore string
		storeErr  error
		wantErr   error
	}{
		{name: "trims and deletes", confirm: "  me@example.com ", wantStore: "me@example.com"},
		{name: "blank confirm never reaches the store", confirm: "   ", wantErr: service.ErrConfirmMismatch},
		{name: "no matching row is a mismatch", confirm: "nope", wantStore: "nope", storeErr: service.ErrNotFound, wantErr: service.ErrConfirmMismatch},
		{name: "store error is wrapped", confirm: "me@example.com", wantStore: "me@example.com", storeErr: assert.AnError, wantErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockAccountStore(t)
			if tt.wantStore != "" {
				returned := userID
				if tt.storeErr != nil {
					returned = uuid.Nil
				}
				store.EXPECT().DeleteAccount(mock.Anything, tt.wantStore).Return(returned, tt.storeErr)
			}

			got, err := service.NewAccountService(store, mocks.NewMockObjectPurger(t)).Delete(t.Context(), tt.confirm)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Equal(t, uuid.Nil, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, userID, got)
		})
	}
}

func TestUnitAccountService_PurgeStorage(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		userID   uuid.UUID
		purgeErr error
		wantErr  bool
	}{
		{name: "purges the user's items, staged imports, backups and og cards", userID: userID},
		{name: "purge error is returned", userID: userID, purgeErr: assert.AnError, wantErr: true},
		{name: "nil user is rejected", userID: uuid.Nil, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			purger := mocks.NewMockObjectPurger(t)
			if tt.userID != uuid.Nil {
				purger.EXPECT().DeletePrefix(mock.Anything, fmt.Sprintf("items/%s/", tt.userID)).Return(3, tt.purgeErr)
				if tt.purgeErr == nil {
					purger.EXPECT().DeletePrefix(mock.Anything, fmt.Sprintf("imports/%s/", tt.userID)).Return(1, nil)
					purger.EXPECT().DeletePrefix(mock.Anything, fmt.Sprintf("backups/%s/", tt.userID)).Return(2, nil)
					purger.EXPECT().DeletePrefix(mock.Anything, fmt.Sprintf("og/%s/", tt.userID)).Return(4, nil)
				}
			}

			n, err := service.NewAccountService(mocks.NewMockAccountStore(t), purger).PurgeStorage(t.Context(), tt.userID)

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, 10, n)
		})
	}
}

func TestUnitAccountService_PurgeKeys(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		keys     []string
		wantKeys []string
		purgeErr error
	}{
		{
			name:     "deletes keys and their thumbnails",
			keys:     []string{"items/u/a.jpg", "", "outfit-days/2026-12-01/b.png"},
			wantKeys: []string{"items/u/a.jpg", "items/u/a.jpg.thumb480", "items/u/a.jpg.w480.png", "outfit-days/2026-12-01/b.png", "outfit-days/2026-12-01/b.png.thumb480", "outfit-days/2026-12-01/b.png.w480.png"},
		},
		{name: "purge error is wrapped", keys: []string{"k"}, wantKeys: []string{"k", "k.thumb480", "k.w480.png"}, purgeErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			purger := mocks.NewMockObjectPurger(t)
			purger.EXPECT().DeleteKeys(mock.Anything, tt.wantKeys).Return(len(tt.wantKeys), tt.purgeErr)

			n, err := service.NewAccountService(mocks.NewMockAccountStore(t), purger).PurgeKeys(t.Context(), tt.keys)

			if tt.purgeErr != nil {
				require.ErrorIs(t, err, tt.purgeErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, len(tt.wantKeys), n)
		})
	}
}

func TestUnitBatchKeys(t *testing.T) {
	t.Parallel()

	keys := make([]string, service.PurgeKeysBatch*2+5)
	for i := range keys {
		keys[i] = fmt.Sprintf("k%d", i)
	}

	tests := []struct {
		name  string
		keys  []string
		sizes []int
	}{
		{name: "no keys, no batches", keys: nil},
		{name: "splits at the batch size", keys: keys, sizes: []int{service.PurgeKeysBatch, service.PurgeKeysBatch, 5}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			batches := service.BatchKeys(tt.keys)

			var sizes []int
			for _, b := range batches {
				sizes = append(sizes, len(b))
			}
			assert.Equal(t, tt.sizes, sizes)
		})
	}
}
