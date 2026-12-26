package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func TestUnitOutfitService_ListOutfitsForItem(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	firstID := uuid.Must(uuid.NewV7())
	secondID := uuid.Must(uuid.NewV7())
	firstItem := uuid.Must(uuid.NewV7())
	secondItem := uuid.Must(uuid.NewV7())
	lastWorn := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)

	rows := []db.Outfit{
		{ID: firstID, Name: "Weekend Casual", Seasons: []string{"autumn"}},
		{ID: secondID, Name: "Office", Seasons: []string{}},
	}

	tests := []struct {
		name      string
		setup     func(store *mocks.MockOutfitQueries)
		assertion func(t *testing.T, got []service.Outfit, err error)
	}{
		{
			name: "assembles outfits with tags items covers and wear stats",
			setup: func(store *mocks.MockOutfitQueries) {
				store.EXPECT().ListOutfitsForItem(mock.Anything, itemID).Return(rows, nil)
				store.EXPECT().ListOutfitTags(mock.Anything, []uuid.UUID{firstID, secondID}).Return([]db.ListOutfitTagsRow{
					{OutfitID: firstID, Tag: "casual"},
					{OutfitID: firstID, Tag: "weekend"},
					{OutfitID: secondID, Tag: "work"},
				}, nil)
				store.EXPECT().ListOutfitWearStats(mock.Anything).Return([]db.ListOutfitWearStatsRow{
					{OutfitID: firstID, WornCount: 3, LastWorn: pgtype.Date{Time: lastWorn, Valid: true}},
					{OutfitID: secondID, WornCount: 1, LastWorn: pgtype.Date{Time: lastWorn.AddDate(0, 0, -2), Valid: true}},
				}, nil)
				store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, []uuid.UUID{firstID, secondID}).Return([]db.ListOutfitItemsByOutfitRow{
					{OutfitID: firstID, Item: db.Item{ID: firstItem, Name: "Jeans", Category: "Bottoms"}},
					{OutfitID: firstID, Item: db.Item{ID: secondItem, Name: "Tee", Category: "Tops"}},
					{OutfitID: secondID, Item: db.Item{ID: secondItem, Name: "Tee", Category: "Tops"}},
				}, nil)
				store.EXPECT().LatestOutfitPhotos(mock.Anything, []uuid.UUID{firstID, secondID}).Return([]db.LatestOutfitPhotosRow{
					{OutfitID: firstID, ImageUrl: "/images/cover.jpg"},
				}, nil)
			},
			assertion: func(t *testing.T, got []service.Outfit, err error) {
				require.NoError(t, err)
				require.Len(t, got, 2)

				assert.Equal(t, firstID, got[0].ID)
				assert.Equal(t, "Weekend Casual", got[0].Name)
				assert.Equal(t, []string{"casual", "weekend"}, got[0].Tags)
				assert.Equal(t, []string{"autumn"}, got[0].Seasons)
				require.Len(t, got[0].Items, 2)
				assert.Equal(t, firstItem, got[0].Items[0].ID)
				assert.Equal(t, "/images/cover.jpg", got[0].Cover)
				assert.Equal(t, 3, got[0].WornCount)
				assert.Equal(t, lastWorn, got[0].LastWorn)

				assert.Equal(t, secondID, got[1].ID)
				assert.Equal(t, []string{"work"}, got[1].Tags)
				assert.Len(t, got[1].Items, 1)
				assert.Empty(t, got[1].Cover)
				assert.Equal(t, 1, got[1].WornCount)
				assert.Equal(t, lastWorn.AddDate(0, 0, -2), got[1].LastWorn)
			},
		},
		{
			name: "returns an empty list when the item is in no outfits",
			setup: func(store *mocks.MockOutfitQueries) {
				store.EXPECT().ListOutfitsForItem(mock.Anything, itemID).Return([]db.Outfit{}, nil)
				store.EXPECT().ListOutfitWearStats(mock.Anything).Return(nil, nil)
			},
			assertion: func(t *testing.T, got []service.Outfit, err error) {
				require.NoError(t, err)
				assert.Empty(t, got)
			},
		},
		{
			name: "outfit with no items gets an empty slice",
			setup: func(store *mocks.MockOutfitQueries) {
				store.EXPECT().ListOutfitsForItem(mock.Anything, itemID).Return(rows, nil)
				store.EXPECT().ListOutfitTags(mock.Anything, []uuid.UUID{firstID, secondID}).Return(nil, nil)
				store.EXPECT().ListOutfitWearStats(mock.Anything).Return(nil, nil)
				store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, []uuid.UUID{firstID, secondID}).Return([]db.ListOutfitItemsByOutfitRow{
					{OutfitID: firstID, Item: db.Item{ID: firstItem, Name: "Jeans", Category: "Bottoms"}},
				}, nil)
				store.EXPECT().LatestOutfitPhotos(mock.Anything, []uuid.UUID{firstID, secondID}).Return(nil, nil)
			},
			assertion: func(t *testing.T, got []service.Outfit, err error) {
				require.NoError(t, err)
				require.Len(t, got, 2)
				assert.Equal(t, []service.Item{}, got[1].Items)
			},
		},
		{
			name: "item laundry threshold is kept",
			setup: func(store *mocks.MockOutfitQueries) {
				threshold := int32(3)
				store.EXPECT().ListOutfitsForItem(mock.Anything, itemID).Return(rows[:1], nil)
				store.EXPECT().ListOutfitTags(mock.Anything, []uuid.UUID{firstID}).Return(nil, nil)
				store.EXPECT().ListOutfitWearStats(mock.Anything).Return(nil, nil)
				store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, []uuid.UUID{firstID}).Return([]db.ListOutfitItemsByOutfitRow{
					{OutfitID: firstID, Item: db.Item{ID: firstItem, Name: "Jeans", Category: "Bottoms", LaundryThreshold: &threshold}, LaundryThreshold: threshold},
				}, nil)
				store.EXPECT().LatestOutfitPhotos(mock.Anything, []uuid.UUID{firstID}).Return(nil, nil)
			},
			assertion: func(t *testing.T, got []service.Outfit, err error) {
				require.NoError(t, err)
				require.Len(t, got, 1)
				require.Len(t, got[0].Items, 1)
				assert.Equal(t, 3, got[0].Items[0].Laundry.Threshold)
			},
		},
		{
			name: "wraps an item batch error",
			setup: func(store *mocks.MockOutfitQueries) {
				store.EXPECT().ListOutfitsForItem(mock.Anything, itemID).Return(rows, nil)
				store.EXPECT().ListOutfitTags(mock.Anything, []uuid.UUID{firstID, secondID}).Return(nil, nil)
				store.EXPECT().ListOutfitWearStats(mock.Anything).Return(nil, nil).Maybe()
				store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, []uuid.UUID{firstID, secondID}).Return(nil, assert.AnError)
			},
			assertion: func(t *testing.T, got []service.Outfit, err error) {
				require.ErrorIs(t, err, assert.AnError)
				assert.Contains(t, err.Error(), "failed to list outfit items")
				assert.Nil(t, got)
			},
		},
		{
			name: "wraps a query error",
			setup: func(store *mocks.MockOutfitQueries) {
				store.EXPECT().ListOutfitsForItem(mock.Anything, itemID).Return(nil, assert.AnError)
			},
			assertion: func(t *testing.T, got []service.Outfit, err error) {
				require.ErrorIs(t, err, assert.AnError)
				assert.Contains(t, err.Error(), "failed to list outfits for item")
				assert.Nil(t, got)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _ := newTestOutfitService(t)
			tt.setup(store)

			got, err := svc.ListOutfitsForItem(t.Context(), itemID)
			tt.assertion(t, got, err)
		})
	}
}
