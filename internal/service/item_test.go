package service_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
)

func TestItemService_CreateItem(t *testing.T) {
	t.Parallel()

	t.Run("should create item successfully", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())
		name := "Blue T-Shirt"

		store.EXPECT().CreateItem(mock.Anything, userID, mock.MatchedBy(func(input service.CreateItemInput) bool {
			return input.Name == name && input.Category == "Tops"
		})).Return(service.Item{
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

		ctx := t.Context()
		svc, _, _, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		_, err := svc.CreateItem(ctx, userID, service.CreateItemInput{
			Name:     "",
			Category: "Tops",
		})

		assert.ErrorIs(t, err, service.ErrInvalidItem)
	})

	t.Run("should return error when category is empty", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, _, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		_, err := svc.CreateItem(ctx, userID, service.CreateItemInput{
			Name:     "Shirt",
			Category: "",
		})

		assert.ErrorIs(t, err, service.ErrInvalidItem)
	})

	t.Run("should allow empty category for drafts", func(t *testing.T) {
		t.Parallel()

		svc, store, _, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		input := service.CreateItemInput{Name: "Imported", IsDraft: true}
		store.EXPECT().CreateItem(mock.Anything, userID, mock.Anything).Return(service.Item{Name: "Imported", IsDraft: true}, nil)

		got, err := svc.CreateItem(t.Context(), userID, input)

		require.NoError(t, err)
		assert.True(t, got.IsDraft)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		store.EXPECT().CreateItem(mock.Anything, userID, mock.AnythingOfType("service.CreateItemInput")).
			Return(service.Item{}, errors.New("db error"))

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

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Test",
			Category: "Tops",
		}, nil)

		result, err := svc.GetItem(ctx, itemID)

		require.NoError(t, err)
		assert.Equal(t, itemID, result.ID)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().GetItem(mock.Anything, itemID).
			Return(service.Item{}, errors.New("db error"))

		_, err := svc.GetItem(ctx, itemID)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to get item")
	})
}

func TestItemService_ListItems(t *testing.T) {
	t.Parallel()

	t.Run("should list items", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		store.EXPECT().ListItems(mock.Anything).Return([]service.Item{
			{ID: uuid.Must(uuid.NewV7()), UserID: userID, Name: "Item 1", Category: "Tops"},
			{ID: uuid.Must(uuid.NewV7()), UserID: userID, Name: "Item 2", Category: "Bottoms"},
		}, nil)

		result, err := svc.ListItems(ctx)

		require.NoError(t, err)
		assert.Len(t, result, 2)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)

		store.EXPECT().ListItems(mock.Anything).
			Return([]service.Item(nil), errors.New("db error"))

		_, err := svc.ListItems(ctx)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to list items")
	})
}

func TestItemService_ListItemsByID(t *testing.T) {
	t.Parallel()

	t.Run("should list selected items", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Item 1",
			Category: "Tops",
		}, nil)

		result, err := svc.ListItemsByID(ctx, []uuid.UUID{itemID})

		require.NoError(t, err)
		assert.Len(t, result, 1)
		assert.Equal(t, itemID, result[0].ID)
	})

	t.Run("should skip missing items", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{}, service.ErrNotFound)

		result, err := svc.ListItemsByID(ctx, []uuid.UUID{itemID})

		require.NoError(t, err)
		assert.Empty(t, result)
	})

	t.Run("should return error when get item fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{}, errors.New("db error"))

		_, err := svc.ListItemsByID(ctx, []uuid.UUID{itemID})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to get item")
	})
}

func TestUnitItemService_UpdateItemAccessoryType(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		category string
		wantType string
	}{
		{name: "kept on accessories", category: "Accessories", wantType: "Watch"},
		{name: "dropped on other categories", category: "Tops", wantType: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			store.EXPECT().UpdateItem(mock.Anything, itemID, service.UpdateItemInput{
				Name: "Thing", Category: tt.category, AccessoryType: tt.wantType, Materials: []service.Material{{Name: "Steel"}},
			}).Return(service.Item{ID: itemID}, nil)

			_, err := svc.UpdateItem(t.Context(), itemID, service.UpdateItemInput{
				Name: "Thing", Category: tt.category, AccessoryType: "Watch", Materials: []service.Material{{Name: "Steel"}},
			})
			require.NoError(t, err)
		})
	}
}

func TestItemService_UpdateItem(t *testing.T) {
	t.Parallel()

	t.Run("should update item successfully", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().UpdateItem(mock.Anything, itemID, mock.AnythingOfType("service.UpdateItemInput")).Return(service.Item{
			ID:          itemID,
			UserID:      userID,
			Name:        "Updated Shirt",
			Description: "A nice shirt",
			Category:    "Tops",
		}, nil)

		result, err := svc.UpdateItem(ctx, itemID, service.UpdateItemInput{
			Name:        "Updated Shirt",
			Description: "A nice shirt",
			Category:    "Tops",
		})

		require.NoError(t, err)
		assert.Equal(t, "Updated Shirt", result.Name)
		assert.Equal(t, "A nice shirt", result.Description)
	})

	t.Run("should overwrite image url when provided", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().UpdateItem(mock.Anything, itemID, mock.MatchedBy(func(input service.UpdateItemInput) bool {
			return input.ImageURL == "/images/items/new.png"
		})).Return(service.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Shirt",
			ImageURL: "/images/items/new.png",
		}, nil)

		result, err := svc.UpdateItem(ctx, itemID, service.UpdateItemInput{
			Name:     "Shirt",
			Category: "Tops",
			ImageURL: "/images/items/new.png",
		})

		require.NoError(t, err)
		assert.Equal(t, "/images/items/new.png", result.ImageURL)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().UpdateItem(mock.Anything, itemID, mock.AnythingOfType("service.UpdateItemInput")).
			Return(service.Item{}, errors.New("db error"))

		_, err := svc.UpdateItem(ctx, itemID, service.UpdateItemInput{
			Name:     "Shirt",
			Category: "Tops",
		})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to update item")
	})
}

