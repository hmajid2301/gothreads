package handlers_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
)

func TestUnitCalendarHandler_ShowPastPlans(t *testing.T) {
	t.Parallel()

	plan := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: time.Now().UTC().AddDate(0, 0, -2), OutfitName: "Office Oxford", Status: service.OutfitDayPlanned}

	tests := []struct {
		name       string
		plans      []service.OutfitDay
		err        error
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{name: "renders the prompt", plans: []service.OutfitDay{plan}, wantStatus: http.StatusOK, wantInBody: []string{`id="past-plans"`, "Office Oxford", "Mark worn"}},
		{name: "renders nothing once every plan is settled", wantStatus: http.StatusOK, notInBody: []string{"past-plans"}},
		{name: "store errors render nothing", err: errors.New("boom"), wantStatus: http.StatusOK, notInBody: []string{"past-plans"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, _, _ := setupCalendarTest(t)
			cal.EXPECT().PastPlans(mock.Anything, mock.AnythingOfType("time.Time")).Return(tt.plans, tt.err)
			req := authedRequest(t, http.MethodGet, "/calendar/past-plans", nil, uuid.Must(uuid.NewV7()))
			w := httptest.NewRecorder()

			handler.ShowPastPlans(w, req)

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

func TestUnitWardrobeHandler_ShowHomePastPlans(t *testing.T) {
	t.Parallel()

	plan := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: time.Now().UTC().AddDate(0, 0, -2), OutfitName: "Office Oxford", Status: service.OutfitDayPlanned}

	tests := []struct {
		name    string
		plans   []service.OutfitDay
		err     error
		want    []string
		missing []string
	}{
		{name: "home asks about unconfirmed past plans", plans: []service.OutfitDay{plan}, want: []string{`id="past-plans"`, "Confirm past plans", "Office Oxford"}},
		{name: "home stays quiet with nothing to confirm", missing: []string{`id="past-plans"`}},
		{name: "home still renders when past plans fail", err: errors.New("boom"), missing: []string{`id="past-plans"`}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, m := newWardrobeHandler(t)
			m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
			m.outfits.EXPECT().HasOutfits(mock.Anything).Return(true, nil)
			m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
			m.outfits.EXPECT().ListNotWornLately(mock.Anything, mock.Anything).Return(nil, nil)
			m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
			m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			m.calendar.EXPECT().PastPlans(mock.Anything, mock.AnythingOfType("time.Time")).Return(tt.plans, tt.err)
			w := httptest.NewRecorder()

			handler.ShowHome(w, authedRequest(t, http.MethodGet, "/", nil, uuid.Must(uuid.NewV7())))

			assert.Equal(t, http.StatusOK, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}
