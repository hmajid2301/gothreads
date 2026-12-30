package service_test

import (
	"errors"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func newTestOutfitService(t *testing.T) (*service.OutfitService, *mocks.MockOutfitQueries, *mocks.MockItemLister, *mocks.MockOutfitSuggester, *mocks.MockOutfitRater) {
	t.Helper()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
	store := mocks.NewMockOutfitQueries(t)
	itemLister := mocks.NewMockItemLister(t)
	suggester := mocks.NewMockOutfitSuggester(t)
	rater := mocks.NewMockOutfitRater(t)

	return service.NewOutfitService(logger, store, itemLister, suggester, rater, nil, nil), store, itemLister, suggester, rater
}

func TestOutfitService_CreateOutfit(t *testing.T) {
	t.Parallel()

	t.Run("should create outfit successfully", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _ := newTestOutfitService(t)

		outfitID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().FindOutfitWithItems(mock.Anything, mock.Anything).Return(db.Outfit{}, pgx.ErrNoRows).Once()
		store.EXPECT().CreateOutfit(mock.Anything, mock.MatchedBy(func(params db.CreateOutfitParams) bool {
			return params.Name == "Weekend Casual" && slices.Equal(params.ItemIds, []uuid.UUID{itemID})
		})).Return(db.CreateOutfitRow{
			ID:   outfitID,
			Name: "Weekend Casual",
		}, nil)

		store.EXPECT().GetOutfitItems(mock.Anything, outfitID).Return([]db.GetOutfitItemsRow{
			{Item: db.Item{ID: itemID, Name: "Blue Shirt", Category: "Tops"}},
		}, nil)
		store.EXPECT().ListItemPhotosByOutfit(mock.Anything, outfitID).Return(nil, nil)

		result, err := svc.CreateOutfit(ctx, uuid.Must(uuid.NewV7()), service.CreateOutfitInput{
			Name:    "Weekend Casual",
			ItemIDs: []uuid.UUID{itemID},
		})

		require.NoError(t, err)
		assert.Equal(t, "Weekend Casual", result.Name)
		assert.Len(t, result.Items, 1)
	})

	t.Run("should return error when no items", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, _, _, _ := newTestOutfitService(t)

		_, err := svc.CreateOutfit(ctx, uuid.Must(uuid.NewV7()), service.CreateOutfitInput{
			Name:    "Empty Outfit",
			ItemIDs: []uuid.UUID{},
		})

		assert.ErrorIs(t, err, service.ErrInvalidOutfit)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _ := newTestOutfitService(t)

		store.EXPECT().FindOutfitWithItems(mock.Anything, mock.Anything).Return(db.Outfit{}, pgx.ErrNoRows).Once()
		store.EXPECT().CreateOutfit(mock.Anything, mock.AnythingOfType("db.CreateOutfitParams")).
			Return(db.CreateOutfitRow{}, errors.New("db error"))

		_, err := svc.CreateOutfit(ctx, uuid.Must(uuid.NewV7()), service.CreateOutfitInput{
			Name:    "Test",
			ItemIDs: []uuid.UUID{uuid.Must(uuid.NewV7())},
		})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "create outfit")
	})
}

func TestOutfitService_ListOutfits(t *testing.T) {
	t.Parallel()

	t.Run("should list outfits with items", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _ := newTestOutfitService(t)

		outfitID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return([]db.Outfit{
			{ID: outfitID, Name: "Casual Friday"},
		}, nil)

		store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, []uuid.UUID{outfitID}).Return([]db.ListOutfitItemsByOutfitRow{
			{OutfitID: outfitID, Item: db.Item{ID: itemID, Name: "Jeans", Category: "Bottoms"}},
		}, nil)

		store.EXPECT().ListOutfitTags(mock.Anything, []uuid.UUID{outfitID}).Return([]db.ListOutfitTagsRow{{OutfitID: outfitID, Tag: "work"}}, nil).Once()
		store.EXPECT().LatestOutfitPhotos(mock.Anything, []uuid.UUID{outfitID}).Return(nil, nil)
		store.EXPECT().ListOutfitWearStats(mock.Anything).Return(nil, nil)

		result, err := svc.ListOutfits(ctx)

		require.NoError(t, err)
		assert.Len(t, result, 1)
		assert.Equal(t, "Casual Friday", result[0].Name)
		assert.Equal(t, []string{"work"}, result[0].Tags)
		assert.Empty(t, result[0].Cover)
		assert.Len(t, result[0].Items, 1)
	})

	t.Run("should return empty list", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _ := newTestOutfitService(t)

		store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return([]db.Outfit{}, nil)
		store.EXPECT().ListOutfitWearStats(mock.Anything).Return(nil, nil)

		result, err := svc.ListOutfits(ctx)

		require.NoError(t, err)
		assert.Empty(t, result)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _ := newTestOutfitService(t)

		store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return([]db.Outfit(nil), errors.New("db error"))

		_, err := svc.ListOutfits(ctx)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "list outfits")
	})
}

func TestUnitOutfitService_HydrateArchived(t *testing.T) {
	t.Parallel()

	archivedAt := time.Now()
	archived := func(id uuid.UUID) db.Item {
		return db.Item{ID: id, Name: "Jeans", ArchivedAt: pgtype.Timestamptz{Time: archivedAt, Valid: true}}
	}

	t.Run("list outfits marks an outfit archived when any item is archived", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _ := newTestOutfitService(t)
		outfitID := uuid.Must(uuid.NewV7())

		store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return([]db.Outfit{{ID: outfitID, Name: "Fit"}}, nil)
		store.EXPECT().ListOutfitTags(mock.Anything, []uuid.UUID{outfitID}).Return(nil, nil)
		store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, []uuid.UUID{outfitID}).Return([]db.ListOutfitItemsByOutfitRow{
			{OutfitID: outfitID, Item: db.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee"}},
			{OutfitID: outfitID, Item: archived(uuid.Must(uuid.NewV7()))},
		}, nil)
		store.EXPECT().LatestOutfitPhotos(mock.Anything, []uuid.UUID{outfitID}).Return(nil, nil)
		store.EXPECT().ListOutfitWearStats(mock.Anything).Return(nil, nil)

		result, err := svc.ListOutfits(ctx)

		require.NoError(t, err)
		require.Len(t, result, 1)
		assert.True(t, result[0].Archived)
	})

	t.Run("list outfits leaves an all-active outfit unarchived", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _ := newTestOutfitService(t)
		outfitID := uuid.Must(uuid.NewV7())

		store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return([]db.Outfit{{ID: outfitID, Name: "Fit"}}, nil)
		store.EXPECT().ListOutfitTags(mock.Anything, []uuid.UUID{outfitID}).Return(nil, nil)
		store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, []uuid.UUID{outfitID}).Return([]db.ListOutfitItemsByOutfitRow{
			{OutfitID: outfitID, Item: db.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee"}},
		}, nil)
		store.EXPECT().LatestOutfitPhotos(mock.Anything, []uuid.UUID{outfitID}).Return(nil, nil)
		store.EXPECT().ListOutfitWearStats(mock.Anything).Return(nil, nil)

		result, err := svc.ListOutfits(ctx)

		require.NoError(t, err)
		require.Len(t, result, 1)
		assert.False(t, result[0].Archived)
	})

	t.Run("get outfit marks archived from items", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _ := newTestOutfitService(t)
		outfitID := uuid.Must(uuid.NewV7())

		store.EXPECT().GetOutfit(mock.Anything, outfitID).Return(db.Outfit{ID: outfitID, Name: "Date Night"}, nil)
		store.EXPECT().ListOutfitTags(mock.Anything, []uuid.UUID{outfitID}).Return(nil, nil)
		store.EXPECT().GetOutfitItems(mock.Anything, outfitID).Return([]db.GetOutfitItemsRow{{Item: archived(uuid.Must(uuid.NewV7()))}}, nil)
		store.EXPECT().ListItemPhotosByOutfit(mock.Anything, outfitID).Return(nil, nil)
		store.EXPECT().LatestOutfitPhoto(mock.Anything, outfitID).Return("", nil)
		store.EXPECT().ListOutfitPhotos(mock.Anything, outfitID).Return(nil, nil)
		store.EXPECT().GetOutfitWearStats(mock.Anything, outfitID).Return(db.GetOutfitWearStatsRow{}, nil)
		store.EXPECT().ListOutfitOccasionCounts(mock.Anything, outfitID).Return(nil, nil)
		store.EXPECT().ListOutfitWornDates(mock.Anything, outfitID).Return(nil, nil)

		result, err := svc.GetOutfit(ctx, outfitID)

		require.NoError(t, err)
		assert.True(t, result.Archived)
	})
}

