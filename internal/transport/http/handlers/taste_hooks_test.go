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

	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitTasteHooks_SetEntryItems(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	entryID, outfitID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	shirt, chinos, jeans, loafers := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	before := &service.OutfitDay{ID: entryID, Day: day, OutfitID: outfitID, Items: []service.Item{{ID: shirt}, {ID: chinos}}}
	swapCtx := map[string]string{"day": "2026-12-03", "source": "swap"}

	tests := []struct {
		name    string
		itemIDs []uuid.UUID
		want    []service.TasteSignal
	}{
		{
			name:    "removed pieces swap out, added pieces swap in",
			itemIDs: []uuid.UUID{shirt, jeans, loafers},
			want: []service.TasteSignal{
				{Kind: service.TasteSwapOut, ItemID: chinos, OutfitID: outfitID, Weight: 1, Context: swapCtx},
				{Kind: service.TasteSwapIn, ItemID: jeans, OutfitID: outfitID, Weight: 1, Context: swapCtx},
				{Kind: service.TasteSwapIn, ItemID: loafers, OutfitID: outfitID, Weight: 1, Context: swapCtx},
			},
		},
		{name: "same pieces record nothing", itemIDs: []uuid.UUID{chinos, shirt}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cal, taste := mocks.NewMockCalendarService(t), mocks.NewMockTasteRecorder(t)
			ref := service.EntryRef{Day: day, ID: entryID}
			cal.EXPECT().GetEntry(mock.Anything, ref).Return(before, nil)
			cal.EXPECT().SetEntryItems(mock.Anything, service.SetCalendarEntryItemsInput{Ref: ref, ItemIDs: tt.itemIDs}).Return(service.OutfitDay{Swapped: true}, nil)
			if tt.want != nil {
				taste.EXPECT().Record(mock.Anything, tt.want).Return()
			}
			handler := newTasteCalendarHandler(cal, taste)
			body := fmt.Sprintf(`{"date":"2026-12-03","item_ids":[%s]}`, quotedIDs(tt.itemIDs))
			req := authedRequest(t, http.MethodPut, fmt.Sprintf("/calendar/entries/%s/items", entryID), strings.NewReader(body), uuid.Must(uuid.NewV7()))
			req.SetPathValue("entry", entryID.String())
			w := httptest.NewRecorder()

			handler.SetEntryItems(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
		})
	}
}

func TestUnitTasteHooks_SurpriseDay(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	previousID, nextID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		current *service.OutfitDay
		want    []service.TasteSignal
	}{
		{
			name:    "replacing a planned outfit skips it",
			current: &service.OutfitDay{Day: day, OutfitID: previousID, Status: service.OutfitDayPlanned},
			want: []service.TasteSignal{{
				Kind: service.TasteSkipSuggestion, OutfitID: previousID, Weight: 1, Context: map[string]string{"day": "2026-12-03", "source": "surprise"},
			}},
		},
		{name: "replacing a worn outfit records nothing", current: &service.OutfitDay{Day: day, OutfitID: previousID, Status: service.OutfitDayWorn}},
		{name: "empty day records nothing"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cal, outfits, taste := mocks.NewMockCalendarService(t), mocks.NewMockOutfitService(t), mocks.NewMockTasteRecorder(t)
			weather := mocks.NewMockCalendarForecaster(t)
			weather.EXPECT().Forecast(mock.Anything).Return(nil, nil).Maybe()
			cal.EXPECT().GetDay(mock.Anything, day).Return(tt.current, nil)
			outfits.EXPECT().NextSavedForDay(mock.Anything, mock.Anything).Return(service.Outfit{ID: nextID, Name: "Linen Day"}, nil)
			cal.EXPECT().ReplaceOutfitDay(mock.Anything, day, day.AddDate(0, 0, -1), nextID).Return(service.OutfitDay{Day: day, OutfitID: nextID, OutfitName: "Linen Day"}, nil)
			if tt.want != nil {
				taste.EXPECT().Record(mock.Anything, tt.want).Return()
			}
			handler := handlers.NewCalendarHandler(handlers.NewCalendarHandlerInput{
				Logger: slog.New(slog.DiscardHandler), Calendar: cal, Outfits: outfits, Weather: weather, Taste: taste,
				Validate: httptransport.NewRequestValidator(),
			})
			req := authedRequest(t, http.MethodPost, "/calendar/days/2026-12-03/surprise", nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", "2026-12-03")
			w := httptest.NewRecorder()

			handler.SurpriseDay(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
		})
	}
}

