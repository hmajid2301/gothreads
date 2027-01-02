package handlers_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitCalendarHandler_AddPieces(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	userID := uuid.Must(uuid.NewV7())
	pyjamas, socks := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	sleep := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "sleep"}
	night := service.OutfitDay{
		ID: uuid.Must(uuid.NewV7()), Day: day, OutfitName: "Flannel Pyjamas", Status: service.OutfitDayWorn, Occasions: []service.Occasion{sleep},
		Items: []service.Item{{ID: pyjamas, Name: "Flannel Pyjamas", Category: "Loungewear"}, {ID: socks, Name: "Bed Socks", Category: "Socks"}},
	}
	main := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, OutfitName: "Office Fit", Status: service.OutfitDayWorn, Main: true}
	addsBoth := func(in service.AddPiecesInput) bool {
		return in.Owner == userID && in.Day.Equal(day) && in.Today.Equal(today) &&
			slices.Equal(in.ItemIDs, []uuid.UUID{pyjamas, socks}) && slices.Equal(in.Occasions, []service.Occasion{sleep})
	}

	tests := []struct {
		name        string
		date        string
		body        string
		setupMock   func(deps piecesDeps)
		wantStatus  int
		wantTrigger string
		wantRetgt   string
		wantInBody  []string
	}{
		{
			name: "adds the pieces as the day's sleep outfit",
			date: "2026-12-01",
			body: fmt.Sprintf(`{"item_ids":[%q,%q]}`, pyjamas, socks),
			setupMock: func(deps piecesDeps) {
				deps.occasions.EXPECT().Ensure(mock.Anything, "sleep").Return(sleep, nil)
				deps.cal.EXPECT().AddPieces(mock.Anything, mock.MatchedBy(addsBoth)).Return(night, nil)
				deps.cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{main, night}, nil)
			},
			wantStatus:  http.StatusOK,
			wantTrigger: "calendar-day-changed",
			wantInBody: []string{
				"Added for the night", "data-night-line", "At night you wore", "flannel pyjamas", "bed socks",
				`id="day-2026-12-01" hx-swap-oob="true"`, `id="day-editor-title"`,
			},
		},
		{
			name: "keeps the browser's today",
			date: "2026-12-02",
			body: fmt.Sprintf(`{"item_ids":[%q],"today":"2026-12-01"}`, pyjamas),
			setupMock: func(deps piecesDeps) {
				deps.occasions.EXPECT().Ensure(mock.Anything, "sleep").Return(sleep, nil)
				deps.cal.EXPECT().AddPieces(mock.Anything, mock.MatchedBy(func(in service.AddPiecesInput) bool {
					return in.Today.Equal(day) && in.Day.Equal(today)
				})).Return(night, nil)
				deps.cal.EXPECT().GetEntries(mock.Anything, today).Return(nil, nil)
			},
			wantStatus:  http.StatusOK,
			wantTrigger: "calendar-day-changed",
			wantInBody:  []string{"Added for the night", "Tomorrow"},
		},
		{
			name:       "no pieces shows the errors under the night search",
			date:       "2026-12-01",
			body:       `{"item_ids":[]}`,
			wantStatus: http.StatusBadRequest,
			wantRetgt:  "#night-errors",
			wantInBody: []string{`role="alert"`, "item_ids"},
		},
		{
			name:       "a piece that is not an id shows the errors under the night search",
			date:       "2026-12-01",
			body:       `{"item_ids":["nope"]}`,
			wantStatus: http.StatusBadRequest,
			wantRetgt:  "#night-errors",
			wantInBody: []string{`role="alert"`, "item_ids"},
		},
		{name: "a broken body", date: "2026-12-01", body: `{`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid request"}},
		{name: "a broken date", date: "nope", body: fmt.Sprintf(`{"item_ids":[%q]}`, pyjamas), wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid date"}},
		{
			name: "a missing piece",
			date: "2026-12-01",
			body: fmt.Sprintf(`{"item_ids":[%q]}`, pyjamas),
			setupMock: func(deps piecesDeps) {
				deps.occasions.EXPECT().Ensure(mock.Anything, "sleep").Return(sleep, nil)
				deps.cal.EXPECT().AddPieces(mock.Anything, mock.Anything).Return(service.OutfitDay{}, service.ErrInvalidOutfit)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"That piece is gone"},
		},
		{
			name: "a missing outfit",
			date: "2026-12-01",
			body: fmt.Sprintf(`{"item_ids":[%q]}`, pyjamas),
			setupMock: func(deps piecesDeps) {
				deps.occasions.EXPECT().Ensure(mock.Anything, "sleep").Return(sleep, nil)
				deps.cal.EXPECT().AddPieces(mock.Anything, mock.Anything).Return(service.OutfitDay{}, service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"That piece is gone"},
		},
		{
			name: "the sleep occasion cannot be made",
			date: "2026-12-01",
			body: fmt.Sprintf(`{"item_ids":[%q]}`, pyjamas),
			setupMock: func(deps piecesDeps) {
				deps.occasions.EXPECT().Ensure(mock.Anything, "sleep").Return(service.Occasion{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to add those pieces"},
		},
		{
			name: "saving fails",
			date: "2026-12-01",
			body: fmt.Sprintf(`{"item_ids":[%q]}`, pyjamas),
			setupMock: func(deps piecesDeps) {
				deps.occasions.EXPECT().Ensure(mock.Anything, "sleep").Return(sleep, nil)
				deps.cal.EXPECT().AddPieces(mock.Anything, mock.Anything).Return(service.OutfitDay{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to add those pieces"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, deps := setupPiecesTest(t)
			if tt.setupMock != nil {
				tt.setupMock(deps)
			}
			allowDayPane(deps.outfits, deps.weather)
			allowLastNight(deps.cal, day)
			allowLastNight(deps.cal, today)
			deps.occasions.EXPECT().Active(mock.Anything).Return(nil, nil).Maybe()

			req := authedRequest(t, http.MethodPost, fmt.Sprintf("/calendar/days/%s/pieces?panel=1", tt.date), strings.NewReader(tt.body), userID)
			req = req.WithContext(clock.WithNow(req.Context(), today.Add(12*time.Hour)))
			req.SetPathValue("date", tt.date)
			w := httptest.NewRecorder()

			handler.AddPieces(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantTrigger, w.Header().Get("HX-Trigger"))
			assert.Equal(t, tt.wantRetgt, w.Header().Get("HX-Retarget"))
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_SearchPieces(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	item := func(name, category, colour string) service.Item {
		return service.Item{ID: uuid.Must(uuid.NewV7()), Name: name, Category: category, Color: colour}
	}
	pyjamas := item("Flannel Pyjamas", "Loungewear", "Red")
	hoodie := item("Grey Hoodie", "Tops", "Grey")
	joggers := item("Lounge Joggers", "Bottoms", "Grey")
	joggers.InWash = true
	robe := item("Waffle Robe", "Loungewear", "Grey")
	robe.Archived = true
	night := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, OutfitName: "Cosy Night", Items: []service.Item{hoodie}}
	many := make([]service.Item, 10)
	for i := range many {
		many[i] = item(fmt.Sprintf("Sleep Tee %d", i), "Tops", "White")
	}

	tests := []struct {
		name       string
		query      string
		setupMock  func(deps piecesDeps)
		wantStatus int
		wantOrder  []string
		wantInBody []string
		notInBody  []string
	}{
		{
			name:  "matches name, category and colour with pieces in the wash last",
			query: "?q=GREY",
			setupMock: func(deps piecesDeps) {
				deps.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{joggers, pyjamas, robe, hoodie}, nil)
			},
			wantStatus: http.StatusOK,
			wantOrder:  []string{"Grey Hoodie", "Lounge Joggers"},
			wantInBody: []string{"Bottoms · in the wash", `hx-post="/calendar/days/2026-12-01/pieces?panel=1"`},
			notInBody:  []string{"Flannel Pyjamas", "Waffle Robe", "hx-put"},
		},
		{
			name:  "an empty search lists every live piece",
			query: "?view=week",
			setupMock: func(deps piecesDeps) {
				deps.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{pyjamas, robe}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Flannel Pyjamas", `hx-post="/calendar/days/2026-12-01/pieces?panel=1&amp;view=week"`},
			notInBody:  []string{"Waffle Robe"},
		},
		{
			name:  "pieces already in the night outfit are left out and the rest join it",
			query: fmt.Sprintf("?entry=%s", night.ID),
			setupMock: func(deps piecesDeps) {
				deps.cal.EXPECT().GetEntry(mock.Anything, service.EntryRef{Day: day, ID: night.ID}).Return(&night, nil)
				deps.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{hoodie, pyjamas}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Flannel Pyjamas", fmt.Sprintf(`hx-put="/calendar/entries/%s/items?panel=1"`, night.ID), hoodie.ID.String()},
			notInBody:  []string{"Grey Hoodie", "hx-post"},
		},
		{
			name:  "shows at most eight pieces",
			query: "?q=sleep",
			setupMock: func(deps piecesDeps) {
				deps.items.EXPECT().ListItems(mock.Anything).Return(many, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Sleep Tee 0", "Sleep Tee 7"},
			notInBody:  []string{"Sleep Tee 8", "Sleep Tee 9"},
		},
		{
			name:  "nothing matches",
			query: "?q=tuxedo",
			setupMock: func(deps piecesDeps) {
				deps.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{pyjamas}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"No pieces match."},
		},
		{
			name:  "a missing night outfit",
			query: fmt.Sprintf("?entry=%s", night.ID),
			setupMock: func(deps piecesDeps) {
				deps.cal.EXPECT().GetEntry(mock.Anything, mock.Anything).Return(nil, service.ErrOutfitDayNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"No outfit on this day"},
		},
		{
			name:  "the wardrobe fails to load",
			query: "?q=grey",
			setupMock: func(deps piecesDeps) {
				deps.items.EXPECT().ListItems(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to load your wardrobe"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, deps := setupPiecesTest(t)
			tt.setupMock(deps)

			req := authedRequest(t, http.MethodGet, fmt.Sprintf("/calendar/days/2026-12-01/pieces%s", tt.query), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", "2026-12-01")
			w := httptest.NewRecorder()

			handler.SearchPieces(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			body := w.Body.String()
			for _, s := range tt.wantInBody {
				assert.Contains(t, body, s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, body, s)
			}
			for i := 1; i < len(tt.wantOrder); i++ {
				assert.Less(t, strings.Index(body, tt.wantOrder[i-1]), strings.Index(body, tt.wantOrder[i]), "%s before %s", tt.wantOrder[i-1], tt.wantOrder[i])
			}
		})
	}
}

type piecesDeps struct {
	cal       *mocks.MockCalendarService
	outfits   *mocks.MockOutfitService
	weather   *mocks.MockCalendarForecaster
	items     *mocks.MockCalendarItems
	occasions *mocks.MockCalendarOccasions
}

func setupPiecesTest(t *testing.T) (*handlers.CalendarHandler, piecesDeps) {
	t.Helper()

	deps := piecesDeps{
		cal:       mocks.NewMockCalendarService(t),
		outfits:   mocks.NewMockOutfitService(t),
		weather:   mocks.NewMockCalendarForecaster(t),
		items:     mocks.NewMockCalendarItems(t),
		occasions: mocks.NewMockCalendarOccasions(t),
	}
	handler := handlers.NewCalendarHandler(handlers.NewCalendarHandlerInput{
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Calendar:  deps.cal,
		Outfits:   deps.outfits,
		Weather:   deps.weather,
		Occasions: deps.occasions,
		Items:     deps.items,
		Validate:  httptransport.NewRequestValidator(),
	})
	return handler, deps
}
