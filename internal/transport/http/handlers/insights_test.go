package handlers_test

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitInsightsHandler_Show(t *testing.T) {
	t.Parallel()

	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Blue Tee", Category: "Tops"}
	insights := service.Insights{
		Range: service.InsightsRange30d, Since: time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC), DaysDressed: 3, Wears: 4, TotalItems: 1, ItemsWorn: 1, ClosetInUse: 100,
		MostWornItems: []service.ItemCount{{Item: tee, Wears: 4}},
	}

	tests := []struct {
		name         string
		url          string
		wantRange    service.InsightsRange
		insightsErr  error
		analysisErr  error
		inboxErr     error
		occasions    []service.OccasionCount
		occasionsErr error
		wantCode     int
		want         []string
		notWant      []string
	}{
		{
			name: "renders the stats and the cards for the requested range", url: "/insights?range=30d", wantRange: service.InsightsRange30d,
			wantCode: http.StatusOK,
			want: []string{
				"<!doctype html>", "Insights", "Your last 30 days", "1 of 1 pieces", "Blue Tee", `hx-post="/wardrobe/analysis"`,
				"Worth a look", `id="insight-list"`, "Tee has been in the wash for 6 days", `id="repair-modal"`,
			},
		},
		{name: "unknown range falls back to 90 days", url: "/insights?range=bogus", wantRange: service.InsightsRange90d, wantCode: http.StatusOK},
		{
			name: "occasions render", url: "/insights", wantRange: service.InsightsRange90d,
			occasions: []service.OccasionCount{{Occasion: service.Occasion{Name: "Work"}, Count: 3}},
			wantCode:  http.StatusOK, want: []string{"By occasion", "Work · 3"},
		},
		{
			name: "occasions error still renders the page", url: "/insights", wantRange: service.InsightsRange90d,
			occasionsErr: assert.AnError, wantCode: http.StatusOK, want: []string{"Cost per wear"}, notWant: []string{`id="by-occasion"`},
		},
		{name: "insights error", url: "/insights", wantRange: service.InsightsRange90d, insightsErr: assert.AnError, wantCode: http.StatusInternalServerError},
		{name: "analysis error", url: "/insights", wantRange: service.InsightsRange90d, analysisErr: assert.AnError, wantCode: http.StatusInternalServerError},
		{
			name: "inbox error renders the stats without the cards", url: "/insights", wantRange: service.InsightsRange90d, inboxErr: assert.AnError,
			wantCode: http.StatusOK, want: []string{"Cost per wear", `<section id="insight-cards" hidden>`}, notWant: []string{"Worth a look"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			pages := mocks.NewMockInsightsPager(t)
			analysis := mocks.NewMockWardrobeAnalysisService(t)
			occasions := mocks.NewMockOccasionCounter(t)
			overview := service.InsightsOverview{Insights: insights, Inbox: inboxWith(washCard)}
			if tt.inboxErr != nil {
				overview.Inbox, overview.InboxErr = service.InboxView{}, tt.inboxErr
			}
			pages.EXPECT().Overview(mock.Anything, tt.wantRange).Return(overview, tt.insightsErr)
			if tt.insightsErr == nil {
				analysis.EXPECT().LatestWardrobeAnalysis(mock.Anything, userID).Return(service.WardrobeAnalysisState{}, tt.analysisErr)
			}
			if tt.insightsErr == nil && tt.analysisErr == nil {
				occasions.EXPECT().WearCounts(mock.Anything, insights.Since).Return(tt.occasions, tt.occasionsErr)
			}
			handler := handlers.NewInsightsHandler(handlers.NewInsightsHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Insights: pages, Analysis: analysis, Occasions: occasions,
			})

			w := httptest.NewRecorder()
			handler.Show(w, authedRequest(t, http.MethodGet, tt.url, nil, userID))

			assert.Equal(t, tt.wantCode, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitInsightsHandler_Year(t *testing.T) {
	t.Parallel()

	review := service.YearReview{Year: 2026, SoFar: true, Years: []int{2025, 2026}, Days: &service.YearDays{Logged: 312}}

	tests := []struct {
		name       string
		year       string
		wantYear   int
		err        error
		wantCode   int
		want       []string
		weatherErr error
		wantLog    string
	}{
		{name: "renders the year", year: "2026", wantYear: 2026, wantCode: http.StatusOK, want: []string{"<!doctype html>", "2026 so far", "Days you got dressed", "312"}},
		{
			name: "a weather read error still renders the year", year: "2026", wantYear: 2026, weatherErr: assert.AnError,
			wantCode: http.StatusOK, want: []string{"Days you got dressed"}, wantLog: "failed to load the yearly weather",
		},
		{name: "four digits reach the service", year: "0202", wantYear: 202, err: service.ErrNotFound, wantCode: http.StatusNotFound},
		{name: "a year out of range", year: "1999", wantYear: 1999, err: fmt.Errorf("failed to find review year: %w", service.ErrNotFound), wantCode: http.StatusNotFound},
		{name: "a store error", year: "2026", wantYear: 2026, err: assert.AnError, wantCode: http.StatusInternalServerError},
		{name: "letters", year: "abcd", wantCode: http.StatusNotFound},
		{name: "five digits", year: "02026", wantCode: http.StatusNotFound},
		{name: "five digits again", year: "20261", wantCode: http.StatusNotFound},
		{name: "mixed", year: "12a4", wantCode: http.StatusNotFound},
		{name: "a sign", year: "+202", wantCode: http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			pages := mocks.NewMockInsightsPager(t)
			if tt.wantYear != 0 {
				got := review
				got.WeatherErr = tt.weatherErr
				pages.EXPECT().Year(mock.Anything, tt.wantYear).Return(got, tt.err)
			}
			var logs bytes.Buffer
			handler := handlers.NewInsightsHandler(handlers.NewInsightsHandlerInput{
				Logger: slog.New(slog.NewTextHandler(&logs, nil)), Insights: pages,
			})
			req := authedRequest(t, http.MethodGet, fmt.Sprintf("/insights/%s", tt.year), nil, userID)
			req.SetPathValue("year", tt.year)
			w := httptest.NewRecorder()

			handler.Year(w, req)

			assert.Equal(t, tt.wantCode, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			if tt.wantLog != "" {
				assert.Contains(t, logs.String(), tt.wantLog)
			}
		})
	}
}

func TestUnitInsightsHandler_RedirectLegacy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		url  string
		want string
	}{
		{name: "wardrobe analysis", url: "/wardrobe/analysis", want: "/insights"},
		{name: "old stats page", url: "/insights/stats", want: "/insights"},
		{name: "old stats page keeps the range", url: "/insights/stats?range=30d", want: "/insights?range=30d"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			w := httptest.NewRecorder()
			handlers.RedirectToInsights(w, httptest.NewRequest(http.MethodGet, tt.url, nil))

			assert.Equal(t, http.StatusMovedPermanently, w.Code)
			assert.Equal(t, tt.want, w.Header().Get("Location"))
		})
	}
}
