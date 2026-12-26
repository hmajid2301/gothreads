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

func TestIntegrationUserStore_ListActiveUserIDs(t *testing.T) {
	t.Parallel()

	queries := db.New(gothreadstest.NewDB(t))
	users := store.NewUserStore(queries)
	approved, err := users.UpsertUser(t.Context(), "approved@test.com", "Approved", "sub-approved")
	require.NoError(t, err)
	pendingSub := "sub-pending"
	unapproved, err := queries.UpsertUser(t.Context(), db.UpsertUserParams{
		Email:        "pending@test.com",
		Name:         "Pending",
		OauthSubject: &pendingSub,
		IsApproved:   false,
	})
	require.NoError(t, err)

	ids, err := users.ListActiveUserIDs(t.Context())

	require.NoError(t, err)
	assert.Contains(t, ids, approved.ID)
	assert.NotContains(t, ids, unapproved.ID)
}
