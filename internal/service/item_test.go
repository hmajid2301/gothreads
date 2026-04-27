package service_test

import (
	"context"
	"errors"
	"testing"

	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/ai"
	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

var testPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
	0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde, 0x00, 0x00, 0x00,
	0x10, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x62, 0xfa, 0xcf, 0xc0, 0x00,
	0x08, 0x00, 0x00, 0xff, 0xff, 0x03, 0x09, 0x01, 0x02, 0x58, 0xb6, 0xd5,
	0x50, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60,
	0x82,
}

func newTestItemService(t *testing.T) (
	*service.ItemService,
	*mocks.MockItemStore,
	*mocks.MockPhotoUploader,
	*mocks.MockBgRemover,
	*mocks.MockImageDescriber,
) {
	t.Helper()

	store := mocks.NewMockItemStore(t)
	photos := mocks.NewMockPhotoUploader(t)
	rembg := mocks.NewMockBgRemover(t)
	analyzer := mocks.NewMockImageDescriber(t)

	return service.NewItemService(store, photos, rembg, analyzer), store, photos, rembg, analyzer
}

func TestItemService_CreateItem(t *testing.T) {
	t.Parallel()

	t.Run("should create item successfully", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _, _ := newTestItemService(t)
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

	t.Run("should return error when name is empty", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		_, err := svc.CreateItem(ctx, userID, service.CreateItemInput{
			Name:     "",
			Category: "Tops",
		})

		assert.ErrorIs(t, err, service.ErrInvalidItem)
	})

	t.Run("should return error when category is empty", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		_, err := svc.CreateItem(ctx, userID, service.CreateItemInput{
			Name:     "Shirt",
			Category: "",
		})

		assert.ErrorIs(t, err, service.ErrInvalidItem)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		store.On("CreateItem", mock.Anything, mock.AnythingOfType("db.CreateItemParams")).
			Return(db.Item{}, errors.New("db error"))

		_, err := svc.CreateItem(ctx, userID, service.CreateItemInput{
			Name:     "Shirt",
			Category: "Tops",
		})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to create item")
	})
}

func TestItemService_GetItem(t *testing.T) {
	t.Parallel()

	t.Run("should get item successfully", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _, _ := newTestItemService(t)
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

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("GetItem", mock.Anything, mock.Anything, mock.Anything).
			Return(db.Item{}, errors.New("db error"))

		_, err := svc.GetItem(ctx, itemID, userID)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to get item")
	})

	t.Run("should return ErrItemNotFound when store returns pgx.ErrNoRows", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("GetItem", mock.Anything, mock.Anything, mock.Anything).
			Return(db.Item{}, pgx.ErrNoRows)

		_, err := svc.GetItem(ctx, itemID, userID)

		assert.ErrorIs(t, err, service.ErrItemNotFound)
	})
}

func TestItemService_ListItems(t *testing.T) {
	t.Parallel()

	t.Run("should list items", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		store.On("ListItemsByUser", mock.Anything, mock.Anything).Return([]db.Item{
			{ID: uuid.Must(uuid.NewV7()), UserID: userID, Name: "Item 1", Category: "Tops"},
			{ID: uuid.Must(uuid.NewV7()), UserID: userID, Name: "Item 2", Category: "Bottoms"},
		}, nil)

		result, err := svc.ListItems(ctx, userID)

		require.NoError(t, err)
		assert.Len(t, result, 2)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		store.On("ListItemsByUser", mock.Anything, mock.Anything).
			Return([]db.Item(nil), errors.New("db error"))

		_, err := svc.ListItems(ctx, userID)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to list items")
	})
}

func TestItemService_UpdateItem(t *testing.T) {
	t.Parallel()

	t.Run("should update item successfully", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("UpdateItem", mock.Anything, mock.AnythingOfType("db.UpdateItemParams")).Return(db.Item{
			ID:          itemID,
			UserID:      userID,
			Name:        "Updated Shirt",
			Description: pgtype.Text{String: "A nice shirt", Valid: true},
			Category:    "Tops",
		}, nil)

		result, err := svc.UpdateItem(ctx, itemID, userID, service.UpdateItemInput{
			Name:        "Updated Shirt",
			Description: "A nice shirt",
			Category:    "Tops",
		})

		require.NoError(t, err)
		assert.Equal(t, "Updated Shirt", result.Name)
		assert.Equal(t, "A nice shirt", result.Description)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("UpdateItem", mock.Anything, mock.AnythingOfType("db.UpdateItemParams")).
			Return(db.Item{}, errors.New("db error"))

		_, err := svc.UpdateItem(ctx, itemID, userID, service.UpdateItemInput{
			Name:     "Shirt",
			Category: "Tops",
		})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to update item")
	})

	t.Run("should return ErrItemNotFound when store returns pgx.ErrNoRows", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("UpdateItem", mock.Anything, mock.AnythingOfType("db.UpdateItemParams")).
			Return(db.Item{}, pgx.ErrNoRows)

		_, err := svc.UpdateItem(ctx, itemID, userID, service.UpdateItemInput{
			Name:     "Shirt",
			Category: "Tops",
		})

		assert.ErrorIs(t, err, service.ErrItemNotFound)
	})
}

