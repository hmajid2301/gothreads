package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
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

func backdateItems(t *testing.T, email string, days int) {
	t.Helper()
	user := resolveUser(t, email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	_, err := seedPool.Exec(ctx, `UPDATE items SET created_at = created_at - make_interval(days => $2) WHERE user_id = $1`, user.ID, days)
	require.NoError(t, err)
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
