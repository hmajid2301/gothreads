package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"

	"gothreads/internal/seed"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func resolveUser(t *testing.T, email string) service.User {
	t.Helper()
	user, err := store.NewUserStore(db.New(seedPool)).GetUserByOAuthSub(t.Context(), email)
	require.NoErrorf(t, err, "resolve seed user %q", email)
	return user
}

func seedUser(t *testing.T, email string) {
	t.Helper()
	require.NoError(t, seed.Load(t.Context(), seedPool, seedS3, resolveUser(t, email).ID))
}

func seedItem(t *testing.T, email, key string) {
	t.Helper()
	_, err := seed.LoadItems(t.Context(), seedPool, seedS3, resolveUser(t, email).ID, key)
	require.NoError(t, err)
}

func seedOutfit(t *testing.T, email, key string) {
	t.Helper()
	_, err := seed.LoadOutfits(t.Context(), seedPool, seedS3, resolveUser(t, email).ID, key)
	require.NoError(t, err)
}
