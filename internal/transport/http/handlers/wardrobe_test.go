package handlers_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitWardrobeHandler_ShowHome(t *testing.T) {
	t.Parallel()

	today := todayUTC()
	userID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	outfits := []service.Outfit{{ID: outfitID, Name: "City Commute"}}
	planned := &service.OutfitDay{Day: today, OutfitID: outfitID, OutfitName: "City Commute", Status: service.OutfitDayPlanned}
	dirty := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt", Category: "Tops", Laundry: service.Laundry{WearsSinceWash: 3, Threshold: 3}}
	unworn := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Rain Coat", Category: "Outerwear"}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var eight []service.Item
	for _, i := range []int{6, 4, 2, 0, 7, 5, 3, 1} {
		category := "Tops"
		if i%2 == 1 {
			category = "Shoes"
		}
		eight = append(eight, service.Item{
			ID: uuid.Must(uuid.NewV7()), Name: fmt.Sprintf("Item %d", i), Category: category,
			CreatedAt: base.Add(time.Duration(i) * time.Hour),
		})
	}

	tests := []struct {
		name          string
		setup         func(m wardrobeMocks)
		lastWorn      func(m wardrobeMocks)
		wantStatus    int
		want          []string
		missing       []string
		wantRecent    []string
		wantReminders []string
	}{
		{
			name: "drafts render above quick actions",
			setup: func(m wardrobeMocks) {
				draftItem := service.Item{ID: outfitID, Name: "Imported Jacket", IsDraft: true}
				m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{draftItem}, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListDraftOutfits(mock.Anything, int32(8)).Return([]service.Outfit{{ID: outfitID, IsDraft: true, Items: []service.Item{{Name: "Tee", Category: "Tops", ImageURL: "/images/tee.webp"}}}}, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want: []string{
				`id="home-drafts"`,
				">Drafts<",
				"Imported Jacket",
				fmt.Sprintf(`href="/items/%s/edit"`, outfitID),
				fmt.Sprintf(`href="/outfits/%s/edit"`, outfitID),
				"Untitled draft",
				`src="/images/tee.webp?w=`,
				`href="/wardrobe?filter=drafts"`,
				`href="/outfits?tab=drafts"`,
			},
		},
		{
			name: "draft outfit error still renders the page",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListDraftOutfits(mock.Anything, int32(8)).Return(nil, assert.AnError)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			missing:    []string{`id="home-drafts"`},
		},
		{
			name: "empty wardrobe",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{"Upload your first item", "Build your first outfit"},
			missing:    []string{"Total Items", `id="home-drafts"`},
		},
		{
			name: "planned today offers mark as worn",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(outfits, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(planned, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{"City Commute", "Mark as worn"},
		},
		{
			name: "nothing today lists recent outfits from the last 30 days",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(outfits, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
				m.calendar.EXPECT().ListRange(mock.Anything, today.AddDate(0, 0, -30), today).
					Return([]service.OutfitDay{{Day: today.AddDate(0, 0, -2), OutfitID: outfitID, OutfitName: "City Commute"}}, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{`aria-label="Recent outfits"`, ">City Commute</button>"},
		},
		{
			name: "calendar errors still render the page",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(outfits, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, assert.AnError)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusOK,
			want:       []string{`id="today-card"`, "Dress with AI"},
			missing:    []string{"Mark as worn", `aria-label="Recent outfits"`},
		},
		{
			name: "outfit list error still renders the page",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, assert.AnError)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{"Upload your first item"},
		},
		{
			name: "recent items are the newest six",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(eight, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantRecent: []string{"Item 7", "Item 6", "Item 5", "Item 4", "Item 3", "Item 2"},
		},
		{
			name: "due and unworn items are listed",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{dirty, unworn}, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
			},
			lastWorn: func(m wardrobeMocks) {
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(map[uuid.UUID]time.Time{dirty.ID: today}, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{"Due for a wash", "Not worn in 30+ days", "Never worn"},
		},
		{
			name: "tied reminders keep the newest six in each list",
			setup: func(m wardrobeMocks) {
				items := slices.Clone(eight)
				for i := range items {
					items[i].Laundry = service.Laundry{WearsSinceWash: 3, Threshold: 3}
				}
				m.items.EXPECT().ListItems(mock.Anything).Return(items, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
			},
			lastWorn: func(m wardrobeMocks) {
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus:    http.StatusOK,
			wantReminders: []string{"Item 7", "Item 6", "Item 5", "Item 4", "Item 3", "Item 2"},
		},
		{
			name: "last worn error hides the unworn list",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{dirty, unworn}, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
			},
			lastWorn: func(m wardrobeMocks) {
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusOK,
			want:       []string{"Due for a wash"},
			missing:    []string{"Not worn in 30+ days"},
		},
		{
			name: "item list error is a 500",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, m := setupWardrobeHandler(t)
			if tt.lastWorn == nil {
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil).Maybe()
			} else {
				tt.lastWorn(m)
			}
			tt.setup(m)
			m.outfits.EXPECT().ListDraftOutfits(mock.Anything, int32(8)).Return(nil, nil).Maybe()

			req := authedRequest(t, http.MethodGet, "/", nil, userID)
			w := httptest.NewRecorder()
			handler.ShowHome(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, w.Body.String(), s)
			}
			if tt.wantRecent != nil {
				_, recent, _ := strings.Cut(w.Body.String(), "Recent Items")
				matches := regexp.MustCompile(`text-text truncate text-sm font-semibold">([^<]+)</p>`).FindAllStringSubmatch(recent, -1)
				names := make([]string, len(matches))
				for i, match := range matches {
					names[i] = match[1]
				}
				assert.Equal(t, tt.wantRecent, names)
			}
			if tt.wantReminders != nil {
				for _, title := range []string{"Due for a wash", "Not worn in 30+ days"} {
					_, rest, found := strings.Cut(w.Body.String(), title+"</h2>")
					require.True(t, found, "missing reminder section %q", title)
					section, _, _ := strings.Cut(rest, "</section>")
					matches := regexp.MustCompile(`>(Item \d+)</(?:a|span)>`).FindAllStringSubmatch(section, -1)
					var names []string
					for _, match := range matches {
						names = append(names, match[1])
					}
					assert.Equal(t, tt.wantReminders, names, title)
				}
			}
		})
	}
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
		name        string
		url         string
		archived    []service.Item
		want        []string
		missing     []string
		gridMissing []string
	}{
		{
			name: "closet hides archived and links to them", url: "/wardrobe", archived: archived,
			want:        []string{"Active Tee", "My closet", `href="/wardrobe?archived=1"`, "Show archived (1)", "60.00"},
			gridMissing: []string{"Old Coat"},
		},
		{
			name: "archived view lists only archived", url: "/wardrobe?archived=1", archived: archived,
			want:        []string{"Old Coat", "Archived", `href="/wardrobe"`, `aria-current="page"`, "60.00"},
			missing:     []string{"My closet"},
			gridMissing: []string{"Active Tee", "Wear it today"},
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
		{ID: uuid.Must(uuid.NewV7()), Name: "Nike Tee", Category: "Tops", Laundry: service.Laundry{WearsSinceWash: 3, Threshold: 3}},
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
			name:        "due filter keeps items due for a wash",
			url:         "/wardrobe?due=1",
			wantFilter:  service.ItemFilter{Due: true},
			results:     active,
			want:        []string{"Due for a wash", "Nike Tee", "1 item", `name="due" value="1"`},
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
				`hx-push-url="true"`, `hx-select-oob="#wardrobe-count, #active-filters, #filters-count"`,
				`@item-upload-completed.window=`, `hx-push-url="false"`, `hx-include="closest form"`, `hx-sync="closest form:abort"`,
				`id="wardrobe-results"`, `name="q"`, `type="search"`,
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
			name:    "archived view keeps archived in the form",
			url:     "/wardrobe?archived=1",
			values:  service.ItemFilterValues{},
			want:    []string{`name="archived" value="1" type="hidden"`},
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
	handler, m := setupHomeHandler(t)

	items := []service.Item{
		{ID: uuid.Must(uuid.NewV7()), Name: "Hat", Category: "Accessories", ImageURL: "/images/hat.png", Brand: "Nike"},
	}
	m.items.EXPECT().ListItems(mock.Anything).Return(items, nil)
	m.outfits.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{}, nil)
	m.calendar.EXPECT().GetDay(mock.Anything, mock.Anything).Return(nil, nil)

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
				handler, m := setupHomeHandler(t)
				m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{}, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return([]service.Outfit{}, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, mock.Anything).Return(nil, nil)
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
				svc.EXPECT().FilterOutfits(mock.Anything, service.OutfitFilter{}).Return([]service.Outfit{}, nil)
				svc.EXPECT().ListTagCounts(mock.Anything).Return(nil, nil)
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

type wardrobeMocks struct {
	items    *mocks.MockItemService
	outfits  *mocks.MockOutfitService
	calendar *mocks.MockCalendarService
	lastWorn *mocks.MockLastWornLister
}

func setupWardrobeHandler(t *testing.T) (*handlers.WardrobeHandler, wardrobeMocks) {
	t.Helper()

	m := wardrobeMocks{
		items:    mocks.NewMockItemService(t),
		outfits:  mocks.NewMockOutfitService(t),
		calendar: mocks.NewMockCalendarService(t),
		lastWorn: mocks.NewMockLastWornLister(t),
	}
	handler := handlers.NewWardrobeHandler(handlers.NewWardrobeHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Service:  m.items,
		Outfits:  m.outfits,
		Calendar: m.calendar,
		LastWorn: m.lastWorn,
	})
	return handler, m
}

func setupHomeHandler(t *testing.T) (*handlers.WardrobeHandler, wardrobeMocks) {
	t.Helper()

	handler, m := setupWardrobeHandler(t)
	m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil).Maybe()
	m.outfits.EXPECT().ListDraftOutfits(mock.Anything, int32(8)).Return(nil, nil).Maybe()
	return handler, m
}

func setupWardrobeTest(t *testing.T) (*handlers.WardrobeHandler, *mocks.MockItemService, *mocks.MockOutfitService) {
	t.Helper()

	handler, m := setupWardrobeHandler(t)
	return handler, m.items, m.outfits
}

func todayUTC() time.Time {
	y, mo, d := time.Now().UTC().Date()
	return time.Date(y, mo, d, 0, 0, 0, 0, time.UTC)
}
