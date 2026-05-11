package service_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"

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

func newTestOutfitService(t *testing.T) (*service.OutfitService, *mocks.MockOutfitStore, *mocks.MockItemLister, *mocks.MockOutfitSuggester) {
	t.Helper()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
	store := mocks.NewMockOutfitStore(t)
	itemLister := mocks.NewMockItemLister(t)
	suggester := mocks.NewMockOutfitSuggester(t)

	return service.NewOutfitService(logger, store, itemLister, suggester), store, itemLister, suggester
}

func TestOutfitService_CreateOutfit(t *testing.T) {
	t.Parallel()

	t.Run("should create outfit successfully", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _ := newTestOutfitService(t)

		outfitID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("CreateOutfit", mock.Anything, mock.MatchedBy(func(p db.CreateOutfitParams) bool {
			return p.Name == "Weekend Casual"
		})).Return(db.Outfit{
			ID:   outfitID,
			Name: "Weekend Casual",
		}, nil)

		store.On("AddItemToOutfit", mock.Anything, mock.MatchedBy(func(p db.AddItemToOutfitParams) bool {
			return p.OutfitID == outfitID && p.ItemID == itemID
		})).Return(nil)

		store.On("GetOutfitItems", mock.Anything, outfitID).Return([]db.Item{
			{ID: itemID, Name: "Blue Shirt", Category: "Tops"},
		}, nil)

		result, err := svc.CreateOutfit(ctx, uuid.Must(uuid.NewV7()), service.CreateOutfitInput{
			Name:    "Weekend Casual",
			ItemIDs: []uuid.UUID{itemID},
		})

		require.NoError(t, err)
		assert.Equal(t, "Weekend Casual", result.Name)
		assert.Len(t, result.Items, 1)
	})

	t.Run("should return error when name is empty", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, _, _, _ := newTestOutfitService(t)


		_, err := svc.CreateOutfit(ctx, uuid.Must(uuid.NewV7()), service.CreateOutfitInput{
			Name:    "",
			ItemIDs: []uuid.UUID{uuid.Must(uuid.NewV7())},
		})

		assert.ErrorIs(t, err, service.ErrInvalidOutfit)
	})

	t.Run("should return error when no items", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, _, _, _ := newTestOutfitService(t)


		_, err := svc.CreateOutfit(ctx, uuid.Must(uuid.NewV7()), service.CreateOutfitInput{
			Name:    "Empty Outfit",
			ItemIDs: []uuid.UUID{},
		})

		assert.ErrorIs(t, err, service.ErrInvalidOutfit)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _ := newTestOutfitService(t)


		store.On("CreateOutfit", mock.Anything, mock.AnythingOfType("db.CreateOutfitParams")).
			Return(db.Outfit{}, errors.New("db error"))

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

		ctx := context.Background()
		svc, store, _, _ := newTestOutfitService(t)

		outfitID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("ListOutfits", mock.Anything).Return([]db.Outfit{
			{ID: outfitID, Name: "Casual Friday"},
		}, nil)

		store.On("GetOutfitItems", mock.Anything, outfitID).Return([]db.Item{
			{ID: itemID, Name: "Jeans", Category: "Bottoms"},
		}, nil)

		result, err := svc.ListOutfits(ctx)

		require.NoError(t, err)
		assert.Len(t, result, 1)
		assert.Equal(t, "Casual Friday", result[0].Name)
		assert.Len(t, result[0].Items, 1)
	})

	t.Run("should return empty list", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _ := newTestOutfitService(t)


		store.On("ListOutfits", mock.Anything).Return([]db.Outfit{}, nil)

		result, err := svc.ListOutfits(ctx)

		require.NoError(t, err)
		assert.Empty(t, result)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _ := newTestOutfitService(t)


		store.On("ListOutfits", mock.Anything).Return([]db.Outfit(nil), errors.New("db error"))

		_, err := svc.ListOutfits(ctx)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "list outfits")
	})
}

func TestOutfitService_GetOutfit(t *testing.T) {
	t.Parallel()

	t.Run("should get outfit with items", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _ := newTestOutfitService(t)

		outfitID := uuid.Must(uuid.NewV7())

		store.On("GetOutfit", mock.Anything, outfitID).Return(db.Outfit{
			ID:   outfitID,
			Name: "Date Night",
		}, nil)

		store.On("GetOutfitItems", mock.Anything, outfitID).Return([]db.Item{
			{ID: uuid.Must(uuid.NewV7()), Name: "Blazer", Category: "Outerwear"},
		}, nil)

		result, err := svc.GetOutfit(ctx, outfitID)

		require.NoError(t, err)
		assert.Equal(t, "Date Night", result.Name)
		assert.Len(t, result.Items, 1)
	})

	t.Run("should return not found", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _ := newTestOutfitService(t)

		outfitID := uuid.Must(uuid.NewV7())

		store.On("GetOutfit", mock.Anything, outfitID).Return(db.Outfit{}, pgx.ErrNoRows)

		_, err := svc.GetOutfit(ctx, outfitID)

		assert.ErrorIs(t, err, service.ErrOutfitNotFound)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _ := newTestOutfitService(t)

		outfitID := uuid.Must(uuid.NewV7())

		store.On("GetOutfit", mock.Anything, outfitID).Return(db.Outfit{}, errors.New("db error"))

		_, err := svc.GetOutfit(ctx, outfitID)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "get outfit")
	})
}