func TestItemService_DeleteItem(t *testing.T) {
	t.Parallel()

	t.Run("should delete item successfully", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().DeleteItem(mock.Anything, itemID).Return(nil)

		err := svc.DeleteItem(ctx, itemID)

		require.NoError(t, err)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().DeleteItem(mock.Anything, itemID).
			Return(errors.New("db error"))

		err := svc.DeleteItem(ctx, itemID)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to delete item")
	})
}

func TestItemService_UploadAndAnalyzeMany(t *testing.T) {
	t.Parallel()

	t.Run("should create queued uploads for a batch", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, uploads, photos, _, _, jobs := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		uploadID1 := uuid.Must(uuid.NewV7())
		uploadID2 := uuid.Must(uuid.NewV7())

		uploads.EXPECT().CreateJob(mock.Anything, mock.MatchedBy(func(input service.CreateJobInput) bool {
			return input.UserID == userID && input.Kind == service.ItemAnalyzeUploadJobKind && input.Label == "shirt.png" && input.Status == service.JobStatusPending
		})).RunAndReturn(func(_ context.Context, input service.CreateJobInput) (service.JobSnapshot, error) {
			return service.JobSnapshot{ID: uploadID1, UserID: input.UserID, Kind: input.Kind, Label: input.Label, Status: input.Status, Payload: input.Payload}, nil
		})
		uploads.EXPECT().CreateJob(mock.Anything, mock.MatchedBy(func(input service.CreateJobInput) bool {
			return input.UserID == userID && input.Kind == service.ItemAnalyzeUploadJobKind && input.Label == "jeans.png" && input.Status == service.JobStatusPending
		})).RunAndReturn(func(_ context.Context, input service.CreateJobInput) (service.JobSnapshot, error) {
			return service.JobSnapshot{ID: uploadID2, UserID: input.UserID, Kind: input.Kind, Label: input.Label, Status: input.Status, Payload: input.Payload}, nil
		})
		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(nil).Twice()
		jobs.EXPECT().EnqueueAnalyzeUpload(mock.Anything, mock.MatchedBy(func(input service.EnqueueAnalyzeUploadInput) bool {
			return input.UserID == userID && input.JobID == uploadID1 && input.SourceFilename == "shirt.png" && input.SourceImageKey != "" && input.SourceContentType == "image/png"
		})).Return(int64(42), nil)
		jobs.EXPECT().EnqueueAnalyzeUpload(mock.Anything, mock.MatchedBy(func(input service.EnqueueAnalyzeUploadInput) bool {
			return input.UserID == userID && input.JobID == uploadID2 && input.SourceFilename == "jeans.png" && input.SourceImageKey != "" && input.SourceContentType == "image/png"
		})).Return(int64(43), nil)
		uploads.EXPECT().SetJobQueued(mock.Anything, uploadID1, int64(42)).Return(service.JobSnapshot{ID: uploadID1, RiverJobID: 42, Label: "shirt.png", Status: service.JobStatusQueued}, nil)
		uploads.EXPECT().SetJobQueued(mock.Anything, uploadID2, int64(43)).Return(service.JobSnapshot{ID: uploadID2, RiverJobID: 43, Label: "jeans.png", Status: service.JobStatusQueued}, nil)

		result, err := svc.UploadAndAnalyzeMany(ctx, userID, service.UploadAndAnalyzeManyInput{
			Files: []service.UploadFileInput{{Filename: "shirt.png", ImageData: testPNG}, {Filename: "jeans.png", ImageData: testPNG}},
		})

		require.NoError(t, err)
		require.Len(t, result.Uploads, 2)
		assert.NotEqual(t, uuid.Nil, result.BatchID)
		assert.Equal(t, service.ItemUploadStatusQueued, result.Uploads[0].Status)
		assert.Equal(t, service.ItemUploadStatusQueued, result.Uploads[1].Status)
	})

	t.Run("should mark upload as failed when source upload fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, uploads, photos, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		uploadID := uuid.Must(uuid.NewV7())

		uploads.EXPECT().CreateJob(mock.Anything, mock.AnythingOfType("service.CreateJobInput")).RunAndReturn(func(_ context.Context, input service.CreateJobInput) (service.JobSnapshot, error) {
			return service.JobSnapshot{ID: uploadID, UserID: input.UserID, Kind: input.Kind, Label: input.Label, Status: input.Status, Payload: input.Payload}, nil
		})
		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(errors.New("upload failed"))
		uploads.EXPECT().MarkJobFailed(mock.Anything, uploadID, mock.MatchedBy(func(message string) bool {
			return message == "Couldn't save this photo. Try again in a moment."
		})).Return(service.JobSnapshot{ID: uploadID, Label: "shirt.png", Status: service.JobStatusFailed, ErrorMessage: "Couldn't save this photo. Try again in a moment."}, nil)

		result, err := svc.UploadAndAnalyzeMany(ctx, userID, service.UploadAndAnalyzeManyInput{
			Files: []service.UploadFileInput{{Filename: "shirt.png", ImageData: testPNG}},
		})

		require.NoError(t, err)
		require.Len(t, result.Uploads, 1)
		assert.Equal(t, service.ItemUploadStatusFailed, result.Uploads[0].Status)
		assert.Equal(t, "Couldn't save this photo. Try again in a moment.", result.Uploads[0].ErrorMessage)
	})

	t.Run("should return error when create job fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, uploads, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		uploads.EXPECT().CreateJob(mock.Anything, mock.AnythingOfType("service.CreateJobInput")).Return(service.JobSnapshot{}, errors.New("db error"))

		_, err := svc.UploadAndAnalyzeMany(ctx, userID, service.UploadAndAnalyzeManyInput{
			Files: []service.UploadFileInput{{Filename: "shirt.png", ImageData: testPNG}},
		})

		require.EqualError(t, err, "failed to create upload job: db error")
	})

	t.Run("should cleanup and fail upload when enqueue fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, uploads, photos, _, _, jobs := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		uploadID := uuid.Must(uuid.NewV7())

		uploads.EXPECT().CreateJob(mock.Anything, mock.AnythingOfType("service.CreateJobInput")).RunAndReturn(func(_ context.Context, input service.CreateJobInput) (service.JobSnapshot, error) {
			return service.JobSnapshot{ID: uploadID, UserID: input.UserID, Kind: input.Kind, Label: input.Label, Status: input.Status, Payload: input.Payload}, nil
		})
		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(nil)
		jobs.EXPECT().EnqueueAnalyzeUpload(mock.Anything, mock.MatchedBy(func(input service.EnqueueAnalyzeUploadInput) bool {
			return input.UserID == userID && input.JobID == uploadID && input.SourceFilename == "shirt.png" && input.SourceImageKey != ""
		})).Return(int64(0), errors.New("queue error"))
		photos.EXPECT().DeleteImage(mock.Anything, mock.Anything).Return(nil)
		uploads.EXPECT().MarkJobFailed(mock.Anything, uploadID, mock.MatchedBy(func(message string) bool {
			return message == "Couldn't start tagging this photo. Try again in a moment."
		})).Return(service.JobSnapshot{ID: uploadID, Label: "shirt.png", Status: service.JobStatusFailed, ErrorMessage: "Couldn't start tagging this photo. Try again in a moment."}, nil)

		result, err := svc.UploadAndAnalyzeMany(ctx, userID, service.UploadAndAnalyzeManyInput{
			Files: []service.UploadFileInput{{Filename: "shirt.png", ImageData: testPNG}},
		})

		require.NoError(t, err)
		require.Len(t, result.Uploads, 1)
		assert.Equal(t, service.ItemUploadStatusFailed, result.Uploads[0].Status)
	})

	t.Run("should return error when set queued fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, uploads, photos, _, _, jobs := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		uploadID := uuid.Must(uuid.NewV7())

		uploads.EXPECT().CreateJob(mock.Anything, mock.AnythingOfType("service.CreateJobInput")).RunAndReturn(func(_ context.Context, input service.CreateJobInput) (service.JobSnapshot, error) {
			return service.JobSnapshot{ID: uploadID, UserID: input.UserID, Kind: input.Kind, Label: input.Label, Status: input.Status, Payload: input.Payload}, nil
		})
		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(nil)
		jobs.EXPECT().EnqueueAnalyzeUpload(mock.Anything, mock.Anything).Return(int64(42), nil)
		uploads.EXPECT().SetJobQueued(mock.Anything, uploadID, int64(42)).Return(service.JobSnapshot{}, errors.New("set queued failed"))

		_, err := svc.UploadAndAnalyzeMany(ctx, userID, service.UploadAndAnalyzeManyInput{
			Files: []service.UploadFileInput{{Filename: "shirt.png", ImageData: testPNG}},
		})

		require.ErrorContains(t, err, "failed to update queued upload job")
	})

	t.Run("should return error when mark failed update fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, uploads, photos, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		uploadID := uuid.Must(uuid.NewV7())

		uploads.EXPECT().CreateJob(mock.Anything, mock.AnythingOfType("service.CreateJobInput")).RunAndReturn(func(_ context.Context, input service.CreateJobInput) (service.JobSnapshot, error) {
			return service.JobSnapshot{ID: uploadID, UserID: input.UserID, Kind: input.Kind, Label: input.Label, Status: input.Status, Payload: input.Payload}, nil
		})
		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(errors.New("upload failed"))
		uploads.EXPECT().MarkJobFailed(mock.Anything, uploadID, mock.Anything).Return(service.JobSnapshot{}, errors.New("mark failed db error"))

		_, err := svc.UploadAndAnalyzeMany(ctx, userID, service.UploadAndAnalyzeManyInput{
			Files: []service.UploadFileInput{{Filename: "shirt.png", ImageData: testPNG}},
		})

		require.ErrorContains(t, err, "failed to update failed upload job")
	})
}

