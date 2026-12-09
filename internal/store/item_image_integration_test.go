package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestIntegrationItemStore_SetItemImage(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	item := createItem(t, ownerCtx, env.items, ownerID)

	tests := []struct {
		name    string
		itemID  uuid.UUID
		url     string
		wantOld string
		wantErr error
	}{
		{name: "first image returns no old url", itemID: item.ID, url: "/images/a.png", wantOld: ""},
		{name: "replacing returns the previous url", itemID: item.ID, url: "/images/b.png", wantOld: "/images/a.png"},
		{name: "missing item", itemID: uuid.Must(uuid.NewV7()), url: "/images/c.png", wantErr: service.ErrNotFound},
	}

	// Steps build on each other, so they run in order.
	for _, tt := range tests {
		old, err := env.items.SetItemImage(ownerCtx, tt.itemID, tt.url)
		if tt.wantErr != nil {
			require.ErrorIs(t, err, tt.wantErr, tt.name)
			continue
		}
		require.NoError(t, err, tt.name)
		assert.Equal(t, tt.wantOld, old, tt.name)
	}

	strangerCtx := authContext(t.Context(), createUser(t, env.pool))
	_, err := env.items.SetItemImage(strangerCtx, item.ID, "/images/evil.png")
	require.ErrorIs(t, err, service.ErrNotFound, "another user's item is hidden by RLS")

	got, err := env.items.GetItem(ownerCtx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, "/images/b.png", got.ImageURL)
}
