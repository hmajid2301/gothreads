package service_test

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitShareService_CreateShareLink(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		expiry   service.ShareExpiry
		wantDays int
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
						return service.ShareLink{ID: uuid.Must(uuid.NewV7()), Token: p.Token, Label: p.Label, ExpiresAt: p.ExpiresAt}, nil
					})
			}

			link, err := service.NewShareService(store).CreateShareLink(t.Context(), service.CreateShareLinkInput{
				UserID: userID, Label: "For Sam", Expiry: tt.expiry, OutfitID: uuid.Must(uuid.NewV7()),
			})
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)

			assert.Len(t, link.Token, 43, "32 random bytes, base64url without padding")
			assert.Equal(t, link.Token, got.Token)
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

func TestUnitShareService_CreateShareLinkShowSizes(t *testing.T) {
	t.Parallel()

	for _, showSizes := range []bool{false, true} {
		t.Run(strconv.FormatBool(showSizes), func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockShareStore(t)
			var got service.CreateShareLinkParams
			store.EXPECT().CreateShareLink(mock.Anything, mock.Anything).
				RunAndReturn(func(_ context.Context, p service.CreateShareLinkParams) (service.ShareLink, error) {
					got = p
					return service.ShareLink{}, nil
				})

			_, err := service.NewShareService(store).CreateShareLink(t.Context(), service.CreateShareLinkInput{OutfitID: uuid.Must(uuid.NewV7()), ShowSizes: showSizes})
			require.NoError(t, err)
			assert.Equal(t, showSizes, got.ShowSizes)
		})
	}
}

func TestUnitShareService_CreateShareLinkScopeAndPassword(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		input    service.CreateShareLinkInput
		storeErr error
		check    func(t *testing.T, p service.CreateShareLinkParams)
		wantErr  error
	}{
		{
			name:  "no password stores no hash",
			input: service.CreateShareLinkInput{OutfitID: outfitID},
			check: func(t *testing.T, p service.CreateShareLinkParams) {
				t.Helper()
				assert.Nil(t, p.PasswordHash)
				assert.Equal(t, &outfitID, p.OutfitID)
			},
		},
		{
			name:  "password is bcrypt hashed, never stored raw",
			input: service.CreateShareLinkInput{Password: "hunter2", OutfitID: outfitID},
			check: func(t *testing.T, p service.CreateShareLinkParams) {
				t.Helper()
				require.NotEmpty(t, p.PasswordHash)
				assert.NotContains(t, string(p.PasswordHash), "hunter2")
				owner := service.ShareOwner{PasswordHash: p.PasswordHash}
				assert.True(t, owner.CheckPassword("hunter2"))
				assert.False(t, owner.CheckPassword("hunter3"))
				assert.Equal(t, &outfitID, p.OutfitID)
			},
		},
		{
			name:     "outfit not visible to owner",
			input:    service.CreateShareLinkInput{OutfitID: outfitID},
			storeErr: service.ErrNotFound,
			wantErr:  service.ErrShareOutfitNotFound,
		},
		{
			name:    "missing outfit is rejected before the store",
			input:   service.CreateShareLinkInput{},
			wantErr: service.ErrShareOutfitNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockShareStore(t)
			var got service.CreateShareLinkParams
			store.EXPECT().CreateShareLink(mock.Anything, mock.Anything).
				RunAndReturn(func(_ context.Context, p service.CreateShareLinkParams) (service.ShareLink, error) {
					got = p
					return service.ShareLink{}, tt.storeErr
				}).Maybe()

			_, err := service.NewShareService(store).CreateShareLink(t.Context(), tt.input)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			tt.check(t, got)
		})
	}
}

func TestUnitShareOwner_UnlockProof(t *testing.T) {
	t.Parallel()

	a := service.ShareOwner{PasswordHash: []byte("hash-a")}
	b := service.ShareOwner{PasswordHash: []byte("hash-b")}

	tests := []struct {
		name  string
		owner service.ShareOwner
		token string
		proof string
		want  bool
	}{
		{name: "matching proof", owner: a, token: "tok", proof: a.UnlockProof("tok"), want: true},
		{name: "other token", owner: a, token: "other", proof: a.UnlockProof("tok")},
		{name: "password changed", owner: b, token: "tok", proof: a.UnlockProof("tok")},
		{name: "unprotected link never valid", owner: service.ShareOwner{}, token: "tok", proof: service.ShareOwner{}.UnlockProof("tok")},
		{name: "garbage", owner: a, token: "tok", proof: "nope"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.owner.ValidUnlockProof(tt.token, tt.proof))
		})
	}
}

func TestUnitShareService_CreateShareLinkUniqueTokens(t *testing.T) {
	t.Parallel()

	store := mocks.NewMockShareStore(t)
	store.EXPECT().CreateShareLink(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, p service.CreateShareLinkParams) (service.ShareLink, error) {
			return service.ShareLink{Token: p.Token}, nil
		}).Times(2)
	svc := service.NewShareService(store)

	outfit := service.CreateShareLinkInput{OutfitID: uuid.Must(uuid.NewV7())}
	a, err := svc.CreateShareLink(t.Context(), outfit)
	require.NoError(t, err)
	b, err := svc.CreateShareLink(t.Context(), outfit)
	require.NoError(t, err)
	assert.NotEqual(t, a.Token, b.Token)
}

func TestUnitShareService_RevokeShareLink(t *testing.T) {
	t.Parallel()

	ownerID := uuid.Must(uuid.FromString("0190a8a0-0000-7000-8000-000000000001"))
	storeErr := errors.New("boom")
	tests := []struct {
		name      string
		storeErr  error
		wantPurge bool
		purgeErr  error
		wantErr   error
	}{
		{name: "revokes and drops the owner's cached og cards", wantPurge: true},
		{name: "a failed purge doesn't fail the revoke", wantPurge: true, purgeErr: errors.New("bucket down")},
		{name: "not found keeps the cards", storeErr: service.ErrNotFound, wantErr: service.ErrShareLinkNotFound},
		{name: "wraps other errors and keeps the cards", storeErr: storeErr, wantErr: storeErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := identity.SetInContext(t.Context(), identity.User{UserID: ownerID, IsAuthenticated: true})
			id := uuid.Must(uuid.NewV7())
			store := mocks.NewMockShareStore(t)
			store.EXPECT().DeleteShareLink(mock.Anything, id).Return(tt.storeErr)
			purger := mocks.NewMockOGCardPurger(t)
			if tt.wantPurge {
				purger.EXPECT().PurgeOwner(mock.Anything, ownerID).Return(tt.purgeErr)
			}
			svc := service.NewShareService(store).WithOGCards(purger, slog.New(slog.DiscardHandler))

			err := svc.RevokeShareLink(ctx, id)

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

func TestUnitShareLink_Title(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		link service.ShareLink
		want string
	}{
		{name: "label wins", link: service.ShareLink{Label: "For Sam", OutfitName: "Weekend"}, want: "For Sam"},
		{name: "falls back to outfit", link: service.ShareLink{OutfitName: "Weekend"}, want: "Weekend"},
		{name: "outfit deleted", link: service.ShareLink{}, want: "Deleted outfit"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.link.Title())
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
