package store_test

import (
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/carelabel"
	"gothreads/internal/store"
)

func TestIntegrationItemStore_ListItemsCategoryOrder(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	for _, input := range []service.CreateItemInput{
		{Name: "Tee", Category: "Tops"},
		{Name: "Boots", Category: "Shoes"},
		{Name: "Parka", Category: "Outerwear"},
		{Name: "Chinos", Category: "Bottoms"},
		{Name: "Cap", Category: "Accessories"},
		{Name: "Scarf", Category: "Zzz"},
		{Name: "Polo", Category: "Tops"},
	} {
		_, err := env.items.CreateItem(ctx, userID, input)
		require.NoError(t, err)
	}

	items, err := env.items.ListItems(ctx)
	require.NoError(t, err)
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = item.Name
		assert.False(t, item.CreatedAt.IsZero(), "%s has no creation time", item.Name)
	}
	assert.Equal(t, []string{"Polo", "Tee", "Chinos", "Boots", "Parka", "Cap", "Scarf"}, names)
}

func TestIntegrationItemStore_SetItemArchived(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	kept := createItem(t, ctx, env.items, userID)
	item := createItem(t, ctx, env.items, userID)

	tests := []struct {
		name         string
		archived     bool
		wantActive   int
		wantArchived int
	}{
		{name: "archive hides from active list", archived: true, wantActive: 1, wantArchived: 1},
		{name: "archive twice is idempotent", archived: true, wantActive: 1, wantArchived: 1},
		{name: "unarchive restores", archived: false, wantActive: 2, wantArchived: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := env.items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: item.ID, Archived: tt.archived})
			require.NoError(t, err)
			assert.Equal(t, tt.archived, got.Archived)

			fetched, err := env.items.GetItem(ctx, item.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.archived, fetched.Archived)

			active, err := env.items.ListItems(ctx)
			require.NoError(t, err)
			assert.Len(t, active, tt.wantActive)
			assert.Contains(t, itemIDs(active), kept.ID)

			archived, err := env.items.ListArchivedItems(ctx)
			require.NoError(t, err)
			assert.Len(t, archived, tt.wantArchived)
		})
	}
}

func TestIntegrationItemStore_SetItemArchivedOtherUser(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	ownerID := createUser(t, env.pool)
	item := createItem(t, authContext(t.Context(), ownerID), env.items, ownerID)

	strangerCtx := authContext(t.Context(), createUser(t, env.pool))
	_, err := env.items.SetItemArchived(strangerCtx, service.SetItemArchivedInput{ItemID: item.ID, Archived: true})
	require.ErrorIs(t, err, service.ErrItemNotFound)
}

func TestIntegrationShareRLS_HidesArchivedItems(t *testing.T) {
	t.Parallel()

	env := setupShareRLS(t)
	env.createLink(t, "live", nil)
	_, err := env.items.SetItemArchived(env.ownerCtx, service.SetItemArchivedInput{ItemID: env.item.ID, Archived: true})
	require.NoError(t, err)

	ctx := shareContext(t.Context(), "live")
	items, err := env.items.ListItems(ctx)
	require.NoError(t, err)
	assert.Empty(t, items)

	archived, err := env.items.ListArchivedItems(ctx)
	require.NoError(t, err)
	assert.Empty(t, archived)

	_, err = env.items.GetItem(ctx, env.item.ID)
	require.ErrorIs(t, err, service.ErrItemNotFound)

	outfit, err := env.outfits.GetOutfit(ctx, env.outfit.ID)
	require.NoError(t, err)
	assert.Empty(t, outfit.Items)

	outfit, err = env.outfits.GetOutfit(env.ownerCtx, env.outfit.ID)
	require.NoError(t, err)
	require.Len(t, outfit.Items, 1)
	assert.True(t, outfit.Items[0].Archived)
}