func TestUnitOutfitService_FilterOutfitsArchived(t *testing.T) {
	t.Parallel()

	archivedAt := time.Now()
	archivedOutfit := db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Archived Fit"}
	activeOutfit := db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Active Fit"}

	setup := func(store *mocks.MockOutfitQueries) {
		ids := []uuid.UUID{archivedOutfit.ID, activeOutfit.ID}
		store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return([]db.Outfit{archivedOutfit, activeOutfit}, nil)
		store.EXPECT().ListOutfitTags(mock.Anything, ids).Return(nil, nil)
		store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, ids).Return([]db.ListOutfitItemsByOutfitRow{
			{OutfitID: archivedOutfit.ID, Item: db.Item{ID: uuid.Must(uuid.NewV7()), ArchivedAt: pgtype.Timestamptz{Time: archivedAt, Valid: true}}},
			{OutfitID: activeOutfit.ID, Item: db.Item{ID: uuid.Must(uuid.NewV7())}},
		}, nil)
		store.EXPECT().LatestOutfitPhotos(mock.Anything, ids).Return(nil, nil)
		store.EXPECT().ListOutfitWearStats(mock.Anything).Return(nil, nil)
	}

	t.Run("only archived", func(t *testing.T) {
		t.Parallel()

		svc, store, _, _, _ := newTestOutfitService(t)
		setup(store)
		archivedOnly := true

		got, err := svc.FilterOutfits(t.Context(), service.OutfitFilter{Archived: &archivedOnly})

		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "Archived Fit", got[0].Name)
	})

	t.Run("only active", func(t *testing.T) {
		t.Parallel()

		svc, store, _, _, _ := newTestOutfitService(t)
		setup(store)
		activeOnly := false

		got, err := svc.FilterOutfits(t.Context(), service.OutfitFilter{Archived: &activeOnly})

		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "Active Fit", got[0].Name)
	})

	t.Run("all", func(t *testing.T) {
		t.Parallel()

		svc, store, _, _, _ := newTestOutfitService(t)
		setup(store)

		got, err := svc.FilterOutfits(t.Context(), service.OutfitFilter{})

		require.NoError(t, err)
		require.Len(t, got, 2)
	})
}

func TestUnitOutfitService_WearFlowsSkipArchived(t *testing.T) {
	t.Parallel()

	archivedAt := time.Now()
	archivedOutfit := db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Archived Fit"}
	activeOutfit := db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Active Fit"}

	setup := func(store *mocks.MockOutfitQueries) {
		ids := []uuid.UUID{archivedOutfit.ID, activeOutfit.ID}
		store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return([]db.Outfit{archivedOutfit, activeOutfit}, nil)
		store.EXPECT().ListOutfitTags(mock.Anything, ids).Return(nil, nil)
		store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, ids).Return([]db.ListOutfitItemsByOutfitRow{
			{OutfitID: archivedOutfit.ID, Item: db.Item{ID: uuid.Must(uuid.NewV7()), ArchivedAt: pgtype.Timestamptz{Time: archivedAt, Valid: true}}},
			{OutfitID: activeOutfit.ID, Item: db.Item{ID: uuid.Must(uuid.NewV7())}},
		}, nil)
		store.EXPECT().LatestOutfitPhotos(mock.Anything, ids).Return(nil, nil)
		store.EXPECT().ListOutfitWearStats(mock.Anything).Return(nil, nil)
	}

	t.Run("list not worn lately skips archived", func(t *testing.T) {
		t.Parallel()

		svc, store, _, _, _ := newTestOutfitService(t)
		setup(store)
		cutoff := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)

		got, err := svc.ListNotWornLately(t.Context(), service.NotWornLatelyInput{Cutoff: cutoff, Season: "", Limit: 10})

		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "Active Fit", got[0].Name)
	})

	t.Run("suggest for day skips archived", func(t *testing.T) {
		t.Parallel()

		svc, store, _, _, _ := newTestOutfitService(t)
		setup(store)

		got, err := svc.SuggestForDay(t.Context(), time.Now(), 0, 5)

		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "Active Fit", got[0].Outfit.Name)
	})
}

func TestUnitOutfitService_UpdateOutfit(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	valid := service.CreateOutfitInput{Name: "Office", Description: "Smart", ItemIDs: []uuid.UUID{itemID}}

	tests := []struct {
		name      string
		input     service.CreateOutfitInput
		setup     func(*mocks.MockOutfitQueries)
		wantErr   error
		wantItems int
	}{
		{
			name:  "replaces details and items",
			input: valid,
			setup: func(store *mocks.MockOutfitQueries) {
				store.EXPECT().UpdateOutfit(mock.Anything, db.UpdateOutfitParams{
					ID: outfitID, Name: "Office", Description: &valid.Description, ItemIds: []uuid.UUID{itemID}, Positions: []int32{0}, Tags: []string{}, Seasons: []string{},
				}).Return(db.UpdateOutfitRow{ID: outfitID, Name: "Office"}, nil)
				store.EXPECT().GetOutfitItems(mock.Anything, outfitID).Return([]db.GetOutfitItemsRow{{Item: db.Item{ID: itemID}}}, nil)
				store.EXPECT().ListItemPhotosByOutfit(mock.Anything, outfitID).Return(nil, nil)
			},
			wantItems: 1,
		},
		{
			name:    "no items",
			input:   service.CreateOutfitInput{Name: "Office"},
			setup:   func(*mocks.MockOutfitQueries) {},
			wantErr: service.ErrInvalidOutfit,
		},
		{
			name:  "not found",
			input: valid,
			setup: func(store *mocks.MockOutfitQueries) {
				store.EXPECT().UpdateOutfit(mock.Anything, mock.Anything).Return(db.UpdateOutfitRow{}, pgx.ErrNoRows)
			},
			wantErr: service.ErrOutfitNotFound,
		},
		{
			name:  "store error",
			input: valid,
			setup: func(store *mocks.MockOutfitQueries) {
				store.EXPECT().UpdateOutfit(mock.Anything, mock.Anything).Return(db.UpdateOutfitRow{}, assert.AnError)
			},
			wantErr: assert.AnError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _ := newTestOutfitService(t)
			tt.setup(store)

			got, err := svc.UpdateOutfit(t.Context(), outfitID, tt.input)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Len(t, got.Items, tt.wantItems)
		})
	}
}

