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

func TestItemService_CreateItem(t *testing.T) {
	t.Parallel()

	t.Run("should create item successfully", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())
		name := "Blue T-Shirt"

		store.EXPECT().CreateItem(ctx, db.CreateItemParams{
			SizeExtra: []byte(`[]`),
			UserID:    userID, Name: name, Category: "Tops", Description: itemPtr("A blue shirt"),
			PriceMinor: itemPtr(int64(2500)), Currency: itemPtr("GBP"),
			Materials: []byte(`[{"name":"cotton","percent":100}]`), Seasons: []string{"spring", "winter"},
		}).Return(db.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     name,
			Category: "Tops",
		}, nil)

		result, err := svc.CreateItem(ctx, userID, service.CreateItemInput{
			Name: name, Category: "Tops", Description: "A blue shirt",
			Price:     &service.Money{Minor: 2500, Currency: "GBP"},
			Materials: []service.Material{{Name: " cotton ", Percent: pct(100)}},
			Seasons:   []string{" WINTER ", "spring", "Spring", "unknown"},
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
		store.EXPECT().CreateItem(mock.Anything, db.CreateItemParams{
			SizeExtra: []byte(`[]`),
			UserID:    userID, Name: "Imported", IsDraft: true, Materials: []byte(`[]`), Seasons: []string{},
		}).Return(db.Item{Name: "Imported", IsDraft: true}, nil)

		got, err := svc.CreateItem(t.Context(), userID, input)

		require.NoError(t, err)
		assert.True(t, got.IsDraft)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		store.EXPECT().CreateItem(ctx, db.CreateItemParams{
			SizeExtra: []byte(`[]`),
			UserID:    userID, Name: "Shirt", Category: "Tops", Materials: []byte(`[]`), Seasons: []string{},
		}).Return(db.Item{}, errors.New("db error"))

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

		photoID := uuid.Must(uuid.NewV7())
		expectItemWithPhotos(store.MockItemQueries, db.Item{ID: itemID, UserID: userID, Name: "Test", Category: "Tops"}, []db.ListItemPhotosRow{
			{ID: photoID, ImageUrl: "/images/items/detail.png"},
		})

		result, err := svc.GetItem(ctx, itemID)

		require.NoError(t, err)
		assert.Equal(t, itemID, result.ID)
		assert.Equal(t, []service.ItemPhoto{{ID: photoID, ImageURL: "/images/items/detail.png"}}, result.Photos)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().GetItem(ctx, itemID).Return(db.GetItemRow{}, errors.New("db error"))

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

		store.EXPECT().ListItems(ctx, false).Return([]db.ListItemsRow{
			{Item: db.Item{ID: uuid.Must(uuid.NewV7()), UserID: userID, Name: "Item 1", Category: "Tops"}},
			{Item: db.Item{ID: uuid.Must(uuid.NewV7()), UserID: userID, Name: "Item 2", Category: "Bottoms"}},
		}, nil)

		result, err := svc.ListItems(ctx)

		require.NoError(t, err)
		assert.Len(t, result, 2)
	})

	t.Run("should list archived items", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		itemID := uuid.Must(uuid.NewV7())
		store.EXPECT().ListItems(ctx, true).Return([]db.ListItemsRow{{
			Item: db.Item{ID: itemID, ArchivedAt: pgtype.Timestamptz{Time: time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC), Valid: true}},
		}}, nil)

		result, err := svc.ListArchivedItems(ctx)

		require.NoError(t, err)
		require.Len(t, result, 1)
		assert.Equal(t, itemID, result[0].ID)
		assert.True(t, result[0].Archived)
	})

	t.Run("should return error when store fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)

		store.EXPECT().ListItems(ctx, false).Return(nil, errors.New("db error"))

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

		expectItemWithPhotos(store.MockItemQueries, db.Item{ID: itemID, UserID: userID, Name: "Item 1", Category: "Tops"}, nil)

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

		store.EXPECT().GetItem(ctx, itemID).Return(db.GetItemRow{}, pgx.ErrNoRows)

		result, err := svc.ListItemsByID(ctx, []uuid.UUID{itemID})

		require.NoError(t, err)
		assert.Empty(t, result)
	})

	t.Run("should return error when get item fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, store, _, _, _, _, _ := newTestItemService(t)
		itemID := uuid.Must(uuid.NewV7())

		store.EXPECT().GetItem(ctx, itemID).Return(db.GetItemRow{}, errors.New("db error"))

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
		wantType *string
	}{
		{name: "kept on accessories", category: "Accessories", wantType: itemPtr("Watch")},
		{name: "dropped on other categories", category: "Tops"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			store.EXPECT().UpdateItem(mock.Anything, db.UpdateItemParams{
				SizeExtra: []byte(`[]`),
				ID:        itemID, Name: "Thing", Category: tt.category, AccessoryType: tt.wantType,
				Materials: []byte(`[{"name":"Steel","part":"Outer"}]`), Seasons: []string{},
			}).Return(db.Item{ID: itemID}, nil)

			_, err := svc.UpdateItem(t.Context(), itemID, service.UpdateItemInput{
				Name: "Thing", Category: tt.category, AccessoryType: "Watch", Materials: []service.Material{{Name: " Steel ", Part: " Outer "}},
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

		acquired := time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)
		store.EXPECT().UpdateItem(ctx, db.UpdateItemParams{
			SizeExtra: []byte(`[]`),
			ID:        itemID, Name: "Updated Shirt", Description: itemPtr("A nice shirt"), Category: "Tops",
			AcquiredOn: pgtype.Date{Time: acquired, Valid: true}, LaundryThreshold: itemPtr(int32(4)), OutdoorLayer: itemPtr(false),
			Materials: []byte(`[]`), Seasons: []string{"summer", "autumn"},
		}).Return(db.Item{
			ID: itemID, UserID: userID, Name: "Updated Shirt", Description: itemPtr("A nice shirt"), Category: "Tops",
		}, nil)

		result, err := svc.UpdateItem(ctx, itemID, service.UpdateItemInput{
			Name: "Updated Shirt", Description: "A nice shirt", Category: "Tops", AcquiredOn: &acquired,
			LaundryThreshold: itemPtr(4), OutdoorLayer: itemPtr(false), Seasons: []string{" Autumn ", "SUMMER", "summer"},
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

		store.EXPECT().UpdateItem(ctx, db.UpdateItemParams{
			SizeExtra: []byte(`[]`),
			ID:        itemID, Name: "Shirt", Category: "Tops", ImageUrl: itemPtr("/images/items/new.png"), Materials: []byte(`[]`), Seasons: []string{},
		}).Return(db.Item{ID: itemID, UserID: userID, Name: "Shirt", ImageUrl: itemPtr("/images/items/new.png")}, nil)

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

		store.EXPECT().UpdateItem(ctx, db.UpdateItemParams{
			SizeExtra: []byte(`[]`),
			ID:        itemID, Name: "Shirt", Category: "Tops", Materials: []byte(`[]`), Seasons: []string{},
		}).Return(db.Item{}, errors.New("db error"))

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
		svc, _, _, photos, _, _, jobs := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(nil).Twice()
		for _, filename := range []string{"shirt.png", "jeans.png"} {
			jobs.EXPECT().EnqueueAnalyzeUpload(mock.Anything, mock.MatchedBy(func(input service.EnqueueAnalyzeUploadInput) bool {
				return input.Job.UserID == userID && input.Job.Label == filename && input.SourceFilename == filename &&
					input.SourceImageKey != "" && input.SourceContentType == "image/png"
			})).RunAndReturn(func(_ context.Context, in service.EnqueueAnalyzeUploadInput) (service.JobSnapshot, error) {
				return service.JobSnapshot{ID: uuid.Must(uuid.NewV7()), Kind: in.Job.Kind, Label: filename, Status: service.JobStatusQueued, Payload: in.Job.Payload}, nil
			}).Once()
		}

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

		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(errors.New("upload failed"))
		uploads.EXPECT().CreateJob(mock.Anything, mock.MatchedBy(func(in service.CreateJobInput) bool {
			return in.Status == service.JobStatusFailed && in.ErrorMessage == "Couldn't save this photo. Try again in a moment."
		})).RunAndReturn(func(_ context.Context, in service.CreateJobInput) (service.JobSnapshot, error) {
			return service.JobSnapshot{ID: uploadID, Kind: in.Kind, Label: in.Label, Status: in.Status, ErrorMessage: in.ErrorMessage, Payload: in.Payload}, nil
		})

		result, err := svc.UploadAndAnalyzeMany(ctx, userID, service.UploadAndAnalyzeManyInput{
			Files: []service.UploadFileInput{{Filename: "shirt.png", ImageData: testPNG}},
		})

		require.NoError(t, err)
		require.Len(t, result.Uploads, 1)
		assert.Equal(t, service.ItemUploadStatusFailed, result.Uploads[0].Status)
		assert.Equal(t, "Couldn't save this photo. Try again in a moment.", result.Uploads[0].ErrorMessage)
	})

	t.Run("should cleanup and fail upload when enqueue fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, uploads, photos, _, _, jobs := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		uploadID := uuid.Must(uuid.NewV7())

		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(nil)
		jobs.EXPECT().EnqueueAnalyzeUpload(mock.Anything, mock.MatchedBy(func(input service.EnqueueAnalyzeUploadInput) bool {
			return input.Job.UserID == userID && input.SourceFilename == "shirt.png" && input.SourceImageKey != ""
		})).Return(service.JobSnapshot{}, errors.New("queue error"))
		photos.EXPECT().DeleteImage(mock.Anything, mock.Anything).Return(nil)
		uploads.EXPECT().CreateJob(mock.Anything, mock.MatchedBy(func(in service.CreateJobInput) bool {
			return in.Status == service.JobStatusFailed && in.ErrorMessage == "Couldn't start tagging this photo. Try again in a moment."
		})).RunAndReturn(func(_ context.Context, in service.CreateJobInput) (service.JobSnapshot, error) {
			return service.JobSnapshot{ID: uploadID, Kind: in.Kind, Label: in.Label, Status: in.Status, ErrorMessage: in.ErrorMessage, Payload: in.Payload}, nil
		})

		result, err := svc.UploadAndAnalyzeMany(ctx, userID, service.UploadAndAnalyzeManyInput{
			Files: []service.UploadFileInput{{Filename: "shirt.png", ImageData: testPNG}},
		})

		require.NoError(t, err)
		require.Len(t, result.Uploads, 1)
		assert.Equal(t, service.ItemUploadStatusFailed, result.Uploads[0].Status)
	})

	t.Run("should retain source image when commit outcome is unknown", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, _, photos, _, _, jobs := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(nil)
		jobs.EXPECT().EnqueueAnalyzeUpload(mock.Anything, mock.Anything).Return(service.JobSnapshot{}, service.ErrJobDispatchCommitUnknown)

		_, err := svc.UploadAndAnalyzeMany(ctx, userID, service.UploadAndAnalyzeManyInput{
			Files: []service.UploadFileInput{{Filename: "shirt.png", ImageData: testPNG}},
		})

		require.ErrorIs(t, err, service.ErrJobDispatchCommitUnknown)
	})

	t.Run("should return error when recording a failed upload fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, uploads, photos, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(errors.New("upload failed"))
		uploads.EXPECT().CreateJob(mock.Anything, mock.Anything).Return(service.JobSnapshot{}, errors.New("write failed"))

		_, err := svc.UploadAndAnalyzeMany(ctx, userID, service.UploadAndAnalyzeManyInput{
			Files: []service.UploadFileInput{{Filename: "shirt.png", ImageData: testPNG}},
		})

		require.ErrorContains(t, err, "failed to record failed upload")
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

			uploads.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{ID: jobID}, nil)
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

		uploads.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{ID: jobID}, nil)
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
		store.transactions.EXPECT().CompleteItemJob(mock.Anything, mock.MatchedBy(func(input service.CompleteItemJobInput) bool {
			return input.JobID == jobID && input.UserID == userID && input.Item.Name == "Red T-Shirt" && input.Item.Category == "Tops" && strings.HasPrefix(input.Item.ImageURL, "/images/items/")
		})).Return(service.CompleteItemJobResult{Item: service.Item{
			ID:          itemID,
			UserID:      userID,
			Name:        "Red T-Shirt",
			Description: "A bright red t-shirt",
			Category:    "Tops",
			Brand:       "TestBrand",
			Color:       "Red",
			ImageURL:    "/images/final.png",
		}}, nil)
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

		uploads.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{ID: jobID}, nil)
		uploads.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
		photos.EXPECT().GetImage(mock.Anything, "items/source.png").Return(testPNG, "image/png", nil)
		analyzer.EXPECT().AnalyzeImage(mock.Anything, mock.Anything).Return(ai.AnalyzeResult{Name: "Red T-Shirt", Category: "Tops"}, nil)
		rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return([]byte("clean"), nil)
		photos.EXPECT().UploadImage(mock.Anything, userID, []byte("clean"), mock.Anything, "image/png").Return(nil)
		store.transactions.EXPECT().CompleteItemJob(mock.Anything, mock.Anything).Return(service.CompleteItemJobResult{}, errors.New("db error"))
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

		store.EXPECT().CreateItem(ctx, db.CreateItemParams{
			SizeExtra: []byte(`[]`),
			UserID:    userID, Name: "Blue Jeans", Category: "Bottoms", Materials: []byte(`[]`), Seasons: []string{},
		}).Return(db.Item{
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

		store.EXPECT().UpdateItem(ctx, db.UpdateItemParams{
			SizeExtra: []byte(`[]`),
			ID:        itemID, Name: "Blue Jeans", Category: "Bottoms", ImageUrl: &cleanURL, Materials: []byte(`[]`), Seasons: []string{},
		}).Return(db.Item{ID: itemID, UserID: userID, Name: "Blue Jeans", Category: "Bottoms", ImageUrl: &cleanURL}, nil)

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

		store.EXPECT().CreateItem(ctx, db.CreateItemParams{
			SizeExtra: []byte(`[]`),
			UserID:    userID, Name: "Shirt", Category: "Tops", Materials: []byte(`[]`), Seasons: []string{},
		}).Return(db.Item{ID: itemID, UserID: userID, Name: "Shirt", Category: "Tops"}, nil)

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

		store.EXPECT().CreateItem(ctx, db.CreateItemParams{
			SizeExtra: []byte(`[]`),
			UserID:    userID, Name: "Shirt", Category: "Tops", Materials: []byte(`[]`), Seasons: []string{},
		}).Return(db.Item{ID: itemID, UserID: userID, Name: "Shirt", Category: "Tops"}, nil)

		photos.EXPECT().UploadImage(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil)

		rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return(nil, errors.New("rembg failed"))

		store.EXPECT().UpdateItem(ctx, mock.MatchedBy(func(params db.UpdateItemParams) bool {
			return params.ID == itemID && params.Name == "Shirt" && params.Category == "Tops"
		})).Return(db.Item{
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
	isNewImage := mock.MatchedBy(func(params db.SetItemImageParams) bool {
		return params.ID == itemID && strings.HasPrefix(params.ImageUrl, "/images/items/") && params.ImageUrl != oldURL
	})

	tests := []struct {
		name    string
		setup   func(*mocks.MockItemQueries, *mocks.MockImageStorage, *mocks.MockBgRemover)
		wantErr error
	}{
		{
			name: "uploads the cleaned photo and deletes the old one",
			setup: func(store *mocks.MockItemQueries, photos *mocks.MockImageStorage, rembg *mocks.MockBgRemover) {
				expectItemWithPhotos(store, db.Item{ID: itemID, ImageUrl: &oldURL}, nil)
				rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return([]byte("clean"), nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, []byte("clean"), isNewKey, "image/png").Return(nil)
				store.EXPECT().SetItemImage(mock.Anything, isNewImage).Return(&oldURL, nil)
				photos.EXPECT().DeleteImage(mock.Anything, fmt.Sprintf("items/%s/old.png", userID)).Return(nil)
				expectItemWithPhotos(store, db.Item{ID: itemID, ImageUrl: itemPtr("/images/new")}, nil)
			},
		},
		{
			name: "keeps the original when background removal fails, nothing old to delete",
			setup: func(store *mocks.MockItemQueries, photos *mocks.MockImageStorage, rembg *mocks.MockBgRemover) {
				expectItemWithPhotos(store, db.Item{ID: itemID}, nil)
				rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return(nil, errors.New("rembg down"))
				photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, isNewKey, "image/png").Return(nil)
				store.EXPECT().SetItemImage(mock.Anything, isNewImage).Return(nil, nil)
				expectItemWithPhotos(store, db.Item{ID: itemID, ImageUrl: itemPtr("/images/new")}, nil)
			},
		},
		{
			name: "missing item uploads nothing",
			setup: func(store *mocks.MockItemQueries, _ *mocks.MockImageStorage, _ *mocks.MockBgRemover) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(db.GetItemRow{}, pgx.ErrNoRows)
			},
			wantErr: service.ErrItemNotFound,
		},
		{
			name: "store failure removes the new upload",
			setup: func(store *mocks.MockItemQueries, photos *mocks.MockImageStorage, rembg *mocks.MockBgRemover) {
				expectItemWithPhotos(store, db.Item{ID: itemID, ImageUrl: &oldURL}, nil)
				rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return([]byte("clean"), nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, isNewKey, "image/png").Return(nil)
				store.EXPECT().SetItemImage(mock.Anything, isNewImage).Return(nil, pgx.ErrNoRows)
				photos.EXPECT().DeleteImage(mock.Anything, isNewKey).Return(nil)
			},
			wantErr: service.ErrItemNotFound,
		},
		{
			name: "failing to delete the old image still succeeds",
			setup: func(store *mocks.MockItemQueries, photos *mocks.MockImageStorage, rembg *mocks.MockBgRemover) {
				expectItemWithPhotos(store, db.Item{ID: itemID, ImageUrl: &oldURL}, nil)
				rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return([]byte("clean"), nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, isNewKey, "image/png").Return(nil)
				store.EXPECT().SetItemImage(mock.Anything, isNewImage).Return(&oldURL, nil)
				photos.EXPECT().DeleteImage(mock.Anything, mock.Anything).Return(errors.New("s3 down"))
				expectItemWithPhotos(store, db.Item{ID: itemID, ImageUrl: itemPtr("/images/new")}, nil)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, photos, rembg, _, _ := newTestItemService(t)
			tt.setup(store.MockItemQueries, photos, rembg)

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
	src := db.Item{
		ID: itemID, Name: "Tote", Description: itemPtr("Canvas"), Category: "Accessories", Brand: itemPtr("B"), Color: itemPtr("Red"), SizeSystem: itemPtr("letter"), SizeValue: itemPtr("M"), SizeExtra: []byte(`[{"system":"other","value":"Medium"}]`), SizeFit: itemPtr("true"), SizeFitNote: itemPtr("Roomy"),
		ImageUrl: itemPtr(fmt.Sprintf("/images/%s", srcKey)), PriceMinor: &price.Minor, Currency: &price.Currency, SourceUrl: itemPtr("https://shop.test/tote"),
		AccessoryType: itemPtr("Bag"), Materials: []byte(`[{"name":"Canvas"}]`), WashingDetails: itemPtr("Hand wash"),
		AcquiredOn: pgtype.Date{Time: acquired, Valid: true}, WearCount: 7, ArchivedAt: pgtype.Timestamptz{Time: acquired, Valid: true},
		LaundryThreshold: itemPtr(int32(6)), OutdoorLayer: itemPtr(true), Favourite: true, Seasons: []string{"summer", "autumn"},
	}
	isCopyKey := mock.MatchedBy(func(key string) bool {
		return strings.HasPrefix(key, fmt.Sprintf("items/%s/", userID)) && strings.HasSuffix(key, ".webp") && key != srcKey
	})
	wantParams := func(withPhoto bool) any {
		want := db.CreateItemParams{
			UserID: userID, Name: "Tote (copy)", Description: src.Description, Category: src.Category,
			Brand: src.Brand, Color: src.Color, SizeSystem: src.SizeSystem, SizeValue: src.SizeValue, SizeExtra: src.SizeExtra, SizeFit: src.SizeFit, SizeFitNote: src.SizeFitNote, PriceMinor: src.PriceMinor, Currency: src.Currency,
			SourceUrl: src.SourceUrl, AccessoryType: src.AccessoryType, Materials: src.Materials,
			WashingDetails: src.WashingDetails, LaundryThreshold: src.LaundryThreshold, OutdoorLayer: src.OutdoorLayer,
			Seasons: []string{"summer", "autumn"},
		}
		return mock.MatchedBy(func(params db.CreateItemParams) bool {
			if withPhoto {
				if params.ImageUrl == nil || !strings.HasPrefix(*params.ImageUrl, "/images/items/") || *params.ImageUrl == *src.ImageUrl {
					return false
				}
				params.ImageUrl = nil
			}
			return assert.ObjectsAreEqual(want, params)
		})
	}

	tests := []struct {
		name    string
		setup   func(*mocks.MockItemQueries, *mocks.MockImageStorage)
		wantErr error
	}{
		{
			name: "copies fields and the photo to a new key",
			setup: func(store *mocks.MockItemQueries, photos *mocks.MockImageStorage) {
				expectItemWithPhotos(store, src, nil)
				photos.EXPECT().GetImage(mock.Anything, srcKey).Return([]byte("img"), "image/webp", nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, []byte("img"), isCopyKey, "image/webp").Return(nil)
				store.EXPECT().CreateItem(mock.Anything, wantParams(true)).Return(db.Item{ID: cloneID}, nil)
			},
		},
		{
			name: "item without photo copies nothing",
			setup: func(store *mocks.MockItemQueries, _ *mocks.MockImageStorage) {
				noPhoto := src
				noPhoto.ImageUrl = nil
				expectItemWithPhotos(store, noPhoto, nil)
				store.EXPECT().CreateItem(mock.Anything, wantParams(false)).Return(db.Item{ID: cloneID}, nil)
			},
		},
		{
			name: "missing item",
			setup: func(store *mocks.MockItemQueries, _ *mocks.MockImageStorage) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(db.GetItemRow{}, pgx.ErrNoRows)
			},
			wantErr: service.ErrItemNotFound,
		},
		{
			name: "photo read failure creates nothing",
			setup: func(store *mocks.MockItemQueries, photos *mocks.MockImageStorage) {
				expectItemWithPhotos(store, src, nil)
				photos.EXPECT().GetImage(mock.Anything, srcKey).Return(nil, "", assert.AnError)
			},
			wantErr: assert.AnError,
		},
		{
			name: "create failure removes the copied photo",
			setup: func(store *mocks.MockItemQueries, photos *mocks.MockImageStorage) {
				expectItemWithPhotos(store, src, nil)
				photos.EXPECT().GetImage(mock.Anything, srcKey).Return([]byte("img"), "image/webp", nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, isCopyKey, "image/webp").Return(nil)
				store.EXPECT().CreateItem(mock.Anything, wantParams(true)).Return(db.Item{}, assert.AnError)
				photos.EXPECT().DeleteImage(mock.Anything, isCopyKey).Return(nil)
			},
			wantErr: assert.AnError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, photos, _, _, _ := newTestItemService(t)
			tt.setup(store.MockItemQueries, photos)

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
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		storeErr error
		rows     []db.SearchItemsRow
	}{
		{name: "returns store results", rows: []db.SearchItemsRow{{Item: db.Item{ID: itemID, Name: "Tee"}, LaundryThreshold: 5}}},
		{name: "wraps store error", storeErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			store.EXPECT().SearchItems(mock.Anything, db.SearchItemsParams{
				Terms: []string{"nike"}, Category: itemPtr("Tops"),
			}).Return(tt.rows, tt.storeErr)

			got, err := svc.SearchItems(t.Context(), filter)
			if tt.storeErr != nil {
				require.ErrorIs(t, err, tt.storeErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []service.Item{{ID: itemID, Name: "Tee", Laundry: service.Laundry{Threshold: 5}, Seasons: []string{}}}, got)
		})
	}
}

func TestUnitItemService_ListItemFilterValues(t *testing.T) {
	t.Parallel()

	values := service.ItemFilterValues{Brands: []string{"Nike"}, Colors: []string{"Blue"}, Sizes: []service.Size{{System: service.SizeUK, Value: "9"}, {System: service.SizeLetter, Value: "M"}}}
	rows := []db.ListItemFilterValuesRow{{Facet: "brand", Value: "Nike"}, {Facet: "color", Value: "Blue"}, {Facet: "size", Value: "letter:M"}, {Facet: "size", Value: "uk:9"}, {Facet: "size", Value: "garbage"}}

	tests := []struct {
		name     string
		storeErr error
		rows     []db.ListItemFilterValuesRow
	}{
		{name: "returns store values", rows: rows},
		{name: "wraps store error", storeErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			store.EXPECT().ListItemFilterValues(mock.Anything).Return(tt.rows, tt.storeErr)

			got, err := svc.ListItemFilterValues(t.Context())
			if tt.storeErr != nil {
				require.ErrorIs(t, err, tt.storeErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, values, got)
		})
	}
}

func TestUnitItemService_KeepBackground(t *testing.T) {
	t.Parallel()

	t.Run("enqueue carries keep background to the job", func(t *testing.T) {
		t.Parallel()

		svc, _, _, photos, _, _, jobs := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		photos.EXPECT().UploadImage(mock.Anything, userID, testPNG, mock.Anything, "image/png").Return(nil)
		jobs.EXPECT().EnqueueAnalyzeUpload(mock.Anything, mock.MatchedBy(func(input service.EnqueueAnalyzeUploadInput) bool {
			return input.Job.UserID == userID && input.KeepBackground
		})).Return(service.JobSnapshot{ID: uuid.Must(uuid.NewV7()), Status: service.JobStatusQueued}, nil)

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

		uploads.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{ID: jobID}, nil)
		uploads.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
		photos.EXPECT().GetImage(mock.Anything, "items/source.png").Return(testPNG, "image/png", nil)
		analyzer.EXPECT().AnalyzeImage(mock.Anything, mock.Anything).Return(ai.AnalyzeResult{Name: "Tee", Category: "Tops"}, nil)
		photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, mock.MatchedBy(func(key string) bool {
			return strings.HasPrefix(key, fmt.Sprintf("items/%s/", userID)) && key != "items/source.png"
		}), "image/png").Return(nil)
		store.transactions.EXPECT().CompleteItemJob(mock.Anything, mock.Anything).Return(service.CompleteItemJobResult{Item: service.Item{ID: itemID, Name: "Tee"}}, nil)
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

		store.EXPECT().CreateItem(mock.Anything, db.CreateItemParams{
			SizeExtra: []byte(`[]`),
			UserID:    userID, Name: "Tee", Category: "Tops", Materials: []byte(`[]`), Seasons: []string{},
		}).Return(db.Item{ID: itemID, Name: "Tee", Category: "Tops"}, nil)
		photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, fmt.Sprintf("items/%s/%s.png", userID, itemID), "image/png").Return(nil).Once()
		store.EXPECT().UpdateItem(mock.Anything, db.UpdateItemParams{
			SizeExtra: []byte(`[]`),
			ID:        itemID, Name: "Tee", Category: "Tops", ImageUrl: &rawURL, Materials: []byte(`[]`), Seasons: []string{},
		}).Return(db.Item{ID: itemID, ImageUrl: &rawURL}, nil)

		got, err := svc.UploadManual(t.Context(), userID, service.UploadManualInput{
			Name: "Tee", Category: "Tops", ImageData: testPNG, KeepBackground: true,
		})
		require.NoError(t, err)
		assert.Equal(t, rawURL, got.ImageURL)
	})

	t.Run("should reject an invalid size before creating or uploading", func(t *testing.T) {
		t.Parallel()

		svc, _, _, _, _, _, _ := newTestItemService(t)

		_, err := svc.UploadManual(t.Context(), uuid.Must(uuid.NewV7()), service.UploadManualInput{
			Name: "Tee", Category: "Tops", ImageData: testPNG,
			Size: service.ItemSize{Main: &service.Size{System: service.SizeUK, Value: "9"}},
		})
		require.ErrorIs(t, err, service.ErrSizeSystemNotAllowed)
	})
}

type itemTestPersistence struct {
	*mocks.MockItemQueries
	transactions *mocks.MockItemTransactions
}

func newTestItemService(t *testing.T) (
	*service.ItemService,
	itemTestPersistence,
	*mocks.MockItemUploadStore,
	*mocks.MockImageStorage,
	*mocks.MockBgRemover,
	*mocks.MockImageDescriber,
	*mocks.MockItemJobDispatcher,
) {
	t.Helper()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
	queries := mocks.NewMockItemQueries(t)
	transactions := mocks.NewMockItemTransactions(t)
	uploads := mocks.NewMockItemUploadStore(t)
	photos := mocks.NewMockImageStorage(t)
	rembg := mocks.NewMockBgRemover(t)
	analyzer := mocks.NewMockImageDescriber(t)
	matcher := mocks.NewMockStyleMatcher(t)
	jobs := mocks.NewMockItemJobDispatcher(t)

	return service.NewItemService(service.NewItemServiceInput{
		Logger:       logger,
		Queries:      queries,
		Transactions: transactions,
		Uploads:      uploads,
		Images: service.ItemImagePipeline{
			Storage:           photos,
			BackgroundRemover: rembg,
		},
		AI: service.ItemAI{
			Analyzer: analyzer,
			Matcher:  matcher,
		},
		Jobs: jobs,
	}), itemTestPersistence{MockItemQueries: queries, transactions: transactions}, uploads, photos, rembg, analyzer, jobs
}

func expectItemWithPhotos(queries *mocks.MockItemQueries, item db.Item, photos []db.ListItemPhotosRow) {
	queries.EXPECT().GetItem(mock.Anything, item.ID).Return(db.GetItemRow{Item: item}, nil).Once()
	queries.EXPECT().ListItemPhotos(mock.Anything, item.ID).Return(photos, nil).Once()
}

func itemPtr[T any](value T) *T {
	return &value
}