func TestItemService_ListRecentItemUploads(t *testing.T) {
	t.Parallel()

	t.Run("should map recent upload jobs", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, uploads, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		batchID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())
		now := time.Now().UTC()

		uploads.EXPECT().ListRecentJobsByKinds(mock.Anything, userID, []string{service.ItemAnalyzeUploadJobKind, service.ItemImportLinkJobKind}, int32(20)).Return([]service.JobSnapshot{{
			ID:           uuid.Must(uuid.NewV7()),
			UserID:       userID,
			Kind:         service.ItemAnalyzeUploadJobKind,
			Label:        "fallback.png",
			Status:       service.JobStatusCompleted,
			Payload:      fmt.Appendf(nil, `{"batch_id":"%s","source_filename":"shirt.png"}`, batchID.String()),
			ResourceID:   itemID,
			HasResource:  true,
			CreatedAt:    now,
			UpdatedAt:    now,
			ItemName:     "Oxford Shirt",
			ItemCategory: "Tops",
			ItemBrand:    "Brand",
			ItemImageURL: "/images/shirt.png",
		}}, nil)

		result, err := svc.ListRecentItemUploads(ctx, userID, 0)

		require.NoError(t, err)
		require.Len(t, result, 1)
		assert.Equal(t, batchID, result[0].BatchID)
		assert.Equal(t, "shirt.png", result[0].SourceFilename)
		assert.Equal(t, service.ItemUploadStatusCompleted, result[0].Status)
		require.NotNil(t, result[0].CreatedItem)
		assert.Equal(t, itemID, result[0].CreatedItem.ID)
		assert.Equal(t, "Oxford Shirt", result[0].CreatedItem.Name)
	})

	t.Run("should map link import jobs", func(t *testing.T) {
		t.Parallel()

		svc, _, uploads, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		outfitID := uuid.Must(uuid.NewV7())

		uploads.EXPECT().ListRecentJobsByKinds(mock.Anything, userID, []string{service.ItemAnalyzeUploadJobKind, service.ItemImportLinkJobKind}, int32(20)).Return([]service.JobSnapshot{{
			ID:      uuid.Must(uuid.NewV7()),
			Kind:    service.ItemImportLinkJobKind,
			Label:   "https://shop.example/p/1",
			Status:  service.JobStatusProcessing,
			Payload: fmt.Appendf(nil, `{"source_url":"https://shop.example/p/1","outfit_id":"%s","stage":"reading"}`, outfitID),
		}}, nil)

		result, err := svc.ListRecentItemUploads(t.Context(), userID, 0)

		require.NoError(t, err)
		require.Len(t, result, 1)
		assert.Equal(t, service.ItemImportLinkJobKind, result[0].Kind)
		assert.Equal(t, "https://shop.example/p/1", result[0].SourceURL)
		assert.Equal(t, service.ImportStageReading, result[0].Stage)
		require.NotNil(t, result[0].OutfitID)
		assert.Equal(t, outfitID, *result[0].OutfitID)
	})

	t.Run("should return wrapped error when list fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, uploads, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		uploads.EXPECT().ListRecentJobsByKinds(mock.Anything, userID, []string{service.ItemAnalyzeUploadJobKind, service.ItemImportLinkJobKind}, int32(5)).Return(nil, errors.New("db error"))

		_, err := svc.ListRecentItemUploads(ctx, userID, 5)

		require.EqualError(t, err, "failed to list item uploads: db error")
	})
}