func TestOutfitService_DeleteOutfit(t *testing.T) {
	t.Parallel()

	t.Run("should delete outfit successfully", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _ := newTestOutfitService(t)

		outfitID := uuid.Must(uuid.NewV7())

		store.On("DeleteOutfit", mock.Anything, outfitID).Return(nil)

		err := svc.DeleteOutfit(ctx, outfitID)

		require.NoError(t, err)
	})

	t.Run("should return not found", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _ := newTestOutfitService(t)

		outfitID := uuid.Must(uuid.NewV7())

		store.On("DeleteOutfit", mock.Anything, outfitID).Return(pgx.ErrNoRows)

		err := svc.DeleteOutfit(ctx, outfitID)

		assert.ErrorIs(t, err, service.ErrOutfitNotFound)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _ := newTestOutfitService(t)

		outfitID := uuid.Must(uuid.NewV7())

		store.On("DeleteOutfit", mock.Anything, outfitID).Return(errors.New("db error"))

		err := svc.DeleteOutfit(ctx, outfitID)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "delete outfit")
	})
}

func TestOutfitService_ListItemsForBuilder(t *testing.T) {
	t.Parallel()

	t.Run("should list items", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, _, itemLister, _ := newTestOutfitService(t)


		itemLister.On("ListItems", mock.Anything).Return([]db.Item{
			{ID: uuid.Must(uuid.NewV7()), Name: "Shirt", Category: "Tops"},
		}, nil)

		result, err := svc.ListItemsForBuilder(ctx)

		require.NoError(t, err)
		assert.Len(t, result, 1)
	})

	t.Run("should return error when itemLister fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, _, itemLister, _ := newTestOutfitService(t)


		itemLister.On("ListItems", mock.Anything).Return([]db.Item(nil), errors.New("db error"))

		_, err := svc.ListItemsForBuilder(ctx)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "list items for builder")
	})
}

func TestOutfitService_SuggestOutfit(t *testing.T) {
	t.Parallel()

	t.Run("should return suggestion from suggester", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, _, itemLister, suggester := newTestOutfitService(t)

		itemID := uuid.Must(uuid.NewV7())
		itemLister.On("ListItems", mock.Anything).Return([]db.Item{
			{ID: itemID, Name: "Blue Shirt", Category: "Tops", Color: pgtype.Text{String: "Blue", Valid: true}},
		}, nil)

		want := ai.OutfitSuggestion{
			Items:     []ai.SuggestedItem{{ID: itemID.String(), Name: "Blue Shirt", Category: "Tops", Reason: "Great choice"}},
			Reasoning: "Classic look",
		}
		suggester.On("SuggestOutfit", mock.Anything, "Casual", mock.MatchedBy(func(summaries []ai.ItemSummary) bool {
			return len(summaries) == 1 && summaries[0].ID == itemID.String() && summaries[0].Color == "Blue"
		})).Return(want, nil)

		got, err := svc.SuggestOutfit(ctx, "Casual")

		require.NoError(t, err)
		assert.Equal(t, want, got)
	})

	t.Run("should handle items with null color", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, _, itemLister, suggester := newTestOutfitService(t)

		itemID := uuid.Must(uuid.NewV7())
		itemLister.On("ListItems", mock.Anything).Return([]db.Item{
			{ID: itemID, Name: "Shirt", Category: "Tops", Color: pgtype.Text{Valid: false}},
		}, nil)

		suggester.On("SuggestOutfit", mock.Anything, "Formal", mock.MatchedBy(func(summaries []ai.ItemSummary) bool {
			return summaries[0].Color == ""
		})).Return(ai.OutfitSuggestion{}, nil)

		_, err := svc.SuggestOutfit(ctx, "Formal")

		require.NoError(t, err)
	})

	t.Run("should return error when itemLister fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, _, itemLister, _ := newTestOutfitService(t)

		itemLister.On("ListItems", mock.Anything).Return([]db.Item(nil), errors.New("db error"))

		_, err := svc.SuggestOutfit(ctx, "Casual")

		require.Error(t, err)
		assert.Contains(t, err.Error(), "list items for suggestion")
	})

	t.Run("should return error when suggester fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, _, itemLister, suggester := newTestOutfitService(t)

		itemLister.On("ListItems", mock.Anything).Return([]db.Item{
			{ID: uuid.Must(uuid.NewV7()), Name: "Shirt", Category: "Tops"},
		}, nil)

		suggester.On("SuggestOutfit", mock.Anything, "Casual", mock.Anything).Return(ai.OutfitSuggestion{}, errors.New("ai error"))

		_, err := svc.SuggestOutfit(ctx, "Casual")

		require.Error(t, err)
		assert.Equal(t, "ai error", err.Error())
	})

	t.Run("should return error with empty wardrobe", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, _, itemLister, suggester := newTestOutfitService(t)

		itemLister.On("ListItems", mock.Anything).Return([]db.Item{}, nil)

		suggester.On("SuggestOutfit", mock.Anything, "Casual", mock.MatchedBy(func(summaries []ai.ItemSummary) bool {
			return len(summaries) == 0
		})).Return(ai.OutfitSuggestion{Items: []ai.SuggestedItem{}}, nil)

		got, err := svc.SuggestOutfit(ctx, "Casual")

		require.NoError(t, err)
		assert.Empty(t, got.Items)
	})
}