func TestUnitOutfitService_Tags(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	ids := []uuid.UUID{uuid.Must(uuid.NewV7())}
	nine := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}

	tests := []struct {
		name    string
		tags    []string
		want    []string
		wantErr error
	}{
		{name: "tags reach the store normalized", tags: []string{" Work", "work", "Rainy  Day"}, want: []string{"work", "rainy day"}},
		{name: "no tags", tags: nil, want: nil},
		{name: "too many tags is invalid", tags: nine, wantErr: service.ErrInvalidOutfit},
	}

	for _, tt := range tests {
		t.Run("create/"+tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _ := newTestOutfitService(t)
			if tt.wantErr == nil {
				store.EXPECT().FindOutfitWithItems(mock.Anything, mock.Anything).Return(db.Outfit{}, pgx.ErrNoRows).Once()
				store.EXPECT().CreateOutfit(mock.Anything, mock.MatchedBy(func(p db.CreateOutfitParams) bool { return p.Tags != nil && slices.Equal(p.Tags, tt.want) })).
					Return(db.CreateOutfitRow{ID: outfitID, Name: "Office"}, nil)
				store.EXPECT().GetOutfitItems(mock.Anything, outfitID).Return(nil, nil)
				store.EXPECT().ListItemPhotosByOutfit(mock.Anything, outfitID).Return(nil, nil)
			}

			got, err := svc.CreateOutfit(t.Context(), uuid.Must(uuid.NewV7()), service.CreateOutfitInput{Name: "Office", Tags: tt.tags, ItemIDs: ids})
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, slices.Sorted(slices.Values(tt.want)), got.Tags)
		})

		t.Run("update/"+tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _ := newTestOutfitService(t)
			if tt.wantErr == nil {
				store.EXPECT().UpdateOutfit(mock.Anything, mock.MatchedBy(func(p db.UpdateOutfitParams) bool { return p.Tags != nil && slices.Equal(p.Tags, tt.want) })).
					Return(db.UpdateOutfitRow{ID: outfitID, Name: "Office"}, nil)
				store.EXPECT().GetOutfitItems(mock.Anything, outfitID).Return(nil, nil)
				store.EXPECT().ListItemPhotosByOutfit(mock.Anything, outfitID).Return(nil, nil)
			}

			_, err := svc.UpdateOutfit(t.Context(), outfitID, service.CreateOutfitInput{Name: "Office", Tags: tt.tags, ItemIDs: ids})
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}

	t.Run("tag counts come from the store", func(t *testing.T) {
		t.Parallel()

		svc, store, _, _, _ := newTestOutfitService(t)
		store.EXPECT().ListTagCounts(mock.Anything).Return([]db.ListTagCountsRow{{Tag: "work", N: 2}}, nil)
		got, err := svc.ListTagCounts(t.Context())
		require.NoError(t, err)
		assert.Equal(t, []service.TagCount{{Tag: "work", N: 2}}, got)
	})
}

func TestUnitOutfitService_DefaultNameOnSave(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"}
	coat := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Coat", Category: "Outerwear"}
	ids := []uuid.UUID{tee.ID, coat.ID}

	tests := []struct {
		name     string
		input    service.CreateOutfitInput
		listed   []service.Item
		wantName string
		wantErr  error
	}{
		{name: "empty name uses the first two items by category", input: service.CreateOutfitInput{ItemIDs: ids}, listed: []service.Item{tee, coat}, wantName: "Coat + Tee"},
		{name: "blank name is treated as empty", input: service.CreateOutfitInput{Name: "   ", ItemIDs: ids}, listed: []service.Item{tee, coat}, wantName: "Coat + Tee"},
		{name: "no items found is invalid", input: service.CreateOutfitInput{ItemIDs: ids}, listed: nil, wantErr: service.ErrInvalidOutfit},
		{name: "given name is kept", input: service.CreateOutfitInput{Name: "Office", ItemIDs: ids}, wantName: "Office"},
	}

	for _, tt := range tests {
		t.Run("create/"+tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, items, _, _ := newTestOutfitService(t)
			if tt.input.Name == "" || tt.listed != nil || tt.wantErr != nil {
				items.EXPECT().ListItemsByID(mock.Anything, ids).Return(tt.listed, nil).Maybe()
			}
			if tt.wantErr == nil {
				store.EXPECT().FindOutfitWithItems(mock.Anything, mock.Anything).Return(db.Outfit{}, pgx.ErrNoRows).Once()
				store.EXPECT().CreateOutfit(mock.Anything, mock.MatchedBy(func(p db.CreateOutfitParams) bool { return p.Name == tt.wantName })).
					Return(db.CreateOutfitRow{ID: outfitID, Name: tt.wantName}, nil)
				store.EXPECT().GetOutfitItems(mock.Anything, outfitID).Return([]db.GetOutfitItemsRow{{Item: db.Item{ID: tee.ID}}, {Item: db.Item{ID: coat.ID}}}, nil)
				store.EXPECT().ListItemPhotosByOutfit(mock.Anything, outfitID).Return(nil, nil)
			}

			got, err := svc.CreateOutfit(t.Context(), uuid.Must(uuid.NewV7()), tt.input)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantName, got.Name)
		})

		t.Run("update/"+tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, items, _, _ := newTestOutfitService(t)
			if tt.input.Name == "" || tt.listed != nil || tt.wantErr != nil {
				items.EXPECT().ListItemsByID(mock.Anything, ids).Return(tt.listed, nil).Maybe()
			}
			if tt.wantErr == nil {
				store.EXPECT().UpdateOutfit(mock.Anything, mock.MatchedBy(func(p db.UpdateOutfitParams) bool { return p.Name == tt.wantName })).
					Return(db.UpdateOutfitRow{ID: outfitID, Name: tt.wantName}, nil)
				store.EXPECT().GetOutfitItems(mock.Anything, outfitID).Return([]db.GetOutfitItemsRow{{Item: db.Item{ID: tee.ID}}, {Item: db.Item{ID: coat.ID}}}, nil)
				store.EXPECT().ListItemPhotosByOutfit(mock.Anything, outfitID).Return(nil, nil)
			}

			got, err := svc.UpdateOutfit(t.Context(), outfitID, tt.input)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantName, got.Name)
		})
	}
}