func TestItemService_DeleteItem(t *testing.T) {
	t.Parallel()

	t.Run("should delete item successfully", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("DeleteItem", mock.Anything, mock.Anything, mock.Anything).Return(nil)

		err := svc.DeleteItem(ctx, itemID, userID)

		require.NoError(t, err)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("DeleteItem", mock.Anything, mock.Anything, mock.Anything).
			Return(errors.New("db error"))

		err := svc.DeleteItem(ctx, itemID, userID)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to delete item")
	})
}

func TestItemService_UploadAndAnalyze(t *testing.T) {
	t.Parallel()

	t.Run("should upload and analyze image successfully", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, photos, rembg, analyzer := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("CreateItem", mock.Anything, mock.MatchedBy(func(p db.CreateItemParams) bool {
			return p.Name == "Uploading..." && p.Category == "Tops"
		})).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Uploading...",
			Category: "Tops",
		}, nil)

		photos.On("UploadImage", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil).Twice()

		rembg.On("RemoveBackground", mock.Anything, mock.Anything).Return(testPNG, nil)

		analyzer.On("AnalyzeImage", mock.Anything, mock.Anything).Return(ai.AnalyzeResult{
			Name:        "Red T-Shirt",
			Description: "A bright red t-shirt",
			Category:    "Tops",
			Color:       "Red",
			Brand:       "TestBrand",
			Tags:        []string{"casual", "cotton"},
		}, nil)

		store.On("UpdateItem", mock.Anything, mock.MatchedBy(func(p db.UpdateItemParams) bool {
			return p.Name == "Red T-Shirt" && p.Category == "Tops"
		})).Return(db.Item{
			ID:          itemID,
			UserID:      userID,
			Name:        "Red T-Shirt",
			Description: pgtype.Text{String: "A bright red t-shirt", Valid: true},
			Category:    "Tops",
			Brand:       pgtype.Text{String: "TestBrand", Valid: true},
			Color:       pgtype.Text{String: "Red", Valid: true},
		}, nil)

		result, err := svc.UploadAndAnalyze(ctx, userID, testPNG)

		require.NoError(t, err)
		assert.Equal(t, "Red T-Shirt", result.Item.Name)
		assert.Equal(t, "Tops", result.Item.Category)
		assert.Equal(t, "Red T-Shirt", result.Analysis.Name)
		assert.Equal(t, "Red", result.Analysis.Color)
	})

	t.Run("should cleanup and return error when upload fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, photos, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("CreateItem", mock.Anything, mock.AnythingOfType("db.CreateItemParams")).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Uploading...",
			Category: "Tops",
		}, nil)

		photos.On("UploadImage", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(errors.New("upload failed"))

		store.On("DeleteItem", mock.Anything, mock.Anything, mock.Anything).Return(nil)

		_, err := svc.UploadAndAnalyze(ctx, userID, testPNG)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "upload image")
	})

	t.Run("should create item with defaults when analyzer fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, photos, rembg, analyzer := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("CreateItem", mock.Anything, mock.AnythingOfType("db.CreateItemParams")).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Uploading...",
			Category: "Tops",
		}, nil)

		photos.On("UploadImage", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil).Twice()

		rembg.On("RemoveBackground", mock.Anything, mock.Anything).Return(testPNG, nil)

		analyzer.On("AnalyzeImage", mock.Anything, mock.Anything).
			Return(ai.AnalyzeResult{}, errors.New("analyzer unavailable"))

		store.On("UpdateItem", mock.Anything, mock.MatchedBy(func(p db.UpdateItemParams) bool {
			return p.Name == "Untitled" && p.Category == "Tops"
		})).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Untitled",
			Category: "Tops",
		}, nil)

		result, err := svc.UploadAndAnalyze(ctx, userID, testPNG)

		require.NoError(t, err)
		assert.Equal(t, "Untitled", result.Item.Name)
		assert.Equal(t, "Tops", result.Item.Category)
	})

	t.Run("should return error when create placeholder fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		store.On("CreateItem", mock.Anything, mock.AnythingOfType("db.CreateItemParams")).
			Return(db.Item{}, errors.New("db error"))

		_, err := svc.UploadAndAnalyze(ctx, userID, testPNG)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "create placeholder")
	})

	t.Run("should return error when update item with analysis fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, photos, rembg, analyzer := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("CreateItem", mock.Anything, mock.AnythingOfType("db.CreateItemParams")).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Uploading...",
			Category: "Tops",
		}, nil)

		photos.On("UploadImage", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil).Twice()

		rembg.On("RemoveBackground", mock.Anything, mock.Anything).Return(testPNG, nil)

		analyzer.On("AnalyzeImage", mock.Anything, mock.Anything).Return(ai.AnalyzeResult{
			Name:     "Test",
			Category: "Tops",
		}, nil)

		store.On("UpdateItem", mock.Anything, mock.AnythingOfType("db.UpdateItemParams")).
			Return(db.Item{}, errors.New("update failed"))

		_, err := svc.UploadAndAnalyze(ctx, userID, testPNG)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "update item with analysis")
	})

	t.Run("should use raw key when rembg fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, photos, rembg, analyzer := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("CreateItem", mock.Anything, mock.AnythingOfType("db.CreateItemParams")).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Uploading...",
			Category: "Tops",
		}, nil)

		photos.On("UploadImage", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil).Once()

		rembg.On("RemoveBackground", mock.Anything, mock.Anything).
			Return(nil, errors.New("rembg unavailable"))

		analyzer.On("AnalyzeImage", mock.Anything, mock.Anything).Return(ai.AnalyzeResult{
			Name:     "Test",
			Category: "Tops",
		}, nil)

		store.On("UpdateItem", mock.Anything, mock.MatchedBy(func(p db.UpdateItemParams) bool {
			expectedKey := fmt.Sprintf("items/%s/%s.png", userID.String(), itemID.String())
			return p.ImageUrl.String == fmt.Sprintf("/images/%s", expectedKey)
		})).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Test",
			Category: "Tops",
			ImageUrl: pgtype.Text{String: fmt.Sprintf("/images/items/%s/%s.png", userID.String(), itemID.String()), Valid: true},
		}, nil)

		result, err := svc.UploadAndAnalyze(ctx, userID, testPNG)

		require.NoError(t, err)
		assert.Contains(t, result.Item.ImageURL, "/images/items/")
	})

	t.Run("should use raw key when clean upload fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, photos, rembg, analyzer := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("CreateItem", mock.Anything, mock.AnythingOfType("db.CreateItemParams")).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Uploading...",
			Category: "Tops",
		}, nil)

		photos.On("UploadImage", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil).Once()
		photos.On("UploadImage", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(errors.New("clean upload failed")).Once()

		rembg.On("RemoveBackground", mock.Anything, mock.Anything).Return(testPNG, nil)

		analyzer.On("AnalyzeImage", mock.Anything, mock.Anything).Return(ai.AnalyzeResult{
			Name:     "Test",
			Category: "Tops",
		}, nil)

		store.On("UpdateItem", mock.Anything, mock.AnythingOfType("db.UpdateItemParams")).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Test",
			Category: "Tops",
			ImageUrl: pgtype.Text{String: fmt.Sprintf("/images/items/%s/%s.png", userID.String(), itemID.String()), Valid: true},
		}, nil)

		result, err := svc.UploadAndAnalyze(ctx, userID, testPNG)

		require.NoError(t, err)
		assert.Contains(t, result.Item.ImageURL, "/images/items/")
	})

	t.Run("should return error when process image fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		_, err := svc.UploadAndAnalyze(ctx, userID, []byte("not an image"))

		require.Error(t, err)
		assert.Contains(t, err.Error(), "process image")
	})
}

