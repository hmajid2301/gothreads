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

func newTestAuthService(t *testing.T) (*service.AuthService, *mocks.MockUserStore) {
	t.Helper()
	store := mocks.NewMockUserStore(t)
	return service.NewAuthService(store), store
}

func TestAuthService_UpsertUserFromOAuth(t *testing.T) {
	t.Parallel()

	t.Run("returns existing user by oauth sub", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store := newTestAuthService(t)
		existingUser := service.User{ID: uuid.Must(uuid.NewV7()), Email: "alice@test.com"}

		store.EXPECT().GetUserByOAuthSub(mock.Anything, "sub-123").Return(existingUser, nil)

		user, err := svc.UpsertUserFromOAuth(ctx, "sub-123", "alice@test.com", "Alice")
		require.NoError(t, err)
		assert.Equal(t, existingUser.ID, user.ID)
	})

	t.Run("creates new user when not found", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store := newTestAuthService(t)
		newUser := service.User{ID: uuid.Must(uuid.NewV7()), Email: "bob@test.com"}

		store.EXPECT().GetUserByOAuthSub(mock.Anything, "sub-new").Return(service.User{}, service.ErrNotFound)
		store.EXPECT().GetUserByEmail(mock.Anything, "bob@test.com").Return(service.User{}, service.ErrNotFound)
		store.EXPECT().UpsertUser(mock.Anything, "bob@test.com", "Bob", "sub-new").Return(newUser, nil)

		user, err := svc.UpsertUserFromOAuth(ctx, "sub-new", "bob@test.com", "Bob")
		require.NoError(t, err)
		assert.Equal(t, newUser.ID, user.ID)
	})

	t.Run("updates existing user found by email", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store := newTestAuthService(t)
		updatedUser := service.User{ID: uuid.Must(uuid.NewV7()), Email: "carol@test.com"}

		store.EXPECT().GetUserByOAuthSub(mock.Anything, "sub-new").Return(service.User{}, service.ErrNotFound)
		store.EXPECT().GetUserByEmail(mock.Anything, "carol@test.com").Return(service.User{Email: "carol@test.com"}, nil)
		store.EXPECT().UpsertUser(mock.Anything, "carol@test.com", "Carol", "sub-new").Return(updatedUser, nil)

		user, err := svc.UpsertUserFromOAuth(ctx, "sub-new", "carol@test.com", "Carol")
		require.NoError(t, err)
		assert.Equal(t, updatedUser.ID, user.ID)
	})

	t.Run("get by sub returns unexpected error", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store := newTestAuthService(t)

		store.EXPECT().GetUserByOAuthSub(mock.Anything, "sub-err").Return(service.User{}, errors.New("db down"))

		_, err := svc.UpsertUserFromOAuth(ctx, "sub-err", "x@test.com", "X")
		assert.Error(t, err)
		assert.ErrorIs(t, err, service.ErrGetUserByOAuthSub)
	})

	t.Run("get by email returns unexpected error", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store := newTestAuthService(t)

		store.EXPECT().GetUserByOAuthSub(mock.Anything, "sub-err").Return(service.User{}, service.ErrNotFound)
		store.EXPECT().GetUserByEmail(mock.Anything, "x@test.com").Return(service.User{}, errors.New("db down"))

		_, err := svc.UpsertUserFromOAuth(ctx, "sub-err", "x@test.com", "X")
		assert.Error(t, err)
		assert.ErrorIs(t, err, service.ErrGetUserByOAuthSub)
	})

	t.Run("upsert fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store := newTestAuthService(t)

		store.EXPECT().GetUserByOAuthSub(mock.Anything, "sub-fail").Return(service.User{}, service.ErrNotFound)
		store.EXPECT().GetUserByEmail(mock.Anything, "fail@test.com").Return(service.User{}, service.ErrNotFound)
		store.EXPECT().UpsertUser(mock.Anything, "fail@test.com", "Fail", "sub-fail").Return(service.User{}, errors.New("constraint"))

		_, err := svc.UpsertUserFromOAuth(ctx, "sub-fail", "fail@test.com", "Fail")
		assert.Error(t, err)
		assert.ErrorIs(t, err, service.ErrCreateUser)
	})
}
