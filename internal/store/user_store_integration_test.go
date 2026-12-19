package store_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationUserStore_UpsertUserWithoutIdentity(t *testing.T) {
	t.Parallel()

	users := store.NewUserStore(db.New(gothreadstest.NewDB(t)))

	first, err := users.UpsertUser(t.Context(), "login@test.com", "First", "sub-login")
	require.NoError(t, err)
	again, err := users.UpsertUser(t.Context(), "login@test.com", "Renamed", "sub-login")
	require.NoError(t, err)

	assert.Equal(t, first.ID, again.ID)
	assert.Equal(t, "Renamed", again.Name)
}