func TestUnitProcessAnalyzeUploadFailureMessages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		image   []byte
		aiErr   error
		message string
	}{
		{name: "unreadable photo", image: []byte("not an image"), message: "Couldn't read that photo. Try a JPG, PNG or WebP."},
		{name: "ai failure", image: testPNG, aiErr: errors.New("openai: 503"), message: "AI couldn't tag this photo. Try again, or use Quick Add."},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			svc, _, uploads, photos, _, analyzer, _ := newTestItemService(t)
			jobID := uuid.Must(uuid.NewV7())

			uploads.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
			photos.EXPECT().GetImage(mock.Anything, "items/source.png").Return(tt.image, "image/png", nil)
			if tt.aiErr != nil {
				analyzer.EXPECT().AnalyzeImage(mock.Anything, mock.Anything).Return(ai.AnalyzeResult{}, tt.aiErr)
			}
			uploads.EXPECT().MarkJobFailed(mock.Anything, jobID, tt.message).Return(service.JobSnapshot{}, nil)

			_, err := svc.ProcessAnalyzeUpload(ctx, service.ProcessAnalyzeUploadInput{JobID: jobID, SourceImageKey: "items/source.png"})
			require.Error(t, err)
		})
	}
}

func TestItemService_ProcessAnalyzeUpload(t *testing.T) {
	t.Parallel()

	t.Run("should create analyzed item from queued upload", func(t *testing.T) {
		t.Parallel()

		userID := uuid.Must(uuid.NewV7())
		ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
		svc, store, uploads, photos, rembg, analyzer, _ := newTestItemService(t)
		itemID := uuid.Must(uuid.NewV7())
		jobID := uuid.Must(uuid.NewV7())

		uploads.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
		photos.EXPECT().GetImage(mock.Anything, "items/source.png").Return(testPNG, "image/png", nil)
		analyzer.EXPECT().AnalyzeImage(mock.Anything, mock.Anything).Return(ai.AnalyzeResult{
			Name:        "Red T-Shirt",
			Description: "A bright red t-shirt",
			Category:    "Tops",
			Color:       "Red",
			Brand:       "TestBrand",
		}, nil)
		rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return([]byte("clean"), nil)
		photos.EXPECT().UploadImage(mock.Anything, userID, []byte("clean"), mock.Anything, "image/png").Return(nil)
		store.EXPECT().CreateItem(mock.Anything, userID, mock.MatchedBy(func(input service.CreateItemInput) bool {
			return input.Name == "Red T-Shirt" && input.Category == "Tops" && input.ImageURL != ""
		})).Return(service.Item{
			ID:          itemID,
			UserID:      userID,
			Name:        "Red T-Shirt",
			Description: "A bright red t-shirt",
			Category:    "Tops",
			Brand:       "TestBrand",
			Color:       "Red",
			ImageURL:    "/images/final.png",
		}, nil).Run(func(_ context.Context, _ uuid.UUID, input service.CreateItemInput) {
			assert.Contains(t, input.ImageURL, "/images/items/")
		})
		uploads.EXPECT().MarkJobCompleted(mock.Anything, mock.MatchedBy(func(input service.MarkJobCompletedInput) bool {
			return input.ID == jobID && input.ResourceID == itemID && input.ResourceType == "item"
		})).Return(nil)
		photos.EXPECT().DeleteImage(mock.Anything, "items/source.png").Return(nil)

		result, err := svc.ProcessAnalyzeUpload(ctx, service.ProcessAnalyzeUploadInput{
			JobID:          jobID,
			SourceImageKey: "items/source.png",
		})

		require.NoError(t, err)
		assert.Equal(t, itemID, result.Item.ID)
		assert.Equal(t, "Red T-Shirt", result.Analysis.Name)
	})

	t.Run("should cleanup final image when create item fails", func(t *testing.T) {
		t.Parallel()

		userID := uuid.Must(uuid.NewV7())
		ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
		svc, store, uploads, photos, rembg, analyzer, _ := newTestItemService(t)
		jobID := uuid.Must(uuid.NewV7())

		uploads.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
		photos.EXPECT().GetImage(mock.Anything, "items/source.png").Return(testPNG, "image/png", nil)
		analyzer.EXPECT().AnalyzeImage(mock.Anything, mock.Anything).Return(ai.AnalyzeResult{Name: "Red T-Shirt", Category: "Tops"}, nil)
		rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return([]byte("clean"), nil)
		photos.EXPECT().UploadImage(mock.Anything, userID, []byte("clean"), mock.Anything, "image/png").Return(nil)
		store.EXPECT().CreateItem(mock.Anything, userID, mock.AnythingOfType("service.CreateItemInput")).Return(service.Item{}, errors.New("db error"))
		photos.EXPECT().DeleteImage(mock.Anything, mock.MatchedBy(func(key string) bool {
			return key != "items/source.png"
		})).Return(nil)
		uploads.EXPECT().MarkJobFailed(mock.Anything, jobID, mock.MatchedBy(func(message string) bool {
			return message == "Couldn't add this photo. Try again in a moment."
		})).Return(service.JobSnapshot{ID: jobID, Status: service.JobStatusFailed}, nil)

		_, err := svc.ProcessAnalyzeUpload(ctx, service.ProcessAnalyzeUploadInput{
			JobID:          jobID,
			SourceImageKey: "items/source.png",
		})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to create analyzed item")
	})
}

