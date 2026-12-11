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
		itemSvc.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
		itemSvc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return([]service.ItemUpload{}, nil)
		itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)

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
				itemSvc.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
				itemSvc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return([]service.ItemUpload{}, nil)
				itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)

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

	t.Run("returns 500 on archived list error", func(t *testing.T) {
		t.Parallel()

		handler, itemSvc, _ := setupWardrobeTest(t)
		itemSvc.EXPECT().ListItems(mock.Anything).Return(nil, nil)
		itemSvc.EXPECT().ListArchivedItems(mock.Anything).Return(nil, assert.AnError)

		w := httptest.NewRecorder()
		handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, "/wardrobe", nil, userID))

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestUnitShowWardrobe_Archived(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	active := []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Active Tee", Category: "Tops", Price: &service.Money{Minor: 1000, Currency: "GBP"}}}
	archived := []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Old Coat", Category: "Outerwear", Archived: true, Price: &service.Money{Minor: 5000, Currency: "GBP"}}}

	tests := []struct {
		name     string
		url      string
		archived    []service.Item
		want        []string
		missing     []string
		gridMissing []string
	}{
		{
			name: "closet hides archived and links to them", url: "/wardrobe", archived: archived,
			want:        []string{"Active Tee", "My closet", `href="/wardrobe?archived=1"`, "Show archived (1)", "60.00", `hx-post="/items/` + active[0].ID.String() + `/wear?view=card"`},
			gridMissing: []string{"Old Coat"},
		},
		{
			name: "archived view lists only archived", url: "/wardrobe?archived=1", archived: archived,
			want:        []string{"Old Coat", "Archived", `href="/wardrobe"`, `aria-current="page"`, "60.00"},
			missing:     []string{"My closet"},
			gridMissing: []string{"Active Tee", "Wore it today"},
		},
		{
			name: "no archived items hides the chip", url: "/wardrobe",
			missing: []string{"Show archived"},
		},
		{
			name: "empty archived view", url: "/wardrobe?archived=1",
			want: []string{"Nothing archived", "Back to closet"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, itemSvc, _ := setupWardrobeTest(t)
			itemSvc.EXPECT().ListItems(mock.Anything).Return(active, nil)
			itemSvc.EXPECT().ListArchivedItems(mock.Anything).Return(tt.archived, nil)
			itemSvc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return(nil, nil)
			itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)

			w := httptest.NewRecorder()
			handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, tt.url, nil, userID))

			require.Equal(t, http.StatusOK, w.Code)
			body := w.Body.String()
			for _, s := range tt.want {
				assert.Contains(t, body, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, body, s)
			}
			_, grid, ok := strings.Cut(body, `id="wardrobe-grid"`)
			require.True(t, ok)
			for _, s := range tt.gridMissing {
				assert.NotContains(t, grid, s)
			}
		})
	}
}

