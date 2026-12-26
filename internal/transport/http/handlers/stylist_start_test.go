package handlers_test

import (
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
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitStylistHandlerStartPrompts(t *testing.T) {
	t.Parallel()

	today := clock.TodayAt(time.Now(), time.UTC)
	old := today.AddDate(0, -6, 0)
	knit := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Cream Knit", CreatedAt: old}
	shirt := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt", CreatedAt: old, InWash: true}
	worn := map[uuid.UUID]time.Time{shirt.ID: today.AddDate(0, 0, -1)}
	sunny := service.WeatherReport{
		Location: &service.Location{Name: "London"},
		Weather:  &service.Weather{Code: 0, TempMin: 4, TempMax: 9},
	}
	inTwo := today.AddDate(0, 0, 2)
	interview := service.OutfitDay{Day: inTwo, OutfitName: "Navy suit", Occasions: []service.Occasion{{Name: "Interview"}}}
	plain := service.OutfitDay{Day: today, OutfitName: "Jeans day"}
	weekday := inTwo.Weekday().String()

	weatherCard := []string{`data-prompt="What should I wear today?"`, "Clear, 4–9°C in London"}
	calendarCard := []string{
		weekday + ": Interview",
		"From your calendar · Navy suit",
		`data-prompt="What should I wear to Interview on ` + weekday + `?"`,
	}
	idleCard := []string{"Style something I haven&#39;t worn", "1 piece idle for 30+ days", "like my Cream Knit."}
	laundryCard := []string{"Dress me around the laundry", "1 piece needs a wash"}
	fallbackToday := []string{`data-prompt="What should I wear today?"`, "Picks from your wardrobe"}
	fallbackLately := []string{`data-prompt="What haven&#39;t I worn lately?"`}

	tests := []struct {
		name       string
		deps       startDeps
		wantCards  int
		contains   [][]string
		notContain []string
	}{
		{
			name:      "every source gives a card",
			deps:      startDeps{report: sunny, days: []service.OutfitDay{plain, interview}, items: []service.Item{knit, shirt}, lastWorn: worn},
			wantCards: 4,
			contains:  [][]string{weatherCard, calendarCard, idleCard, laundryCard},
			notContain: []string{"Picks from your wardrobe", "Jeans day"},
		},
		{
			name:       "no weather location leaves the weather card out",
			deps:       startDeps{days: []service.OutfitDay{interview}, items: []service.Item{knit, shirt}, lastWorn: worn},
			wantCards:  3,
			contains:   [][]string{calendarCard, idleCard, laundryCard},
			notContain: []string{`data-prompt="What should I wear today?"`},
		},
		{
			name:       "weather error leaves the weather card out",
			deps:       startDeps{reportErr: assert.AnError, days: []service.OutfitDay{interview}, items: []service.Item{knit, shirt}, lastWorn: worn},
			wantCards:  3,
			notContain: []string{"in London"},
		},
		{
			name:       "entries without an occasion give no calendar card",
			deps:       startDeps{report: sunny, days: []service.OutfitDay{plain}, items: []service.Item{knit, shirt}, lastWorn: worn},
			wantCards:  3,
			contains:   [][]string{weatherCard, idleCard, laundryCard},
			notContain: []string{"From your calendar"},
		},
		{
			name:       "calendar error leaves the calendar card out",
			deps:       startDeps{report: sunny, daysErr: assert.AnError, items: []service.Item{knit, shirt}, lastWorn: worn},
			wantCards:  3,
			notContain: []string{"From your calendar"},
		},
		{
			name:       "last-worn error leaves the idle card out",
			deps:       startDeps{report: sunny, days: []service.OutfitDay{interview}, items: []service.Item{knit, shirt}, lastWornErr: assert.AnError},
			wantCards:  3,
			contains:   [][]string{weatherCard, calendarCard, laundryCard},
			notContain: []string{"idle for"},
		},
		{
			name:      "one source is topped up with today's fallback",
			deps:      startDeps{items: []service.Item{shirt}, lastWorn: worn},
			wantCards: 2,
			contains:  [][]string{laundryCard, fallbackToday},
		},
		{
			name:       "weather alone is topped up without repeating today",
			deps:       startDeps{report: sunny},
			wantCards:  2,
			contains:   [][]string{weatherCard, fallbackLately},
			notContain: []string{"Picks from your wardrobe"},
		},
		{
			name:      "nothing to go on shows both fallbacks",
			deps:      startDeps{itemsErr: assert.AnError},
			wantCards: 2,
			contains:  [][]string{fallbackToday, fallbackLately},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := newStartHandler(t, tt.deps)
			req := httptest.NewRequest(http.MethodGet, "/ask/new", nil)
			req = req.WithContext(clock.WithLocation(auth.SetInContext(t.Context(), auth.User{UserID: startUserID, IsAuthenticated: true}), time.UTC))
			rec := httptest.NewRecorder()

			h.New(rec, req)

			require.Equal(t, http.StatusOK, rec.Code)
			body := rec.Body.String()
			assert.Equal(t, tt.wantCards, strings.Count(body, "data-prompt="))
			for _, card := range tt.contains {
				for _, want := range card {
					assert.Contains(t, body, want)
				}
			}
			for _, unwanted := range tt.notContain {
				assert.NotContains(t, body, unwanted)
			}
		})
	}
}

