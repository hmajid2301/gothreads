package handlers_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	servicemocks "gothreads/internal/service/mocks"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitWardrobeHandler_ShowHome(t *testing.T) {
	t.Parallel()

	today := todayUTC()
	cutoff := today.AddDate(0, 0, -service.NotWornDays)
	userID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	outfits := []service.Outfit{{ID: outfitID, Name: "City Commute"}}
	planned := &service.OutfitDay{Day: today, OutfitID: outfitID, OutfitName: "City Commute", Status: service.OutfitDayPlanned}
	wornDay := &service.OutfitDay{Day: today, OutfitID: outfitID, OutfitName: "City Commute", Status: service.OutfitDayWorn}
	dirty := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt", Category: "Tops", Laundry: service.Laundry{WearsSinceWash: 3, Threshold: 3}}
	draft := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Imported Jacket", Category: "Outerwear", IsDraft: true}
	unworn := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Rain Coat", Category: "Outerwear"}
	london := &service.Location{Name: "London, England, United Kingdom", Latitude: 51.5}
	rainy := service.WeatherReport{
		Location: london,
		Weather:  &service.Weather{Code: 61, TempMin: 6, TempMax: 10, PrecipChance: 45},
	}
	rainOutfit := service.Outfit{
		ID:    uuid.Must(uuid.NewV7()),
		Name:  "Raincoat Look",
		Items: []service.Item{{Name: "Raincoat", Category: "Outerwear"}},
	}
	rainCandidates := []service.Outfit{
		{ID: uuid.Must(uuid.NewV7()), Name: "Never", Items: []service.Item{{Name: "Tee", Category: "Tops"}}},
		{ID: uuid.Must(uuid.NewV7()), Name: "Old A", LastWorn: today.AddDate(0, 0, -50)},
		{ID: uuid.Must(uuid.NewV7()), Name: "Old B", LastWorn: today.AddDate(0, 0, -40)},
		{ID: uuid.Must(uuid.NewV7()), Name: "Old C", LastWorn: today.AddDate(0, 0, -30)},
		{ID: uuid.Must(uuid.NewV7()), Name: "Boots", LastWorn: today.AddDate(0, 0, -20), Items: []service.Item{{Name: "Desert Boots", Category: "Shoes"}}},
	}
	drafts9 := make([]service.Item, 9)
	for i := range drafts9 {
		drafts9[i] = service.Item{ID: uuid.Must(uuid.NewV7()), Name: fmt.Sprintf("Draft %d", i), IsDraft: true}
	}

	tests := []struct {
		name       string
		setup      func(m wardrobeMocks)
		wantStatus int
		want       []string
		missing    []string
	}{
		{
			name: "chips show only non-zero counts and link to filters",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{dirty, draft, unworn}, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, cutoff, "", 20).Return(nil, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(map[uuid.UUID]time.Time{
					dirty.ID: today,
					draft.ID: today,
				}, nil)
			},
			wantStatus: http.StatusOK,
			want: []string{
				"🫧 1 to wash", `href="/wardrobe?due=1"`,
				"🧺 1 draft", `href="/wardrobe?filter=drafts"`,
				"👕 1 not worn lately", `href="/wardrobe?notworn=1"`,
			},
			missing: []string{"Recent Items", "Quick Actions", "Due for a wash", "Not worn in 30+ days"},
		},
		{
			name: "no weather location renders the page with an empty season",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(outfits, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, cutoff, "", 20).Return([]service.Outfit{
					{ID: outfitID, Name: "City Commute", LastWorn: today.AddDate(0, 0, -44)},
				}, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want: []string{
				"What are you wearing?", `id="today-card"`, "Or change to", "City Commute", "Last worn 44 days ago",
			},
			missing: []string{"°C"},
		},
		{
			name: "empty wardrobe hides alternatives and chips",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, cutoff, "", 20).Return(nil, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{"Build your first outfit", `href="/outfits/new"`, "What are you wearing?"},
			missing: []string{
				"Or change to", "Suggest an outfit for today",
				`href="/wardrobe?due=1"`, `href="/wardrobe?filter=drafts"`, `href="/wardrobe?notworn=1"`,
			},
		},
		{
			name: "worn today shows worn state and count",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(outfits, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, cutoff, "", 20).Return(nil, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(wornDay, nil)
				m.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, Name: "City Commute", WornCount: 3}, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want: []string{
				"Worn today ✓", "Worn 3×", "City Commute", "Swap a piece", "Change outfit",
				fmt.Sprintf(`hx-get="/calendar/days/%s/edit"`, today.Format(time.DateOnly)),
			},
			missing: []string{"Mark as worn", "Planned today"},
		},
		{
			name: "planned today shows planned state and mark as worn",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(outfits, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, cutoff, "", 20).Return(nil, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(planned, nil)
				m.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, Name: "City Commute", WornCount: 1}, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want: []string{
				"Planned today", "Mark as worn", "Worn 1×",
				fmt.Sprintf(`hx-post="/calendar/days/%s/worn"`, today.Format(time.DateOnly)),
			},
			missing: []string{"Worn today ✓"},
		},
		{
			name: "weather location sets season and rain promotes an alternative",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(outfits, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(rainy, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, cutoff, service.CurrentSeason(today, london.Latitude), 20).
					Return([]service.Outfit{rainOutfit}, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want: []string{
				"London", "Rain, 6–10°C, 45% chance of rain. What are you wearing?",
				"Or change to", "Raincoat Look", "Has an outer layer, for rain",
			},
			missing: []string{"England", "United Kingdom"},
		},
		{
			name: "weather error falls back to the question",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, assert.AnError)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, cutoff, "", 20).Return(nil, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{"What are you wearing?"},
			missing:    []string{"°C"},
		},
		{
			name: "not worn list error still renders the page",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(outfits, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, cutoff, "", 20).Return(nil, assert.AnError)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{`id="today-card"`, "✨ Suggest an outfit for today"},
			missing:    []string{"Or change to"},
		},
		{
			name: "get outfit error shows zero worn count",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(outfits, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, cutoff, "", 20).Return(nil, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(wornDay, nil)
				m.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{}, assert.AnError)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{"Worn today ✓", "Worn 0×", "City Commute"},
		},
		{
			name: "outfit list error still renders the empty state",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, assert.AnError)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, cutoff, "", 20).Return(nil, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{"Build your first outfit"},
		},
		{
			name: "calendar errors still render the page",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(outfits, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, cutoff, "", 20).Return(nil, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, assert.AnError)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{`id="today-card"`, "Suggest an outfit for today"},
			missing:    []string{"Mark as worn"},
		},
		{
			name: "last worn error hides the not worn chip",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{unworn}, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, cutoff, "", 20).Return(nil, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusOK,
			want:       []string{`id="today-card"`},
			missing:    []string{`href="/wardrobe?notworn=1"`},
		},
		{
			name: "rain promotes a rain-ready candidate ranked past the first three",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(outfits, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{
					Weather: &service.Weather{PrecipChance: 45},
				}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, cutoff, "", 20).Return(rainCandidates, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{"Or change to", "Boots", "Has boots, for rain"},
		},
		{
			name: "draft chip counts all drafts and pluralises",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(drafts9, nil)
				m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, cutoff, "", 20).Return(nil, nil)
				m.calendar.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{"🧺 9 drafts", `href="/wardrobe?filter=drafts"`},
			missing:    []string{"🧺 1 draft", "🧺 8 draft", `href="/wardrobe?notworn=1"`},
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
			tt.setup(m)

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
		body := w.Body.String()
		for _, s := range []string{
			"Shirt",
			">Wardrobe</h1>",
			`x-show="view === 'type'" x-cloak`,
			`x-show="view === 'grid'" x-cloak`,
			`view: &#39;type&#39;`,
			`data-shelf="Tops"`,
			`id="wardrobe-results"`,
			`href="/wardrobe/analysis"`,
			`form="wardrobe-filters"`,
		} {
			assert.Contains(t, body, s)
		}
		assert.Contains(t, beforeWardrobeSections(t, body), `name="q"`)
		assert.NotContains(t, wardrobeGridSection(t, body), `name="q"`)
		assert.NotContains(t, body, `id="wardrobe-stats"`)
	})

	t.Run("shows shelves instead of stats", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name           string
			items          []service.Item
			want           []string
			missing        []string
			emptyStateCopy string
		}{
			{
				name:  "empty wardrobe still shows every category shelf",
				items: []service.Item{},
				want: []string{
					`data-shelf="Tops"`, `data-shelf="Dresses"`, `data-shelf="Accessories"`,
					"+ Add Tops", "+ Add Dresses", "0 items", "Your wardrobe is empty",
				},
				missing:        []string{`id="wardrobe-stats"`, "Most worn", "Least worn", "Add prices to your items", "Avg cost / wear"},
				emptyStateCopy: "Your wardrobe is empty",
			},
			{
				name: "items land on their category shelf",
				items: []service.Item{
					{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"},
					{ID: uuid.Must(uuid.NewV7()), Name: "Boots", Category: "Shoes"},
				},
				want:    []string{`data-shelf="Tops"`, "Tee", `data-shelf="Shoes"`, "Boots", "+ Add Accessories", "2 items"},
				missing: []string{`id="wardrobe-stats"`, "Most worn", "Least worn"},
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
				if tt.emptyStateCopy != "" {
					assert.Contains(t, beforeWardrobeSections(t, body), tt.emptyStateCopy, "empty state must be visible in the default shelves view")
					assert.NotContains(t, wardrobeGridSection(t, body), tt.emptyStateCopy, "empty state must not be hidden inside the grid section")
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
		name           string
		url            string
		archived       []service.Item
		want           []string
		missing        []string
		gridMissing    []string
		emptyStateCopy string
	}{
		{
			name: "closet hides archived and links to them", url: "/wardrobe", archived: archived,
			want:        []string{"Active Tee", `>Wardrobe</h1>`, `href="/wardrobe?archived=1"`, "Show archived (1)"},
			missing:     []string{`id="wardrobe-stats"`, "60.00"},
			gridMissing: []string{"Old Coat"},
		},
		{
			name: "archived view lists only archived", url: "/wardrobe?archived=1", archived: archived,
			want:        []string{"Old Coat", ">Archived</h1>", `href="/wardrobe"`, `aria-current="page"`},
			missing:     []string{"My closet", `id="wardrobe-stats"`, "60.00"},
			gridMissing: []string{"Active Tee", "Wear it today"},
		},
		{
			name: "no archived items hides the chip", url: "/wardrobe",
			missing: []string{"Show archived"},
		},
		{
			name: "empty archived view", url: "/wardrobe?archived=1",
			want:           []string{"Nothing archived", "Back to closet"},
			emptyStateCopy: "Nothing archived",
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
			if tt.emptyStateCopy != "" {
				assert.Contains(t, beforeWardrobeSections(t, body), tt.emptyStateCopy, "empty state must be visible in the default shelves view")
				assert.NotContains(t, wardrobeGridSection(t, body), tt.emptyStateCopy, "empty state must not be hidden inside the grid section")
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
		name           string
		url            string
		wantFilter     service.ItemFilter
		results        []service.Item
		want           []string
		gridMissing    []string
		emptyStateCopy string
	}{
		{
			name:        "query params filter the grid",
			url:         "/wardrobe?q=+nike+&category=Tops&brand=Nike&color=Black&size=uk:9&material=Wool",
			wantFilter:  service.ItemFilter{Query: "nike", Category: "Tops", Brand: "Nike", Color: "Black", Size: &service.Size{System: service.SizeUK, Value: "9"}, Material: "Wool"},
			results:     match,
			want:        []string{"Nike Tee", "1 item", `view: &#39;grid&#39;`, `x-show="view === 'grid'" x-cloak`, `id="wardrobe-results"`},
			gridMissing: []string{"Jeans"},
		},
		{
			name:       "malformed size is ignored",
			url:        "/wardrobe?size=garbage&q=nike",
			wantFilter: service.ItemFilter{Query: "nike"},
			results:    active,
			want:       []string{"Nike Tee", "Jeans"},
		},
		{
			name:       "unknown size system is ignored",
			url:        "/wardrobe?size=foo:1&q=nike",
			wantFilter: service.ItemFilter{Query: "nike"},
			results:    active,
			want:       []string{"Nike Tee", "Jeans"},
		},
		{
			name:       "empty size value is ignored",
			url:        "/wardrobe?size=uk:&q=nike",
			wantFilter: service.ItemFilter{Query: "nike"},
			results:    active,
			want:       []string{"Nike Tee", "Jeans"},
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
			name:           "archived view searches archived items",
			url:            "/wardrobe?archived=1&q=coat",
			wantFilter:     service.ItemFilter{Query: "coat", Archived: true},
			results:        []service.Item{},
			want:           []string{"No matches", `href="/wardrobe?archived=1"`},
			emptyStateCopy: "No matches",
		},
		{
			name:           "no results shows clear filters",
			url:            "/wardrobe?q=sandals",
			wantFilter:     service.ItemFilter{Query: "sandals"},
			results:        []service.Item{},
			want:           []string{"No matches", "Clear filters", `href="/wardrobe"`, "0 items"},
			gridMissing:    []string{"Nike Tee", "Jeans"},
			emptyStateCopy: "No matches",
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
			if tt.emptyStateCopy != "" {
				assert.Contains(t, beforeWardrobeSections(t, body), tt.emptyStateCopy, "empty state must not be hidden inside the grid section")
				assert.NotContains(t, wardrobeGridSection(t, body), tt.emptyStateCopy)
			}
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
				`hx-push-url="true"`, `hx-select-oob="#wardrobe-count, #active-filters, #filters-count, #wardrobe-empty-state, #wardrobe-shelves"`,
				`hx-select-oob="#wardrobe-count, #wardrobe-empty-state, #wardrobe-shelves"`, `id="wardrobe-shelves"`, `role="search"`,
				`hx-trigger="input changed delay:300ms from:#wardrobe-search, change, submit"`,
				`@item-upload-completed.window=`, `hx-push-url="false"`, `hx-include="closest form"`, `hx-sync="closest form:abort"`,
				`id="wardrobe-results"`, `name="q"`, `form="wardrobe-filters"`, `id="wardrobe-search"`, `type="search"`,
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

func TestUnitWardrobe_UploadRedirect(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name         string
		url          string
		setup        func(*mocks.MockItemService)
		wantStatus   int
		wantLocation string
	}{
		{
			name:         "upload query redirects to the add page",
			url:          "/wardrobe?upload=1",
			wantStatus:   http.StatusSeeOther,
			wantLocation: "/items/new",
		},
		{
			name: "plain wardrobe still renders",
			url:  "/wardrobe",
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				s.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
				s.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return(nil, nil)
				s.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)
			},
			wantStatus: http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, itemSvc, _ := setupWardrobeTest(t)
			if tt.setup != nil {
				tt.setup(itemSvc)
			}
			w := httptest.NewRecorder()
			handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, tt.url, nil, userID))

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantLocation != "" {
				assert.Equal(t, tt.wantLocation, w.Header().Get("Location"))
			}
		})
	}
}

type wardrobeMocks struct {
	items    *mocks.MockItemService
	outfits  *mocks.MockOutfitService
	calendar *mocks.MockCalendarService
	lastWorn *mocks.MockLastWornLister
	weather  *servicemocks.MockTodayWeather
}

func setupWardrobeHandler(t *testing.T) (*handlers.WardrobeHandler, wardrobeMocks) {
	t.Helper()

	m := wardrobeMocks{
		items:    mocks.NewMockItemService(t),
		outfits:  mocks.NewMockOutfitService(t),
		calendar: mocks.NewMockCalendarService(t),
		lastWorn: mocks.NewMockLastWornLister(t),
		weather:  servicemocks.NewMockTodayWeather(t),
	}
	handler := handlers.NewWardrobeHandler(handlers.NewWardrobeHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Service:  m.items,
		Outfits:  m.outfits,
		Calendar: m.calendar,
		LastWorn: m.lastWorn,
		Weather:  m.weather,
	})
	return handler, m
}

func setupHomeHandler(t *testing.T) (*handlers.WardrobeHandler, wardrobeMocks) {
	t.Helper()

	handler, m := setupWardrobeHandler(t)
	m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil).Maybe()
	m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil).Maybe()
	m.outfits.EXPECT().ListNotWornLately(mock.Anything, mock.Anything, mock.Anything, 20).Return(nil, nil).Maybe()
	return handler, m
}

func setupWardrobeTest(t *testing.T) (*handlers.WardrobeHandler, *mocks.MockItemService, *mocks.MockOutfitService) {
	t.Helper()

	handler, m := setupWardrobeHandler(t)
	return handler, m.items, m.outfits
}

func beforeWardrobeSections(t *testing.T, html string) string {
	t.Helper()

	prefix, _, ok := strings.Cut(html, `<section id="wardrobe-shelves"`)
	require.True(t, ok, "missing shelves section")
	return prefix
}

func wardrobeGridSection(t *testing.T, html string) string {
	t.Helper()

	_, rest, ok := strings.Cut(html, `<section x-show="view === 'grid'"`)
	require.True(t, ok, "missing grid section")
	grid, _, ok := strings.Cut(rest, "</section>")
	require.True(t, ok, "unterminated grid section")
	return grid
}

func todayUTC() time.Time {
	y, mo, d := time.Now().UTC().Date()
	return time.Date(y, mo, d, 0, 0, 0, 0, time.UTC)
}
