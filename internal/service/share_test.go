package service_test

import (
	"context"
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

func TestUnitShareService_CreateShareLink(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		expiry   service.ShareExpiry
		wantDays int // 0 means never expires
		wantErr  bool
	}{
		{name: "defaults to 7 days", expiry: "", wantDays: 7},
		{name: "7 days", expiry: service.ShareExpiry7Days, wantDays: 7},
		{name: "30 days", expiry: service.ShareExpiry30Days, wantDays: 30},
		{name: "never", expiry: service.ShareExpiryNever},
		{name: "unknown expiry", expiry: "1y", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockShareStore(t)
			var got service.CreateShareLinkParams
			if !tt.wantErr {
				store.EXPECT().CreateShareLink(mock.Anything, mock.Anything).
					RunAndReturn(func(_ context.Context, p service.CreateShareLinkParams) (service.ShareLink, error) {
						got = p
						return service.ShareLink{ID: uuid.Must(uuid.NewV7()), Label: p.Label, ExpiresAt: p.ExpiresAt}, nil
					})
			}

			link, token, err := service.NewShareService(store).CreateShareLink(t.Context(), service.CreateShareLinkInput{
				UserID: userID, Label: "For Sam", Expiry: tt.expiry,
			})
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)

			assert.Len(t, token, 43, "32 random bytes, base64url without padding")
			assert.Equal(t, service.HashShareToken(token), got.TokenHash)
			assert.Equal(t, userID, got.UserID)
			assert.Equal(t, "For Sam", link.Label)
			if tt.wantDays == 0 {
				assert.Nil(t, got.ExpiresAt)
				return
			}
			require.NotNil(t, got.ExpiresAt)
			assert.WithinDuration(t, time.Now().AddDate(0, 0, tt.wantDays), *got.ExpiresAt, time.Minute)
		})
	}
}

func TestUnitShareService_CreateShareLinkUniqueTokens(t *testing.T) {
	t.Parallel()

	store := mocks.NewMockShareStore(t)
	store.EXPECT().CreateShareLink(mock.Anything, mock.Anything).Return(service.ShareLink{}, nil).Times(2)
	svc := service.NewShareService(store)

	_, a, err := svc.CreateShareLink(t.Context(), service.CreateShareLinkInput{})
	require.NoError(t, err)
	_, b, err := svc.CreateShareLink(t.Context(), service.CreateShareLinkInput{})
	require.NoError(t, err)
	assert.NotEqual(t, a, b)
}

func TestUnitShareService_RevokeShareLink(t *testing.T) {
	t.Parallel()

	storeErr := errors.New("boom")
	tests := []struct {
		name     string
		storeErr error
		wantErr  error
	}{
		{name: "revokes"},
		{name: "not found", storeErr: service.ErrNotFound, wantErr: service.ErrShareLinkNotFound},
		{name: "wraps other errors", storeErr: storeErr, wantErr: storeErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			id := uuid.Must(uuid.NewV7())
			store := mocks.NewMockShareStore(t)
			store.EXPECT().DeleteShareLink(mock.Anything, id).Return(tt.storeErr)

			err := service.NewShareService(store).RevokeShareLink(t.Context(), id)
			if tt.wantErr == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}

func TestUnitShareService_ResolveShare(t *testing.T) {
	t.Parallel()

	owner := service.ShareOwner{ID: uuid.Must(uuid.NewV7()), Name: "Sam"}
	storeErr := errors.New("boom")
	tests := []struct {
		name     string
		storeErr error
		want     service.ShareOwner
		wantErr  error
	}{
		{name: "live link", want: owner},
		{name: "unknown, expired or revoked", storeErr: service.ErrNotFound, wantErr: service.ErrShareLinkNotFound},
		{name: "wraps other errors", storeErr: storeErr, wantErr: storeErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockShareStore(t)
			store.EXPECT().GetShareOwner(mock.Anything).Return(owner, tt.storeErr)

			got, err := service.NewShareService(store).ResolveShare(t.Context())
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitShareLink_Expired(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	past, future := now.Add(-time.Second), now.Add(time.Second)

	tests := []struct {
		name string
		link service.ShareLink
		want bool
	}{
		{name: "never expires", link: service.ShareLink{}},
		{name: "future", link: service.ShareLink{ExpiresAt: &future}},
		{name: "at expiry", link: service.ShareLink{ExpiresAt: &now}, want: true},
		{name: "past", link: service.ShareLink{ExpiresAt: &past}, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.link.Expired(now))
		})
	}
}
