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
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitCalendarHandler_ShowSwap(t *testing.T) {
	t.Parallel()

	y, m, d := time.Now().UTC().Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	date := today.Format(time.DateOnly)
	newItem := func(name, category string) service.Item {
		return service.Item{ID: uuid.Must(uuid.NewV7()), Name: name, Category: category}
	}
	tee, jeans, greyTee, sneakers := newItem("White tee", "Tops"), newItem("Dark jeans", "Bottoms"), newItem("Grey tee", "Tops"), newItem("Tan sneakers", "Shoes")
	loafers, boots := newItem("Loafers", "Shoes"), newItem("Chelsea Boots", "Shoes")
	washing := newItem("Washing tee", "Tops")
	washing.InWash = true
	dueTee := newItem("Due tee", "Tops")
	dueTee.Laundry = service.Laundry{WearsSinceWash: 6, Threshold: 6}
	overcoat := newItem("Navy overcoat", "Outerwear")
	entryID := uuid.Must(uuid.NewV7())
	ref := service.EntryRef{Day: today, ID: entryID}
	entry := service.OutfitDay{ID: entryID, Day: today, OutfitName: "Boxing Day", Items: []service.Item{tee, jeans, sneakers}}
	wardrobe := []service.Item{tee, jeans, greyTee, sneakers, loafers, boots, washing, dueTee, overcoat}
	lastWorn := map[uuid.UUID]time.Time{boots.ID: today.AddDate(0, 0, -1)}

	tests := []struct {
		name       string
		entry      string
		query      string
		setupMock  func(*mocks.MockCalendarService, *mocks.MockCalendarItems, *mocks.MockLastWornLister, *mocks.MockCalendarForecaster)
		wantStatus int
		wantInBody []string
		notInBody  []string
		wantOrder  []string
	}{
		{
			name:  "lists free pieces of the same category",
			entry: entryID.String(), query: fmt.Sprintf("date=%s&item=%s", date, tee.ID),
			setupMock: func(cal *mocks.MockCalendarService, items *mocks.MockCalendarItems, worn *mocks.MockLastWornLister, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().GetEntry(mock.Anything, ref).Return(&entry, nil)
				items.EXPECT().ListItems(mock.Anything).Return(wardrobe, nil)
				worn.EXPECT().ListLastWornDates(mock.Anything).Return(lastWorn, nil)
				weather.EXPECT().Forecast(mock.Anything).Return(map[string]service.Weather{date: {PrecipChance: 10}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				"Swap your White tee", "Grey tee", fmt.Sprintf(`hx-put="/calendar/entries/%s/items"`, entryID),
				fmt.Sprintf(`&#34;item_ids&#34;:[&#34;%s&#34;,&#34;%s&#34;,&#34;%s&#34;]`, greyTee.ID, jeans.ID, sneakers.ID),
			},
			notInBody: []string{"Washing tee", "Loafers", "good for rain"},
		},
		{
			name:  "boots go first when rain is likely",
			entry: entryID.String(), query: fmt.Sprintf("date=%s&item=%s", date, sneakers.ID),
			setupMock: func(cal *mocks.MockCalendarService, items *mocks.MockCalendarItems, worn *mocks.MockLastWornLister, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().GetEntry(mock.Anything, ref).Return(&entry, nil)
				items.EXPECT().ListItems(mock.Anything).Return(wardrobe, nil)
				worn.EXPECT().ListLastWornDates(mock.Anything).Return(lastWorn, nil)
				weather.EXPECT().Forecast(mock.Anything).Return(map[string]service.Weather{date: {PrecipChance: 70}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Swap your Tan sneakers", "🌧 good for rain"},
			wantOrder:  []string{"Chelsea Boots", "Loafers"},
		},
		{
			name:  "last worn and forecast failures still list pieces",
			entry: entryID.String(), query: fmt.Sprintf("date=%s&item=%s", date, tee.ID),
			setupMock: func(cal *mocks.MockCalendarService, items *mocks.MockCalendarItems, worn *mocks.MockLastWornLister, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().GetEntry(mock.Anything, ref).Return(&entry, nil)
				items.EXPECT().ListItems(mock.Anything).Return(wardrobe, nil)
				worn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, assert.AnError)
				weather.EXPECT().Forecast(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Grey tee"},
		},
		{
			name:  "piece not in the outfit",
			entry: entryID.String(), query: fmt.Sprintf("date=%s&item=%s", date, greyTee.ID),
			setupMock: func(cal *mocks.MockCalendarService, _ *mocks.MockCalendarItems, _ *mocks.MockLastWornLister, _ *mocks.MockCalendarForecaster) {
				cal.EXPECT().GetEntry(mock.Anything, ref).Return(&entry, nil)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"That piece isn&#39;t in this outfit"},
		},
		{
			name:  "missing entry",
			entry: entryID.String(), query: fmt.Sprintf("date=%s&item=%s", date, tee.ID),
			setupMock: func(cal *mocks.MockCalendarService, _ *mocks.MockCalendarItems, _ *mocks.MockLastWornLister, _ *mocks.MockCalendarForecaster) {
				cal.EXPECT().GetEntry(mock.Anything, ref).Return(nil, service.ErrOutfitDayNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"No outfit on this day"},
		},
		{
			name:  "items failure",
			entry: entryID.String(), query: fmt.Sprintf("date=%s&item=%s", date, tee.ID),
			setupMock: func(cal *mocks.MockCalendarService, items *mocks.MockCalendarItems, _ *mocks.MockLastWornLister, _ *mocks.MockCalendarForecaster) {
				cal.EXPECT().GetEntry(mock.Anything, ref).Return(&entry, nil)
				items.EXPECT().ListItems(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to load your wardrobe"},
		},
		{
			name:  "the drawer swaps in place, with pieces due a wash last",
			entry: entryID.String(), query: fmt.Sprintf("date=%s&item=%s&panel=1&view=week", date, tee.ID),
			setupMock: func(cal *mocks.MockCalendarService, items *mocks.MockCalendarItems, worn *mocks.MockLastWornLister, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().GetEntry(mock.Anything, ref).Return(&entry, nil)
				items.EXPECT().ListItems(mock.Anything).Return(wardrobe, nil)
				worn.EXPECT().ListLastWornDates(mock.Anything).Return(lastWorn, nil)
				weather.EXPECT().Forecast(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				fmt.Sprintf(`hx-put="/calendar/entries/%s/items?panel=1&amp;view=week"`, entryID), "data-swap-back", "← Back to the day",
				fmt.Sprintf(`hx-get="/calendar/days/%s/edit?panel=1&amp;view=week"`, date), "Wash me first",
			},
			wantOrder: []string{"Grey tee", "Due tee"},
		},
		{
			name:  "adds an outer layer after the outfit's pieces",
			entry: entryID.String(), query: fmt.Sprintf("date=%s&add=outer&panel=1", date),
			setupMock: func(cal *mocks.MockCalendarService, items *mocks.MockCalendarItems, worn *mocks.MockLastWornLister, weather *mocks.MockCalendarForecaster) {
				cal.EXPECT().GetEntry(mock.Anything, ref).Return(&entry, nil)
				items.EXPECT().ListItems(mock.Anything).Return(wardrobe, nil)
				worn.EXPECT().ListLastWornDates(mock.Anything).Return(lastWorn, nil)
				weather.EXPECT().Forecast(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				"Add an outer layer", "Adding an outer layer", "Navy overcoat", "Add →",
				fmt.Sprintf(`&#34;item_ids&#34;:[&#34;%s&#34;,&#34;%s&#34;,&#34;%s&#34;,&#34;%s&#34;]`, tee.ID, jeans.ID, sneakers.ID, overcoat.ID),
			},
			notInBody: []string{"data-current-piece", "Grey tee", "Swapping the"},
		},
		{name: "unknown add slot", entry: entryID.String(), query: fmt.Sprintf("date=%s&add=hat", date), wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid request"}},
		{name: "invalid entry id", entry: "nope", query: fmt.Sprintf("date=%s&item=%s", date, tee.ID), wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid calendar outfit"}},
		{name: "missing piece", entry: entryID.String(), query: fmt.Sprintf("date=%s", date), wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid request"}},
		{name: "invalid date", entry: entryID.String(), query: fmt.Sprintf("date=soon&item=%s", tee.ID), wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid request"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, items, worn, weather := setupCalendarSwapTest(t)
			if tt.setupMock != nil {
				tt.setupMock(cal, items, worn, weather)
			}

			req := authedRequest(t, http.MethodGet, fmt.Sprintf("/calendar/entries/%s/swap?%s", tt.entry, tt.query), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("entry", tt.entry)
			w := httptest.NewRecorder()

			handler.ShowSwap(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			body := w.Body.String()
			for _, s := range tt.wantInBody {
				assert.Contains(t, body, s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, body, s)
			}
			for i := 1; i < len(tt.wantOrder); i++ {
				assert.Less(t, strings.Index(body, tt.wantOrder[i-1]), strings.Index(body, tt.wantOrder[i]))
			}
		})
	}
}

func TestUnitCalendarHandler_SetEntryItems(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	entryID := uuid.Must(uuid.NewV7())
	ref := service.EntryRef{Day: day, ID: entryID}
	tee, jeans, grey := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	entry := service.OutfitDay{ID: entryID, Day: day, OutfitName: "Boxing Day", Items: []service.Item{{ID: tee}, {ID: jeans}}}
	swapBody := fmt.Sprintf(`{"date":"2026-12-25","item_ids":[%q,%q]}`, grey, jeans)
	undo := fmt.Sprintf(`hx-vals="{&#34;date&#34;:&#34;2026-12-25&#34;,&#34;item_ids&#34;:[&#34;%s&#34;,&#34;%s&#34;]}"`, tee, jeans)

	tests := []struct {
		name         string
		entry        string
		body         string
		setupMock    func(*mocks.MockCalendarService)
		wantStatus   int
		wantTrigger  string
		wantRetarget string
		wantInBody   []string
	}{
		{
			name:  "swap offers an undo with the previous pieces",
			entry: entryID.String(), body: swapBody,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().GetEntry(mock.Anything, ref).Return(&entry, nil)
				cal.EXPECT().SetEntryPieces(mock.Anything, service.SetEntryPiecesInput{Ref: ref, ItemIDs: []uuid.UUID{grey, jeans}}).
					Return(service.OutfitDay{ID: entryID, Day: day, OutfitName: "Grey Everyday Tee + Dark Jeans"}, nil)
			},
			wantStatus:  http.StatusOK,
			wantTrigger: "calendar-day-changed, day-editor-close",
			wantInBody: []string{
				"Swapped · now Grey Everyday Tee + Dark Jeans", fmt.Sprintf(`hx-put="/calendar/entries/%s/items"`, entryID), undo, ">Undo</button>", `id="toast-container"`,
			},
		},
		{
			name:  "swapping back to an existing outfit's pieces",
			entry: entryID.String(), body: fmt.Sprintf(`{"date":"2026-12-25","item_ids":[%q,%q]}`, tee, jeans),
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().GetEntry(mock.Anything, ref).Return(&entry, nil)
				cal.EXPECT().SetEntryPieces(mock.Anything, service.SetEntryPiecesInput{Ref: ref, ItemIDs: []uuid.UUID{tee, jeans}}).
					Return(service.OutfitDay{ID: entryID, Day: day, OutfitName: "City Commute"}, nil)
			},
			wantStatus:  http.StatusOK,
			wantTrigger: "calendar-day-changed, day-editor-close",
			wantInBody:  []string{"Swapped · now City Commute", ">Undo</button>"},
		},
		{
			name:  "unknown piece",
			entry: entryID.String(), body: swapBody,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().GetEntry(mock.Anything, ref).Return(&entry, nil)
				cal.EXPECT().SetEntryPieces(mock.Anything, mock.Anything).Return(service.OutfitDay{}, service.ErrOutfitDayNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"That outfit or piece is gone"},
		},
		{
			name:  "missing entry",
			entry: entryID.String(), body: swapBody,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().GetEntry(mock.Anything, ref).Return(nil, service.ErrOutfitDayNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"No outfit on this day"},
		},
		{
			name:  "save failure",
			entry: entryID.String(), body: swapBody,
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().GetEntry(mock.Anything, ref).Return(&entry, nil)
				cal.EXPECT().SetEntryPieces(mock.Anything, mock.Anything).Return(service.OutfitDay{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to swap"},
		},
		{
			name: "no pieces", entry: entryID.String(), body: `{"date":"2026-12-25","item_ids":[]}`,
			wantStatus: http.StatusBadRequest, wantRetarget: "#swap-errors", wantInBody: []string{`role="alert"`, "item_ids"},
		},
		{
			name: "piece that isn't an id", entry: entryID.String(), body: `{"date":"2026-12-25","item_ids":["tee"]}`,
			wantStatus: http.StatusBadRequest, wantRetarget: "#swap-errors", wantInBody: []string{`role="alert"`, "item_ids"},
		},
		{
			name: "bad date", entry: entryID.String(), body: fmt.Sprintf(`{"date":"soon","item_ids":[%q]}`, tee),
			wantStatus: http.StatusBadRequest, wantRetarget: "#swap-errors", wantInBody: []string{`role="alert"`, "date"},
		},
		{name: "invalid json", entry: entryID.String(), body: `{`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid request"}},
		{name: "invalid entry id", entry: "nope", body: swapBody, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid calendar outfit"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, _, _, _ := setupCalendarSwapTest(t)
			if tt.setupMock != nil {
				tt.setupMock(cal)
			}

			req := authedRequest(t, http.MethodPut, fmt.Sprintf("/calendar/entries/%s/items", tt.entry), strings.NewReader(tt.body), uuid.Must(uuid.NewV7()))
			req.SetPathValue("entry", tt.entry)
			w := httptest.NewRecorder()

			handler.SetEntryItems(w, req)

			require.Equal(t, tt.wantStatus, w.Code, w.Body.String())
			assert.Equal(t, tt.wantTrigger, w.Header().Get("HX-Trigger"))
			assert.Equal(t, tt.wantRetarget, w.Header().Get("HX-Retarget"))
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func setupCalendarSwapTest(t *testing.T) (*handlers.CalendarHandler, *mocks.MockCalendarService, *mocks.MockCalendarItems, *mocks.MockLastWornLister, *mocks.MockCalendarForecaster) {
	t.Helper()

	cal := mocks.NewMockCalendarService(t)
	items := mocks.NewMockCalendarItems(t)
	worn := mocks.NewMockLastWornLister(t)
	weather := mocks.NewMockCalendarForecaster(t)
	handler := handlers.NewCalendarHandler(handlers.NewCalendarHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Calendar: cal,
		Items:    items,
		LastWorn: worn,
		Weather:  weather,
		Validate: httptransport.NewRequestValidator(),
	})
	return handler, cal, items, worn, weather
}
