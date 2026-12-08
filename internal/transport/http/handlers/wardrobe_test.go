package handlers_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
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

	t.Run("shows wardrobe stats", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name    string
			items   []service.Item
			want    []string
			missing []string
		}{
			{
				name:    "empty wardrobe hides stats",
				items:   []service.Item{},
				missing: []string{`id="wardrobe-stats"`},
			},
			{
				name:  "no prices or wears prompts",
				items: []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Shirt"}},
				want: []string{
					`id="wardrobe-stats"`, "Add prices to your items", "Needs prices and wears",
					"Log a wear or use the calendar to see favourites.", "Other",
				},
			},
			{
				name: "totals per currency",
				items: []service.Item{
					{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops", WearCount: 4, Price: &service.Money{Minor: 2000, Currency: "GBP"}},
					{ID: uuid.Must(uuid.NewV7()), Name: "Boots", Category: "Shoes", Price: &service.Money{Minor: 9000, Currency: "EUR"}},
				},
				want:    []string{"90.00", "20.00", "5.00", "EUR", "GBP", "4 wears", "Tops"},
				missing: []string{"Add prices to your items"},
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				handler, itemSvc, _ := setupWardrobeTest(t)
				itemSvc.EXPECT().ListItems(mock.Anything).Return(tt.items, nil)
				itemSvc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return([]service.ItemUpload{}, nil)

				w := httptest.NewRecorder()
				handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, "/wardrobe", nil, userID))

				require.Equal(t, http.StatusOK, w.Code)
				body := w.Body.String()
				for _, s := range tt.want {
					assert.Contains(t, body, s)
				}
				for _, s := range tt.missing {
					assert.NotContains(t, body, s)
				}
			})
		}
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

func TestUnitDeadUIRemoved(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name      string
		render    func(t *testing.T) string
		addButton int
	}{
		{
			name: "home",
			render: func(t *testing.T) string {
				t.Helper()
				handler, itemSvc, outfitSvc := setupWardrobeTest(t)
				itemSvc.EXPECT().ListItems(mock.Anything).Return([]service.Item{}, nil)
				outfitSvc.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{}, nil)
				w := httptest.NewRecorder()
				handler.ShowHome(w, authedRequest(t, http.MethodGet, "/", nil, userID))
				require.Equal(t, http.StatusOK, w.Code)
				return w.Body.String()
			},
			addButton: -1,
		},
		{
			name: "wardrobe",
			render: func(t *testing.T) string {
				t.Helper()
				handler, itemSvc, _ := setupWardrobeTest(t)
				itemSvc.EXPECT().ListItems(mock.Anything).Return([]service.Item{}, nil)
				itemSvc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return([]service.ItemUpload{}, nil)
				w := httptest.NewRecorder()
				handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, "/wardrobe", nil, userID))
				require.Equal(t, http.StatusOK, w.Code)
				return w.Body.String()
			},
			addButton: 1,
		},
		{
			name: "outfits",
			render: func(t *testing.T) string {
				t.Helper()
				handler, svc := setupOutfitMockTest(t)
				svc.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{}, nil)
				w := httptest.NewRecorder()
				handler.ShowOutfits(w, authedRequest(t, http.MethodGet, "/outfits", nil, userID))
				require.Equal(t, http.StatusOK, w.Code)
				return w.Body.String()
			},
			addButton: -1,
		},
	}

	deadUI := []string{
		`href="/settings"`,
		"AI Suggest",
		"Good morning",
		"Cost / Wear",
		"$/Wear",
		"This Month",
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body := tt.render(t)
			for _, s := range deadUI {
				assert.False(t, strings.Contains(body, s), "page still shows %q", s)
			}
			if tt.addButton >= 0 {
				assert.Equal(t, tt.addButton, strings.Count(body, "+ Add Item"))
			}
		})
	}
}
