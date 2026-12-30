package handlers_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitSaveOutfitHandler(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())

	tests := []struct {
		name         string
		path         string
		body         string
		setup        func(*mocks.MockOutfitService)
		wantStatus   int
		wantRedirect string
		wantInBody   string
	}{
		{
			name: "saves under the given name", path: id.String(), body: `{"name":"  Chinos Friday "}`,
			setup: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().SaveOutfit(mock.Anything, service.SaveOutfitInput{ID: id, Name: "Chinos Friday"}).Return(service.Outfit{ID: id}, nil)
			},
			wantStatus: http.StatusOK, wantRedirect: fmt.Sprintf("/outfits/%s", id),
		},
		{name: "an empty name is rejected", path: id.String(), body: `{"name":"  "}`, setup: func(*mocks.MockOutfitService) {}, wantStatus: http.StatusBadRequest, wantInBody: "Invalid value for Name"},
		{name: "a bad id is rejected", path: "nope", body: `{"name":"x"}`, setup: func(*mocks.MockOutfitService) {}, wantStatus: http.StatusBadRequest},
		{
			name: "a missing outfit is not found", path: id.String(), body: `{"name":"x"}`,
			setup: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().SaveOutfit(mock.Anything, mock.Anything).Return(service.Outfit{}, service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupOutfitMockTest(t)
			tt.setup(svc)
			req := authedRequest(t, http.MethodPost, fmt.Sprintf("/outfits/%s/save", tt.path), strings.NewReader(tt.body), uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.path)
			w := httptest.NewRecorder()

			handler.SaveOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantRedirect, w.Header().Get("HX-Redirect"))
			assert.Contains(t, w.Body.String(), tt.wantInBody)
		})
	}
}

func TestUnitRemoveFromSavedHandler(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantInBody string
	}{
		{name: "removes a worn outfit from saved", wantStatus: http.StatusOK},
		{name: "an outfit never worn is refused", err: service.ErrOutfitNeverWorn, wantStatus: http.StatusConflict, wantInBody: "delete it instead"},
		{name: "a missing outfit is not found", err: service.ErrOutfitNotFound, wantStatus: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupOutfitMockTest(t)
			svc.EXPECT().RemoveFromSaved(mock.Anything, id).Return(service.Outfit{ID: id, Unsaved: true}, tt.err)
			req := authedRequest(t, http.MethodPost, fmt.Sprintf("/outfits/%s/unsave", id), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", id.String())
			w := httptest.NewRecorder()

			handler.RemoveFromSaved(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantInBody)
			if tt.err == nil {
				assert.Equal(t, fmt.Sprintf("/outfits/%s", id), w.Header().Get("HX-Redirect"))
			}
		})
	}
}

func TestUnitShowWornOutfits(t *testing.T) {
	t.Parallel()

	handler, svc, _ := setupOutfitMockTest(t)
	id := uuid.Must(uuid.NewV7())
	svc.EXPECT().ListWornOutfits(mock.Anything).Return([]service.WornOutfit{{
		Outfit: service.Outfit{ID: id, Name: "Grey Tee + Chinos", Unsaved: true},
		Days: []service.OutfitDayRef{
			{Day: time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC), Status: service.OutfitDayPlanned},
			{Day: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC), Status: service.OutfitDayWorn},
		},
	}}, nil)
	req := authedRequest(t, http.MethodGet, "/outfits?tab=worn", nil, uuid.Must(uuid.NewV7()))
	w := httptest.NewRecorder()

	handler.ShowOutfits(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	for _, want := range []string{"Grey Tee + Chinos", "Worn Tue 29 Dec", "Planned Sat 2 Jan", `href="/outfits?tab=worn"`, fmt.Sprintf(`data-worn-outfit="%s"`, id)} {
		assert.Contains(t, body, want)
	}
}

func TestUnitSaveEntryOutfit(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	entryID, outfitID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	unsaved := service.OutfitDay{ID: entryID, Day: day, OutfitID: outfitID, OutfitName: "Grey Tee + Chinos", OutfitUnsaved: true, Status: service.OutfitDayWorn}

	tests := []struct {
		name       string
		entry      uuid.UUID
		body       string
		setup      func(*mocks.MockCalendarService, *mocks.MockOutfitService)
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{
			name: "saves the day's outfit and redraws the day", entry: entryID, body: `{"name":"Chinos Friday","today":"2026-12-02"}`,
			setup: func(cal *mocks.MockCalendarService, outfits *mocks.MockOutfitService) {
				saved := unsaved
				saved.OutfitUnsaved, saved.OutfitName = false, "Chinos Friday"
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{unsaved}, nil).Once()
				outfits.EXPECT().SaveOutfit(mock.Anything, service.SaveOutfitInput{ID: outfitID, Name: "Chinos Friday"}).Return(service.Outfit{ID: outfitID}, nil)
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{saved}, nil).Once()
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Saved to Outfits", "Chinos Friday", `id="day-editor-title"`},
			notInBody:  []string{"data-save-outfit"},
		},
		{
			name: "an entry that isn't on the day is not found", entry: uuid.Must(uuid.NewV7()), body: `{"name":"Chinos Friday"}`,
			setup: func(cal *mocks.MockCalendarService, _ *mocks.MockOutfitService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{unsaved}, nil)
			},
			wantStatus: http.StatusNotFound,
		},
		{name: "a name is required", entry: entryID, body: `{"name":""}`, setup: func(*mocks.MockCalendarService, *mocks.MockOutfitService) {}, wantStatus: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, weather := setupCalendarTest(t)
			tt.setup(cal, outfits)
			weather.EXPECT().Forecast(mock.Anything).Return(nil, nil).Maybe()
			outfits.EXPECT().BrowseOutfits(mock.Anything, mock.Anything).Return(service.OutfitBrowse{}, nil).Maybe()
			outfits.EXPECT().ListItemsForBuilder(mock.Anything).Return(nil, nil).Maybe()
			outfits.EXPECT().SuggestForDay(mock.Anything, mock.Anything, mock.Anything, 3).Return(nil, nil).Maybe()
			cal.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
			req := authedRequest(t, http.MethodPost, fmt.Sprintf("/calendar/days/2026-12-01/entries/%s/save-outfit", tt.entry), strings.NewReader(tt.body), uuid.Must(uuid.NewV7()))
			req = req.WithContext(clock.WithNow(req.Context(), time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)))
			req.SetPathValue("date", "2026-12-01")
			req.SetPathValue("entry", tt.entry.String())
			w := httptest.NewRecorder()

			handler.SaveEntryOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, want := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), want)
			}
			for _, unwanted := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), unwanted)
			}
		})
	}
}

