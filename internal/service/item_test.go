package service_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func ptrStr(s string) *string { return &s }

func ptrInt64(v int64) *int64 { return &v }

func TestItemService_CreateItem(t *testing.T) {
	t.Parallel()

	t.Run("should create item successfully", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())
		name := "Blue T-Shirt"

		store.EXPECT().CreateItem(mock.Anything, mock.MatchedBy(func(p db.CreateItemParams) bool {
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

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		store.EXPECT().CreateItem(mock.Anything, mock.AnythingOfType("db.CreateItemParams")).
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

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().GetItem(mock.Anything, itemID).Return(db.Item{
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
			Return(db.Item{}, errors.New("db error"))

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

		store.EXPECT().ListItems(mock.Anything).Return([]db.Item{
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
			Return([]db.Item(nil), errors.New("db error"))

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

		store.EXPECT().GetItem(mock.Anything, itemID).Return(db.Item{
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

		store.EXPECT().GetItem(mock.Anything, itemID).Return(db.Item{}, pgx.ErrNoRows)

		result, err := svc.ListItemsByID(ctx, []uuid.UUID{itemID})

		require.NoError(t, err)
		assert.Empty(t, result)
	})

	t.Run("should return error when get item fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().GetItem(mock.Anything, itemID).Return(db.Item{}, errors.New("db error"))

		_, err := svc.ListItemsByID(ctx, []uuid.UUID{itemID})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to get item")
	})
}

func TestItemService_UpdateItem(t *testing.T) {
	t.Parallel()

	t.Run("should update item successfully", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().UpdateItem(mock.Anything, mock.AnythingOfType("db.UpdateItemParams")).Return(db.Item{
			ID:          itemID,
			UserID:      userID,
			Name:        "Updated Shirt",
			Description: ptrStr("A nice shirt"),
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

		store.EXPECT().UpdateItem(mock.Anything, mock.MatchedBy(func(p db.UpdateItemParams) bool {
			return p.ImageUrl != nil && *p.ImageUrl == "/images/items/new.png"
		})).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Shirt",
			ImageUrl: ptrStr("/images/items/new.png"),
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

		store.EXPECT().UpdateItem(mock.Anything, mock.AnythingOfType("db.UpdateItemParams")).
			Return(db.Item{}, errors.New("db error"))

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

		uploads.EXPECT().CreateJob(mock.Anything, mock.MatchedBy(func(params db.CreateJobParams) bool {
			return params.UserID == userID && params.Kind == service.ItemAnalyzeUploadJobKind && params.Label == "shirt.png" && params.Status == db.JobStatusPending
		})).RunAndReturn(func(_ context.Context, params db.CreateJobParams) (db.Job, error) {
			return db.Job{ID: uploadID1, UserID: params.UserID, Kind: params.Kind, Label: params.Label, Status: params.Status, Payload: params.Payload}, nil
		})
		uploads.EXPECT().CreateJob(mock.Anything, mock.MatchedBy(func(params db.CreateJobParams) bool {
			return params.UserID == userID && params.Kind == service.ItemAnalyzeUploadJobKind && params.Label == "jeans.png" && params.Status == db.JobStatusPending
		})).RunAndReturn(func(_ context.Context, params db.CreateJobParams) (db.Job, error) {
			return db.Job{ID: uploadID2, UserID: params.UserID, Kind: params.Kind, Label: params.Label, Status: params.Status, Payload: params.Payload}, nil
		})
		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(nil).Twice()
		jobs.EXPECT().EnqueueAnalyzeUpload(mock.Anything, mock.MatchedBy(func(input service.EnqueueAnalyzeUploadInput) bool {
			return input.UserID == userID && input.JobID == uploadID1 && input.SourceFilename == "shirt.png" && input.SourceImageKey != "" && input.SourceContentType == "image/png"
		})).Return(int64(42), nil)
		jobs.EXPECT().EnqueueAnalyzeUpload(mock.Anything, mock.MatchedBy(func(input service.EnqueueAnalyzeUploadInput) bool {
			return input.UserID == userID && input.JobID == uploadID2 && input.SourceFilename == "jeans.png" && input.SourceImageKey != "" && input.SourceContentType == "image/png"
		})).Return(int64(43), nil)
		uploads.EXPECT().SetJobQueued(mock.Anything, mock.MatchedBy(func(params db.SetJobQueuedParams) bool {
			return params.ID == uploadID1 && params.RiverJobID != nil && *params.RiverJobID == 42
		})).Return(db.Job{ID: uploadID1, RiverJobID: ptrInt64(42), Label: "shirt.png", Status: db.JobStatusQueued}, nil)
		uploads.EXPECT().SetJobQueued(mock.Anything, mock.MatchedBy(func(params db.SetJobQueuedParams) bool {
			return params.ID == uploadID2 && params.RiverJobID != nil && *params.RiverJobID == 43
		})).Return(db.Job{ID: uploadID2, RiverJobID: ptrInt64(43), Label: "jeans.png", Status: db.JobStatusQueued}, nil)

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

		uploads.EXPECT().CreateJob(mock.Anything, mock.AnythingOfType("db.CreateJobParams")).RunAndReturn(func(_ context.Context, params db.CreateJobParams) (db.Job, error) {
			return db.Job{ID: uploadID, UserID: params.UserID, Kind: params.Kind, Label: params.Label, Status: params.Status, Payload: params.Payload}, nil
		})
		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(errors.New("upload failed"))
		uploads.EXPECT().MarkJobFailed(mock.Anything, mock.MatchedBy(func(params db.MarkJobFailedParams) bool {
			return params.ID == uploadID && params.ErrorMessage != nil && strings.Contains(*params.ErrorMessage, "failed to upload source image")
		})).Return(db.Job{ID: uploadID, Label: "shirt.png", Status: db.JobStatusFailed, ErrorMessage: ptrStr("failed to upload source image: upload failed")}, nil)

		result, err := svc.UploadAndAnalyzeMany(ctx, userID, service.UploadAndAnalyzeManyInput{
			Files: []service.UploadFileInput{{Filename: "shirt.png", ImageData: testPNG}},
		})

		require.NoError(t, err)
		require.Len(t, result.Uploads, 1)
		assert.Equal(t, service.ItemUploadStatusFailed, result.Uploads[0].Status)
		assert.Contains(t, result.Uploads[0].ErrorMessage, "failed to upload source image")
	})

	t.Run("should return error when create job fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, uploads, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		uploads.EXPECT().CreateJob(mock.Anything, mock.AnythingOfType("db.CreateJobParams")).Return(db.Job{}, errors.New("db error"))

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

		uploads.EXPECT().CreateJob(mock.Anything, mock.AnythingOfType("db.CreateJobParams")).RunAndReturn(func(_ context.Context, params db.CreateJobParams) (db.Job, error) {
			return db.Job{ID: uploadID, UserID: params.UserID, Kind: params.Kind, Label: params.Label, Status: params.Status, Payload: params.Payload}, nil
		})
		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(nil)
		jobs.EXPECT().EnqueueAnalyzeUpload(mock.Anything, mock.MatchedBy(func(input service.EnqueueAnalyzeUploadInput) bool {
			return input.UserID == userID && input.JobID == uploadID && input.SourceFilename == "shirt.png" && input.SourceImageKey != ""
		})).Return(int64(0), errors.New("queue error"))
		photos.EXPECT().DeleteImage(mock.Anything, mock.Anything).Return(nil)
		uploads.EXPECT().MarkJobFailed(mock.Anything, mock.MatchedBy(func(params db.MarkJobFailedParams) bool {
			return params.ID == uploadID && params.ErrorMessage != nil && strings.Contains(*params.ErrorMessage, "failed to enqueue analyze upload job")
		})).Return(db.Job{ID: uploadID, Label: "shirt.png", Status: db.JobStatusFailed, ErrorMessage: ptrStr("failed to enqueue analyze upload job: queue error")}, nil)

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

		uploads.EXPECT().CreateJob(mock.Anything, mock.AnythingOfType("db.CreateJobParams")).RunAndReturn(func(_ context.Context, params db.CreateJobParams) (db.Job, error) {
			return db.Job{ID: uploadID, UserID: params.UserID, Kind: params.Kind, Label: params.Label, Status: params.Status, Payload: params.Payload}, nil
		})
		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(nil)
		jobs.EXPECT().EnqueueAnalyzeUpload(mock.Anything, mock.Anything).Return(int64(42), nil)
		uploads.EXPECT().SetJobQueued(mock.Anything, mock.MatchedBy(func(params db.SetJobQueuedParams) bool {
			return params.ID == uploadID && params.RiverJobID != nil && *params.RiverJobID == 42
		})).Return(db.Job{}, errors.New("set queued failed"))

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

		uploads.EXPECT().CreateJob(mock.Anything, mock.AnythingOfType("db.CreateJobParams")).RunAndReturn(func(_ context.Context, params db.CreateJobParams) (db.Job, error) {
			return db.Job{ID: uploadID, UserID: params.UserID, Kind: params.Kind, Label: params.Label, Status: params.Status, Payload: params.Payload}, nil
		})
		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(errors.New("upload failed"))
		uploads.EXPECT().MarkJobFailed(mock.Anything, mock.Anything).Return(db.Job{}, errors.New("mark failed db error"))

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
		now := pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}

		uploads.EXPECT().ListRecentJobsByKind(mock.Anything, mock.MatchedBy(func(params db.ListRecentJobsByKindParams) bool {
			return params.UserID == userID && params.Kind == service.ItemAnalyzeUploadJobKind && params.Limit == 20
		})).Return([]db.ListRecentJobsByKindRow{{
			ID:           uuid.Must(uuid.NewV7()),
			UserID:       userID,
			Kind:         service.ItemAnalyzeUploadJobKind,
			Label:        "fallback.png",
			Status:       db.JobStatusCompleted,
			Payload:      fmt.Appendf(nil, `{"batch_id":"%s","source_filename":"shirt.png"}`, batchID.String()),
			ErrorMessage: (*string)(nil),
			ResourceID:   uuid.NullUUID{UUID: itemID, Valid: true},
			CreatedAt:    now,
			UpdatedAt:    now,
			ItemName:     ptrStr("Oxford Shirt"),
			ItemCategory: ptrStr("Tops"),
			ItemBrand:    ptrStr("Brand"),
			ItemImageUrl: ptrStr("/images/shirt.png"),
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

	t.Run("should return wrapped error when list fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, uploads, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		uploads.EXPECT().ListRecentJobsByKind(mock.Anything, mock.Anything).Return(nil, errors.New("db error"))

		_, err := svc.ListRecentItemUploads(ctx, userID, 5)

		require.EqualError(t, err, "failed to list item uploads: failed to list jobs by kind \"item.analyze_upload\": db error")
	})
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

		uploads.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(db.Job{ID: jobID, Status: db.JobStatusProcessing}, nil)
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
		store.EXPECT().CreateItem(mock.Anything, mock.MatchedBy(func(p db.CreateItemParams) bool {
			return p.Name == "Red T-Shirt" && p.Category == "Tops" && p.ImageUrl != nil
		})).Return(db.Item{
			ID:          itemID,
			UserID:      userID,
			Name:        "Red T-Shirt",
			Description: ptrStr("A bright red t-shirt"),
			Category:    "Tops",
			Brand:       ptrStr("TestBrand"),
			Color:       ptrStr("Red"),
			ImageUrl:    ptrStr("/images/final.png"),
		}, nil).Run(func(_ context.Context, params db.CreateItemParams) {
			assert.Contains(t, *params.ImageUrl, "/images/items/")
		})
		uploads.EXPECT().MarkJobCompleted(mock.Anything, mock.MatchedBy(func(p db.MarkJobCompletedParams) bool {
			return p.ID == jobID && p.ResourceID.Valid && p.ResourceID.UUID == itemID && p.ResourceType != nil && *p.ResourceType == "item"
		})).Return(db.Job{ID: jobID, Status: db.JobStatusCompleted, ResourceID: uuid.NullUUID{UUID: itemID, Valid: true}}, nil)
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

		uploads.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(db.Job{ID: jobID, Status: db.JobStatusProcessing}, nil)
		photos.EXPECT().GetImage(mock.Anything, "items/source.png").Return(testPNG, "image/png", nil)
		analyzer.EXPECT().AnalyzeImage(mock.Anything, mock.Anything).Return(ai.AnalyzeResult{Name: "Red T-Shirt", Category: "Tops"}, nil)
		rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return([]byte("clean"), nil)
		photos.EXPECT().UploadImage(mock.Anything, userID, []byte("clean"), mock.Anything, "image/png").Return(nil)
		store.EXPECT().CreateItem(mock.Anything, mock.AnythingOfType("db.CreateItemParams")).Return(db.Item{}, errors.New("db error"))
		photos.EXPECT().DeleteImage(mock.Anything, mock.MatchedBy(func(key string) bool {
			return key != "items/source.png"
		})).Return(nil)
		uploads.EXPECT().MarkJobFailed(mock.Anything, mock.MatchedBy(func(params db.MarkJobFailedParams) bool {
			return params.ID == jobID && params.ErrorMessage != nil && strings.Contains(*params.ErrorMessage, "failed to create analyzed item")
		})).Return(db.Job{ID: jobID, Status: db.JobStatusFailed}, nil)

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

	t.Run("should upload manual item with image successfully", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, photos, rembg, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().CreateItem(mock.Anything, mock.MatchedBy(func(p db.CreateItemParams) bool {
			return p.Name == "Blue Jeans" && p.Category == "Bottoms"
		})).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Blue Jeans",
			Category: "Bottoms",
		}, nil)

		photos.EXPECT().UploadImage(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil).Twice()

		rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return([]byte("clean"), nil)

		photos.EXPECT().DeleteImage(mock.Anything, mock.Anything).Return(nil).Maybe()

		store.EXPECT().UpdateItem(mock.Anything, mock.AnythingOfType("db.UpdateItemParams")).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Blue Jeans",
			Category: "Bottoms",
			ImageUrl: ptrStr(fmt.Sprintf("/images/items/%s/%s.png", userID.String(), itemID.String())),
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

		ctx := t.Context()
		svc, store, _, photos, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().CreateItem(mock.Anything, mock.AnythingOfType("db.CreateItemParams")).Return(db.Item{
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

		store.EXPECT().CreateItem(mock.Anything, mock.AnythingOfType("db.CreateItemParams")).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Shirt",
			Category: "Tops",
		}, nil)

		photos.EXPECT().UploadImage(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil)

		rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return(nil, errors.New("rembg failed"))

		store.EXPECT().UpdateItem(mock.Anything, mock.AnythingOfType("db.UpdateItemParams")).Return(db.Item{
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
	0x50, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60,
	0x82,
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