func TestOutfitService_GetOutfit(t *testing.T) {
	t.Parallel()

	t.Run("should get outfit with items", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _ := newTestOutfitService(t)

		outfitID := uuid.Must(uuid.NewV7())

		store.EXPECT().GetOutfit(mock.Anything, outfitID).Return(db.Outfit{
			ID:   outfitID,
			Name: "Date Night",
		}, nil)
		store.EXPECT().ListOutfitTags(mock.Anything, []uuid.UUID{outfitID}).Return(nil, nil)

		store.EXPECT().GetOutfitItems(mock.Anything, outfitID).Return([]db.GetOutfitItemsRow{
			{Item: db.Item{ID: uuid.Must(uuid.NewV7()), Name: "Blazer", Category: "Outerwear"}},
		}, nil)
		store.EXPECT().ListItemPhotosByOutfit(mock.Anything, outfitID).Return(nil, nil)

		store.EXPECT().LatestOutfitPhoto(mock.Anything, outfitID).Return("", nil)
		store.EXPECT().ListOutfitPhotos(mock.Anything, outfitID).Return(nil, nil)
		lastWorn := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		store.EXPECT().GetOutfitWearStats(mock.Anything, outfitID).Return(db.GetOutfitWearStatsRow{WornCount: 3, LastWorn: pgtype.Date{Time: lastWorn, Valid: true}}, nil)
		store.EXPECT().ListOutfitWornDates(mock.Anything, outfitID).Return([]pgtype.Date{{Time: lastWorn, Valid: true}}, nil)
		workID := uuid.Must(uuid.NewV7())
		store.EXPECT().ListOutfitOccasionCounts(mock.Anything, outfitID).Return([]db.ListOutfitOccasionCountsRow{{ID: workID, Name: "Work", WornCount: 2}}, nil)

		result, err := svc.GetOutfit(ctx, outfitID)

		require.NoError(t, err)
		assert.Equal(t, "Date Night", result.Name)
		assert.Len(t, result.Items, 1)
		assert.Equal(t, 3, result.WornCount)
		assert.Equal(t, lastWorn, result.LastWorn)
		assert.Equal(t, []time.Time{lastWorn}, result.WornDates)
		assert.Equal(t, []service.OccasionCount{{Occasion: service.Occasion{ID: workID, Name: "Work"}, Count: 2}}, result.Occasions)
	})

	t.Run("should return not found", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _ := newTestOutfitService(t)

		outfitID := uuid.Must(uuid.NewV7())

		store.EXPECT().GetOutfit(mock.Anything, outfitID).Return(db.Outfit{}, pgx.ErrNoRows)

		_, err := svc.GetOutfit(ctx, outfitID)

		assert.ErrorIs(t, err, service.ErrOutfitNotFound)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _ := newTestOutfitService(t)

		outfitID := uuid.Must(uuid.NewV7())

		store.EXPECT().GetOutfit(mock.Anything, outfitID).Return(db.Outfit{}, errors.New("db error"))

		_, err := svc.GetOutfit(ctx, outfitID)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "get outfit")
	})
}

func TestOutfitService_DeleteOutfit(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	dbErr := errors.New("db error")

	tests := []struct {
		name     string
		deleted  int64
		queryErr error
		worn     *bool
		wantErr  error
	}{
		{name: "deletes the outfit", deleted: 1},
		{name: "a missing or another user's outfit is not found", deleted: 0, worn: new(false), wantErr: service.ErrOutfitNotFound},
		{name: "an outfit with worn days is kept", deleted: 0, worn: new(true), wantErr: service.ErrOutfitWorn},
		{name: "store failure is wrapped", queryErr: dbErr, wantErr: dbErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _ := newTestOutfitService(t)
			store.EXPECT().DeleteUnwornOutfit(mock.Anything, outfitID).Return(tt.deleted, tt.queryErr).Once()
			if tt.worn != nil {
				store.EXPECT().OutfitHasWornDays(mock.Anything, outfitID).Return(*tt.worn, nil).Once()
			}

			err := svc.DeleteOutfit(t.Context(), outfitID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestOutfitService_ListItemsForBuilder(t *testing.T) {
	t.Parallel()

	t.Run("should list items", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, itemLister, _, _ := newTestOutfitService(t)

		itemLister.EXPECT().ListItems(mock.Anything).Return([]service.Item{
			{ID: uuid.Must(uuid.NewV7()), Name: "Shirt", Category: "Tops"},
		}, nil)

		result, err := svc.ListItemsForBuilder(ctx)

		require.NoError(t, err)
		assert.Len(t, result, 1)
	})

	t.Run("should return error when itemLister fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, itemLister, _, _ := newTestOutfitService(t)

		itemLister.EXPECT().ListItems(mock.Anything).Return([]service.Item(nil), errors.New("db error"))

		_, err := svc.ListItemsForBuilder(ctx)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "list items for builder")
	})
}

func TestOutfitService_SuggestOutfit(t *testing.T) {
	t.Parallel()

	t.Run("should return suggestion from suggester", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, itemLister, suggester, _ := newTestOutfitService(t)

		itemID := uuid.Must(uuid.NewV7())
		itemLister.EXPECT().ListItems(mock.Anything).Return([]service.Item{
			{ID: itemID, Name: "Blue Shirt", Category: "Tops", Color: "Blue"},
		}, nil)

		want := ai.OutfitSuggestion{
			Items:     []ai.SuggestedItem{{ID: itemID.String(), Name: "Blue Shirt", Category: "Tops", Reason: "Great choice"}},
			Reasoning: "Classic look",
		}
		suggester.EXPECT().SuggestOutfit(mock.Anything, mock.MatchedBy(func(in ai.SuggestOutfitInput) bool {
			return slices.Equal(in.Tags, []string{"casual"}) && len(in.Items) == 1 && in.Items[0].ID == itemID.String() && in.Items[0].Color == "Blue" && in.Weather == ""
		})).Return(want, nil)

		got, err := svc.SuggestOutfit(ctx, service.SuggestOutfitRequest{Tags: []string{"casual"}})

		require.NoError(t, err)
		assert.Equal(t, want, got)
	})

	t.Run("flags outdoor layers for the suggester", func(t *testing.T) {
		t.Parallel()

		svc, _, itemLister, suggester, _ := newTestOutfitService(t)
		itemLister.EXPECT().ListItems(mock.Anything).Return([]service.Item{
			{ID: uuid.Must(uuid.NewV7()), Name: "Scarf", Category: "Accessories", AccessoryType: "Scarf"},
			{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"},
		}, nil)
		suggester.EXPECT().SuggestOutfit(mock.Anything, mock.MatchedBy(func(in ai.SuggestOutfitInput) bool {
			return len(in.Items) == 2 && in.Items[0].OutdoorLayer && !in.Items[1].OutdoorLayer
		})).Return(ai.OutfitSuggestion{}, nil)

		_, err := svc.SuggestOutfit(t.Context(), service.SuggestOutfitRequest{})
		require.NoError(t, err)
	})

	t.Run("should handle items with null color", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, itemLister, suggester, _ := newTestOutfitService(t)

		itemID := uuid.Must(uuid.NewV7())
		itemLister.EXPECT().ListItems(mock.Anything).Return([]service.Item{
			{ID: itemID, Name: "Shirt", Category: "Tops", Color: ""},
		}, nil)

		suggester.EXPECT().SuggestOutfit(mock.Anything, mock.MatchedBy(func(in ai.SuggestOutfitInput) bool {
			return slices.Equal(in.Tags, []string{"formal", "evening"}) && in.Items[0].Color == ""
		})).Return(ai.OutfitSuggestion{}, nil)

		_, err := svc.SuggestOutfit(ctx, service.SuggestOutfitRequest{Tags: []string{"formal", "evening"}})

		require.NoError(t, err)
	})

	t.Run("should return error when itemLister fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, itemLister, _, _ := newTestOutfitService(t)

		itemLister.EXPECT().ListItems(mock.Anything).Return([]service.Item(nil), errors.New("db error"))

		_, err := svc.SuggestOutfit(ctx, service.SuggestOutfitRequest{Tags: []string{"casual"}})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "list items for suggestion")
	})

	t.Run("should return error when suggester fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, itemLister, suggester, _ := newTestOutfitService(t)

		itemLister.EXPECT().ListItems(mock.Anything).Return([]service.Item{
			{ID: uuid.Must(uuid.NewV7()), Name: "Shirt", Category: "Tops"},
		}, nil)

		suggester.EXPECT().SuggestOutfit(mock.Anything, mock.Anything).Return(ai.OutfitSuggestion{}, errors.New("ai error"))

		_, err := svc.SuggestOutfit(ctx, service.SuggestOutfitRequest{Tags: []string{"casual"}})

		require.Error(t, err)
		assert.Equal(t, "ai error", err.Error())
	})

	t.Run("should return error with empty wardrobe", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, itemLister, suggester, _ := newTestOutfitService(t)

		itemLister.EXPECT().ListItems(mock.Anything).Return([]service.Item{}, nil)

		suggester.EXPECT().SuggestOutfit(mock.Anything, mock.MatchedBy(func(in ai.SuggestOutfitInput) bool {
			return len(in.Items) == 0
		})).Return(ai.OutfitSuggestion{Items: []ai.SuggestedItem{}}, nil)

		got, err := svc.SuggestOutfit(ctx, service.SuggestOutfitRequest{Tags: []string{"casual"}})

		require.NoError(t, err)
		assert.Empty(t, got.Items)
	})
}