func TestUnitTasteHooks_SetDay(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	previousID, chosenID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	planned := &service.OutfitDay{Day: day, OutfitID: previousID, Status: service.OutfitDayPlanned}

	tests := []struct {
		name       string
		body       string
		current    *service.OutfitDay
		currentErr error
		want       []service.TasteSignal
	}{
		{
			name:    "replacing a planned outfit skips it",
			body:    fmt.Sprintf(`{"outfit_id":%q,"replace":true}`, chosenID),
			current: planned,
			want: []service.TasteSignal{{
				Kind: service.TasteSkipSuggestion, OutfitID: previousID, Weight: 1, Context: map[string]string{"day": "2026-12-03", "source": "day_editor"},
			}},
		},
		{name: "keeping the planned outfit records nothing", body: fmt.Sprintf(`{"outfit_id":%q,"replace":true}`, previousID), current: planned},
		{name: "adding beside a planned outfit records nothing", body: fmt.Sprintf(`{"outfit_id":%q}`, chosenID)},
		{
			name: "picking a home alternative records a pick",
			body: fmt.Sprintf(`{"outfit_id":%q,"source":"alternative"}`, chosenID),
			want: []service.TasteSignal{{
				Kind: service.TastePickSuggestion, OutfitID: chosenID, Weight: 1, Context: map[string]string{"day": "2026-12-03", "source": "alternative"},
			}},
		},
		{name: "a failed day lookup still saves without a signal", body: fmt.Sprintf(`{"outfit_id":%q,"replace":true}`, chosenID), currentErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cal, taste := mocks.NewMockCalendarService(t), mocks.NewMockTasteRecorder(t)
			saved := service.OutfitDay{Day: day, OutfitName: "Office Fit"}
			if strings.Contains(tt.body, `"replace":true`) {
				cal.EXPECT().GetDay(mock.Anything, day).Return(tt.current, tt.currentErr)
				cal.EXPECT().ReplaceOutfitDay(mock.Anything, day, mock.Anything, mock.Anything).Return(saved, nil)
			} else {
				cal.EXPECT().SetOutfitDay(mock.Anything, day, mock.Anything, mock.Anything).Return(saved, nil)
			}
			cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{saved}, nil).Maybe()
			if tt.want != nil {
				taste.EXPECT().Record(mock.Anything, tt.want).Return()
			}
			handler := newTasteCalendarHandler(cal, taste)
			req := authedRequest(t, http.MethodPut, "/calendar/days/2026-12-03", strings.NewReader(tt.body), uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", "2026-12-03")
			w := httptest.NewRecorder()

			handler.SetDay(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
		})
	}

	t.Run("unknown source is rejected", func(t *testing.T) {
		t.Parallel()

		handler := newTasteCalendarHandler(mocks.NewMockCalendarService(t), mocks.NewMockTasteRecorder(t))
		body := fmt.Sprintf(`{"outfit_id":%q,"source":"elsewhere"}`, chosenID)
		req := authedRequest(t, http.MethodPut, "/calendar/days/2026-12-03", strings.NewReader(body), uuid.Must(uuid.NewV7()))
		req.SetPathValue("date", "2026-12-03")
		w := httptest.NewRecorder()

		handler.SetDay(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestUnitTasteHooks_AskWear(t *testing.T) {
	t.Parallel()

	userID, itemID, outfitID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())

	tests := []struct {
		name   string
		setErr error
		want   []service.TasteSignal
		status int
	}{
		{
			name:   "wearing an Ask outfit records a pick",
			status: http.StatusOK,
			want: []service.TasteSignal{{
				Kind: service.TastePickSuggestion, OutfitID: outfitID, Weight: 1, Context: map[string]string{"day": "2099-01-15", "source": "ask"},
			}},
		},
		{name: "a failed save records nothing", setErr: assert.AnError, status: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			outfits, calendar, taste := mocks.NewMockStylistOutfits(t), mocks.NewMockStylistCalendar(t), mocks.NewMockTasteRecorder(t)
			outfits.EXPECT().CreateOutfit(mock.Anything, userID, mock.Anything).Return(service.Outfit{ID: outfitID}, nil)
			calendar.EXPECT().SetOutfitDay(mock.Anything, time.Date(2099, 1, 15, 0, 0, 0, 0, time.UTC), mock.Anything, outfitID).Return(service.OutfitDay{}, tt.setErr)
			if tt.want != nil {
				taste.EXPECT().Record(mock.Anything, tt.want).Return()
			}
			handler := handlers.NewStylistHandler(handlers.NewStylistHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Service: mocks.NewMockStylistService(t),
				Outfits: outfits, Calendar: calendar, Taste: taste, Validate: validator.New(),
			})
			req := httptest.NewRequest(http.MethodPost, "/ask/wear", strings.NewReader(fmt.Sprintf("item_ids=%s&date=2099-01-15", itemID)))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: userID, IsAuthenticated: true}))
			w := httptest.NewRecorder()

			handler.Wear(w, req)

			assert.Equal(t, tt.status, w.Code)
		})
	}
}

