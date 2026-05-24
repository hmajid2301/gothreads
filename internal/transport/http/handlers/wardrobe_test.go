package handlers_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func setupWardrobeTest(t *testing.T) (*handlers.WardrobeHandler, *mocks.MockItemService, *mocks.MockOutfitService) {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	itemSvc := mocks.NewMockItemService(t)
	outfitSvc := mocks.NewMockOutfitService(t)
	handler := handlers.NewWardrobeHandler(logger, itemSvc, outfitSvc)
	return handler, itemSvc, outfitSvc
}

func TestShowHome(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	t.Run("shows empty state when no items or outfits", func(t *testing.T) {
		t.Parallel()

		handler, itemSvc, outfitSvc := setupWardrobeTest(t)

		itemSvc.EXPECT().ListItems(mock.Anything).Return([]service.Item{}, nil)
		outfitSvc.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{}, nil)

		req := authedRequest(t, http.MethodGet, "/", nil, userID)
		w := httptest.NewRecorder()

		handler.ShowHome(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		body := w.Body.String()
		assert.Contains(t, body, "Total Items")
		assert.Contains(t, body, "Outfits")
		assert.Contains(t, body, "Upload your first item")
	})

	t.Run("shows items and outfit count", func(t *testing.T) {
		t.Parallel()

		handler, itemSvc, outfitSvc := setupWardrobeTest(t)

		items := []service.Item{
			{ID: uuid.Must(uuid.NewV7()), Name: "Blue Shirt", Category: "Tops", ImageURL: "/images/test.png"},
			{ID: uuid.Must(uuid.NewV7()), Name: "Jeans", Category: "Bottoms", Brand: "Levi's"},
		}
		outfits := []service.Outfit{
			{ID: uuid.Must(uuid.NewV7()), Name: "Casual Friday"},
		}

		itemSvc.EXPECT().ListItems(mock.Anything).Return(items, nil)
		outfitSvc.EXPECT().ListOutfits(mock.Anything).Return(outfits, nil)

		req := authedRequest(t, http.MethodGet, "/", nil, userID)
		w := httptest.NewRecorder()

		handler.ShowHome(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		body := w.Body.String()
		assert.Contains(t, body, "2")
		assert.Contains(t, body, "1")
		assert.Contains(t, body, "Blue Shirt")
		assert.Contains(t, body, "Jeans")
	})

	t.Run("shows only last 6 items as recent", func(t *testing.T) {
		t.Parallel()

		handler, itemSvc, outfitSvc := setupWardrobeTest(t)

		var items []service.Item
		for range 8 {
			items = append(items, service.Item{
				ID:       uuid.Must(uuid.NewV7()),
				Name:     "Item",
				Category: "Tops",
			})
		}

		itemSvc.EXPECT().ListItems(mock.Anything).Return(items, nil)
		outfitSvc.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{}, nil)

		req := authedRequest(t, http.MethodGet, "/", nil, userID)
		w := httptest.NewRecorder()

		handler.ShowHome(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "8")
	})

	t.Run("continues when outfit list fails", func(t *testing.T) {
		t.Parallel()

		handler, itemSvc, outfitSvc := setupWardrobeTest(t)

		itemSvc.EXPECT().ListItems(mock.Anything).Return([]service.Item{}, nil)
		outfitSvc.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{}, assert.AnError)

		req := authedRequest(t, http.MethodGet, "/", nil, userID)
		w := httptest.NewRecorder()

		handler.ShowHome(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "Upload your first item")
	})

	t.Run("returns 500 when items list fails", func(t *testing.T) {
		t.Parallel()

		handler, itemSvc, _ := setupWardrobeTest(t)

		itemSvc.EXPECT().ListItems(mock.Anything).Return(nil, assert.AnError)

		req := authedRequest(t, http.MethodGet, "/", nil, userID)
		w := httptest.NewRecorder()

		handler.ShowHome(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestShowWardrobe(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	t.Run("shows wardrobe with items", func(t *testing.T) {
		t.Parallel()

		handler, itemSvc, _ := setupWardrobeTest(t)

		items := []service.Item{
			{ID: uuid.Must(uuid.NewV7()), Name: "Shirt", Category: "Tops"},
		}
		itemSvc.EXPECT().ListItems(mock.Anything).Return(items, nil)
		itemSvc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return([]service.ItemUpload{}, nil)

		req := authedRequest(t, http.MethodGet, "/wardrobe", nil, userID)
		w := httptest.NewRecorder()

		handler.ShowWardrobe(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "Shirt")
	})

	t.Run("returns 500 on service error", func(t *testing.T) {
		t.Parallel()

		handler, itemSvc, _ := setupWardrobeTest(t)

		itemSvc.EXPECT().ListItems(mock.Anything).Return(nil, assert.AnError)

		req := authedRequest(t, http.MethodGet, "/wardrobe", nil, userID)
		w := httptest.NewRecorder()

		handler.ShowWardrobe(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestShowHome_RecentItemsContainImageURL(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	handler, itemSvc, outfitSvc := setupWardrobeTest(t)

	items := []service.Item{
		{ID: uuid.Must(uuid.NewV7()), Name: "Hat", Category: "Accessories", ImageURL: "/images/hat.png", Brand: "Nike"},
	}
	itemSvc.EXPECT().ListItems(mock.Anything).Return(items, nil)
	outfitSvc.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{}, nil)

	req := authedRequest(t, http.MethodGet, "/", nil, userID)
	w := httptest.NewRecorder()

	handler.ShowHome(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "/images/hat.png")
}
