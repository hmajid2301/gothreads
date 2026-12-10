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
		{name: "purges the user prefix", userID: userID},
		{name: "purge error is returned", userID: userID, purgeErr: assert.AnError, wantErr: true},
		{name: "nil user is rejected", userID: uuid.Nil, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			purger := mocks.NewMockObjectPurger(t)
			if tt.userID != uuid.Nil {
				purger.EXPECT().DeletePrefix(mock.Anything, fmt.Sprintf("items/%s/", tt.userID)).Return(3, tt.purgeErr)
			}

			n, err := service.NewAccountService(mocks.NewMockAccountStore(t), purger).PurgeStorage(t.Context(), tt.userID)

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, 3, n)
		})
	}
}