func TestUnitSuggestOutfitKeep(t *testing.T) {
	t.Parallel()

	a := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt", Category: "Tops", ImageURL: "/a.jpg"}
	b := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Chinos", Category: "Bottoms"}
	c := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Loafers", Category: "Shoes"}
	unknown := uuid.Must(uuid.NewV7())

	suggested := func(it service.Item, reason string) ai.SuggestedItem {
		return ai.SuggestedItem{ID: it.ID.String(), Name: it.Name, Category: it.Category, ImageURL: it.ImageURL, Reason: reason}
	}

	tests := []struct {
		name      string
		keepIDs   []uuid.UUID
		lookupIDs []uuid.UUID
		category  string
		found     []service.Item
		aiItems   []ai.SuggestedItem
		checkIn   func(in ai.SuggestOutfitInput) bool
		wantItems []ai.SuggestedItem
	}{
		{
			name:      "kept items are prepended and deduped",
			keepIDs:   []uuid.UUID{a.ID, b.ID},
			found:     []service.Item{a, b},
			aiItems:   []ai.SuggestedItem{suggested(b, "again"), suggested(c, "Polishes it off")},
			wantItems: []ai.SuggestedItem{suggested(a, ""), suggested(b, ""), suggested(c, "Polishes it off")},
		},
		{
			name:      "nothing new",
			keepIDs:   []uuid.UUID{a.ID, b.ID, c.ID},
			found:     []service.Item{a, b, c},
			wantItems: []ai.SuggestedItem{suggested(a, ""), suggested(b, ""), suggested(c, "")},
		},
		{
			name:    "unknown kept id dropped",
			keepIDs: []uuid.UUID{a.ID, unknown},
			found:   []service.Item{a},
			checkIn: func(in ai.SuggestOutfitInput) bool {
				return len(in.Keep) == 1 && in.Keep[0].ID == a.ID.String()
			},
			wantItems: []ai.SuggestedItem{suggested(a, "")},
		},
		{
			name:      "repeated kept ids are looked up once",
			keepIDs:   []uuid.UUID{a.ID, a.ID, b.ID},
			lookupIDs: []uuid.UUID{a.ID, b.ID},
			found:     []service.Item{a, b},
			wantItems: []ai.SuggestedItem{suggested(a, ""), suggested(b, "")},
		},
		{
			name:      "suggest one keeps a single item from the asked row",
			keepIDs:   []uuid.UUID{a.ID},
			category:  "Shoes",
			found:     []service.Item{a},
			aiItems:   []ai.SuggestedItem{suggested(b, "Wrong row"), suggested(c, "Right row"), {ID: "x", Name: "Boots", Category: "Shoes", Reason: "Second pair"}},
			wantItems: []ai.SuggestedItem{suggested(a, ""), suggested(c, "Right row")},
		},
		{
			name:     "kept items excluded from wardrobe list",
			keepIDs:  []uuid.UUID{a.ID, b.ID},
			category: "Shoes",
			found:    []service.Item{a, b},
			checkIn: func(in ai.SuggestOutfitInput) bool {
				return len(in.Items) == 1 && in.Items[0].ID == c.ID.String() && in.Category == "Shoes"
			},
			aiItems:   []ai.SuggestedItem{suggested(c, "Finishes it")},
			wantItems: []ai.SuggestedItem{suggested(a, ""), suggested(b, ""), suggested(c, "Finishes it")},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, _, itemLister, suggester, _ := newTestOutfitService(t)
			itemLister.EXPECT().ListItems(mock.Anything).Return([]service.Item{a, b, c}, nil)
			lookup := tt.lookupIDs
			if lookup == nil {
				lookup = tt.keepIDs
			}
			itemLister.EXPECT().ListItemsByID(mock.Anything, lookup).Return(tt.found, nil)
			suggester.EXPECT().SuggestOutfit(mock.Anything, mock.MatchedBy(func(in ai.SuggestOutfitInput) bool {
				return tt.checkIn == nil || tt.checkIn(in)
			})).Return(ai.OutfitSuggestion{Name: "Fit", Items: tt.aiItems}, nil)

			got, err := svc.SuggestOutfit(t.Context(), service.SuggestOutfitRequest{KeepItemIDs: tt.keepIDs, Category: tt.category})

			require.NoError(t, err)
			assert.Equal(t, "Fit", got.Name)
			assert.Equal(t, tt.wantItems, got.Items)
		})
	}
}

