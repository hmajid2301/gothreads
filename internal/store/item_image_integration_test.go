package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/store/db"
)

func TestIntegrationItemStore_SetItemImage(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	item := createItem(t, ownerCtx, env.items, ownerID)
	queries := db.New(env.pool)
	firstURL := "/images/a.png"

	tests := []struct {
		name    string
		itemID  uuid.UUID
		url     string
		wantOld *string
		wantErr error
	}{
		{name: "first image returns no old url", itemID: item.ID, url: firstURL},
		{name: "replacing returns the previous url", itemID: item.ID, url: "/images/b.png", wantOld: &firstURL},
		{name: "missing item", itemID: uuid.Must(uuid.NewV7()), url: "/images/c.png", wantErr: pgx.ErrNoRows},
	}

	for _, tt := range tests {
		old, err := queries.SetItemImage(ownerCtx, db.SetItemImageParams{ID: tt.itemID, ImageUrl: tt.url})
		if tt.wantErr != nil {
			require.ErrorIs(t, err, tt.wantErr, tt.name)
			continue
		}
		require.NoError(t, err, tt.name)
		assert.Equal(t, tt.wantOld, old, tt.name)
	}

	strangerCtx := authContext(t.Context(), createUser(t, env.pool))
	_, err := queries.SetItemImage(strangerCtx, db.SetItemImageParams{ID: item.ID, ImageUrl: "/images/evil.png"})
	require.ErrorIs(t, err, pgx.ErrNoRows, "another user's item is hidden by RLS")

	got, err := env.items.GetItem(ownerCtx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, "/images/b.png", got.ImageURL)
}
