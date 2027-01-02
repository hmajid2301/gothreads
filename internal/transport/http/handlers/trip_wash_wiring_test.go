package handlers_test

import (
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

	"gothreads/internal/clock"
	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitHomeTripWashPrompt(t *testing.T) {
	userID := uuid.Must(uuid.NewV7())
	trip := uuid.Must(uuid.NewV7())
	for _, tc := range []struct {
		name   string
		prompt *service.TripWashPrompt
		err    error
		want   bool
	}{
		{name: "shows the prompt", prompt: &service.TripWashPrompt{TripID: trip, Destination: "Lisbon", ItemIDs: []uuid.UUID{uuid.Must(uuid.NewV7())}}, want: true},
		{name: "no trip to wash"},
		{name: "errors keep home working", err: assert.AnError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, m := setupHomeHandler(t)
			trips := mocks.NewMockHomeTrips(t)
			trips.EXPECT().WashPrompt(mock.Anything, userID, mock.Anything).Return(tc.prompt, tc.err)
			handler := handlers.NewWardrobeHandler(handlers.NewWardrobeHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Service: m.items, Outfits: m.outfits,
				Calendar: m.calendar, LastWorn: m.lastWorn, Weather: m.weather, Trips: trips,
			})
			m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{}, nil)
			m.outfits.EXPECT().HasOutfits(mock.Anything).Return(false, nil)
			m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)

			w := httptest.NewRecorder()
			handler.ShowHome(w, authedRequest(t, http.MethodGet, "/", nil, userID))

			require.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, tc.want, strings.Contains(w.Body.String(), "Back from Lisbon: 1 item worn"))
		})
	}
}

func TestUnitCalendarTripRailWiring(t *testing.T) {
	userID := uuid.Must(uuid.NewV7())
	trip := uuid.Must(uuid.NewV7())
	cal := mocks.NewMockCalendarService(t)
	trips := mocks.NewMockCalendarTrips(t)
	from, to := time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	cal.EXPECT().ListRange(mock.Anything, from, to).Return(nil, nil)
	cal.EXPECT().ListRange(mock.Anything, time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)).Return(nil, nil)
	upcoming, horizon := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 2, 16, 0, 0, 0, 0, time.UTC)
	cal.EXPECT().ListRange(mock.Anything, upcoming, horizon).Return(nil, nil)
	trips.EXPECT().Spans(mock.Anything, userID, upcoming, horizon).Return(nil, nil)
	trips.EXPECT().Spans(mock.Anything, userID, from, to).Return([]service.TripSpan{{
		ID: trip, Destination: "Lisbon", Depart: time.Date(2027, 1, 7, 0, 0, 0, 0, time.UTC), Return: time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC),
	}}, nil)
	weather := mocks.NewMockCalendarForecaster(t)
	weather.EXPECT().Forecast(mock.Anything).Return(nil, nil)
	handler := handlers.NewCalendarHandler(handlers.NewCalendarHandlerInput{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Calendar: cal, Outfits: mocks.NewMockOutfitService(t),
		Weather: weather, Occasions: mocks.NewMockCalendarOccasions(t), Trips: trips, Validate: httptransport.NewRequestValidator(),
	})

	w := httptest.NewRecorder()
	req := authedRequest(t, http.MethodGet, "/calendar?date=2027-01-07", nil, userID)
	handler.ShowCalendar(w, req.WithContext(clock.WithNow(req.Context(), time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC))))

	require.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	assert.Equal(t, 4, strings.Count(body, `title="Lisbon trip"`))
	assert.Equal(t, 4, strings.Count(body, `<span aria-hidden="true">✈</span>`))
	assert.Equal(t, 4, strings.Count(body, `<span class="sr-only">Lisbon trip</span>`))
	assert.NotContains(t, body, "bg-info -mx-0.5")
}
