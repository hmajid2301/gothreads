package store_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store"
)

func TestIntegrationItemMissingSearch(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	otherID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	otherCtx := authContext(t.Context(), otherID)

	create := func(input service.CreateItemInput) service.Item {
		item, err := env.items.CreateItem(ctx, userID, input)
		require.NoError(t, err)
		return item
	}
	size := service.ItemSize{Main: &service.Size{System: service.SizeLetter, Value: "M"}}
	wool := []service.Material{{Name: "Wool"}}
	bare := create(service.CreateItemInput{Name: "Grey Tee", Category: "Tops"})
	sized := create(service.CreateItemInput{Name: "Navy Chinos", Category: "Bottoms", Size: size})
	cover := create(service.CreateItemInput{Name: "White Oxford Shirt", Category: "Tops", ImageURL: "/images/oxford.png"})
	gallery := create(service.CreateItemInput{Name: "Brown Loafers", Category: "Shoes"})
	_, err := store.NewItemTransactions(env.pool).CreateItemPhoto(ctx, service.CreateItemPhotoParams{ItemID: gallery.ID, ImageURL: "/images/loafers.png", MaxPhotos: 5})
	require.NoError(t, err)
	fabric := create(service.CreateItemInput{Name: "Charcoal Jumper", Category: "Outerwear", Materials: wool})
	complete := create(service.CreateItemInput{Name: "Camel Overcoat", Category: "Outerwear", Size: size, ImageURL: "/images/coat.png", Materials: wool})
	_, err = env.items.CreateItem(otherCtx, otherID, service.CreateItemInput{Name: "Other Tee", Category: "Tops"})
	require.NoError(t, err)

	tests := []struct {
		name   string
		filter service.ItemFilter
		want   []service.Item
	}{
		{name: "no filter", filter: service.ItemFilter{}, want: []service.Item{bare, sized, cover, gallery, fabric, complete}},
		{name: "size", filter: service.ItemFilter{Missing: []service.MissingField{service.MissingSize}}, want: []service.Item{bare, cover, gallery, fabric}},
		{name: "photo counts gallery photos", filter: service.ItemFilter{Missing: []service.MissingField{service.MissingPhoto}}, want: []service.Item{bare, sized, fabric}},
		{name: "materials", filter: service.ItemFilter{Missing: []service.MissingField{service.MissingMaterials}}, want: []service.Item{bare, sized, cover, gallery}},
		{name: "size and photo", filter: service.ItemFilter{Missing: []service.MissingField{service.MissingSize, service.MissingPhoto}}, want: []service.Item{bare, fabric}},
		{name: "every field", filter: service.ItemFilter{Missing: service.MissingFields}, want: []service.Item{bare}},
		{name: "with category", filter: service.ItemFilter{Category: "Tops", Missing: []service.MissingField{service.MissingSize}}, want: []service.Item{bare, cover}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := env.items.SearchItems(ctx, tt.filter)
			require.NoError(t, err)

			assert.ElementsMatch(t, itemIDs(tt.want), itemIDs(got))
		})
	}
}
