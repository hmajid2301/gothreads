package service_test

import (
	"context"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func newTestItemService(t *testing.T) (*service.ItemService, *mocks.MockItemStore) {
	t.Helper()
	store := mocks.NewMockItemStore(t)
	photos := mocks.NewMockPhotoUploader(t)
	rembg := mocks.NewMockBgRemover(t)
	analyzer := mocks.NewMockImageDescriber(t)
	return service.NewItemService(store, photos, rembg, analyzer), store
}

func TestItemService_CreateItem(t *testing.T) {
	t.Parallel()

	t.Run("should create item successfully", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())
		name := "Blue T-Shirt"

		store.On("CreateItem", mock.Anything, mock.MatchedBy(func(p db.CreateItemParams) bool {
			return p.Name == name && p.Category == "Tops"
		})).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     name,
			Category: "Tops",
		}, nil)

		result, err := svc.CreateItem(ctx, userID, service.CreateItemInput{
			Name:     name,
			Category: "Tops",
		})

		require.NoError(t, err)
		assert.Equal(t, name, result.Name)
		assert.Equal(t, "Tops", result.Category)
	})
}

func TestItemService_GetItem(t *testing.T) {
	t.Parallel()

	t.Run("should get item successfully", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("GetItem", mock.Anything, mock.Anything, mock.Anything).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Test",
			Category: "Tops",
		}, nil)

		result, err := svc.GetItem(ctx, itemID, userID)

		require.NoError(t, err)
		assert.Equal(t, itemID, result.ID)
	})
}

func TestItemService_ListItems(t *testing.T) {
	t.Parallel()

	t.Run("should list items", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		store.On("ListItemsByUser", mock.Anything, mock.Anything).Return([]db.Item{
			{ID: uuid.Must(uuid.NewV7()), UserID: userID, Name: "Item 1", Category: "Tops"},
			{ID: uuid.Must(uuid.NewV7()), UserID: userID, Name: "Item 2", Category: "Bottoms"},
		}, nil)

		result, err := svc.ListItems(ctx, userID)

		require.NoError(t, err)
		assert.Len(t, result, 2)
	})
}
