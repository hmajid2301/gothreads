package handlers_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitCalendarHandler_SurpriseDay(t *testing.T) {
	t.Parallel()

	y, m, d := time.Now().UTC().Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	date := today.Format(time.DateOnly)
	dayURL := fmt.Sprintf("/calendar/days/%s", date)
	previousID, nextID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	next := service.Outfit{ID: nextID, Name: "Linen Day"}
	saved := service.OutfitDay{Day: today, OutfitID: nextID, OutfitName: "Linen Day", Status: service.OutfitDayWorn}

	tests := []struct {
		name       string
		date       string
		setupMock  func(*mocks.MockCalendarService, *mocks.MockOutfitService)
		wantStatus int
		wantHeader string
		wantInBody []string
		notInBody  []string
	}{
		{
			name: "nothing planned sets the top outfit and undo clears the day",
			date: date,
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
				outfits.EXPECT().NextSavedForDay(mock.Anything, service.NextSavedForDayInput{Day: today}).Return(next, nil)
				cal.EXPECT().ReplaceOutfitDay(mock.Anything, today, today.AddDate(0, 0, -1), nextID).Return(saved, nil)
			},
			wantStatus: http.StatusOK,
			wantHeader: "calendar-day-changed",
			wantInBody: []string{"Logged Linen Day as worn", fmt.Sprintf(`hx-delete="%s"`, dayURL), ">Undo</button>"},
			notInBody:  []string{"hx-put"},
		},
		{
			name: "worn outfit moves on and undo puts it back",
			date: date,
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetDay(mock.Anything, today).Return(&service.OutfitDay{OutfitID: previousID, Status: service.OutfitDayWorn}, nil)
				outfits.EXPECT().NextSavedForDay(mock.Anything, service.NextSavedForDayInput{Day: today, Current: previousID}).Return(next, nil)
				cal.EXPECT().ReplaceOutfitDay(mock.Anything, today, today.AddDate(0, 0, -1), nextID).Return(saved, nil)
			},
			wantStatus: http.StatusOK,
			wantHeader: "calendar-day-changed",
			wantInBody: []string{fmt.Sprintf(`hx-put="%s"`, dayURL), fmt.Sprintf(`{&#34;outfit_id&#34;:&#34;%s&#34;,&#34;replace&#34;:true}`, previousID)},
			notInBody:  []string{"hx-delete"},
		},
		{
			name: "undo keeps a planned outfit planned",
			date: date,
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetDay(mock.Anything, today).Return(&service.OutfitDay{OutfitID: previousID, Status: service.OutfitDayPlanned}, nil)
				outfits.EXPECT().NextSavedForDay(mock.Anything, service.NextSavedForDayInput{Day: today, Current: previousID}).Return(next, nil)
				cal.EXPECT().ReplaceOutfitDay(mock.Anything, today, today.AddDate(0, 0, -1), nextID).Return(saved, nil)
			},
			wantStatus: http.StatusOK,
			wantHeader: "calendar-day-changed",
			wantInBody: []string{fmt.Sprintf(`&#34;today&#34;:&#34;%s&#34;`, today.AddDate(0, 0, -1).Format(time.DateOnly))},
		},
		{
			name: "no other outfit warns without saving",
			date: date,
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
				outfits.EXPECT().NextSavedForDay(mock.Anything, mock.Anything).Return(service.Outfit{}, service.ErrNoOtherOutfit)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"No other saved outfits to pick"},
		},
		{
			name: "day lookup fails",
			date: date,
			setupMock: func(cal *mocks.MockCalendarService, _ *mocks.MockOutfitService) {
				cal.EXPECT().GetDay(mock.Anything, today).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to pick an outfit"},
		},
		{
			name: "ranking fails",
			date: date,
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
				outfits.EXPECT().NextSavedForDay(mock.Anything, mock.Anything).Return(service.Outfit{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to pick an outfit"},
		},
		{
			name: "saving fails",
			date: date,
			setupMock: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				cal.EXPECT().GetDay(mock.Anything, today).Return(nil, nil)
				outfits.EXPECT().NextSavedForDay(mock.Anything, mock.Anything).Return(next, nil)
				cal.EXPECT().ReplaceOutfitDay(mock.Anything, today, today.AddDate(0, 0, -1), nextID).Return(service.OutfitDay{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to save day"},
		},
		{name: "invalid date", date: "nope", wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid date"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, weather := setupCalendarTest(t)
			weather.EXPECT().Forecast(mock.Anything).Return(nil, nil).Maybe()
			if tt.setupMock != nil {
				tt.setupMock(cal, outfits)
			}

			req := authedRequest(t, http.MethodPost, fmt.Sprintf("/calendar/days/%s/surprise", tt.date), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", tt.date)
			w := httptest.NewRecorder()

			handler.SurpriseDay(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantHeader, w.Header().Get("HX-Trigger"))
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}