func TestIntegrationItemStore_CreateItemKeepsAccessoryFields(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	got, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{
		Name: "Belt (copy)", Category: "Accessories", AccessoryType: "Belt", Materials: []service.Material{{Name: "Leather"}},
	})
	require.NoError(t, err)
	assert.Equal(t, "Belt", got.AccessoryType)
	assert.Equal(t, []service.Material{{Name: "Leather"}}, got.Materials)
	assert.Zero(t, got.WearCount)
	assert.False(t, got.Archived)
}

func TestIntegrationItemStore_CloneCopiesNameByCount(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	anchor, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Tee", Category: "Tops"})
	require.NoError(t, err)

	first, err := env.items.CloneItem(ctx, userID, anchor.ID)
	require.NoError(t, err)
	assert.Equal(t, "Tee (copy)", first.Name)

	second, err := env.items.CloneItem(ctx, userID, first.ID)
	require.NoError(t, err)
	assert.Equal(t, "Tee (copy 2)", second.Name)

	third, err := env.items.CloneItem(ctx, userID, anchor.ID)
	require.NoError(t, err)
	assert.Equal(t, "Tee (copy 3)", third.Name)

	copies, err := env.items.ListCopies(ctx, &anchor.ID)
	require.NoError(t, err)
	require.Len(t, copies, 4)
}

func TestIntegrationItemStore_StructuredCare(t *testing.T) {
	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	rows := []carelabel.Instruction{{Kind: carelabel.DryFlat, Text: "Dry flat in shade", Shade: true}, {Kind: carelabel.DoNotIron, Text: "Do not iron"}}
	notes := "Original washing note"
	item, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Tee", Category: "Tops", CareInstructions: rows, WashingDetails: notes})
	require.NoError(t, err)

	updated, err := env.items.UpdateItem(ctx, item.ID, service.UpdateItemInput{Name: "Tee", Category: "Tops", WashingDetails: notes})
	require.NoError(t, err)
	assert.Equal(t, rows, updated.CareInstructions)

	clone, err := env.items.CloneItem(ctx, userID, item.ID)
	require.NoError(t, err)
	assert.Equal(t, rows, clone.CareInstructions)
	assert.Equal(t, notes, clone.WashingDetails)

	data, err := store.NewExportStore(env.pool).Export(ctx)
	require.NoError(t, err)
	require.Len(t, data.Items, 2)
	assert.Equal(t, rows, data.Items[0].CareInstructions)
	assert.Equal(t, notes, data.Items[0].WashingDetails)

	_, err = env.items.UpdateItem(ctx, item.ID, service.UpdateItemInput{Name: "Tee", Category: "Tops", WashingDetails: notes, CareInstructions: &[]carelabel.Instruction{}})
	require.NoError(t, err)
	got, err := env.items.GetItem(ctx, item.ID)
	require.NoError(t, err)
	assert.Empty(t, got.CareInstructions)
	assert.Equal(t, notes, got.WashingDetails)
}

func TestIntegrationItemStore_CareAndAcquired(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)
	acquired := time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		input   service.UpdateItemInput
		wantErr bool
	}{
		{name: "sets both", input: service.UpdateItemInput{Name: "Tee", Category: "Tops", WashingDetails: "Wash 30°C", AcquiredOn: &acquired}},
		{name: "clears both", input: service.UpdateItemInput{Name: "Tee", Category: "Tops"}},
		{name: "care over 2000 chars rejected", input: service.UpdateItemInput{Name: "Tee", Category: "Tops", WashingDetails: strings.Repeat("x", 2001)}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := env.items.UpdateItem(ctx, item.ID, tt.input)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)

			got, err := env.items.GetItem(ctx, item.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.input.WashingDetails, got.WashingDetails)
			if tt.input.AcquiredOn == nil {
				assert.Nil(t, got.AcquiredOn)
				return
			}
			require.NotNil(t, got.AcquiredOn)
			assert.Equal(t, acquired.Format(time.DateOnly), got.AcquiredOn.Format(time.DateOnly))
		})
	}
}

func itemIDs(items []service.Item) []uuid.UUID {
	ids := make([]uuid.UUID, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return ids
}
