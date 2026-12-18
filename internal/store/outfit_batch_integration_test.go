package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/store/db"
)

func TestIntegrationOutfitBatchQueries(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	queries := db.New(env.pool)

	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	shirt := createItem(t, ownerCtx, env.items, ownerID)
	jeans := createItem(t, ownerCtx, env.items, ownerID)
	mine := createOutfitWith(t, ownerCtx, queries, ownerID, "Mine", shirt.ID, jeans.ID)
	_, err := queries.CreateOutfitPhoto(ownerCtx, db.CreateOutfitPhotoParams{OutfitID: mine.ID, ImageUrl: "/images/first.jpg"})
	require.NoError(t, err)
	_, err = queries.CreateOutfitPhoto(ownerCtx, db.CreateOutfitPhotoParams{OutfitID: mine.ID, ImageUrl: "/images/second.jpg"})
	require.NoError(t, err)

	strangerID := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), strangerID)
	hat := createItem(t, strangerCtx, env.items, strangerID)
	theirs := createOutfitWith(t, strangerCtx, queries, strangerID, "Theirs", hat.ID)
	_, err = queries.CreateOutfitPhoto(strangerCtx, db.CreateOutfitPhotoParams{OutfitID: theirs.ID, ImageUrl: "/images/theirs.jpg"})
	require.NoError(t, err)

	ids := []uuid.UUID{mine.ID, theirs.ID}

	tests := []struct {
		name      string
		assertion func(t *testing.T)
	}{
		{
			name: "items come back in outfit position order and only for the caller",
			assertion: func(t *testing.T) {
				rows, err := queries.ListOutfitItemsByOutfit(ownerCtx, ids)
				require.NoError(t, err)
				require.Len(t, rows, 2)
				assert.Equal(t, mine.ID, rows[0].OutfitID)
				assert.Equal(t, mine.ID, rows[1].OutfitID)
				assert.Equal(t, []uuid.UUID{shirt.ID, jeans.ID}, []uuid.UUID{rows[0].Item.ID, rows[1].Item.ID})
			},
		},
		{
			name: "cover is the latest photo and only for the caller",
			assertion: func(t *testing.T) {
				rows, err := queries.LatestOutfitPhotos(ownerCtx, ids)
				require.NoError(t, err)
				require.Len(t, rows, 1)
				assert.Equal(t, mine.ID, rows[0].OutfitID)
				assert.Equal(t, "/images/second.jpg", rows[0].ImageUrl)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.assertion)
	}
}