func TestUnitStylistHandlerStartPromptsOnlyForEmptyChats(t *testing.T) {
	t.Parallel()

	conversation := service.StylistConversation{ID: uuid.Must(uuid.NewV7()), Title: "Interview outfit"}
	svc := mocks.NewMockStylistService(t)
	items := mocks.NewMockStylistItems(t)
	svc.EXPECT().Conversation(mock.Anything, startUserID, conversation.ID).Return(conversation, nil, nil)
	svc.EXPECT().ListConversations(mock.Anything, startUserID, "").Return([]service.StylistConversation{conversation}, nil)
	h := handlers.NewStylistHandler(handlers.NewStylistHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Service:  svc,
		Items:    items,
		Calendar: mocks.NewMockStylistCalendar(t),
		Weather:  mocks.NewMockWeatherReporter(t),
		LastWorn: mocks.NewMockLastWornLister(t),
		Validate: validator.New(),
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ask/{id}", h.ShowConversation)
	req := httptest.NewRequest(http.MethodGet, "/ask/"+conversation.ID.String(), nil)
	req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: startUserID, IsAuthenticated: true}))
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "What are we dressing for?")
}

var startUserID = uuid.Must(uuid.NewV7())

type startDeps struct {
	report      service.WeatherReport
	reportErr   error
	days        []service.OutfitDay
	daysErr     error
	items       []service.Item
	itemsErr    error
	lastWorn    map[uuid.UUID]time.Time
	lastWornErr error
}

func newStartHandler(t *testing.T, d startDeps) *handlers.StylistHandler {
	t.Helper()
	svc := mocks.NewMockStylistService(t)
	items := mocks.NewMockStylistItems(t)
	calendar := mocks.NewMockStylistCalendar(t)
	weather := mocks.NewMockWeatherReporter(t)
	lastWorn := mocks.NewMockLastWornLister(t)
	svc.EXPECT().ListConversations(mock.Anything, startUserID, "").Return(nil, nil)
	weather.EXPECT().Today(mock.Anything).Return(d.report, d.reportErr)
	today := clock.TodayAt(time.Now(), time.UTC)
	calendar.EXPECT().ListRange(mock.Anything, today, today.AddDate(0, 0, 13)).Return(d.days, d.daysErr)
	items.EXPECT().ListItems(mock.Anything).Return(d.items, d.itemsErr)
	if d.itemsErr == nil {
		lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(d.lastWorn, d.lastWornErr)
	}
	return handlers.NewStylistHandler(handlers.NewStylistHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Service:  svc,
		Items:    items,
		Calendar: calendar,
		Weather:  weather,
		LastWorn: lastWorn,
		Validate: validator.New(),
	})
}