func TestUnitSuggestOutfitTripContext(t *testing.T) {
	tee := service.Item{ID: uuid.UUID{1}, Name: "Tee", Category: "Tops"}
	jeans := service.Item{ID: uuid.UUID{2}, Name: "Jeans", Category: "Bottoms"}
	boots := service.Item{ID: uuid.UUID{3}, Name: "Boots", Category: "Shoes"}
	for _, tc := range []struct {
		name    string
		only    []uuid.UUID
		wantIDs []string
	}{
		{name: "whole wardrobe", wantIDs: []string{tee.ID.String(), jeans.ID.String(), boots.ID.String()}},
		{name: "bag only", only: []uuid.UUID{tee.ID, boots.ID}, wantIDs: []string{tee.ID.String(), boots.ID.String()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, items, suggester, _ := newTestOutfitService(t)
			items.EXPECT().ListItems(mock.Anything).Return([]service.Item{tee, jeans, boots}, nil).Once()
			suggester.EXPECT().SuggestOutfit(mock.Anything, mock.MatchedBy(func(in ai.SuggestOutfitInput) bool {
				ids := make([]string, len(in.Items))
				for i, item := range in.Items {
					ids[i] = item.ID
				}
				return assert.ObjectsAreEqual(tc.wantIDs, ids) && in.Weather == "Lisbon: rain" && in.Context == "Trip to Lisbon"
			})).Return(ai.OutfitSuggestion{Items: []ai.SuggestedItem{{ID: tee.ID.String(), Category: "Tops"}}}, nil).Once()

			got, err := svc.SuggestOutfit(t.Context(), service.SuggestOutfitRequest{Context: "Trip to Lisbon", Weather: "Lisbon: rain", OnlyItemIDs: tc.only})

			require.NoError(t, err)
			require.Len(t, got.Items, 1)
		})
	}
}

func TestUnitSuggestOutfitOutdoorRows(t *testing.T) {
	yes := true
	coat := service.Item{ID: uuid.UUID{1}, Name: "Coat", Category: "Outerwear", OutdoorLayer: &yes}
	scarf := service.Item{ID: uuid.UUID{2}, Name: "Scarf", Category: "Accessories", AccessoryType: "Scarf"}
	watch := service.Item{ID: uuid.UUID{3}, Name: "Watch", Category: "Accessories", AccessoryType: "Watch"}
	wardrobe := []service.Item{coat, scarf, watch}
	suggested := []ai.SuggestedItem{{ID: coat.ID.String(), Category: coat.Category}, {ID: scarf.ID.String(), Category: scarf.Category}, {ID: watch.ID.String(), Category: watch.Category}}

	for _, tc := range []struct {
		row  string
		want uuid.UUID
	}{
		{row: "__outdoor", want: coat.ID},
		{row: "__outdoor_accessories", want: scarf.ID},
		{row: "Accessories", want: watch.ID},
	} {
		t.Run(tc.row, func(t *testing.T) {
			svc, _, items, suggester, _ := newTestOutfitService(t)
			items.EXPECT().ListItems(mock.Anything).Return(wardrobe, nil).Once()
			suggester.EXPECT().SuggestOutfit(mock.Anything, mock.MatchedBy(func(in ai.SuggestOutfitInput) bool {
				return in.Category == tc.row && len(in.Items) == 1 && in.Items[0].ID == tc.want.String()
			})).Return(ai.OutfitSuggestion{Items: suggested}, nil).Once()

			got, err := svc.SuggestOutfit(t.Context(), service.SuggestOutfitRequest{Category: tc.row})

			require.NoError(t, err)
			require.Len(t, got.Items, 1)
			assert.Equal(t, tc.want.String(), got.Items[0].ID)
		})
	}
}

func TestOutfitService_SuggestOutfitWeather(t *testing.T) {
	t.Parallel()

	london := &service.Location{Name: "London"}
	rain := &service.Weather{Code: 61, TempMin: 7, TempMax: 10, PrecipChance: 45}

	tests := []struct {
		name        string
		report      service.WeatherReport
		err         error
		req         service.SuggestOutfitRequest
		wantWeather string
		wantSeason  string
	}{
		{name: "adds today's weather", report: service.WeatherReport{Location: london, Weather: rain}, wantWeather: "London: Rain, 7–10°C, 45% chance of rain", wantSeason: service.CurrentSeason(time.Now().UTC(), 0)},
		{name: "no location", report: service.WeatherReport{}},
		{name: "forecast unavailable", report: service.WeatherReport{Location: london}, wantSeason: service.CurrentSeason(time.Now().UTC(), 0)},
		{name: "weather lookup error still suggests", err: assert.AnError},
		{
			name: "a planned day's forecast and season win", report: service.WeatherReport{Location: london, Weather: rain},
			req:         service.SuggestOutfitRequest{Weather: "London on Sat 4 Jul: Clear, 20–28°C, 0% chance of rain", Season: service.SeasonSummer},
			wantWeather: "London on Sat 4 Jul: Clear, 20–28°C, 0% chance of rain", wantSeason: service.SeasonSummer,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, _, itemLister, suggester, _ := newTestOutfitService(t)
			weather := mocks.NewMockTodayWeather(t)
			svc.WithWeather(weather)

			itemLister.EXPECT().ListItems(mock.Anything).Return([]service.Item{}, nil)
			weather.EXPECT().Today(mock.Anything).Return(tt.report, tt.err)
			suggester.EXPECT().SuggestOutfit(mock.Anything, mock.MatchedBy(func(in ai.SuggestOutfitInput) bool {
				return in.Weather == tt.wantWeather && in.CurrentSeason == tt.wantSeason
			})).Return(ai.OutfitSuggestion{}, nil)

			req := tt.req
			req.Tags = []string{"casual"}
			_, err := svc.SuggestOutfit(t.Context(), req)
			require.NoError(t, err)
		})
	}
}

func TestOutfitService_RateOutfit(t *testing.T) {
	t.Parallel()

	t.Run("should return rating from rater", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, itemLister, _, rater := newTestOutfitService(t)

		itemID := uuid.Must(uuid.NewV7())
		itemLister.EXPECT().ListItemsByID(mock.Anything, []uuid.UUID{itemID}).Return([]service.Item{
			{ID: itemID, Name: "Blue Shirt", Category: "Tops", Color: "Blue"},
		}, nil)

		want := ai.OutfitRating{
			Score:        8,
			Feedback:     "Great color coordination",
			Strengths:    []string{"Nice palette"},
			Improvements: []string{"Add a belt"},
		}
		rater.EXPECT().RateOutfit(mock.Anything, mock.MatchedBy(func(in ai.RateOutfitInput) bool {
			return len(in.Items) == 1 && in.Items[0].ID == itemID.String() && len(in.Photos) == 0
		})).Return(want, nil)

		got, err := svc.RateOutfit(ctx, []uuid.UUID{itemID})

		require.NoError(t, err)
		assert.Equal(t, want, got)
	})

	t.Run("should filter to only selected items", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, itemLister, _, rater := newTestOutfitService(t)

		item1 := uuid.Must(uuid.NewV7())
		itemLister.EXPECT().ListItemsByID(mock.Anything, []uuid.UUID{item1}).Return([]service.Item{
			{ID: item1, Name: "Shirt", Category: "Tops", Color: "Blue"},
		}, nil)

		rater.EXPECT().RateOutfit(mock.Anything, mock.MatchedBy(func(in ai.RateOutfitInput) bool {
			return len(in.Items) == 1 && in.Items[0].Name == "Shirt"
		})).Return(ai.OutfitRating{Score: 5}, nil)

		got, err := svc.RateOutfit(ctx, []uuid.UUID{item1})

		require.NoError(t, err)
		assert.Equal(t, 5, got.Score)
	})

	t.Run("should return error when no items selected", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, itemLister, _, _ := newTestOutfitService(t)

		itemID := uuid.Must(uuid.NewV7())
		itemLister.EXPECT().ListItemsByID(mock.Anything, []uuid.UUID{itemID}).Return([]service.Item{}, nil)

		_, err := svc.RateOutfit(ctx, []uuid.UUID{itemID})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "no items selected")
	})

	t.Run("should return error when itemLister fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, itemLister, _, _ := newTestOutfitService(t)

		itemID := uuid.Must(uuid.NewV7())
		itemLister.EXPECT().ListItemsByID(mock.Anything, []uuid.UUID{itemID}).Return([]service.Item(nil), errors.New("db error"))

		_, err := svc.RateOutfit(ctx, []uuid.UUID{itemID})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "list items for rating")
	})

	t.Run("should return error when rater fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, itemLister, _, rater := newTestOutfitService(t)

		itemID := uuid.Must(uuid.NewV7())
		itemLister.EXPECT().ListItemsByID(mock.Anything, []uuid.UUID{itemID}).Return([]service.Item{
			{ID: itemID, Name: "Shirt", Category: "Tops"},
		}, nil)

		rater.EXPECT().RateOutfit(mock.Anything, mock.Anything).Return(ai.OutfitRating{}, errors.New("ai error"))

		_, err := svc.RateOutfit(ctx, []uuid.UUID{itemID})

		require.Error(t, err)
		assert.Equal(t, "ai error", err.Error())
	})
}