func TestItemService_UploadManual(t *testing.T) {
	t.Parallel()

	t.Run("should point the item at the background-removed image", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, photos, rembg, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().CreateItem(mock.Anything, userID, mock.MatchedBy(func(input service.CreateItemInput) bool {
			return input.Name == "Blue Jeans" && input.Category == "Bottoms"
		})).Return(service.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Blue Jeans",
			Category: "Bottoms",
		}, nil)

		cleanKey := fmt.Sprintf("items/%s/%s.png", userID.String(), itemID.String())
		photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, cleanKey, "image/png").
			Return(nil).Twice()

		rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return([]byte("clean"), nil)

		cleanURL := fmt.Sprintf("/images/items/%s/%s.png", userID.String(), itemID.String())

		store.EXPECT().UpdateItem(mock.Anything, itemID, mock.MatchedBy(func(input service.UpdateItemInput) bool {
			return input.ImageURL == cleanURL
		})).Return(service.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Blue Jeans",
			Category: "Bottoms",
			ImageURL: fmt.Sprintf("/images/items/%s/%s.png", userID.String(), itemID.String()),
		}, nil)

		result, err := svc.UploadManual(ctx, userID, service.UploadManualInput{
			Name:      "Blue Jeans",
			Category:  "Bottoms",
			ImageData: testWebP,
		})

		require.NoError(t, err)
		assert.Equal(t, "Blue Jeans", result.Name)
		assert.Equal(t, cleanURL, result.ImageURL)
	})

	t.Run("should create item with empty imageURL when upload fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, photos, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().CreateItem(mock.Anything, userID, mock.AnythingOfType("service.CreateItemInput")).Return(service.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Shirt",
			Category: "Tops",
		}, nil)

		photos.EXPECT().UploadImage(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(errors.New("upload failed"))

		store.EXPECT().DeleteItem(mock.Anything, itemID).Return(nil)

		result, err := svc.UploadManual(ctx, userID, service.UploadManualInput{
			Name:      "Shirt",
			Category:  "Tops",
			ImageData: testPNG,
		})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "upload image")
		_ = result
	})

	t.Run("should fall back to raw bytes when process image fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, photos, rembg, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		invalidImageData := []byte("not an image")

		store.EXPECT().CreateItem(mock.Anything, userID, mock.AnythingOfType("service.CreateItemInput")).Return(service.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Shirt",
			Category: "Tops",
		}, nil)

		photos.EXPECT().UploadImage(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil)

		rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return(nil, errors.New("rembg failed"))

		store.EXPECT().UpdateItem(mock.Anything, itemID, mock.AnythingOfType("service.UpdateItemInput")).Return(service.Item{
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
}

var testPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
	0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde, 0x00, 0x00, 0x00,
	0x10, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x62, 0xfa, 0xcf, 0xc0, 0x00,
	0x08, 0x00, 0x00, 0xff, 0xff, 0x03, 0x09, 0x01, 0x02, 0x58, 0xb6, 0xd5,
	0x50, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
}

