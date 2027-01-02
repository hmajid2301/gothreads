package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/clock"
	"gothreads/internal/service"
)

func TestUnitCalendarHandler_WeekTries(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	monday, sunday := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)
	saturday := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	airport := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Airport Comfy", Items: []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Grey Cardigan", Category: "Outerwear"}}}
	sundayBefore := service.OutfitDay{Day: monday.AddDate(0, 0, -1), OutfitName: "Cosy Sunday", Status: service.OutfitDayWorn}
	planned := func(day time.Time) service.OutfitDay {
		return service.OutfitDay{Day: day, OutfitName: "Planned", Status: service.OutfitDayPlanned}
	}
	everyDay := func(except ...time.Time) []service.OutfitDay {
		var days []service.OutfitDay
		for d := monday; !d.After(sunday); d = d.AddDate(0, 0, 1) {
			if !containsDate(except, d) {
				days = append(days, planned(d))
			}
		}
		return days
	}

	tests := []struct {
		name      string
		week      []service.OutfitDay
		wantTries bool
		want      []string
		missing   []string
	}{
		{
			name:      "free days ahead show a try with plan it",
			week:      everyDay(saturday),
			wantTries: true,
			want: []string{
				"data-try", ">Try</span>", "Airport Comfy", "Last worn 63 days ago", `hx-post="/calendar/entries?view=week"`,
				`:hx-vals="JSON.stringify({ date: &#34;2027-01-02&#34;, outfit_ids: [&#34;` + airport.ID.String() + `&#34;], today })"`,
				`aria-label="Plan Airport Comfy for Saturday 2 January"`, ">Plan it</button>",
				`hx-trigger="calendar-days-filled from:body, calendar-day-changed from:body, calendar-selection-reconcile[detail.week] from:body"`,
			},
		},
		{
			name:    "a fully planned week asks for no tries",
			week:    everyDay(),
			missing: []string{"data-try", "Plan it"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, weather := setupCalendarTest(t)
			cal.EXPECT().ListRange(mock.Anything, monday, sunday).Return(tt.week, nil)
			cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)).Return(nil, nil)
			cal.EXPECT().ListRange(mock.Anything, today, today.AddDate(0, 0, 15)).Return(tt.week, nil)
			if tt.wantTries {
				cal.EXPECT().ListRange(mock.Anything, sundayBefore.Day, sundayBefore.Day).Return([]service.OutfitDay{sundayBefore}, nil)
				weather.EXPECT().Forecast(mock.Anything).Return(nil, nil)
				outfits.EXPECT().WeekTries(mock.Anything, mock.MatchedBy(func(in service.WeekTriesInput) bool {
					return len(in.Days) == 7 && in.Days[0].Equal(monday) && in.Today.Equal(today) && len(in.Entries) == 7 && in.Entries[0].OutfitName == "Cosy Sunday"
				})).Return(map[string]service.OutfitSuggestion{"2027-01-02": {Outfit: airport, Reason: "Last worn 63 days ago"}}, nil)
			} else {
				weather.EXPECT().Forecast(mock.Anything).Return(nil, nil).Maybe()
			}

			req := authedRequest(t, http.MethodGet, "/calendar?date=2026-12-29", nil, uuid.Must(uuid.NewV7()))
			req = req.WithContext(clock.WithNow(req.Context(), today.Add(12*time.Hour)))
			w := httptest.NewRecorder()
			handler.ShowCalendar(w, req)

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

func containsDate(days []time.Time, day time.Time) bool {
	for _, d := range days {
		if d.Equal(day) {
			return true
		}
	}
	return false
}
