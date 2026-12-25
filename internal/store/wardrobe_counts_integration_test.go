package store_test

import (
	"context"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestIntegrationCountWardrobeFacets(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	queries := db.New(env.pool)

	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	create := func(in service.CreateItemInput) service.Item {
		t.Helper()
		item, err := env.items.CreateItem(ownerCtx, ownerID, in)
		require.NoError(t, err)
		return item
	}
	clone := func(id uuid.UUID) service.Item {
		t.Helper()
		item, err := env.items.CloneItem(ownerCtx, ownerID, id)
		require.NoError(t, err)
		return item
	}

	oxford := create(service.CreateItemInput{
		Name: "Oxford", Category: "Tops", Brand: "Uniqlo", ColorSwatch: "Navy", Seasons: []string{"spring", "autumn"},
		Materials: []service.Material{{Name: "Cotton"}}, Size: service.ItemSize{Main: &service.Size{System: service.SizeLetter, Value: "M"}},
		Formality: "smart_casual", Pattern: "check",
	})
	clone(oxford.ID)
	clone(oxford.ID)
	create(service.CreateItemInput{Name: "Tee", Category: "Tops", Brand: "uniqlo ", Materials: []service.Material{{Name: "cotton "}}})
	draft := create(service.CreateItemInput{Name: "Chinos", Category: "Bottoms", IsDraft: true})
	_, err := env.items.SetItemFavourite(ownerCtx, draft.ID, true)
	require.NoError(t, err)
	_, err = env.items.SetItemInWash(ownerCtx, draft.ID, true)
	require.NoError(t, err)
	coat := create(service.CreateItemInput{Name: "Coat", Category: "Outerwear"})
	setFit(t, ownerCtx, queries, coat.ID, 5)
	_, err = env.owner.Exec(t.Context(), `UPDATE items SET at_repair = true WHERE id = $1`, coat.ID)
	require.NoError(t, err)
	boots := create(service.CreateItemInput{Name: "Boots", Category: "Shoes"})
	setFit(t, ownerCtx, queries, boots.ID, 1)
	for _, id := range []uuid.UUID{clone(boots.ID).ID, create(service.CreateItemInput{Name: "Old", Category: "Tops"}).ID, create(service.CreateItemInput{Name: "Older", Category: "Tops"}).ID} {
		_, err := env.items.SetItemArchived(ownerCtx, service.SetItemArchivedInput{ItemID: id, Archived: true})
		require.NoError(t, err)
	}
	collectionID := uuid.Must(uuid.NewV7())
	_, err = env.owner.Exec(t.Context(), `INSERT INTO collections (id, user_id, name) VALUES ($1, $2, 'Capsule')`, collectionID, ownerID)
	require.NoError(t, err)
	_, err = env.owner.Exec(t.Context(), `INSERT INTO collection_items (collection_id, item_id, user_id) VALUES ($1, $2, $3)`, collectionID, oxford.ID, ownerID)
	require.NoError(t, err)

	strangerID := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), strangerID)
	_, err = env.items.CreateItem(strangerCtx, strangerID, service.CreateItemInput{Name: "Stranger", Category: "Tops", Brand: "Uniqlo", ColorSwatch: "Navy"})
	require.NoError(t, err)

	tests := []struct {
		name string
		ctx  context.Context
		want []db.CountWardrobeFacetsRow
	}{
		{
			name: "counts each copy group once over the owner's items",
			ctx:  ownerCtx,
			want: []db.CountWardrobeFacetsRow{
				{Facet: "archived", Value: "archived", N: 3},
				{Facet: "brand", Value: "Uniqlo", N: 2},
				{Facet: "category", Value: "Bottoms", N: 1},
				{Facet: "category", Value: "Outerwear", N: 1},
				{Facet: "category", Value: "Shoes", N: 1},
				{Facet: "category", Value: "Tops", N: 2},
				{Facet: "collection", Value: collectionID.String(), N: 1},
				{Facet: "color_swatch", Value: "Navy", N: 1},
				{Facet: "fit", Value: "good", N: 1},
				{Facet: "fit", Value: "poor", N: 1},
				{Facet: "fit", Value: "unset", N: 3},
				{Facet: "formality", Value: "none", N: 4},
				{Facet: "formality", Value: "smart_casual", N: 1},
				{Facet: "is", Value: "at_repair", N: 1},
				{Facet: "is", Value: "draft", N: 1},
				{Facet: "is", Value: "favourite", N: 1},
				{Facet: "is", Value: "in_wash", N: 1},
				{Facet: "material", Value: "Cotton", N: 2},
				{Facet: "pattern", Value: "check", N: 1},
				{Facet: "pattern", Value: "none", N: 4},
				{Facet: "season", Value: "autumn", N: 1},
				{Facet: "season", Value: "spring", N: 1},
				{Facet: "size", Value: "letter:M", N: 1},
			},
		},
		{
			name: "a user with no items gets no rows",
			ctx:  authContext(t.Context(), createUser(t, env.pool)),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := queries.CountWardrobeFacets(tt.ctx)
			require.NoError(t, err)

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestIntegrationCountWardrobeItems(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	queries := db.New(env.pool)

	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	for _, level := range []int16{4, 5, 1, 2, 3} {
		setFit(t, ownerCtx, queries, createItem(t, ownerCtx, env.items, ownerID).ID, level)
	}
	createItem(t, ownerCtx, env.items, ownerID)
	draft := createItem(t, ownerCtx, env.items, ownerID)
	_, err := env.items.SetItemDraft(ownerCtx, draft.ID, true)
	require.NoError(t, err)
	archivedFit := createItem(t, ownerCtx, env.items, ownerID)
	setFit(t, ownerCtx, queries, archivedFit.ID, 5)
	for _, id := range []uuid.UUID{archivedFit.ID, createItem(t, ownerCtx, env.items, ownerID).ID} {
		_, err := env.items.SetItemArchived(ownerCtx, service.SetItemArchivedInput{ItemID: id, Archived: true})
		require.NoError(t, err)
	}

	strangerID := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), strangerID)
	setFit(t, strangerCtx, queries, createItem(t, strangerCtx, env.items, strangerID).ID, 5)
	_, err = env.items.SetItemArchived(strangerCtx, service.SetItemArchivedInput{ItemID: createItem(t, strangerCtx, env.items, strangerID).ID, Archived: true})
	require.NoError(t, err)

	tests := []struct {
		name string
		ctx  context.Context
		want service.WardrobeCounts
	}{
		{
			name: "counts archived items and fit over active items including drafts",
			ctx:  ownerCtx,
			want: service.WardrobeCounts{Archived: 2, Fit: map[service.FitFilter]int{
				service.FitFilterGood: 2, service.FitFilterPoor: 2, service.FitFilterUnset: 2,
			}},
		},
		{
			name: "a user with no items sees zero counts",
			ctx:  authContext(t.Context(), createUser(t, env.pool)),
			want: service.WardrobeCounts{Fit: map[service.FitFilter]int{
				service.FitFilterGood: 0, service.FitFilterPoor: 0, service.FitFilterUnset: 0,
			}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := env.items.CountWardrobeItems(tt.ctx)
			require.NoError(t, err)

			assert.Equal(t, tt.want, got)
		})
	}
}

func setFit(t *testing.T, ctx context.Context, queries *db.Queries, itemID uuid.UUID, level int16) {
	t.Helper()

	setBy := "you"
	_, err := queries.SetItemFit(ctx, db.SetItemFitParams{Level: &level, SetBy: &setBy, ItemID: itemID})
	require.NoError(t, err)
}