func TestUnitItemService_ReplaceItemImage(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	oldURL := fmt.Sprintf("/images/items/%s/old.png", userID)
	isNewKey := mock.MatchedBy(func(key string) bool {
		return strings.HasPrefix(key, fmt.Sprintf("items/%s/", userID)) && strings.HasSuffix(key, ".png") && !strings.HasSuffix(key, "old.png")
	})
	isNewURL := mock.MatchedBy(func(url string) bool { return strings.HasPrefix(url, "/images/items/") && url != oldURL })

	tests := []struct {
		name    string
		setup   func(*mocks.MockItemStore, *mocks.MockImageStorage, *mocks.MockBgRemover)
		wantErr error
	}{
		{
			name: "uploads the cleaned photo and deletes the old one",
			setup: func(store *mocks.MockItemStore, photos *mocks.MockImageStorage, rembg *mocks.MockBgRemover) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, ImageURL: oldURL}, nil).Once()
				rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return([]byte("clean"), nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, []byte("clean"), isNewKey, "image/png").Return(nil)
				store.EXPECT().SetItemImage(mock.Anything, itemID, isNewURL).Return(oldURL, nil)
				photos.EXPECT().DeleteImage(mock.Anything, fmt.Sprintf("items/%s/old.png", userID)).Return(nil)
				store.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, ImageURL: "/images/new"}, nil).Once()
			},
		},
		{
			name: "keeps the original when background removal fails, nothing old to delete",
			setup: func(store *mocks.MockItemStore, photos *mocks.MockImageStorage, rembg *mocks.MockBgRemover) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID}, nil)
				rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return(nil, errors.New("rembg down"))
				photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, isNewKey, "image/png").Return(nil)
				store.EXPECT().SetItemImage(mock.Anything, itemID, isNewURL).Return("", nil)
			},
		},
		{
			name: "missing item uploads nothing",
			setup: func(store *mocks.MockItemStore, _ *mocks.MockImageStorage, _ *mocks.MockBgRemover) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{}, service.ErrNotFound)
			},
			wantErr: service.ErrItemNotFound,
		},
		{
			name: "store failure removes the new upload",
			setup: func(store *mocks.MockItemStore, photos *mocks.MockImageStorage, rembg *mocks.MockBgRemover) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, ImageURL: oldURL}, nil)
				rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return([]byte("clean"), nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, isNewKey, "image/png").Return(nil)
				store.EXPECT().SetItemImage(mock.Anything, itemID, isNewURL).Return("", service.ErrNotFound)
				photos.EXPECT().DeleteImage(mock.Anything, isNewKey).Return(nil)
			},
			wantErr: service.ErrItemNotFound,
		},
		{
			name: "failing to delete the old image still succeeds",
			setup: func(store *mocks.MockItemStore, photos *mocks.MockImageStorage, rembg *mocks.MockBgRemover) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, ImageURL: oldURL}, nil)
				rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return([]byte("clean"), nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, isNewKey, "image/png").Return(nil)
				store.EXPECT().SetItemImage(mock.Anything, itemID, isNewURL).Return(oldURL, nil)
				photos.EXPECT().DeleteImage(mock.Anything, mock.Anything).Return(errors.New("s3 down"))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, photos, rembg, _, _ := newTestItemService(t)
			tt.setup(store, photos, rembg)

			_, err := svc.ReplaceItemImage(t.Context(), userID, itemID, testPNG)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitItemService_CloneItem(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	cloneID := uuid.Must(uuid.NewV7())
	srcKey := fmt.Sprintf("items/%s/src.webp", userID)
	acquired := time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)
	price := &service.Money{Minor: 4500, Currency: "GBP"}
	override := 6
	outdoor := true
	src := service.Item{
		ID: itemID, Name: "Tote", Description: "Canvas", Category: "Accessories", Brand: "B", Color: "Red", Size: "M",
		ImageURL: "/images/" + srcKey, Price: price, SourceURL: "https://shop.test/tote", AccessoryType: "Bag", Materials: []service.Material{{Name: "Canvas"}},
		WashingDetails: "Hand wash", AcquiredOn: &acquired, WearCount: 7, Archived: true, LaundryThreshold: &override, OutdoorLayer: &outdoor,
		Favourite: true, Seasons: []string{"summer", "autumn"},
	}
	isCopyKey := mock.MatchedBy(func(key string) bool {
		return strings.HasPrefix(key, fmt.Sprintf("items/%s/", userID)) && strings.HasSuffix(key, ".webp") && key != srcKey
	})
	wantInput := func(imageURL string) any {
		return mock.MatchedBy(func(in service.CreateItemInput) bool {
			return in.Name == "Tote (copy)" && in.Description == "Canvas" && in.Category == "Accessories" &&
				in.Brand == "B" && in.Color == "Red" && in.Size == "M" && in.Price == price &&
				in.SourceURL == "https://shop.test/tote" && in.AccessoryType == "Bag" && len(in.Materials) == 1 && in.Materials[0].Name == "Canvas" &&
				in.WashingDetails == "Hand wash" && in.LaundryThreshold != nil && *in.LaundryThreshold == 6 && in.OutdoorLayer != nil && *in.OutdoorLayer &&
				slices.Equal(in.Seasons, []string{"summer", "autumn"}) &&
				(imageURL == "" && in.ImageURL == "" || imageURL == "copy" && strings.HasPrefix(in.ImageURL, "/images/items/") && in.ImageURL != src.ImageURL)
		})
	}

	tests := []struct {
		name    string
		setup   func(*mocks.MockItemStore, *mocks.MockImageStorage)
		wantErr error
	}{
		{
			name: "copies fields and the photo to a new key",
			setup: func(store *mocks.MockItemStore, photos *mocks.MockImageStorage) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(src, nil)
				photos.EXPECT().GetImage(mock.Anything, srcKey).Return([]byte("img"), "image/webp", nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, []byte("img"), isCopyKey, "image/webp").Return(nil)
				store.EXPECT().CreateItem(mock.Anything, userID, wantInput("copy")).Return(service.Item{ID: cloneID}, nil)
			},
		},
		{
			name: "item without photo copies nothing",
			setup: func(store *mocks.MockItemStore, _ *mocks.MockImageStorage) {
				noPhoto := src
				noPhoto.ImageURL = ""
				store.EXPECT().GetItem(mock.Anything, itemID).Return(noPhoto, nil)
				store.EXPECT().CreateItem(mock.Anything, userID, wantInput("")).Return(service.Item{ID: cloneID}, nil)
			},
		},
		{
			name: "missing item",
			setup: func(store *mocks.MockItemStore, _ *mocks.MockImageStorage) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{}, service.ErrNotFound)
			},
			wantErr: service.ErrItemNotFound,
		},
		{
			name: "photo read failure creates nothing",
			setup: func(store *mocks.MockItemStore, photos *mocks.MockImageStorage) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(src, nil)
				photos.EXPECT().GetImage(mock.Anything, srcKey).Return(nil, "", assert.AnError)
			},
			wantErr: assert.AnError,
		},
		{
			name: "create failure removes the copied photo",
			setup: func(store *mocks.MockItemStore, photos *mocks.MockImageStorage) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(src, nil)
				photos.EXPECT().GetImage(mock.Anything, srcKey).Return([]byte("img"), "image/webp", nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, isCopyKey, "image/webp").Return(nil)
				store.EXPECT().CreateItem(mock.Anything, userID, mock.Anything).Return(service.Item{}, assert.AnError)
				photos.EXPECT().DeleteImage(mock.Anything, isCopyKey).Return(nil)
			},
			wantErr: assert.AnError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, photos, _, _, _ := newTestItemService(t)
			tt.setup(store, photos)

			got, err := svc.CloneItem(t.Context(), userID, itemID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, cloneID, got.ID)
		})
	}
}

