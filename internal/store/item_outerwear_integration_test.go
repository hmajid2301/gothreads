package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationItemStore_OuterwearType(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)

	tests := []struct {
		name     string
		input    service.UpdateItemInput
		wantType string
		wantErr  bool
	}{
		{name: "outerwear with type", input: service.UpdateItemInput{Name: "Mac", Category: "Outerwear", OuterwearType: "Raincoat"}, wantType: "Raincoat"},
		{name: "changing type", input: service.UpdateItemInput{Name: "Knit", Category: "Outerwear", OuterwearType: "Cardigan"}, wantType: "Cardigan"},
		{name: "moving out of outerwear clears type", input: service.UpdateItemInput{Name: "Knit", Category: "Tops", OuterwearType: "Cardigan"}},
		{name: "unknown type rejected", input: service.UpdateItemInput{Name: "Cape", Category: "Outerwear", OuterwearType: "Cape"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := env.items.UpdateItem(ctx, item.ID, tt.input)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantType, got.OuterwearType)

			fetched, err := env.items.GetItem(ctx, item.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.wantType, fetched.OuterwearType)
		})
	}

	t.Run("type outside outerwear rejected", func(t *testing.T) {
		outerwearType := "Coat"
		_, err := db.New(env.pool).UpdateItem(ctx, db.UpdateItemParams{
			ID: item.ID, Name: "Tee", Category: "Tops", OuterwearType: &outerwearType, SizeExtra: []byte(`[]`),
			Materials: []byte(`[]`), Seasons: []string{},
		})
		var constraintErr *pgconn.PgError
		require.ErrorAs(t, err, &constraintErr)
		assert.Equal(t, "items_outerwear_type_only_on_outerwear", constraintErr.ConstraintName)
	})
}

func TestIntegrationItemStore_OuterwearTypeLifecycle(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	coat, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Wool overcoat", Category: "Outerwear", OuterwearType: "Coat"})
	require.NoError(t, err)
	assert.Equal(t, "Coat", coat.OuterwearType)
	assert.True(t, service.IsOutdoorLayer(coat))

	clone, err := env.items.CloneItem(ctx, userID, coat.ID)
	require.NoError(t, err)
	assert.Equal(t, "Coat", clone.OuterwearType)

	found, err := env.items.SearchItems(ctx, service.ItemFilter{Query: "coats"})
	require.NoError(t, err)
	ids := make([]uuid.UUID, len(found))
	for i, it := range found {
		ids[i] = it.ID
	}
	assert.ElementsMatch(t, []uuid.UUID{coat.ID, clone.ID}, ids)

	res, err := store.NewItemBulkStore(db.New(env.pool)).BulkUpdateItems(ctx, service.BulkItemsInput{Action: service.BulkSetCategory, IDs: []uuid.UUID{clone.ID}, Category: "Tops"})
	require.NoError(t, err)
	assert.Equal(t, 1, res.Count)
	moved, err := env.items.GetItem(ctx, clone.ID)
	require.NoError(t, err)
	assert.Empty(t, moved.OuterwearType)
}
