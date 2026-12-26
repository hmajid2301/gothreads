package handlers_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

type errorReader struct{}

func (errorReader) Read(p []byte) (n int, err error) { return 0, io.ErrUnexpectedEOF }
func (errorReader) Close() error                     { return nil }

func setupOutfitMockTest(t *testing.T) (*handlers.OutfitHandler, *mocks.MockOutfitService, *mocks.MockBuilderWeather) {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := mocks.NewMockOutfitService(t)
	weather := mocks.NewMockBuilderWeather(t)
	handler := handlers.NewOutfitHandler(logger, svc).WithWeather(weather)
	return handler, svc, weather
}

func boolPtr(b bool) *bool { return &b }

func TestShowOutfits(t *testing.T) {
	t.Parallel()

	season := service.CurrentSeason(todayUTC(), 51.5)
	seasonLabel := service.SeasonLabel(season)

	tests := []struct {
		name        string
		query       string
		withWeather bool
		wantFilter  service.OutfitFilter
		outfits     []service.Outfit
		err         error
		wantStatus  int
		wantInBody  []string
		notInBody   []string
		checkItems  bool
		items       []service.Item
		itemsErr    error
	}{
		{
			name:        "defaults to this season sorted by longest since worn",
			withWeather: true,
			wantFilter:  service.OutfitFilter{SeasonNow: season, Sort: service.SortLongestWorn, Ratings: true},
			outfits:     []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Office Fit", Tags: []string{"work"}}},
			wantStatus:  http.StatusOK,
			wantInBody:  []string{"Office Fit", "· 1", seasonLabel},
		},
		{
			name:       "all tab shows everything",
			query:      "?tab=all",
			wantFilter: service.OutfitFilter{Sort: service.SortLongestWorn, Ratings: true},
			outfits:    []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Office Fit"}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Office Fit", "· 1"},
		},
		{
			name:       "favourites sets the filter",
			query:      "?fav=1",
			wantFilter: service.OutfitFilter{Favourite: true, Sort: service.SortLongestWorn, Ratings: true},
			outfits:    []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Office", Favourite: true}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Office", `name="fav" value="1" checked`},
		},
		{
			name:       "archived tab shows only archived outfits",
			query:      "?archived=1",
			wantFilter: service.OutfitFilter{Sort: service.SortLongestWorn, Ratings: true, Archived: boolPtr(true)},
			outfits:    []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Sold Fit", Archived: true}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Sold Fit", `name="archived" value="1"`, "Archived"},
		},
		{
			name:       "sort is parsed",
			query:      "?tab=all&sort=worn",
			wantFilter: service.OutfitFilter{Sort: service.SortMostWorn, Ratings: true},
			outfits:    []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Office"}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Office"},
		},
		{
			name:       "tag is lowercased",
			query:      "?tab=all&tag=Work",
			wantFilter: service.OutfitFilter{Tags: []string{"work"}, Sort: service.SortLongestWorn, Ratings: true},
			outfits:    []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Office", Tags: []string{"work"}}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Office", "#work"},
		},
		{
			name:       "repeated tags select several",
			query:      "?tab=all&tag=work&tag=Date%20Night&tag=work&tag=",
			wantFilter: service.OutfitFilter{Tags: []string{"work", "date night"}, Sort: service.SortLongestWorn, Ratings: true},
			outfits:    []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Office", Tags: []string{"work"}}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Office"},
		},
		{
			name:       "q defaults to best match",
			query:      "?tab=all&q=%20navy%20",
			wantFilter: service.OutfitFilter{Q: "navy", Sort: service.SortBestMatch, Ratings: true},
			outfits:    []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Office"}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Office"},
		},
		{
			name:       "q keeps an explicit sort",
			query:      "?tab=all&q=navy&sort=newest",
			wantFilter: service.OutfitFilter{Q: "navy", Sort: service.SortNewest, Ratings: true},
			outfits:    []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Office"}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Office"},
		},
		{
			name:       "rail facets set the filter",
			query:      "?tab=all&notworn=1&never=1&photo=1&swatch=Navy&formality=smart",
			wantFilter: service.OutfitFilter{NotWornLately: true, NeverWorn: true, HasPhoto: true, Swatch: "Navy", Formality: "smart", Sort: service.SortLongestWorn, Ratings: true},
			outfits:    []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Office"}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Office"},
		},
		{
			name:       "a season pick replaces the in-season view",
			query:      "?season=summer",
			wantFilter: service.OutfitFilter{Season: "summer", Sort: service.SortLongestWorn, Ratings: true},
			outfits:    []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Office"}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Office", `name="season" value="summer" checked`},
		},
		{
			name:        "an unknown season is ignored",
			query:       "?season=monsoon",
			withWeather: true,
			wantFilter:  service.OutfitFilter{SeasonNow: season, Sort: service.SortLongestWorn, Ratings: true},
			outfits:     []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Office"}},
			wantStatus:  http.StatusOK,
			wantInBody:  []string{"Office"},
		},
		{
			name:       "favourites tab keeps the other facets",
			query:      "?fav=1&tag=work",
			wantFilter: service.OutfitFilter{Favourite: true, Tags: []string{"work"}, Sort: service.SortLongestWorn, Ratings: true},
			outfits:    []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Office", Favourite: true}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Office"},
		},
		{
			name:       "favourites with the all tab",
			query:      "?tab=all&fav=1",
			wantFilter: service.OutfitFilter{Favourite: true, Sort: service.SortLongestWorn, Ratings: true},
			outfits:    []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Office", Favourite: true}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Office"},
		},
		{
			name:       "empty wardrobe links to item creation instead of the builder",
			wantFilter: service.OutfitFilter{Sort: service.SortLongestWorn, Ratings: true},
			checkItems: true,
			wantStatus: http.StatusOK,
			wantInBody: []string{"Add an item", `href="/items/new"`},
			notInBody:  []string{`href="/outfits/new"`},
		},
		{
			name:       "items are available to build with",
			query:      "?tab=all",
			wantFilter: service.OutfitFilter{Sort: service.SortLongestWorn, Ratings: true},
			checkItems: true,
			items:      []service.Item{{Name: "Shirt", Category: "Tops"}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Create an outfit", `href="/outfits/new"`},
			notInBody:  []string{"Add an item", ">+ New<"},
		},
		{
			name:       "wardrobe lookup errors do not claim the wardrobe is empty",
			wantFilter: service.OutfitFilter{Sort: service.SortLongestWorn, Ratings: true},
			checkItems: true,
			itemsErr:   assert.AnError,
			wantStatus: http.StatusOK,
			wantInBody: []string{"Create an outfit"},
			notInBody:  []string{"Add an item"},
		},
		{
			name:       "empty favourites explains itself",
			query:      "?fav=1",
			wantFilter: service.OutfitFilter{Favourite: true, Sort: service.SortLongestWorn, Ratings: true},
			wantStatus: http.StatusOK,
			wantInBody: []string{"No matching outfits", "Show all outfits"},
			notInBody:  []string{"Add an item", "Create an outfit"},
		},
		{
			name:        "service error",
			withWeather: true,
			wantFilter:  service.OutfitFilter{SeasonNow: season, Sort: service.SortLongestWorn, Ratings: true},
			err:         assert.AnError,
			wantStatus:  http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, weather := setupOutfitMockTest(t)
			if tt.wantFilter.Archived == nil {
				tt.wantFilter.Archived = boolPtr(false)
			}
			svc.EXPECT().BrowseOutfits(mock.Anything, tt.wantFilter).Return(service.OutfitBrowse{Outfits: tt.outfits}, tt.err)
			if tt.checkItems {
				svc.EXPECT().ListItemsForBuilder(mock.Anything).Return(tt.items, tt.itemsErr).Once()
			}
			if tt.withWeather {
				weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{Location: &service.Location{Latitude: 51.5}}, nil)
			} else {
				weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil).Maybe()
			}

			req := authedRequest(t, http.MethodGet, "/outfits"+tt.query, nil, uuid.Must(uuid.NewV7()))
			w := httptest.NewRecorder()

			handler.ShowOutfits(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestShowOutfitBuilder(t *testing.T) {
	t.Parallel()

	t.Run("renders builder page", func(t *testing.T) {
		t.Parallel()

		handler, svc, _ := setupOutfitMockTest(t)

		svc.EXPECT().ListItemsForBuilder(mock.Anything).Return([]service.Item{
			{ID: uuid.Must(uuid.NewV7()), Name: "Shirt", Category: "Tops"},
		}, nil)
		svc.EXPECT().ListTagCounts(mock.Anything).Return([]service.TagCount{{Tag: "work", N: 3}, {Tag: "casual", N: 1}}, nil)

		req := authedRequest(t, http.MethodGet, "/outfits/new", nil, uuid.Must(uuid.NewV7()))
		w := httptest.NewRecorder()

		handler.ShowOutfitBuilder(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		body := w.Body.String()
		assert.Contains(t, body, "Shirt")
		for _, want := range []string{
			`aria-pressed="false"`,
			`role="group" aria-label="Tops items"`,
			`for="outfit-name"`,
			`for="outfit-description"`,
			`for="outfit-tags"`,
			`addTag(&#34;work&#34;)`,
			`addTag(&#34;date night&#34;)`,
			`aria-label="Back to outfits"`,
			`hx-get="/weather/today"`,
		} {
			assert.Contains(t, body, want)
		}
	})

	t.Run("preselects items passed in the query", func(t *testing.T) {
		t.Parallel()

		handler, svc, _ := setupOutfitMockTest(t)
		shirt := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Shirt", Category: "Tops"}
		jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Jeans", Category: "Bottoms"}
		svc.EXPECT().ListItemsForBuilder(mock.Anything).Return([]service.Item{shirt, jeans}, nil)
		svc.EXPECT().ListTagCounts(mock.Anything).Return(nil, nil)

		url := fmt.Sprintf("/outfits/new?items=%s,not-a-uuid,%s", shirt.ID, uuid.Must(uuid.NewV7()))
		w := httptest.NewRecorder()
		handler.ShowOutfitBuilder(w, authedRequest(t, http.MethodGet, url, nil, uuid.Must(uuid.NewV7())))

		assert.Equal(t, http.StatusOK, w.Code)
		body := w.Body.String()
		assert.Contains(t, body, "data-selected=")
		assert.Contains(t, body, fmt.Sprintf("&#34;id&#34;:&#34;%s&#34;", shirt.ID))
		assert.Contains(t, body, "setSelectedItems(JSON.parse($el.dataset.selected))")
		assert.Equal(t, 1, strings.Count(body, "&#34;name&#34;:&#34;"))
	})

	t.Run("returns 500 on service error", func(t *testing.T) {
		t.Parallel()

		handler, svc, _ := setupOutfitMockTest(t)

		svc.EXPECT().ListItemsForBuilder(mock.Anything).Return([]service.Item(nil), assert.AnError)

		req := authedRequest(t, http.MethodGet, "/outfits/new", nil, uuid.Must(uuid.NewV7()))
		w := httptest.NewRecorder()

		handler.ShowOutfitBuilder(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestCreateOutfit(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		body       string
		setupMock  func(*mocks.MockOutfitService)
		wantStatus int
		wantToast  bool
	}{
		{
			name: "success",
			body: url.Values{"name": {"Weekend"}, "item_ids": {itemID.String()}}.Encode(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().CreateOutfit(mock.Anything, userID, mock.MatchedBy(func(input service.CreateOutfitInput) bool {
					return input.Name == "Weekend"
				})).Return(service.Outfit{
					ID:        outfitID,
					Name:      "Weekend",
					Items:     []service.Item{{ID: itemID}},
					CreatedAt: time.Now(),
				}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:       "malformed form",
			body:       "name=%zz",
			setupMock:  func(svc *mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name: "empty name lets the service name it",
			body: url.Values{"name": {"  "}, "item_ids": {itemID.String()}}.Encode(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().CreateOutfit(mock.Anything, userID, mock.MatchedBy(func(input service.CreateOutfitInput) bool {
					return input.Name == ""
				})).Return(service.Outfit{ID: outfitID, Name: "Coat + Tee"}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "empty item ids are ignored",
			body: url.Values{"name": {"Weekend"}, "item_ids": {"", itemID.String()}}.Encode(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().CreateOutfit(mock.Anything, userID, mock.MatchedBy(func(input service.CreateOutfitInput) bool {
					return len(input.ItemIDs) == 1 && input.ItemIDs[0] == itemID
				})).Return(service.Outfit{ID: outfitID, Name: "Weekend"}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:       "validation error no items",
			body:       url.Values{"name": {"Test"}}.Encode(),
			setupMock:  func(svc *mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name: "invalid item id",
			body: url.Values{"name": {"Test"}, "item_ids": {"not-a-uuid"}}.Encode(),
			setupMock: func(svc *mocks.MockOutfitService) {
			},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name: "service invalid outfit error",
			body: url.Values{"name": {"Weekend"}, "item_ids": {itemID.String()}}.Encode(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().CreateOutfit(mock.Anything, userID, mock.Anything).Return(service.Outfit{}, service.ErrInvalidOutfit)
			},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name: "service internal error",
			body: url.Values{"name": {"Weekend"}, "item_ids": {itemID.String()}}.Encode(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().CreateOutfit(mock.Anything, userID, mock.Anything).Return(service.Outfit{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantToast:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupOutfitMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(t, http.MethodPost, "/outfits", strings.NewReader(tt.body), userID)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.SetPathValue("id", "")
			w := httptest.NewRecorder()

			handler.CreateOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantToast {
				assert.Contains(t, w.Body.String(), "toast-container")
			}
		})
	}
}

func TestUnitUpdateOutfit(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	validBody := url.Values{"name": {" Office "}, "description": {"Smart"}, "tags": {"Work", "rainy"}, "item_ids": {itemID.String()}}.Encode()
	returnTo := fmt.Sprintf("/items/%s/edit?return_to=%s", itemID, url.QueryEscape(fmt.Sprintf("/outfits/%s/edit", outfitID)))

	tests := []struct {
		name         string
		pathID       string
		body         string
		setupMock    func(*mocks.MockOutfitService)
		wantStatus   int
		wantRedirect string
	}{
		{
			name:   "success",
			pathID: outfitID.String(),
			body:   validBody,
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().UpdateOutfit(mock.Anything, outfitID, service.CreateOutfitInput{
					Name: "Office", Description: "Smart", Tags: []string{"Work", "rainy"}, ItemIDs: []uuid.UUID{itemID},
				}).Return(service.Outfit{ID: outfitID, Name: "Office"}, nil)
			},
			wantStatus:   http.StatusOK,
			wantRedirect: fmt.Sprintf("/outfits/%s", outfitID.String()),
		},
		{
			name:   "blank tags are dropped",
			pathID: outfitID.String(),
			body:   url.Values{"name": {"Office"}, "tags": {""}, "item_ids": {itemID.String()}}.Encode(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().UpdateOutfit(mock.Anything, outfitID, service.CreateOutfitInput{Name: "Office", ItemIDs: []uuid.UUID{itemID}}).
					Return(service.Outfit{ID: outfitID, Name: "Office"}, nil)
			},
			wantStatus:   http.StatusOK,
			wantRedirect: fmt.Sprintf("/outfits/%s", outfitID.String()),
		},
		{
			name:   "returns to the item being reviewed",
			pathID: outfitID.String(),
			body:   url.Values{"name": {"Office"}, "item_ids": {itemID.String()}, "return_to": {returnTo}}.Encode(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().UpdateOutfit(mock.Anything, outfitID, service.CreateOutfitInput{Name: "Office", ItemIDs: []uuid.UUID{itemID}}).
					Return(service.Outfit{ID: outfitID, Name: "Office"}, nil)
			},
			wantStatus:   http.StatusOK,
			wantRedirect: returnTo,
		},
		{
			name:   "unsafe return falls back to the outfit",
			pathID: outfitID.String(),
			body:   url.Values{"name": {"Office"}, "item_ids": {itemID.String()}, "return_to": {"https://evil.example"}}.Encode(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().UpdateOutfit(mock.Anything, outfitID, service.CreateOutfitInput{Name: "Office", ItemIDs: []uuid.UUID{itemID}}).
					Return(service.Outfit{ID: outfitID, Name: "Office"}, nil)
			},
			wantStatus:   http.StatusOK,
			wantRedirect: fmt.Sprintf("/outfits/%s", outfitID.String()),
		},
		{
			name:       "too many tags",
			pathID:     outfitID.String(),
			body:       url.Values{"name": {"Office"}, "tags": {"a", "b", "c", "d", "e", "f", "g", "h", "i"}, "item_ids": {itemID.String()}}.Encode(),
			setupMock:  func(*mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "tag too long",
			pathID:     outfitID.String(),
			body:       url.Values{"name": {"Office"}, "tags": {strings.Repeat("a", 25)}, "item_ids": {itemID.String()}}.Encode(),
			setupMock:  func(*mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "invalid outfit id",
			pathID:     "nope",
			body:       validBody,
			setupMock:  func(*mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "no items",
			pathID:     outfitID.String(),
			body:       url.Values{"name": {"Office"}}.Encode(),
			setupMock:  func(*mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:   "not found",
			pathID: outfitID.String(),
			body:   validBody,
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().UpdateOutfit(mock.Anything, outfitID, mock.Anything).Return(service.Outfit{}, service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name:   "service error",
			pathID: outfitID.String(),
			body:   validBody,
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().UpdateOutfit(mock.Anything, outfitID, mock.Anything).Return(service.Outfit{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupOutfitMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(t, http.MethodPut, "/outfits/"+tt.pathID, strings.NewReader(tt.body), uuid.Must(uuid.NewV7()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.UpdateOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantRedirect, w.Header().Get("HX-Redirect"))
		})
	}
}

func TestUnitShowEditOutfit(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	outfit := service.Outfit{
		ID:          outfitID,
		Name:        "Office",
		Description: "Smart look",
		Tags:        []string{"formal"},
		Items:       []service.Item{{ID: itemID, Name: "Blazer", Category: "Outerwear"}},
	}

	tests := []struct {
		name       string
		pathID     string
		setupMock  func(*mocks.MockOutfitService)
		wantStatus int
		wantInBody []string
	}{
		{
			name:   "renders builder pre-filled",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().GetOutfit(mock.Anything, outfitID).Return(outfit, nil)
				svc.EXPECT().ListItemsForBuilder(mock.Anything).Return(outfit.Items, nil)
				svc.EXPECT().ListTagCounts(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				fmt.Sprintf(`hx-put="/outfits/%s"`, outfitID.String()),
				`value="Office"`,
				"Smart look",
				itemID.String(),
				"Save Changes",
				"Edit Outfit",
				`tags: [&#34;formal&#34;]`,
			},
		},
		{
			name:       "invalid id",
			pathID:     "nope",
			setupMock:  func(*mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:   "not found",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{}, service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name:   "items error",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().GetOutfit(mock.Anything, outfitID).Return(outfit, nil)
				svc.EXPECT().ListItemsForBuilder(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupOutfitMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(t, http.MethodGet, "/outfits/"+tt.pathID+"/edit", nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.ShowEditOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, want := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), want)
			}
		})
	}
}

func TestGetOutfit(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		setupMock  func(*mocks.MockOutfitService)
		wantStatus int
		wantInBody string
	}{
		{
			name:   "success",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{
					ID:        outfitID,
					Name:      "Date Night",
					Items:     []service.Item{},
					CreatedAt: time.Now(),
				}, nil)
				svc.EXPECT().OutfitRatingState(mock.Anything, mock.Anything, outfitID).Return(service.OutfitRatingState{}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Date Night",
		},
		{
			name:   "card shows the stored AI rating feedback",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, Name: "Date Night"}, nil)
				svc.EXPECT().OutfitRatingState(mock.Anything, mock.Anything, outfitID).Return(service.OutfitRatingState{
					Rating: &service.OutfitRatingResult{Score: 7, Feedback: "Sharp tonal layers."},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Sharp tonal layers.",
		},
		{
			name:   "rating lookup failure still renders the page",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, Name: "Date Night"}, nil)
				svc.EXPECT().OutfitRatingState(mock.Anything, mock.Anything, outfitID).Return(service.OutfitRatingState{}, assert.AnError)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Date Night",
		},
		{
			name:       "invalid uuid",
			pathID:     "not-a-uuid",
			setupMock:  func(svc *mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:   "not found",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{}, service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name:   "internal error",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupOutfitMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(t, http.MethodGet, "/outfits/"+tt.pathID, nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.GetOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
		})
	}
}

func TestUnitGetOutfitShareLinks(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	link := service.ShareLink{ID: uuid.Must(uuid.NewV7()), Token: "tok123", OutfitName: "Date Night", CreatedAt: time.Now()}

	tests := []struct {
		name          string
		draft         bool
		setupShares   func(*mocks.MockOutfitShareReader)
		wantInBody    []string
		wantNotInBody []string
	}{
		{
			name: "lists the outfit's links on the page",
			setupShares: func(s *mocks.MockOutfitShareReader) {
				s.EXPECT().ListShareLinksForOutfit(mock.Anything, outfitID).Return([]service.ShareLink{link}, nil)
			},
			wantInBody: []string{"Shared links", "/s/tok123", "Revoke"},
		},
		{
			name: "listing failure still renders the page",
			setupShares: func(s *mocks.MockOutfitShareReader) {
				s.EXPECT().ListShareLinksForOutfit(mock.Anything, outfitID).Return(nil, assert.AnError)
			},
			wantInBody:    []string{"Date Night", "Shared links"},
			wantNotInBody: []string{"/s/tok123"},
		},
		{
			name:          "drafts skip share links",
			draft:         true,
			setupShares:   func(*mocks.MockOutfitShareReader) {},
			wantNotInBody: []string{"Shared links"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupOutfitMockTest(t)
			shares := mocks.NewMockOutfitShareReader(t)
			handler.WithShares(shares)
			svc.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, Name: "Date Night", IsDraft: tt.draft}, nil)
			svc.EXPECT().OutfitRatingState(mock.Anything, mock.Anything, outfitID).Return(service.OutfitRatingState{}, nil)
			tt.setupShares(shares)

			req := authedRequest(t, http.MethodGet, "http://localhost:9090/outfits/"+outfitID.String(), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", outfitID.String())
			w := httptest.NewRecorder()
			handler.GetOutfit(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitGetOutfitNudge(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Crew Tee", Category: "Tops"}
	poncho := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Cream Knit Poncho", Category: "Outerwear", OuterwearType: "Poncho"}
	raincoat := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Raincoat", Category: "Outerwear", OuterwearType: "Raincoat"}
	washing := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt", Category: "Tops", InWash: true}

	tests := []struct {
		name          string
		items         []service.Item
		setupWeather  func(*mocks.MockBuilderWeather)
		wantInBody    string
		wantNotInBody string
	}{
		{
			name:  "rain today warns about a piece that will get wet",
			items: []service.Item{tee, poncho},
			setupWeather: func(w *mocks.MockBuilderWeather) {
				w.EXPECT().Today(mock.Anything).Return(service.WeatherReport{Weather: &service.Weather{Code: 63, TempMax: 8}}, nil).Once()
			},
			wantInBody: "8° today: the Cream Knit Poncho will get wet",
		},
		{
			name:  "weather failure renders without a nudge",
			items: []service.Item{tee, poncho},
			setupWeather: func(w *mocks.MockBuilderWeather) {
				w.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, assert.AnError).Once()
			},
			wantNotInBody: `id="outfit-nudge"`,
		},
		{
			name:          "an outdoor layer skips the weather lookup",
			items:         []service.Item{tee, raincoat},
			setupWeather:  func(*mocks.MockBuilderWeather) {},
			wantNotInBody: `id="outfit-nudge"`,
		},
		{
			name:         "a piece in the wash skips the weather lookup",
			items:        []service.Item{tee, washing},
			setupWeather: func(*mocks.MockBuilderWeather) {},
			wantInBody:   "Oxford Shirt is in the wash",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, weather := setupOutfitMockTest(t)
			svc.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, Name: "Airport", Items: tt.items}, nil)
			svc.EXPECT().OutfitRatingState(mock.Anything, mock.Anything, outfitID).Return(service.OutfitRatingState{}, nil)
			tt.setupWeather(weather)

			req := authedRequest(t, http.MethodGet, "/outfits/"+outfitID.String(), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", outfitID.String())
			w := httptest.NewRecorder()
			handler.GetOutfit(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
			if tt.wantNotInBody != "" {
				assert.NotContains(t, w.Body.String(), tt.wantNotInBody)
			}
		})
	}
}

func TestDeleteOutfit(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		setupMock  func(*mocks.MockOutfitService)
		wantStatus int
	}{
		{
			name:   "success",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().DeleteOutfit(mock.Anything, outfitID).Return(nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:       "invalid uuid",
			pathID:     "not-a-uuid",
			setupMock:  func(svc *mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:   "not found",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().DeleteOutfit(mock.Anything, outfitID).Return(service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name:   "internal error",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().DeleteOutfit(mock.Anything, outfitID).Return(assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupOutfitMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(t, http.MethodDelete, "/outfits/"+tt.pathID, nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.DeleteOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
		})
	}
}

func TestUnitSuggestOutfit(t *testing.T) {
	t.Parallel()

	jobID := uuid.Must(uuid.NewV7())
	keepA := uuid.Must(uuid.NewV7())
	keepB := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		form       url.Values
		setupMock  func(*mocks.MockOutfitService)
		wantStatus int
		wantToast  string
		wantError  string
	}{
		{
			name: "trims an optional brief",
			form: url.Values{"brief": {"  Rainy work dinner  "}},
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().EnqueueSuggestOutfit(mock.Anything, mock.Anything, service.SuggestOutfitRequest{Brief: "Rainy work dinner"}).Return(jobID, nil)
			},
			wantStatus: http.StatusOK,
			wantToast:  "Outfit suggestion started",
		},
		{
			name:       "rejects an oversized brief without queuing a job",
			form:       url.Values{"brief": {strings.Repeat("é", 301)}},
			setupMock:  func(*mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
			wantError:  "Use at most 300 characters.",
		},
		{
			name: "sends every tag",
			form: url.Values{"tags": {"work", "rainy"}},
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().EnqueueSuggestOutfit(mock.Anything, mock.Anything, service.SuggestOutfitRequest{Tags: []string{"work", "rainy"}}).Return(jobID, nil)
			},
			wantStatus: http.StatusOK,
			wantToast:  "Outfit suggestion started",
		},
		{
			name: "enqueue error",
			form: url.Values{"tags": {"casual"}},
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().EnqueueSuggestOutfit(mock.Anything, mock.Anything, service.SuggestOutfitRequest{Tags: []string{"casual"}}).Return(uuid.Nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantToast:  "Failed to start AI suggestion",
		},
		{
			name: "no tags and a whitespace-only brief use the default",
			form: url.Values{"brief": {" \t\n "}},
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().EnqueueSuggestOutfit(mock.Anything, mock.Anything, service.SuggestOutfitRequest{}).Return(jobID, nil)
			},
			wantStatus: http.StatusOK,
			wantToast:  "Outfit suggestion started",
		},
		{
			name: "keeps picked items and scopes to a category",
			form: url.Values{"keep_item_ids": {keepA.String(), keepB.String()}, "category": {"Shoes"}},
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().EnqueueSuggestOutfit(mock.Anything, mock.Anything, service.SuggestOutfitRequest{KeepItemIDs: []uuid.UUID{keepA, keepB}, Category: "Shoes"}).Return(jobID, nil)
			},
			wantStatus: http.StatusOK,
			wantToast:  "Outfit suggestion started",
		},
		{
			name: "outdoor layer category",
			form: url.Values{"category": {"__outdoor"}},
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().EnqueueSuggestOutfit(mock.Anything, mock.Anything, service.SuggestOutfitRequest{Category: "__outdoor"}).Return(jobID, nil)
			},
			wantStatus: http.StatusOK,
			wantToast:  "Outfit suggestion started",
		},
		{
			name: "outdoor accessories category",
			form: url.Values{"category": {"__outdoor_accessories"}},
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().EnqueueSuggestOutfit(mock.Anything, mock.Anything, service.SuggestOutfitRequest{Category: "__outdoor_accessories"}).Return(jobID, nil)
			},
			wantStatus: http.StatusOK,
			wantToast:  "Outfit suggestion started",
		},
		{
			name:       "unknown category",
			form:       url.Values{"category": {"Hats"}},
			setupMock:  func(*mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  "Unknown category",
		},
		{
			name:       "too many kept items",
			form:       url.Values{"keep_item_ids": tooManyKeepIDs()},
			setupMock:  func(*mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  "Too many items picked",
		},
		{
			name:       "invalid kept item id",
			form:       url.Values{"keep_item_ids": {"not-a-uuid"}},
			setupMock:  func(*mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  "Invalid request",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupOutfitMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(t, http.MethodPost, "/outfits/suggest", strings.NewReader(tt.form.Encode()), uuid.Must(uuid.NewV7()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()

			handler.SuggestOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantError != "" {
				assert.Equal(t, "#outfit-suggestion-errors", w.Header().Get("HX-Retarget"))
				assert.Contains(t, w.Body.String(), tt.wantError)
				return
			}
			if tt.wantToast != "" {
				assert.Contains(t, w.Body.String(), "toast-container")
				assert.Contains(t, w.Body.String(), tt.wantToast)
				return
			}
			assert.Empty(t, w.Body.String())
		})
	}
}

func TestUnitSuggestOutfit_ParseFormError(t *testing.T) {
	t.Parallel()

	handler, _, _ := setupOutfitMockTest(t)

	req := authedRequest(t, http.MethodPost, "/outfits/suggest", errorReader{}, uuid.Must(uuid.NewV7()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()

	handler.SuggestOutfit(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "toast-container")
}

func TestRateOutfit(t *testing.T) {
	t.Parallel()

	item1ID := uuid.Must(uuid.NewV7())
	item2ID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		itemIDs    []string
		setupMock  func(*mocks.MockOutfitService)
		wantStatus int
		wantToast  bool
	}{
		{
			name:       "success",
			itemIDs:    []string{item1ID.String(), item2ID.String()},
			wantStatus: http.StatusOK,
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().OutfitRatingState(mock.Anything, mock.Anything, outfitID).Return(service.OutfitRatingState{Attempt: &service.JobSnapshot{Status: service.JobStatusQueued}}, nil)
				svc.EXPECT().EnqueueRateOutfit(mock.Anything, mock.MatchedBy(func(in service.RateOutfitRequest) bool {
					ids := in.ItemIDs
					return in.OutfitID == outfitID && len(ids) == 2 && ids[0] == item1ID && ids[1] == item2ID
				})).Return(jobID, nil)
			},
		},
		{
			name:       "no items selected",
			itemIDs:    []string{},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
			setupMock:  func(svc *mocks.MockOutfitService) {},
		},
		{
			name:       "invalid uuid",
			itemIDs:    []string{"not-a-uuid"},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
			setupMock:  func(svc *mocks.MockOutfitService) {},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupOutfitMockTest(t)
			tt.setupMock(svc)

			form := url.Values{"item_ids": tt.itemIDs}
			req := authedRequest(t, http.MethodPost, fmt.Sprintf("/outfits/%s/rate?builder=1", outfitID), strings.NewReader(form.Encode()), uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", outfitID.String())
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

			w := httptest.NewRecorder()

			handler.RateOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantToast {
				assert.Contains(t, w.Body.String(), "toast-container")
				return
			}
			assert.Contains(t, w.Body.String(), "Queued")
			assert.Equal(t, "outfit-rating-started", w.Header().Get("HX-Trigger"))
		})
	}
}

func TestUnitOutfitHandler_NameOutfit(t *testing.T) {
	t.Parallel()

	coatID := uuid.Must(uuid.NewV7())
	teeID := uuid.Must(uuid.NewV7())
	in := service.NameOutfitInput{ItemIDs: []uuid.UUID{coatID, teeID}}

	tests := []struct {
		name       string
		form       url.Values
		setupMock  func(*mocks.MockOutfitService)
		wantStatus int
		want       []string
		missing    []string
	}{
		{
			name: "ai fills name and empty description",
			form: url.Values{"item_ids": {coatID.String(), teeID.String()}, "description": {""}, "name": {"Old Name"}},
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().NameOutfit(mock.Anything, service.NameOutfitInput{ItemIDs: in.ItemIDs, Current: "Old Name"}).Return(ai.OutfitName{Name: "Rainy Commute", Description: "Warm layers."}, true, nil)
			},
			wantStatus: http.StatusOK,
			want: []string{
				`id="outfit-name"`, `value="Rainy Commute"`, `hx-swap-oob="true"`,
				`id="outfit-description"`, "Warm layers.",
			},
			missing: []string{"toast-container"},
		},
		{
			name: "existing description is kept",
			form: url.Values{"item_ids": {coatID.String(), teeID.String()}, "description": {"Mine"}},
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().NameOutfit(mock.Anything, in).Return(ai.OutfitName{Name: "Rainy Commute", Description: "Warm layers."}, true, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{`value="Rainy Commute"`},
			missing:    []string{`id="outfit-description"`},
		},
		{
			name: "fallback name says so",
			form: url.Values{"item_ids": {coatID.String(), teeID.String()}},
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().NameOutfit(mock.Anything, in).Return(ai.OutfitName{Name: "Rain Coat + Tee"}, false, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{`value="Rain Coat + Tee"`, "toast-container", "Used a simple name"},
			missing:    []string{`id="outfit-description"`},
		},
		{
			name:       "no items",
			form:       url.Values{},
			setupMock:  func(svc *mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
			want:       []string{"Pick some items first"},
		},
		{
			name:       "invalid attached outfit context",
			form:       url.Values{"item_ids": {coatID.String()}, "outfit_id": {"nope"}},
			setupMock:  func(*mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
			want:       []string{`role="alert"`, "Invalid value for"},
		},
		{
			name: "items gone",
			form: url.Values{"item_ids": {coatID.String(), teeID.String()}},
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().NameOutfit(mock.Anything, in).Return(ai.OutfitName{}, false, service.ErrNoItemsSelected)
			},
			wantStatus: http.StatusBadRequest,
			want:       []string{"Pick some items first"},
		},
		{
			name: "service error",
			form: url.Values{"item_ids": {coatID.String(), teeID.String()}},
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().NameOutfit(mock.Anything, in).Return(ai.OutfitName{}, false, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			want:       []string{"Failed to name outfit"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupOutfitMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(t, http.MethodPost, "/outfits/name", strings.NewReader(tt.form.Encode()), uuid.Must(uuid.NewV7()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()

			handler.NameOutfit(w, req)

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

func TestRateOutfit_ParseBodyError(t *testing.T) {
	t.Parallel()

	handler, _, _ := setupOutfitMockTest(t)

	req := authedRequest(t, http.MethodPost, "/outfits/rate", errorReader{}, uuid.Must(uuid.NewV7()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()

	handler.RateOutfit(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "toast-container")
}

func tooManyKeepIDs() []string {
	ids := make([]string, 51)
	for i := range ids {
		ids[i] = uuid.Must(uuid.NewV7()).String()
	}
	return ids
}

func TestUnitOutfitHandler_ManualRating(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	tests := []struct {
		name       string
		method     string
		pathID     string
		body       string
		setupMock  func(*mocks.MockOutfitService)
		wantStatus int
		want       []string
	}{
		{
			name: "zero", method: http.MethodPut, body: `{"score":0}`,
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().SetManualRating(mock.Anything, service.SetManualRatingInput{OutfitID: outfitID, Score: new(0)}).Return(nil)
			},
			wantStatus: http.StatusOK, want: []string{`id="manual-outfit-rating"`, `<span class="text-lg font-bold">0</span><span class="text-xs font-semibold">/10</span>`},
		},
		{
			name: "ten", method: http.MethodPut, body: `{"score":10}`,
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().SetManualRating(mock.Anything, service.SetManualRatingInput{OutfitID: outfitID, Score: new(10)}).Return(nil)
			},
			wantStatus: http.StatusOK, want: []string{`<span class="text-lg font-bold">10</span>`},
		},
		{
			name: "clear", method: http.MethodDelete,
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().SetManualRating(mock.Anything, service.SetManualRatingInput{OutfitID: outfitID}).Return(nil)
			},
			wantStatus: http.StatusOK, want: []string{"Not rated"},
		},
		{name: "missing", method: http.MethodPut, body: `{}`, wantStatus: http.StatusBadRequest, want: []string{`role="alert"`}},
		{name: "null", method: http.MethodPut, body: `{"score":null}`, wantStatus: http.StatusBadRequest, want: []string{`role="alert"`}},
		{name: "fractional", method: http.MethodPut, body: `{"score":8.5}`, wantStatus: http.StatusBadRequest},
		{name: "string", method: http.MethodPut, body: `{"score":"eight"}`, wantStatus: http.StatusBadRequest},
		{name: "not json", method: http.MethodPut, body: `score=8`, wantStatus: http.StatusBadRequest},
		{name: "below range", method: http.MethodPut, body: `{"score":-1}`, wantStatus: http.StatusBadRequest, want: []string{`role="alert"`}},
		{name: "above range", method: http.MethodPut, body: `{"score":11}`, wantStatus: http.StatusBadRequest, want: []string{`role="alert"`}},
		{name: "invalid id", method: http.MethodPut, pathID: "nope", body: `{"score":5}`, wantStatus: http.StatusBadRequest},
		{
			name: "foreign or draft", method: http.MethodPut, body: `{"score":5}`,
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().SetManualRating(mock.Anything, service.SetManualRatingInput{OutfitID: outfitID, Score: new(5)}).Return(service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name: "clear foreign or draft", method: http.MethodDelete,
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().SetManualRating(mock.Anything, service.SetManualRatingInput{OutfitID: outfitID}).Return(service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name: "store error", method: http.MethodPut, body: `{"score":5}`,
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().SetManualRating(mock.Anything, mock.Anything).Return(assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupOutfitMockTest(t)
			if tt.setupMock != nil {
				tt.setupMock(svc)
			}
			pathID := tt.pathID
			if pathID == "" {
				pathID = outfitID.String()
			}
			req := authedRequest(t, tt.method, fmt.Sprintf("/outfits/%s/manual-rating", pathID), strings.NewReader(tt.body), uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", pathID)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			handler.SetManualRating(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitShowOutfitBuilderNotWorn(t *testing.T) {
	t.Parallel()

	today := todayUTC()
	london := &service.Location{Name: "London", Latitude: 51.5}
	inSeason := service.SeasonWinter
	if service.CurrentSeason(today, london.Latitude) == service.SeasonWinter {
		inSeason = service.SeasonSummer
	}
	coat := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Wool Coat", Category: "Outerwear"}
	scarf := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Red Scarf", Category: "Accessories"}
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Fresh Tee", Category: "Tops"}
	offSeason := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Off Season Shorts", Category: "Bottoms", Seasons: []string{inSeason}}
	items := []service.Item{coat, scarf, tee, offSeason}
	lastWorn := map[uuid.UUID]time.Time{coat.ID: today.AddDate(0, 0, -40), tee.ID: today.AddDate(0, 0, -2)}
	outfit := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Office", Items: []service.Item{coat}}

	tests := []struct {
		name      string
		path      string
		edit      bool
		lastWorn  map[uuid.UUID]time.Time
		lastErr   error
		wantTiles []string
		notTiles  []string
	}{
		{
			name:      "new builder lists stale in-season items",
			path:      "/outfits/new",
			lastWorn:  lastWorn,
			wantTiles: []string{"Add Red Scarf (never worn)", "Add Wool Coat (40 days)"},
			notTiles:  []string{"Fresh Tee", "Off Season Shorts"},
		},
		{
			name:      "new builder skips preselected items",
			path:      fmt.Sprintf("/outfits/new?items=%s", scarf.ID),
			lastWorn:  lastWorn,
			wantTiles: []string{"Add Wool Coat (40 days)"},
			notTiles:  []string{"Red Scarf"},
		},
		{
			name:      "edit skips items already in the outfit",
			edit:      true,
			lastWorn:  lastWorn,
			wantTiles: []string{"Add Red Scarf (never worn)"},
			notTiles:  []string{"Wool Coat"},
		},
		{
			name:     "lister error hides the row",
			path:     "/outfits/new",
			lastErr:  assert.AnError,
			notTiles: []string{"Red Scarf", "Wool Coat"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, weather := setupOutfitMockTest(t)
			lister := mocks.NewMockLastWornLister(t)
			handler.WithLastWorn(lister)
			svc.EXPECT().ListItemsForBuilder(mock.Anything).Return(items, nil)
			svc.EXPECT().ListTagCounts(mock.Anything).Return(nil, nil)
			lister.EXPECT().ListLastWornDates(mock.Anything).Return(tt.lastWorn, tt.lastErr)
			if tt.lastErr == nil {
				weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{Location: london}, nil)
			}
			w := httptest.NewRecorder()

			if tt.edit {
				svc.EXPECT().GetOutfit(mock.Anything, outfit.ID).Return(outfit, nil)
				req := authedRequest(t, http.MethodGet, fmt.Sprintf("/outfits/%s/edit", outfit.ID), nil, uuid.Must(uuid.NewV7()))
				req.SetPathValue("id", outfit.ID.String())
				handler.ShowEditOutfit(w, req)
			} else {
				handler.ShowOutfitBuilder(w, authedRequest(t, http.MethodGet, tt.path, nil, uuid.Must(uuid.NewV7())))
			}

			assert.Equal(t, http.StatusOK, w.Code)
			body := w.Body.String()
			for _, s := range tt.wantTiles {
				assert.Contains(t, body, fmt.Sprintf(`aria-label="%s"`, s))
			}
			for _, s := range tt.notTiles {
				assert.NotContains(t, body, fmt.Sprintf(`aria-label="Add %s`, s))
			}
			assert.Equal(t, len(tt.wantTiles) > 0, strings.Contains(body, "data-not-worn"))
		})
	}
}