var testWebP = []byte{
	0x52, 0x49, 0x46, 0x46, 0x1a, 0x00, 0x00, 0x00, 0x57, 0x45, 0x42, 0x50, 0x56, 0x50, 0x38, 0x4c,
	0x0d, 0x00, 0x00, 0x00, 0x2f, 0x00, 0x00, 0x00, 0x10, 0x07, 0x10, 0x11, 0x11, 0x88, 0x88, 0xfe, 0x07, 0x00,
}

func TestUnitItemService_SearchItems(t *testing.T) {
	t.Parallel()

	filter := service.ItemFilter{Query: "nike", Category: "Tops"}
	items := []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Tee"}}

	tests := []struct {
		name     string
		storeErr error
		want     []service.Item
	}{
		{name: "returns store results", want: items},
		{name: "wraps store error", storeErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			store.EXPECT().SearchItems(mock.Anything, filter).Return(tt.want, tt.storeErr)

			got, err := svc.SearchItems(t.Context(), filter)
			if tt.storeErr != nil {
				require.ErrorIs(t, err, tt.storeErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitItemService_ListItemFilterValues(t *testing.T) {
	t.Parallel()

	values := service.ItemFilterValues{Brands: []string{"Nike"}, Colors: []string{"Blue"}, Sizes: []string{"M"}}

	tests := []struct {
		name     string
		storeErr error
		want     service.ItemFilterValues
	}{
		{name: "returns store values", want: values},
		{name: "wraps store error", storeErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			store.EXPECT().ListItemFilterValues(mock.Anything).Return(tt.want, tt.storeErr)

			got, err := svc.ListItemFilterValues(t.Context())
			if tt.storeErr != nil {
				require.ErrorIs(t, err, tt.storeErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitItemService_KeepBackground(t *testing.T) {
	t.Parallel()

	t.Run("enqueue carries keep background to the job", func(t *testing.T) {
		t.Parallel()

		svc, _, uploads, photos, _, _, jobs := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		uploadID := uuid.Must(uuid.NewV7())

		uploads.EXPECT().CreateJob(mock.Anything, mock.Anything).Return(service.JobSnapshot{ID: uploadID}, nil)
		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(nil)
		jobs.EXPECT().EnqueueAnalyzeUpload(mock.Anything, mock.MatchedBy(func(input service.EnqueueAnalyzeUploadInput) bool {
			return input.JobID == uploadID && input.KeepBackground
		})).Return(int64(7), nil)
		uploads.EXPECT().SetJobQueued(mock.Anything, uploadID, int64(7)).Return(service.JobSnapshot{ID: uploadID, Status: service.JobStatusQueued}, nil)

		_, err := svc.UploadAndAnalyzeMany(t.Context(), userID, service.UploadAndAnalyzeManyInput{
			Files:          []service.UploadFileInput{{Filename: "shirt.png", ImageData: testPNG}},
			KeepBackground: true,
		})
		require.NoError(t, err)
	})

	t.Run("queued upload skips rembg and stores the oriented image", func(t *testing.T) {
		t.Parallel()

		userID := uuid.Must(uuid.NewV7())
		ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
		svc, store, uploads, photos, _, analyzer, _ := newTestItemService(t)
		jobID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		uploads.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
		photos.EXPECT().GetImage(mock.Anything, "items/source.png").Return(testPNG, "image/png", nil)
		analyzer.EXPECT().AnalyzeImage(mock.Anything, mock.Anything).Return(ai.AnalyzeResult{Name: "Tee", Category: "Tops"}, nil)
		photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, mock.MatchedBy(func(key string) bool {
			return strings.HasPrefix(key, fmt.Sprintf("items/%s/", userID)) && key != "items/source.png"
		}), "image/png").Return(nil)
		store.EXPECT().CreateItem(mock.Anything, userID, mock.Anything).Return(service.Item{ID: itemID, Name: "Tee"}, nil)
		uploads.EXPECT().MarkJobCompleted(mock.Anything, mock.Anything).Return(nil)
		photos.EXPECT().DeleteImage(mock.Anything, "items/source.png").Return(nil)

		_, err := svc.ProcessAnalyzeUpload(ctx, service.ProcessAnalyzeUploadInput{
			JobID:          jobID,
			SourceImageKey: "items/source.png",
			KeepBackground: true,
		})
		require.NoError(t, err)
	})

	t.Run("quick add skips rembg and keeps the raw upload", func(t *testing.T) {
		t.Parallel()

		svc, store, _, photos, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())
		rawURL := fmt.Sprintf("/images/items/%s/%s.png", userID, itemID)

		store.EXPECT().CreateItem(mock.Anything, userID, mock.Anything).Return(service.Item{ID: itemID, Name: "Tee", Category: "Tops"}, nil)
		photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, fmt.Sprintf("items/%s/%s.png", userID, itemID), "image/png").Return(nil).Once()
		store.EXPECT().UpdateItem(mock.Anything, itemID, mock.MatchedBy(func(input service.UpdateItemInput) bool {
			return input.ImageURL == rawURL
		})).Return(service.Item{ID: itemID, ImageURL: rawURL}, nil)

		got, err := svc.UploadManual(t.Context(), userID, service.UploadManualInput{
			Name: "Tee", Category: "Tops", ImageData: testPNG, KeepBackground: true,
		})
		require.NoError(t, err)
		assert.Equal(t, rawURL, got.ImageURL)
	})
}

func newTestItemService(t *testing.T) (
	*service.ItemService,
	*mocks.MockItemStore,
	*mocks.MockItemUploadStore,
	*mocks.MockImageStorage,
	*mocks.MockBgRemover,
	*mocks.MockImageDescriber,
	*mocks.MockItemJobDispatcher,
) {
	t.Helper()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
	store := mocks.NewMockItemStore(t)
	uploads := mocks.NewMockItemUploadStore(t)
	photos := mocks.NewMockImageStorage(t)
	rembg := mocks.NewMockBgRemover(t)
	analyzer := mocks.NewMockImageDescriber(t)
	matcher := mocks.NewMockStyleMatcher(t)
	jobs := mocks.NewMockItemJobDispatcher(t)

	return service.NewItemService(service.NewItemServiceInput{
		Logger:  logger,
		Store:   store,
		Uploads: uploads,
		Images: service.ItemImagePipeline{
			Storage:           photos,
			BackgroundRemover: rembg,
		},
		AI: service.ItemAI{
			Analyzer: analyzer,
			Matcher:  matcher,
		},
		Jobs: jobs,
	}), store, uploads, photos, rembg, analyzer, jobs
}