func TestUnitOutfitService_FilterOutfits(t *testing.T) {
	t.Parallel()

	day := func(month time.Month, d int) pgtype.Date {
		return pgtype.Date{Time: time.Date(2026, month, d, 0, 0, 0, 0, time.UTC), Valid: true}
	}
	ts := func(month time.Month, d int) pgtype.Timestamptz {
		return pgtype.Timestamptz{Time: time.Date(2026, month, d, 0, 0, 0, 0, time.UTC), Valid: true}
	}
	row := func(name string, seasons []string, created time.Month, d int) db.Outfit {
		return db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: name, Seasons: seasons, CreatedAt: ts(created, d)}
	}

	setupRows := func(store *mocks.MockOutfitQueries, rows []db.Outfit, stats []db.ListOutfitWearStatsRow) {
		ids := make([]uuid.UUID, len(rows))
		for i, r := range rows {
			ids[i] = r.ID
		}
		store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return(rows, nil)
		store.EXPECT().ListOutfitTags(mock.Anything, ids).Return(nil, nil).Maybe()
		store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, ids).Return(nil, nil).Maybe()
		store.EXPECT().LatestOutfitPhotos(mock.Anything, ids).Return(nil, nil).Maybe()
		store.EXPECT().ListOutfitWearStats(mock.Anything).Return(stats, nil).Once()
	}

	t.Run("loads wear stats onto each outfit", func(t *testing.T) {
		t.Parallel()

		svc, store, _, _, _ := newTestOutfitService(t)
		a := row("A", nil, time.January, 1)
		b := row("B", nil, time.January, 2)
		setupRows(store, []db.Outfit{a, b}, []db.ListOutfitWearStatsRow{{OutfitID: a.ID, WornCount: 3, LastWorn: day(time.December, 1)}})

		got, err := svc.FilterOutfits(t.Context(), service.OutfitFilter{})
		require.NoError(t, err)
		require.Len(t, got, 2)
		byName := map[string]service.Outfit{}
		for _, o := range got {
			byName[o.Name] = o
		}
		assert.Equal(t, 3, byName["A"].WornCount)
		assert.Equal(t, day(time.December, 1).Time, byName["A"].LastWorn)
		assert.Zero(t, byName["B"].WornCount)
		assert.True(t, byName["B"].LastWorn.IsZero())
	})

	t.Run("AI ratings are loaded only when asked for", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name      string
			ratings   bool
			wantScore *int
		}{
			{name: "skipped by default", ratings: false},
			{name: "attached when requested", ratings: true, wantScore: new(7)},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				store := mocks.NewMockOutfitQueries(t)
				jobs := mocks.NewMockOutfitJobStore(t)
				svc := service.NewOutfitService(slog.New(slog.DiscardHandler), store, nil, nil, nil, jobs, nil)
				a := row("A", nil, time.January, 1)
				setupRows(store, []db.Outfit{a}, nil)
				if tt.ratings {
					jobs.EXPECT().ListCompletedRatingsForOutfits(mock.Anything, mock.Anything, []uuid.UUID{a.ID}).
						Return([]service.JobSnapshot{{ResourceID: a.ID, Result: []byte(`{"score":7,"feedback":"Sharp"}`)}}, nil)
				}

				got, err := svc.FilterOutfits(t.Context(), service.OutfitFilter{Ratings: tt.ratings})

				require.NoError(t, err)
				require.Len(t, got, 1)
				assert.Equal(t, tt.wantScore, got[0].AIRatingScore)
			})
		}
	})

	t.Run("season-now keeps untagged and in-season outfits", func(t *testing.T) {
		t.Parallel()

		svc, store, _, _, _ := newTestOutfitService(t)
		untagged := row("Untagged", []string{}, time.January, 1)
		winter := row("Winter", []string{"winter"}, time.January, 2)
		summer := row("Summer", []string{"summer"}, time.January, 3)
		setupRows(store, []db.Outfit{untagged, winter, summer}, nil)

		got, err := svc.FilterOutfits(t.Context(), service.OutfitFilter{SeasonNow: "winter"})
		require.NoError(t, err)
		names := make([]string, len(got))
		for i, o := range got {
			names[i] = o.Name
		}
		assert.ElementsMatch(t, []string{"Untagged", "Winter"}, names)
	})

	tests := []struct {
		name string
		sort service.OutfitSort
		want []string
	}{
		{
			name: "longest: never worn first then oldest last worn",
			sort: service.SortLongestWorn,
			want: []string{"Never", "Older", "Recent"},
		},
		{
			name: "most worn: highest count first",
			sort: service.SortMostWorn,
			want: []string{"Recent", "Older", "Never"},
		},
		{
			name: "newest: most recent creation first",
			sort: service.SortNewest,
			want: []string{"Recent", "Older", "Never"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _ := newTestOutfitService(t)
			never := row("Never", nil, time.January, 1)
			older := row("Older", nil, time.January, 2)
			recent := row("Recent", nil, time.January, 3)
			setupRows(store, []db.Outfit{older, recent, never}, []db.ListOutfitWearStatsRow{
				{OutfitID: older.ID, WornCount: 1, LastWorn: day(time.November, 1)},
				{OutfitID: recent.ID, WornCount: 5, LastWorn: day(time.December, 1)},
			})

			got, err := svc.FilterOutfits(t.Context(), service.OutfitFilter{Sort: tt.sort})
			require.NoError(t, err)
			names := make([]string, len(got))
			for i, o := range got {
				names[i] = o.Name
			}
			assert.Equal(t, tt.want, names)
		})
	}
}