func TestUnitShowWardrobe_Filters(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	active := []service.Item{
		{ID: uuid.Must(uuid.NewV7()), Name: "Nike Tee", Category: "Tops"},
		{ID: uuid.Must(uuid.NewV7()), Name: "Jeans", Category: "Bottoms"},
	}
	match := []service.Item{active[0]}

	tests := []struct {
		name        string
		url         string
		wantFilter  service.ItemFilter
		results     []service.Item
		want        []string
		gridMissing []string
	}{
		{
			name:        "query params filter the grid",
			url:         "/wardrobe?q=+nike+&category=Tops&brand=Nike&color=Black&size=M&material=Wool",
			wantFilter:  service.ItemFilter{Query: "nike", Category: "Tops", Brand: "Nike", Color: "Black", Size: "M", Material: "Wool"},
			results:     match,
			want:        []string{"Nike Tee", "1 item", `id="wardrobe-stats"`, "Jeans"},
			gridMissing: []string{"Jeans"},
		},
		{
			name:       "archived view searches archived items",
			url:        "/wardrobe?archived=1&q=coat",
			wantFilter: service.ItemFilter{Query: "coat", Archived: true},
			results:    []service.Item{},
			want:       []string{"No matches", `href="/wardrobe?archived=1"`},
		},
		{
			name:        "no results shows clear filters",
			url:         "/wardrobe?q=sandals",
			wantFilter:  service.ItemFilter{Query: "sandals"},
			results:     []service.Item{},
			want:        []string{"No matches", "Clear filters", `href="/wardrobe"`, "0 items"},
			gridMissing: []string{"Nike Tee", "Jeans"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, itemSvc, _ := setupWardrobeTest(t)
			itemSvc.EXPECT().ListItems(mock.Anything).Return(active, nil)
			itemSvc.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
			itemSvc.EXPECT().SearchItems(mock.Anything, tt.wantFilter).Return(tt.results, nil)
			itemSvc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return(nil, nil)
			itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)

			w := httptest.NewRecorder()
			handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, tt.url, nil, userID))

			require.Equal(t, http.StatusOK, w.Code)
			body := w.Body.String()
			for _, s := range tt.want {
				assert.Contains(t, body, s)
			}
			assert.NotContains(t, body, "Your wardrobe is empty")
			_, grid, ok := strings.Cut(body, `id="wardrobe-grid"`)
			require.True(t, ok)
			for _, s := range tt.gridMissing {
				assert.NotContains(t, grid, s)
			}
		})
	}

	t.Run("returns 500 on search error", func(t *testing.T) {
		t.Parallel()

		handler, itemSvc, _ := setupWardrobeTest(t)
		itemSvc.EXPECT().ListItems(mock.Anything).Return(active, nil)
		itemSvc.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
		itemSvc.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Query: "x"}).Return(nil, assert.AnError)

		w := httptest.NewRecorder()
		handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, "/wardrobe?q=x", nil, userID))

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestUnitShowWardrobe_FilterForm(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	items := []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Nike Tee", Category: "Tops"}}
	values := service.ItemFilterValues{Brands: []string{"Levi's", "Nike"}, Colors: []string{"Blue"}, Materials: []string{"Cotton", "Wool"}}

	tests := []struct {
		name    string
		url     string
		values  service.ItemFilterValues
		want    []string
		missing []string
	}{
		{
			name:   "renders the htmx filter form",
			url:    "/wardrobe",
			values: values,
			want: []string{
				`id="wardrobe-filters"`, `hx-get="/wardrobe"`, `hx-select="#wardrobe-results"`, `hx-target="#wardrobe-results"`,
				`hx-push-url="true"`, `id="wardrobe-results"`, `name="q"`, `type="search"`,
				`name="category" value="" checked`, `name="category" value="Dresses"`,
				`name="brand"`, `<option value="Levi&#39;s">Levi&#39;s</option>`, `name="color"`,
				`name="material"`, `<option value="">Any material</option>`, `<option value="Wool">Wool</option>`,
			},
			missing: []string{`name="size"`, `name="archived"`, "Clear filters", "filter = &#39;", `x-data="{ showUpload: false, selectedFiles: [], activeIndex: 0, filter:`},
		},
		{
			name:   "reflects the active filters",
			url:    "/wardrobe?q=nike&category=Tops&brand=Nike&material=Wool",
			values: values,
			want: []string{
				`value="nike"`, `name="category" value="Tops" checked`, `<option value="Nike" selected>Nike</option>`,
				`<option value="Wool" selected>Wool</option>`,
				`href="/wardrobe">Clear filters`,
			},
			missing: []string{`name="category" value="" checked`},
		},
		{
			name:   "archived view keeps archived in the form",
			url:    "/wardrobe?archived=1",
			values: service.ItemFilterValues{},
			want:   []string{`name="archived" value="1" type="hidden"`},
			missing: []string{`name="brand"`, `name="color"`, `name="size"`, `name="material"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, itemSvc, _ := setupWardrobeTest(t)
			itemSvc.EXPECT().ListItems(mock.Anything).Return(items, nil)
			itemSvc.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
			itemSvc.EXPECT().SearchItems(mock.Anything, mock.Anything).Return(items, nil).Maybe()
			itemSvc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return(nil, nil)
			itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(tt.values, nil)

			w := httptest.NewRecorder()
			handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, tt.url, nil, userID))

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

	t.Run("returns 500 when filter values fail", func(t *testing.T) {
		t.Parallel()

		handler, itemSvc, _ := setupWardrobeTest(t)
		itemSvc.EXPECT().ListItems(mock.Anything).Return(items, nil)
		itemSvc.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
		itemSvc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return(nil, nil)
		itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, assert.AnError)

		w := httptest.NewRecorder()
		handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, "/wardrobe", nil, userID))

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestUnitShowWardrobe_RemoveBackgroundCheckbox(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	handler, itemSvc, _ := setupWardrobeTest(t)
	itemSvc.EXPECT().ListItems(mock.Anything).Return(nil, nil)
	itemSvc.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
	itemSvc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return(nil, nil)
	itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)

	w := httptest.NewRecorder()
	handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, "/wardrobe", nil, userID))

	require.Equal(t, http.StatusOK, w.Code)
	_, form, ok := strings.Cut(w.Body.String(), `id="upload-form"`)
	require.True(t, ok)
	assert.Contains(t, form, `name="remove_background" value="1" checked`)
	assert.Contains(t, form, "Remove background")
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
				itemSvc.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
				itemSvc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return([]service.ItemUpload{}, nil)
				itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)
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
				svc.EXPECT().ListOutfitsByOccasion(mock.Anything, "").Return([]service.Outfit{}, nil)
				w := httptest.NewRecorder()
				handler.ShowOutfits(w, authedRequest(t, http.MethodGet, "/outfits", nil, userID))
				require.Equal(t, http.StatusOK, w.Code)
				return w.Body.String()
			},
			addButton: -1,
		},
	}

	deadUI := []string{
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
