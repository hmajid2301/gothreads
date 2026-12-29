package service_test

import (
	"context"
	"errors"
	"fmt"
	"image/color"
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
	"gothreads/internal/service/carelabel"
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
		store.EXPECT().GetItem(mock.Anything, itemID).Return(db.GetItemRow{Item: db.Item{ID: itemID, UserID: userID, Name: "Test", Category: "Tops"}}, nil)
		store.EXPECT().ListItemPhotos(mock.Anything, itemID).Return([]db.ListItemPhotosRow{{ID: photoID, ImageUrl: "/images/items/detail.png"}}, nil)
		store.EXPECT().SumRepairCostsByItem(mock.Anything, []uuid.UUID{itemID}).Return([]db.SumRepairCostsByItemRow{{ItemID: itemID, Currency: "GBP", TotalMinor: 2500, Repairs: 1}}, nil)

		result, err := svc.GetItem(ctx, itemID)

		require.NoError(t, err)
		assert.Equal(t, itemID, result.ID)
		assert.Equal(t, []service.ItemPhoto{{ID: photoID, ImageURL: "/images/items/detail.png"}}, result.Photos)
		assert.Equal(t, []service.RepairCost{{Total: service.Money{Minor: 2500, Currency: "GBP"}, Repairs: 1}}, result.RepairCosts)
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

func TestUnitAttachRepairCosts(t *testing.T) {
	t.Parallel()

	first := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Boots"}
	second := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee"}
	dbErr := errors.New("db down")

	tests := []struct {
		name    string
		items   []service.Item
		setup   func(q *mocks.MockItemQueries)
		want    []service.Item
		wantErr error
	}{
		{
			name:  "empty list makes no query",
			items: nil,
			setup: func(*mocks.MockItemQueries) {},
			want:  nil,
		},
		{
			name:  "attaches totals per currency",
			items: []service.Item{first, second},
			setup: func(q *mocks.MockItemQueries) {
				q.EXPECT().SumRepairCostsByItem(mock.Anything, []uuid.UUID{first.ID, second.ID}).Return([]db.SumRepairCostsByItemRow{
					{ItemID: first.ID, Currency: "EUR", TotalMinor: 1500, Repairs: 1},
					{ItemID: first.ID, Currency: "GBP", TotalMinor: 3500, Repairs: 2},
				}, nil)
			},
			want: []service.Item{
				{ID: first.ID, Name: "Boots", RepairCosts: []service.RepairCost{
					{Total: service.Money{Minor: 1500, Currency: "EUR"}, Repairs: 1},
					{Total: service.Money{Minor: 3500, Currency: "GBP"}, Repairs: 2},
				}},
				second,
			},
		},
		{
			name:  "wraps query errors",
			items: []service.Item{first},
			setup: func(q *mocks.MockItemQueries) {
				q.EXPECT().SumRepairCostsByItem(mock.Anything, []uuid.UUID{first.ID}).Return(nil, dbErr)
			},
			wantErr: dbErr,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			tt.setup(store.MockItemQueries)

			got, err := svc.AttachRepairCosts(t.Context(), tt.items)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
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

func TestUnitItemService_FacetCounts(t *testing.T) {
	t.Parallel()

	collection := uuid.Must(uuid.NewV7())
	group := uuid.Must(uuid.NewV7())
	old := facetsToday.AddDate(0, 0, -90)
	neverWornCopy := facetRow(facetRowInput{id: group, group: group, created: old})
	neverWornCopy2 := facetRow(facetRowInput{id: uuid.Must(uuid.NewV7()), group: group, created: old})
	wornYesterday := facetRow(facetRowInput{id: uuid.Must(uuid.NewV7()), created: old})
	wornLongAgo := facetRow(facetRowInput{id: uuid.Must(uuid.NewV7()), created: old})
	fresh := facetRow(facetRowInput{id: uuid.Must(uuid.NewV7()), created: facetsToday.AddDate(0, 0, -5)})

	tests := []struct {
		name     string
		rows     []db.CountWardrobeFacetsRow
		items    []db.ListItemsRow
		lastWorn []db.ListLastWornDatesRow
		err      error
		want     service.FacetCounts
		wantErr  string
	}{
		{
			name: "maps each facet row",
			rows: []db.CountWardrobeFacetsRow{
				{Facet: "archived", Value: "archived", N: 3},
				{Facet: "brand", Value: "Uniqlo", N: 2},
				{Facet: "category", Value: "Tops", N: 58},
				{Facet: "collection", Value: collection.String(), N: 4},
				{Facet: "color_swatch", Value: "Navy", N: 14},
				{Facet: "fit", Value: "good", N: 5},
				{Facet: "fit", Value: "unset", N: 7},
				{Facet: "formality", Value: "none", N: 6},
				{Facet: "is", Value: "at_repair", N: 1},
				{Facet: "is", Value: "draft", N: 2},
				{Facet: "is", Value: "favourite", N: 9},
				{Facet: "is", Value: "in_wash", N: 4},
				{Facet: "material", Value: "Cotton", N: 11},
				{Facet: "pattern", Value: "check", N: 3},
				{Facet: "season", Value: "winter", N: 8},
				{Facet: "size", Value: "letter:M", N: 12},
			},
			want: wantFacetCounts(func(c *service.FacetCounts) {
				c.Archived, c.AtRepair, c.Drafts, c.Favourites, c.InWash = 3, 1, 2, 9, 4
				c.Brand["Uniqlo"] = 2
				c.Category["Tops"] = 58
				c.Collection[collection] = 4
				c.Swatch["Navy"] = 14
				c.Fit[service.FitFilterGood], c.Fit[service.FitFilterUnset] = 5, 7
				c.Formality["none"] = 6
				c.Material["Cotton"] = 11
				c.Pattern["check"] = 3
				c.Season["winter"] = 8
				c.Size["letter:M"] = 12
			}),
		},
		{
			name:  "not worn lately counts copy groups once, skipping recent wears and new items",
			items: []db.ListItemsRow{neverWornCopy, neverWornCopy2, wornYesterday, wornLongAgo, fresh},
			lastWorn: []db.ListLastWornDatesRow{
				{ItemID: wornYesterday.Item.ID, LastWorn: pgtype.Date{Time: facetsToday.AddDate(0, 0, -1), Valid: true}},
				{ItemID: wornLongAgo.Item.ID, LastWorn: pgtype.Date{Time: facetsToday.AddDate(0, 0, -45), Valid: true}},
			},
			want: wantFacetCounts(func(c *service.FacetCounts) { c.NotWorn = 2 }),
		},
		{name: "store error", err: assert.AnError, wantErr: "failed to count wardrobe facets"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			queries := mocks.NewMockItemQueries(t)
			svc := service.NewItemService(service.NewItemServiceInput{
				Queries: queries,
				Now:     func() time.Time { return facetsToday.Add(9 * time.Hour) },
			})
			queries.EXPECT().CountWardrobeFacets(mock.Anything).Return(tt.rows, tt.err)
			queries.EXPECT().ListItems(mock.Anything, false).Return(tt.items, nil).Maybe()
			queries.EXPECT().ListLastWornDates(mock.Anything).Return(tt.lastWorn, nil).Maybe()

			got, err := svc.FacetCounts(t.Context())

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

func TestUnitItemService_UpdateItemOuterwearType(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		category string
		wantType *string
	}{
		{name: "kept on outerwear", category: "Outerwear", wantType: itemPtr("Coat")},
		{name: "dropped on other categories", category: "Tops"},
		{name: "dropped on accessories", category: "Accessories"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			store.EXPECT().UpdateItem(mock.Anything, db.UpdateItemParams{
				SizeExtra: []byte(`[]`),
				ID:        itemID, Name: "Thing", Category: tt.category, OuterwearType: tt.wantType,
				Materials: []byte(`[]`), Seasons: []string{},
			}).Return(db.Item{ID: itemID}, nil)

			_, err := svc.UpdateItem(t.Context(), itemID, service.UpdateItemInput{
				Name: "Thing", Category: tt.category, OuterwearType: "Coat",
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
		store.EXPECT().GetItem(ctx, itemID).Return(db.GetItemRow{Item: db.Item{ID: itemID}}, nil)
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
			return in.Status == service.JobStatusFailed && in.FailureConfirmed && in.ErrorMessage == "Couldn't save this photo. Try again in a moment."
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

		uploads.EXPECT().ListOrdinaryItemUploads(mock.Anything, service.ListOrdinaryItemUploadsInput{UserID: userID, Kinds: []string{service.ItemAnalyzeUploadJobKind, service.ItemImportLinkJobKind, service.ItemPhotoJobKind}, Limit: 20}).Return([]service.JobSnapshot{{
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

		uploads.EXPECT().ListOrdinaryItemUploads(mock.Anything, service.ListOrdinaryItemUploadsInput{UserID: userID, Kinds: []string{service.ItemAnalyzeUploadJobKind, service.ItemImportLinkJobKind, service.ItemPhotoJobKind}, Limit: 20}).Return([]service.JobSnapshot{{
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

	t.Run("should map item photo jobs", func(t *testing.T) {
		t.Parallel()

		svc, _, uploads, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		uploads.EXPECT().ListOrdinaryItemUploads(mock.Anything, service.ListOrdinaryItemUploadsInput{UserID: userID, Kinds: []string{service.ItemAnalyzeUploadJobKind, service.ItemImportLinkJobKind, service.ItemPhotoJobKind}, Limit: 20}).Return([]service.JobSnapshot{{
			ID:      uuid.Must(uuid.NewV7()),
			Kind:    service.ItemPhotoJobKind,
			Label:   "back.png",
			Status:  service.JobStatusCompleted,
			Payload: fmt.Appendf(nil, `{"item_id":"%s","item_name":"Navy Oxford Shirt","source_filename":"back.png","keep_background":true}`, itemID),
			Result:  []byte(`{"photo_url":"/images/items/u/photos/i/back.png","cover":true,"background_kept":true}`),
		}}, nil)

		result, err := svc.ListRecentItemUploads(t.Context(), userID, 0)

		require.NoError(t, err)
		require.Len(t, result, 1)
		assert.Equal(t, "back.png", result[0].SourceFilename)
		assert.Nil(t, result[0].CreatedItem)
		assert.Equal(t, &service.ItemUploadPhoto{ItemID: itemID, ItemName: "Navy Oxford Shirt", KeepBackground: true, PhotoURL: "/images/items/u/photos/i/back.png", Cover: true, BackgroundKept: true}, result[0].Photo)
	})

	t.Run("should map why an item photo job failed", func(t *testing.T) {
		t.Parallel()

		svc, _, uploads, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		uploads.EXPECT().ListOrdinaryItemUploads(mock.Anything, mock.Anything).Return([]service.JobSnapshot{{
			ID: uuid.Must(uuid.NewV7()), Kind: service.ItemPhotoJobKind, Status: service.JobStatusFailed,
			Payload: []byte(`{"item_id":"x","fail_reason":"limit"}`),
		}}, nil)

		result, err := svc.ListRecentItemUploads(t.Context(), userID, 0)

		require.NoError(t, err)
		require.Len(t, result, 1)
		assert.Equal(t, service.ItemPhotoFailLimit, result[0].FailReason)
	})

	t.Run("should return wrapped error when list fails", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		svc, _, uploads, _, _, _, _ := newTestItemService(t)
		userID := uuid.Must(uuid.NewV7())

		uploads.EXPECT().ListOrdinaryItemUploads(mock.Anything, service.ListOrdinaryItemUploadsInput{UserID: userID, Kinds: []string{service.ItemAnalyzeUploadJobKind, service.ItemImportLinkJobKind, service.ItemPhotoJobKind}, Limit: 5}).Return(nil, errors.New("db error"))

		_, err := svc.ListRecentItemUploads(ctx, userID, 5)

		require.EqualError(t, err, "failed to list item uploads: db error")
	})
}

func TestUnitProcessAnalyzeUploadFailureMessages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		image      []byte
		aiErr      error
		attempt    service.JobAttempt
		wantStatus string
		message    string
		permanent  bool
	}{
		{
			name: "unreadable photo fails without retrying", image: []byte("not an image"), attempt: service.JobAttempt{Attempt: 1, MaxAttempts: 5},
			wantStatus: service.JobStatusFailed, message: "Couldn't read that photo. Try a JPG, PNG or WebP.", permanent: true,
		},
		{
			name: "ai failure retries while attempts remain", image: testPNG, aiErr: errors.New("openai: 503"), attempt: service.JobAttempt{Attempt: 4, MaxAttempts: 5},
			wantStatus: service.JobStatusRetrying,
		},
		{
			name: "ai failure fails on the last attempt", image: testPNG, aiErr: errors.New("openai: 503"), attempt: service.JobAttempt{Attempt: 5, MaxAttempts: 5},
			wantStatus: service.JobStatusFailed, message: "AI couldn't tag this photo. Try again, or use Quick Add.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			ctx = service.ContextWithJobAttempt(ctx, tt.attempt)
			svc, _, uploads, photos, _, analyzer, _ := newTestItemService(t)
			jobID := uuid.Must(uuid.NewV7())

			uploads.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{ID: jobID}, nil)
			uploads.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
			photos.EXPECT().GetImage(mock.Anything, "items/source.png").Return(tt.image, "image/png", nil)
			if tt.aiErr != nil {
				analyzer.EXPECT().AnalyzeImage(mock.Anything, mock.Anything).Return(ai.AnalyzeResult{}, tt.aiErr)
			}
			uploads.EXPECT().MarkJobOutcome(mock.Anything, service.MarkJobOutcomeInput{ID: jobID, Status: tt.wantStatus, Message: tt.message}).Return(nil)

			_, err := svc.ProcessAnalyzeUpload(ctx, service.ProcessAnalyzeUploadInput{JobID: jobID, SourceImageKey: "items/source.png"})

			require.Error(t, err)
			assert.Equal(t, tt.permanent, errors.Is(err, service.ErrJobPermanent))
		})
	}
}

func TestUnitAnalyzeUploadCoverSwatch(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, swatch, colour, want string }{
		{name: "photo fills missing swatch", want: "Navy"},
		{name: "valid analysis swatch wins", swatch: "Pink", want: "Pink"},
		{name: "existing colour text still maps to swatch", colour: "olive", want: "Green"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			userID, jobID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			svc, store, uploads, photos, rembg, analyzer, _ := newTestItemService(t)
			cutout := lightnessPNG(t, color.NRGBA{R: 31, G: 42, B: 68, A: 255})
			uploads.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{ID: jobID}, nil)
			uploads.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
			photos.EXPECT().GetImage(mock.Anything, "items/source.png").Return(testPNG, "image/png", nil)
			analyzer.EXPECT().AnalyzeImage(mock.Anything, mock.Anything).Return(ai.AnalyzeResult{Name: "Tee", ColorSwatch: tt.swatch, Color: tt.colour}, nil)
			rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return(cutout, nil)
			store.objects.EXPECT().RecordUploadCandidate(mock.Anything, jobID, mock.Anything).Return(nil)
			photos.EXPECT().UploadImage(mock.Anything, userID, cutout, mock.Anything, "image/png").Return(nil)
			store.transactions.EXPECT().CompleteItemJob(mock.Anything, mock.Anything).Run(func(_ context.Context, in service.CompleteItemJobInput) {
				assert.Equal(t, tt.want, in.Item.ColorSwatch)
			}).Return(service.CompleteItemJobResult{Item: service.Item{ID: uuid.Must(uuid.NewV7())}}, nil)

			_, err := svc.ProcessAnalyzeUpload(ctx, service.ProcessAnalyzeUploadInput{JobID: jobID, SourceImageKey: "items/source.png"})

			require.NoError(t, err)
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
			Name:             "Red T-Shirt",
			Description:      "A bright red t-shirt",
			Category:         "Tops",
			Color:            "Red",
			Brand:            "TestBrand",
			Materials:        []ai.ProductMaterial{{Name: " Cotton ", Percent: pct(100)}, {Name: " "}},
			CareInstructions: []carelabel.Instruction{{Kind: carelabel.DryFlat, Text: "Dry flat"}},
		}, nil)
		rembg.EXPECT().RemoveBackground(mock.Anything, mock.Anything).Return([]byte("clean"), nil)
		photos.EXPECT().UploadImage(mock.Anything, userID, []byte("clean"), mock.Anything, "image/png").Return(nil)
		store.transactions.EXPECT().CompleteItemJob(mock.Anything, mock.MatchedBy(func(input service.CompleteItemJobInput) bool {
			return input.JobID == jobID && input.UserID == userID && input.Item.Name == "Red T-Shirt" && input.Item.Category == "Tops" && strings.HasPrefix(input.Item.ImageURL, "/images/items/")
		})).Run(func(_ context.Context, input service.CompleteItemJobInput) {
			assert.Equal(t, []service.Material{{Name: "Cotton", Percent: pct(100)}}, input.Item.Materials)
			assert.Equal(t, []carelabel.Instruction{{Kind: carelabel.DryFlat, Text: "Dry flat"}}, input.Item.CareInstructions)
		}).Return(service.CompleteItemJobResult{Item: service.Item{
			ID:          itemID,
			UserID:      userID,
			Name:        "Red T-Shirt",
			Description: "A bright red t-shirt",
			Category:    "Tops",
			Brand:       "TestBrand",
			Color:       "Red",
			ImageURL:    "/images/final.png",
		}}, nil)
		store.objects.EXPECT().RecordUploadCandidate(mock.Anything, jobID, mock.MatchedBy(func(key string) bool {
			return strings.HasPrefix(key, fmt.Sprintf("items/%s/", userID)) && key != "items/source.png"
		})).Return(nil)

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
		var candidate string
		store.objects.EXPECT().RecordUploadCandidate(mock.Anything, jobID, mock.Anything).RunAndReturn(func(_ context.Context, _ uuid.UUID, key string) error {
			candidate = key
			return nil
		})
		store.objects.EXPECT().ReleaseUploadCandidate(mock.Anything, mock.MatchedBy(func(key string) bool {
			return key == candidate && key != "items/source.png"
		})).Return(nil)
		uploads.EXPECT().MarkJobOutcome(mock.Anything, service.MarkJobOutcomeInput{
			ID: jobID, Status: service.JobStatusFailed, Message: "Couldn't add this photo. Try again in a moment.",
		}).Return(nil)

		_, err := svc.ProcessAnalyzeUpload(ctx, service.ProcessAnalyzeUploadInput{
			JobID:          jobID,
			SourceImageKey: "items/source.png",
		})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to create analyzed item")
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

func TestUnitItemService_CloneItem(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	cloneID := uuid.Must(uuid.NewV7())
	anchorID := uuid.Must(uuid.NewV7())
	srcKey := fmt.Sprintf("items/%s/src.webp", userID)
	acquired := time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)
	price := &service.Money{Minor: 4500, Currency: "GBP"}
	src := db.Item{
		ID: itemID, Name: "Tote", Description: itemPtr("Canvas"), Category: "Accessories", Brand: itemPtr("B"), Color: itemPtr("Red"), ColorSwatch: itemPtr("Pattern"), SizeSystem: itemPtr("letter"), SizeValue: itemPtr("M"), SizeExtra: []byte(`[{"system":"other","value":"Medium"}]`), SizeFit: itemPtr("true"), SizeFitNote: itemPtr("Roomy"),
		ImageUrl: itemPtr(fmt.Sprintf("/images/%s", srcKey)), PriceMinor: &price.Minor, Currency: &price.Currency, SourceUrl: itemPtr("https://shop.test/tote"),
		AccessoryType: itemPtr("Bag"), Materials: []byte(`[{"name":"Canvas"}]`), WashingDetails: itemPtr("Hand wash"),
		AcquiredOn: pgtype.Date{Time: acquired, Valid: true}, WearCount: 7, ArchivedAt: pgtype.Timestamptz{Time: acquired, Valid: true},
		LaundryThreshold: itemPtr(int32(6)), OutdoorLayer: itemPtr(true), Favourite: true, Seasons: []string{"summer", "autumn"},
	}
	isCopyKey := mock.MatchedBy(func(key string) bool {
		return strings.HasPrefix(key, fmt.Sprintf("items/%s/", userID)) && strings.HasSuffix(key, ".webp") && key != srcKey
	})
	wantCloneInput := func(withPhoto bool, groupID uuid.UUID) any {
		return mock.MatchedBy(func(in service.CreateCopiesInput) bool {
			if in.UserID != userID || in.SourceID != itemID || in.GroupID != groupID || len(in.Items) != 1 {
				return false
			}
			item := in.Items[0]
			if item.Name != "Tote" || item.Description != "Canvas" || item.Category != "Accessories" ||
				item.Brand != "B" || item.Color != "Red" || item.AccessoryType != "Bag" || item.WashingDetails != "Hand wash" {
				return false
			}
			if item.GroupID == nil || *item.GroupID != groupID {
				return false
			}
			if !assert.ObjectsAreEqual([]service.Material{{Name: "Canvas"}}, item.Materials) {
				return false
			}
			if withPhoto {
				return item.ImageURL != "" && strings.HasPrefix(item.ImageURL, "/images/items/") && item.ImageURL != *src.ImageUrl
			}
			return item.ImageURL == ""
		})
	}

	tests := []struct {
		name    string
		setup   func(*mocks.MockItemQueries, *mocks.MockItemTransactions, *mocks.MockImageStorage)
		wantErr error
	}{
		{
			name: "copies fields and the photo to a new key",
			setup: func(store *mocks.MockItemQueries, tx *mocks.MockItemTransactions, photos *mocks.MockImageStorage) {
				expectItemWithPhotos(store, src, nil)
				photos.EXPECT().GetImage(mock.Anything, srcKey).Return([]byte("img"), "image/webp", nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, []byte("img"), isCopyKey, "image/webp").Return(nil)
				tx.EXPECT().CreateCopies(mock.Anything, wantCloneInput(true, itemID)).Return([]service.Item{{ID: cloneID}}, nil)
			},
		},
		{
			name: "item without photo copies nothing",
			setup: func(store *mocks.MockItemQueries, tx *mocks.MockItemTransactions, _ *mocks.MockImageStorage) {
				noPhoto := src
				noPhoto.ImageUrl = nil
				expectItemWithPhotos(store, noPhoto, nil)
				tx.EXPECT().CreateCopies(mock.Anything, wantCloneInput(false, itemID)).Return([]service.Item{{ID: cloneID}}, nil)
			},
		},
		{
			name: "joins the existing group under the same name",
			setup: func(store *mocks.MockItemQueries, tx *mocks.MockItemTransactions, photos *mocks.MockImageStorage) {
				grouped := src
				grouped.GroupID = uuid.NullUUID{UUID: anchorID, Valid: true}
				expectItemWithPhotos(store, grouped, nil)
				photos.EXPECT().GetImage(mock.Anything, srcKey).Return([]byte("img"), "image/webp", nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, []byte("img"), isCopyKey, "image/webp").Return(nil)
				tx.EXPECT().CreateCopies(mock.Anything, wantCloneInput(true, anchorID)).Return([]service.Item{{ID: cloneID}}, nil)
			},
		},
		{
			name: "missing item",
			setup: func(store *mocks.MockItemQueries, _ *mocks.MockItemTransactions, _ *mocks.MockImageStorage) {
				store.EXPECT().GetItem(mock.Anything, itemID).Return(db.GetItemRow{}, pgx.ErrNoRows)
			},
			wantErr: service.ErrItemNotFound,
		},
		{
			name: "photo read failure creates nothing",
			setup: func(store *mocks.MockItemQueries, _ *mocks.MockItemTransactions, photos *mocks.MockImageStorage) {
				expectItemWithPhotos(store, src, nil)
				photos.EXPECT().GetImage(mock.Anything, srcKey).Return(nil, "", assert.AnError)
			},
			wantErr: assert.AnError,
		},
		{
			name: "create failure removes the copied photo",
			setup: func(store *mocks.MockItemQueries, tx *mocks.MockItemTransactions, photos *mocks.MockImageStorage) {
				expectItemWithPhotos(store, src, nil)
				photos.EXPECT().GetImage(mock.Anything, srcKey).Return([]byte("img"), "image/webp", nil)
				photos.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, isCopyKey, "image/webp").Return(nil)
				tx.EXPECT().CreateCopies(mock.Anything, wantCloneInput(true, itemID)).Return(nil, assert.AnError)
				photos.EXPECT().DeleteImage(mock.Anything, isCopyKey).Return(nil)
			},
			wantErr: assert.AnError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, photos, _, _, _ := newTestItemService(t)
			tt.setup(store.MockItemQueries, store.transactions, photos)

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

func TestUnitItemService_ListCopies(t *testing.T) {
	t.Parallel()

	groupID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	copyID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name  string
		group *uuid.UUID
		setup func(*mocks.MockItemQueries)
		want  []string
	}{
		{
			name: "no group returns nil",
		},
		{
			name:  "grouped returns all copies",
			group: &groupID,
			setup: func(store *mocks.MockItemQueries) {
				store.EXPECT().ListCopies(mock.Anything, groupID).Return([]db.ListCopiesRow{
					{Item: db.Item{ID: itemID, Name: "Tee", Category: "Tops"}, LaundryThreshold: 6},
					{Item: db.Item{ID: copyID, Name: "Tee (copy)", Category: "Tops"}, LaundryThreshold: 6},
				}, nil)
			},
			want: []string{"Tee", "Tee (copy)"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			if tt.setup != nil {
				tt.setup(store.MockItemQueries)
			}

			got, err := svc.ListCopies(t.Context(), tt.group)
			require.NoError(t, err)
			require.Len(t, got, len(tt.want))
			for i, name := range tt.want {
				assert.Equal(t, name, got[i].Name)
			}
		})
	}
}

func TestUnitGroupCopies(t *testing.T) {
	t.Parallel()

	anchor := uuid.Must(uuid.NewV7())
	copyID := uuid.Must(uuid.NewV7())
	single := uuid.Must(uuid.NewV7())
	group := anchor

	tests := []struct {
		name    string
		items   []service.Item
		wantIDs []uuid.UUID
		want    []int
	}{
		{
			name: "collapses a group to the anchor",
			items: []service.Item{
				{ID: copyID, Name: "Tee (copy)", GroupID: &group},
				{ID: anchor, Name: "Tee", GroupID: &group},
			},
			wantIDs: []uuid.UUID{anchor},
			want:    []int{2},
		},
		{
			name: "singles pass through and groups collapse",
			items: []service.Item{
				{ID: single, Name: "Jeans"},
				{ID: copyID, Name: "Tee (copy)", GroupID: &group},
				{ID: anchor, Name: "Tee", GroupID: &group},
			},
			wantIDs: []uuid.UUID{single, anchor},
			want:    []int{0, 2},
		},
		{
			name: "missing anchor falls back to the first copy",
			items: []service.Item{
				{ID: copyID, Name: "Tee (copy)", GroupID: &group},
				{ID: uuid.Must(uuid.NewV7()), Name: "Tee 2", GroupID: &group},
			},
			wantIDs: []uuid.UUID{copyID},
			want:    []int{2},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.GroupCopies(tt.items)
			require.Len(t, got, len(tt.want))
			for i, item := range got {
				assert.Equal(t, tt.want[i], item.CopyCount)
				assert.Equal(t, tt.wantIDs[i], item.ID)
			}
		})
	}
}

func TestUnitItemService_SearchItems(t *testing.T) {
	t.Parallel()

	filter := service.ItemFilter{Query: "nike", Category: "Tops"}
	params := db.SearchItemsParams{Terms: []string{"nike"}, Category: itemPtr("Tops")}
	itemID := uuid.Must(uuid.NewV7())
	rows := []db.SearchItemsRow{{Item: db.Item{ID: itemID, Name: "Tee"}, LaundryThreshold: 5}}

	tests := []struct {
		name     string
		filter   service.ItemFilter
		params   db.SearchItemsParams
		storeErr error
		rows     []db.SearchItemsRow
	}{
		{name: "returns store results", filter: filter, params: params, rows: rows},
		{
			name:   "passes every missing field",
			filter: service.ItemFilter{Missing: []service.MissingField{service.MissingSize, service.MissingPhoto, service.MissingMaterials}},
			params: db.SearchItemsParams{Terms: []string{}, MissingSize: true, MissingPhoto: true, MissingMaterials: true},
			rows:   rows,
		},
		{
			name:   "passes only the listed missing fields",
			filter: service.ItemFilter{Missing: []service.MissingField{service.MissingPhoto}},
			params: db.SearchItemsParams{Terms: []string{}, MissingPhoto: true},
			rows:   rows,
		},
		{name: "wraps store error", filter: filter, params: params, storeErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			store.EXPECT().SearchItems(mock.Anything, tt.params).Return(tt.rows, tt.storeErr)

			got, err := svc.SearchItems(t.Context(), tt.filter)
			if tt.storeErr != nil {
				require.ErrorIs(t, err, tt.storeErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []service.Item{{ID: itemID, Name: "Tee", Laundry: service.Laundry{Threshold: 5}, Seasons: []string{}}}, got)
		})
	}
}

func TestUnitParseMissingFields(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		values  []string
		want    []service.MissingField
		wantErr error
	}{
		{name: "none", values: nil, want: nil},
		{name: "every field", values: []string{"size", "photo", "materials"}, want: []service.MissingField{service.MissingSize, service.MissingPhoto, service.MissingMaterials}},
		{name: "trims, lowercases and drops repeats", values: []string{" Photo ", "photo"}, want: []service.MissingField{service.MissingPhoto}},
		{name: "unknown field", values: []string{"size", "price"}, wantErr: service.ErrUnknownMissingField},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := service.ParseMissingFields(tt.values)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitItemService_ListItemFilterValues(t *testing.T) {
	t.Parallel()

	values := service.ItemFilterValues{Brands: []string{"Nike"}, Swatches: []string{"Navy", "White"}, Sizes: []service.Size{{System: service.SizeUK, Value: "9"}, {System: service.SizeLetter, Value: "M"}}}
	rows := []db.ListItemFilterValuesRow{{Facet: "brand", Value: "Nike"}, {Facet: "color_swatch", Value: "White"}, {Facet: "color_swatch", Value: "Navy"}, {Facet: "size", Value: "letter:M"}, {Facet: "size", Value: "uk:9"}, {Facet: "size", Value: "garbage"}}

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
		store.objects.EXPECT().RecordUploadCandidate(mock.Anything, jobID, mock.Anything).Return(nil)
		store.transactions.EXPECT().CompleteItemJob(mock.Anything, mock.Anything).Return(service.CompleteItemJobResult{Item: service.Item{ID: itemID, Name: "Tee"}}, nil)

		_, err := svc.ProcessAnalyzeUpload(ctx, service.ProcessAnalyzeUploadInput{
			JobID:          jobID,
			SourceImageKey: "items/source.png",
			KeepBackground: true,
		})
		require.NoError(t, err)
	})
}

func TestUnitItemService_ItemFromRowArchivedNote(t *testing.T) {
	t.Parallel()

	t.Run("maps note", func(t *testing.T) {
		t.Parallel()
		item := service.ItemFromRow(db.Item{ArchivedNote: itemPtr("sold on Vinted")})
		assert.Equal(t, "sold on Vinted", item.ArchivedNote)
	})

	t.Run("nil note is empty", func(t *testing.T) {
		t.Parallel()
		item := service.ItemFromRow(db.Item{})
		assert.Equal(t, "", item.ArchivedNote)
	})
}

func TestUnitItemService_ItemFromRowInWashSince(t *testing.T) {
	t.Parallel()

	since := time.Date(2026, 12, 20, 9, 30, 0, 0, time.UTC)
	tests := []struct {
		name string
		row  db.Item
		want *time.Time
	}{
		{name: "maps the timestamp", row: db.Item{InWash: true, InWashSince: pgtype.Timestamptz{Time: since, Valid: true}}, want: &since},
		{name: "null stays nil", row: db.Item{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, service.ItemFromRow(tt.row).InWashSince)
		})
	}
}

type itemTestPersistence struct {
	*mocks.MockItemQueries
	transactions *mocks.MockItemTransactions
	objects      *mocks.MockUploadObjectRecorder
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
	objects := mocks.NewMockUploadObjectRecorder(t)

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
		Jobs:    jobs,
		Objects: objects,
	}), itemTestPersistence{MockItemQueries: queries, transactions: transactions, objects: objects}, uploads, photos, rembg, analyzer, jobs
}

func expectItemWithPhotos(queries *mocks.MockItemQueries, item db.Item, photos []db.ListItemPhotosRow) {
	queries.EXPECT().GetItem(mock.Anything, item.ID).Return(db.GetItemRow{Item: item}, nil).Once()
	queries.EXPECT().ListItemPhotos(mock.Anything, item.ID).Return(photos, nil).Once()
	queries.EXPECT().SumRepairCostsByItem(mock.Anything, []uuid.UUID{item.ID}).Return(nil, nil).Once()
}

func itemPtr[T any](value T) *T {
	return &value
}

var facetsToday = time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

type facetRowInput struct {
	id, group uuid.UUID
	created   time.Time
}

func facetRow(in facetRowInput) db.ListItemsRow {
	item := db.Item{ID: in.id, Name: in.id.String(), Category: "Tops", CreatedAt: pgtype.Timestamptz{Time: in.created, Valid: true}}
	if in.group != uuid.Nil {
		item.GroupID = uuid.NullUUID{UUID: in.group, Valid: true}
	}
	return db.ListItemsRow{Item: item}
}

func wantFacetCounts(set func(*service.FacetCounts)) service.FacetCounts {
	c := service.FacetCounts{
		Category: map[string]int{}, Swatch: map[string]int{}, Brand: map[string]int{}, Material: map[string]int{},
		Size: map[string]int{}, Season: map[string]int{}, Formality: map[string]int{}, Pattern: map[string]int{},
		Collection: map[uuid.UUID]int{},
		Fit:        map[service.FitFilter]int{service.FitFilterGood: 0, service.FitFilterPoor: 0, service.FitFilterUnset: 0},
	}
	set(&c)
	return c
}