func TestUnitOutfitService_HasOutfits(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		has     bool
		err     error
		want    bool
		wantErr string
	}{
		{name: "user has outfits", has: true, want: true},
		{name: "user has no outfits", has: false, want: false},
		{name: "store error", err: assert.AnError, wantErr: "failed to check for outfits"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _ := newTestOutfitService(t)
			store.EXPECT().HasOutfits(mock.Anything).Return(tt.has, tt.err)

			got, err := svc.HasOutfits(t.Context())

			if tt.wantErr != "" {
				require.ErrorIs(t, err, tt.err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitOutfitService_ListNotWornLately(t *testing.T) {
	t.Parallel()

	day := func(month time.Month, d int) pgtype.Date {
		return pgtype.Date{Time: time.Date(2026, month, d, 0, 0, 0, 0, time.UTC), Valid: true}
	}
	cutoff := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)

	untagged := db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Untagged", Seasons: []string{}}
	winterOld := db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Winter Old", Seasons: []string{"winter"}}
	winterMid := db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Winter Mid", Seasons: []string{"winter"}}
	winterRecent := db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Winter Recent", Seasons: []string{"winter"}}
	summerOld := db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Summer Old", Seasons: []string{"summer"}}
	draft := db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Draft", Seasons: []string{}, IsDraft: true}

	stats := []db.ListOutfitWearStatsRow{
		{OutfitID: winterOld.ID, WornCount: 2, LastWorn: day(time.November, 6)},
		{OutfitID: winterMid.ID, WornCount: 1, LastWorn: day(time.November, 11)},
		{OutfitID: winterRecent.ID, WornCount: 5, LastWorn: day(time.December, 6)},
		{OutfitID: summerOld.ID, WornCount: 3, LastWorn: day(time.November, 1)},
	}

	tests := []struct {
		name   string
		rows   []db.Outfit
		season string
		limit  int
		want   []string
	}{
		{
			name:   "keeps untagged outfits and drops out-of-season ones",
			rows:   []db.Outfit{untagged, summerOld},
			season: "winter",
			limit:  10,
			want:   []string{"Untagged"},
		},
		{
			name:   "drops outfits worn inside the cutoff",
			rows:   []db.Outfit{winterOld, winterRecent},
			season: "winter",
			limit:  10,
			want:   []string{"Winter Old"},
		},
		{
			name:   "orders never worn first then oldest last worn",
			rows:   []db.Outfit{winterMid, winterOld, untagged, summerOld},
			season: "",
			limit:  10,
			want:   []string{"Untagged", "Summer Old", "Winter Old", "Winter Mid"},
		},
		{
			name:   "truncates to the limit",
			rows:   []db.Outfit{winterMid, winterOld, untagged, summerOld},
			season: "",
			limit:  2,
			want:   []string{"Untagged", "Summer Old"},
		},
		{
			name:   "drops drafts",
			rows:   []db.Outfit{untagged, draft},
			season: "",
			limit:  10,
			want:   []string{"Untagged"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _ := newTestOutfitService(t)
			ids := make([]uuid.UUID, len(tt.rows))
			for i, row := range tt.rows {
				ids[i] = row.ID
			}
			store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return(tt.rows, nil)
			store.EXPECT().ListOutfitTags(mock.Anything, ids).Return(nil, nil).Maybe()
			store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, ids).Return(nil, nil).Maybe()
			store.EXPECT().LatestOutfitPhotos(mock.Anything, ids).Return(nil, nil).Maybe()
			store.EXPECT().ListOutfitWearStats(mock.Anything).Return(stats, nil).Once()

			got, err := svc.ListNotWornLately(t.Context(), service.NotWornLatelyInput{Cutoff: cutoff, Season: tt.season, Limit: tt.limit})
			require.NoError(t, err)
			names := make([]string, len(got))
			for i, outfit := range got {
				names[i] = outfit.Name
			}
			assert.Equal(t, tt.want, names)
		})
	}

	t.Run("carries wear stats onto the outfits", func(t *testing.T) {
		t.Parallel()

		svc, store, _, _, _ := newTestOutfitService(t)
		store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return([]db.Outfit{winterOld, untagged}, nil)
		store.EXPECT().ListOutfitTags(mock.Anything, []uuid.UUID{winterOld.ID, untagged.ID}).Return(nil, nil)
		store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, []uuid.UUID{winterOld.ID, untagged.ID}).Return([]db.ListOutfitItemsByOutfitRow{
			{OutfitID: winterOld.ID, Item: db.Item{ID: uuid.Must(uuid.NewV7()), Name: "Coat"}},
		}, nil)
		store.EXPECT().LatestOutfitPhotos(mock.Anything, []uuid.UUID{winterOld.ID, untagged.ID}).Return(nil, nil)
		store.EXPECT().ListOutfitWearStats(mock.Anything).Return(stats, nil).Once()

		got, err := svc.ListNotWornLately(t.Context(), service.NotWornLatelyInput{Cutoff: cutoff, Season: "", Limit: 10})
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.True(t, got[0].LastWorn.IsZero())
		assert.Equal(t, 0, got[0].WornCount)
		assert.Equal(t, 2, got[1].WornCount)
		assert.Equal(t, day(time.November, 6).Time, got[1].LastWorn)
		assert.Len(t, got[1].Items, 1)
	})

	t.Run("returns an error when wear stats fail", func(t *testing.T) {
		t.Parallel()

		svc, store, _, _, _ := newTestOutfitService(t)
		store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return([]db.Outfit{}, nil)
		store.EXPECT().ListOutfitWearStats(mock.Anything).Return(nil, assert.AnError).Once()

		_, err := svc.ListNotWornLately(t.Context(), service.NotWornLatelyInput{Cutoff: cutoff, Season: "winter", Limit: 3})
		require.ErrorIs(t, err, assert.AnError)
		assert.Contains(t, err.Error(), "failed to list outfits not worn lately")
	})

	t.Run("returns an error when outfits fail", func(t *testing.T) {
		t.Parallel()

		svc, store, _, _, _ := newTestOutfitService(t)
		store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return(nil, assert.AnError)

		_, err := svc.ListNotWornLately(t.Context(), service.NotWornLatelyInput{Cutoff: cutoff, Season: "winter", Limit: 3})
		require.ErrorIs(t, err, assert.AnError)
		assert.Contains(t, err.Error(), "failed to list outfits not worn lately")
	})
}

func TestUnitFlatLayLayer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		item service.Item
		want int
	}{
		{name: "hat sits on top", item: service.Item{Category: "Accessories", AccessoryType: "Hat"}, want: 0},
		{name: "outerwear below hat", item: service.Item{Category: "Outerwear"}, want: 1},
		{name: "top layers below outerwear", item: service.Item{Category: "Tops"}, want: 2},
		{name: "dress layers like a top", item: service.Item{Category: "Dresses"}, want: 2},
		{name: "bottoms below top", item: service.Item{Category: "Bottoms"}, want: 3},
		{name: "socks above shoes", item: service.Item{Category: "Accessories", AccessoryType: "Socks"}, want: 4},
		{name: "shoes at the base", item: service.Item{Category: "Shoes"}, want: 5},
		{name: "bag floats free", item: service.Item{Category: "Accessories", AccessoryType: "Bag"}, want: 6},
		{name: "unknown category defaults to free", item: service.Item{Category: "Other"}, want: 6},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, service.FlatLayLayer(tt.item))
		})
	}
}