func TestItemService_UploadManual(t *testing.T) {
	t.Parallel()

	t.Run("should upload manual item with image successfully", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, photos, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("CreateItem", mock.Anything, mock.MatchedBy(func(p db.CreateItemParams) bool {
			return p.Name == "Blue Jeans" && p.Category == "Bottoms"
		})).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Blue Jeans",
			Category: "Bottoms",
		}, nil)

		photos.On("UploadImage", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil)

		store.On("UpdateItem", mock.Anything, mock.AnythingOfType("db.UpdateItemParams")).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Blue Jeans",
			Category: "Bottoms",
			ImageUrl: pgtype.Text{String: "/images/items/" + userID.String() + "/" + itemID.String() + ".png", Valid: true},
		}, nil)

		result, err := svc.UploadManual(ctx, userID, service.UploadManualInput{
			Name:      "Blue Jeans",
			Category:  "Bottoms",
			ImageData: testPNG,
		})

		require.NoError(t, err)
		assert.Equal(t, "Blue Jeans", result.Name)
		assert.Contains(t, result.ImageURL, "/images/")
	})

	t.Run("should create item with empty imageURL when upload fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, photos, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("CreateItem", mock.Anything, mock.AnythingOfType("db.CreateItemParams")).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Shirt",
			Category: "Tops",
		}, nil)

		photos.On("UploadImage", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(errors.New("upload failed"))

		store.On("UpdateItem", mock.Anything, mock.MatchedBy(func(p db.UpdateItemParams) bool {
			return p.ImageUrl.String == ""
		})).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Shirt",
			Category: "Tops",
		}, nil)

		result, err := svc.UploadManual(ctx, userID, service.UploadManualInput{
			Name:      "Shirt",
			Category:  "Tops",
			ImageData: testPNG,
		})

		require.NoError(t, err)
		assert.Equal(t, "Shirt", result.Name)
		assert.Equal(t, "", result.ImageURL)
	})

	t.Run("should fall back to raw bytes when process image fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, photos, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		invalidImageData := []byte("not an image")

		store.On("CreateItem", mock.Anything, mock.AnythingOfType("db.CreateItemParams")).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Shirt",
			Category: "Tops",
		}, nil)

		photos.On("UploadImage", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil)

		store.On("UpdateItem", mock.Anything, mock.AnythingOfType("db.UpdateItemParams")).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Shirt",
			Category: "Tops",
		}, nil)

		result, err := svc.UploadManual(ctx, userID, service.UploadManualInput{
			Name:      "Shirt",
			Category:  "Tops",
			ImageData: invalidImageData,
		})

		require.NoError(t, err)
		assert.Equal(t, "Shirt", result.Name)
	})

	t.Run("should return error when create item fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		store.On("CreateItem", mock.Anything, mock.AnythingOfType("db.CreateItemParams")).
			Return(db.Item{}, errors.New("db error"))

		_, err := svc.UploadManual(ctx, userID, service.UploadManualInput{
			Name:      "Shirt",
			Category:  "Tops",
			ImageData: testPNG,
		})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "create item")
	})

	t.Run("should return error when update item fails", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, photos, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.On("CreateItem", mock.Anything, mock.AnythingOfType("db.CreateItemParams")).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Shirt",
			Category: "Tops",
		}, nil)

		photos.On("UploadImage", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil)

		store.On("UpdateItem", mock.Anything, mock.AnythingOfType("db.UpdateItemParams")).
			Return(db.Item{}, errors.New("update failed"))

		_, err := svc.UploadManual(ctx, userID, service.UploadManualInput{
			Name:      "Shirt",
			Category:  "Tops",
			ImageData: testPNG,
		})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "update item")
	})

	t.Run("should use bin extension for unknown content type", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		svc, store, photos, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		unknownData := []byte{0x01, 0x02, 0x03, 0x04, 0x05}

		store.On("CreateItem", mock.Anything, mock.AnythingOfType("db.CreateItemParams")).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Shirt",
			Category: "Tops",
		}, nil)

		photos.On("UploadImage", mock.Anything, mock.Anything, mock.Anything, mock.Anything, "application/octet-stream").
			Return(nil)

		store.On("UpdateItem", mock.Anything, mock.MatchedBy(func(p db.UpdateItemParams) bool {
			return p.ImageUrl.Valid && p.ImageUrl.String == fmt.Sprintf("/images/items/%s/%s.bin", userID.String(), itemID.String())
		})).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Shirt",
			Category: "Tops",
			ImageUrl: pgtype.Text{String: fmt.Sprintf("/images/items/%s/%s.bin", userID.String(), itemID.String()), Valid: true},
		}, nil)

		result, err := svc.UploadManual(ctx, userID, service.UploadManualInput{
			Name:      "Shirt",
			Category:  "Tops",
			ImageData: unknownData,
		})

		require.NoError(t, err)
		assert.Contains(t, result.ImageURL, ".bin")
	})
}
