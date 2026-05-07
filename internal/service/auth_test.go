package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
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

		ctx := context.Background()
		svc, store := newTestAuthService(t)
		existingUser := db.User{ID: uuid.Must(uuid.NewV7()), Email: "alice@test.com"}

		store.On("GetUserByOAuthSub", mock.Anything, "sub-123").Return(existingUser, nil)

		user, err := svc.UpsertUserFromOAuth(ctx, "sub-123", "alice@test.com", "Alice")
		require.NoError(t, err)
		assert.Equal(t, existingUser.ID, user.ID)
	})

	t.Run("creates new user when not found", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store := newTestAuthService(t)
		newUser := db.User{ID: uuid.Must(uuid.NewV7()), Email: "bob@test.com"}

		store.On("GetUserByOAuthSub", mock.Anything, "sub-new").Return(db.User{}, pgx.ErrNoRows)
		store.On("GetUserByEmail", mock.Anything, "bob@test.com").Return(db.User{}, pgx.ErrNoRows)
		store.On("UpsertUser", mock.Anything, "bob@test.com", "Bob", "sub-new").Return(newUser, nil)

		user, err := svc.UpsertUserFromOAuth(ctx, "sub-new", "bob@test.com", "Bob")
		require.NoError(t, err)
		assert.Equal(t, newUser.ID, user.ID)
	})

	t.Run("updates existing user found by email", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store := newTestAuthService(t)
		updatedUser := db.User{ID: uuid.Must(uuid.NewV7()), Email: "carol@test.com"}

		store.On("GetUserByOAuthSub", mock.Anything, "sub-new").Return(db.User{}, pgx.ErrNoRows)
		store.On("GetUserByEmail", mock.Anything, "carol@test.com").Return(db.User{Email: "carol@test.com"}, nil)
		store.On("UpsertUser", mock.Anything, "carol@test.com", "Carol", "sub-new").Return(updatedUser, nil)

		user, err := svc.UpsertUserFromOAuth(ctx, "sub-new", "carol@test.com", "Carol")
		require.NoError(t, err)
		assert.Equal(t, updatedUser.ID, user.ID)
	})

	t.Run("get by sub returns unexpected error", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store := newTestAuthService(t)

		store.On("GetUserByOAuthSub", mock.Anything, "sub-err").Return(db.User{}, errors.New("db down"))

		_, err := svc.UpsertUserFromOAuth(ctx, "sub-err", "x@test.com", "X")
		assert.Error(t, err)
		assert.ErrorIs(t, err, service.ErrGetUserByOAuthSub)
	})

	t.Run("get by email returns unexpected error", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store := newTestAuthService(t)

		store.On("GetUserByOAuthSub", mock.Anything, "sub-err").Return(db.User{}, pgx.ErrNoRows)
		store.On("GetUserByEmail", mock.Anything, "x@test.com").Return(db.User{}, errors.New("db down"))

		_, err := svc.UpsertUserFromOAuth(ctx, "sub-err", "x@test.com", "X")
		assert.Error(t, err)
		assert.ErrorIs(t, err, service.ErrGetUserByOAuthSub)
	})

	t.Run("upsert fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store := newTestAuthService(t)

		store.On("GetUserByOAuthSub", mock.Anything, "sub-fail").Return(db.User{}, pgx.ErrNoRows)
		store.On("GetUserByEmail", mock.Anything, "fail@test.com").Return(db.User{}, pgx.ErrNoRows)
		store.On("UpsertUser", mock.Anything, "fail@test.com", "Fail", "sub-fail").Return(db.User{}, errors.New("constraint"))

		_, err := svc.UpsertUserFromOAuth(ctx, "sub-fail", "fail@test.com", "Fail")
		assert.Error(t, err)
		assert.ErrorIs(t, err, service.ErrCreateUser)
	})
}