func TestUnitTasteHooks_SetManualRating(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	ratingSignal := func(weight int) []service.TasteSignal {
		return []service.TasteSignal{{Kind: service.TasteRating, OutfitID: outfitID, Weight: weight, Context: map[string]string{"source": "manual"}}}
	}

	tests := []struct {
		name     string
		method   string
		body     string
		storeErr error
		want     []service.TasteSignal
		status   int
	}{
		{name: "score 9 weighs +4", method: http.MethodPut, body: `{"score":9}`, want: ratingSignal(4), status: http.StatusOK},
		{name: "score 0 weighs -5", method: http.MethodPut, body: `{"score":0}`, want: ratingSignal(-5), status: http.StatusOK},
		{name: "clearing a rating records nothing", method: http.MethodDelete, status: http.StatusOK},
		{name: "a failed save records nothing", method: http.MethodPut, body: `{"score":7}`, storeErr: assert.AnError, status: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, taste := mocks.NewMockOutfitService(t), mocks.NewMockTasteRecorder(t)
			svc.EXPECT().SetManualRating(mock.Anything, mock.Anything).Return(tt.storeErr)
			if tt.want != nil {
				taste.EXPECT().Record(mock.Anything, tt.want).Return()
			}
			handler := handlers.NewOutfitHandler(slog.New(slog.DiscardHandler), svc).WithTaste(taste)
			req := authedRequest(t, tt.method, fmt.Sprintf("/outfits/%s/manual-rating", outfitID), strings.NewReader(tt.body), uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", outfitID.String())
			w := httptest.NewRecorder()

			handler.SetManualRating(w, req)

			assert.Equal(t, tt.status, w.Code)
		})
	}
}

func newTasteCalendarHandler(cal handlers.CalendarService, taste handlers.TasteRecorder) *handlers.CalendarHandler {
	return handlers.NewCalendarHandler(handlers.NewCalendarHandlerInput{
		Logger: slog.New(slog.DiscardHandler), Calendar: cal, Taste: taste, Validate: httptransport.NewRequestValidator(),
	})
}

func quotedIDs(ids []uuid.UUID) string {
	quoted := make([]string, len(ids))
	for i, id := range ids {
		quoted[i] = fmt.Sprintf("%q", id)
	}
	return strings.Join(quoted, ",")
}
