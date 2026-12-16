package handlers_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	servicemocks "gothreads/internal/service/mocks"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitWardrobeAnalysisHandler_Show(t *testing.T) {
	t.Parallel()

	gbp := "GBP"
	wardrobe := []service.Item{
		{ID: uuid.Must(uuid.NewV7()), Name: "Leather Boots", Category: "Shoes", WearCount: 4, Price: &service.Money{Minor: 4000, Currency: gbp}},
		{ID: uuid.Must(uuid.NewV7()), Name: "Blue Tee", Category: "Tops", WearCount: 2, Price: &service.Money{Minor: 1000, Currency: gbp}, Laundry: service.Laundry{WearsSinceWash: 3, Threshold: 2}},
	}

	tests := []struct {
		name         string
		state        service.WardrobeAnalysisState
		items        []service.Item
		itemsErr     error
		analysisErr  error
		occasions    []service.OccasionCount
		occasionsErr error
		wantCode     int
		want         []string
		notWant      []string
	}{
		{
			name:     "never run renders the full insights page",
			items:    wardrobe,
			wantCode: http.StatusOK,
			want: []string{
				"<!doctype html>", "Wardrobe", `href="/items/new"`, `href="/wardrobe"`, `href="/wardrobe/analysis"`,
				"Spent", "50.00", "Avg cost / wear", "Wears", "Due a wash",
				"Cost per wear", "Leather Boots", "Blue Tee", "style=\"width: 100%;\"", "style=\"width: 50%;\"",
				"By category", "1 item · 4 wears", "1 item · 2 wears",
				"Analyse my wardrobe", `hx-post="/wardrobe/analysis"`,
			},
		},
		{name: "empty wardrobe renders dashes and zeros", wantCode: http.StatusOK, want: []string{"Spent", "—", ">0</p>", "Add prices and log wears to see cost per wear.", "Analyse my wardrobe"}},
		{name: "running listens for the result", state: service.WardrobeAnalysisState{Status: service.WardrobeAnalysisRunning}, wantCode: http.StatusOK, want: []string{`sse-connect="/wardrobe/analysis/events"`, "Analysing your wardrobe", "usually takes under a minute"}},
		{
			name: "done shows all four sections",
			state: service.WardrobeAnalysisState{Status: service.WardrobeAnalysisDone, Result: ai.WardrobeAnalysis{
				Summary: "Solid basics.", MissingItems: []string{"Rain jacket"}, Strengths: []string{"Denim"}, Tips: []string{"Layer more"},
			}},
			wantCode: http.StatusOK,
			want:     []string{"Solid basics.", "Missing items", "Rain jacket", "Strengths", "Denim", "Tips", "Layer more", "Re-analyse"},
		},
		{name: "failed offers retry", state: service.WardrobeAnalysisState{Status: service.WardrobeAnalysisFailed}, wantCode: http.StatusOK, want: []string{"Try again", "The last analysis failed."}},
		{name: "failed shows the reason", state: service.WardrobeAnalysisState{Status: service.WardrobeAnalysisFailed, Message: "AI is busy"}, wantCode: http.StatusOK, want: []string{"AI is busy", "Try again"}},
		{name: "occasion counts render", occasions: []service.OccasionCount{{Occasion: service.Occasion{Name: "Work"}, Count: 3}}, wantCode: http.StatusOK, want: []string{"Wears by occasion", "Work", "3 wears"}},
		{name: "occasion counts error still renders the page", occasionsErr: assert.AnError, wantCode: http.StatusOK, want: []string{"Cost per wear"}, notWant: []string{"Wears by occasion"}},
		{name: "items error", itemsErr: assert.AnError, wantCode: http.StatusInternalServerError},
		{name: "service error", analysisErr: assert.AnError, wantCode: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			handler, svc, items, occasions := setupWardrobeAnalysisOccasionsTest(t)
			items.EXPECT().ListItems(mock.Anything).Return(tt.items, tt.itemsErr)
			if tt.itemsErr == nil {
				svc.EXPECT().LatestWardrobeAnalysis(mock.Anything, userID).Return(tt.state, tt.analysisErr)
			}
			if tt.itemsErr == nil && tt.analysisErr == nil {
				occasions.EXPECT().WearCounts(mock.Anything).Return(tt.occasions, tt.occasionsErr)
			}

			req := authedRequest(t, http.MethodGet, "/wardrobe/analysis", nil, userID)
			w := httptest.NewRecorder()
			handler.Show(w, req)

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

func TestUnitWardrobeAnalysisHandler_ShowFullPage(t *testing.T) {
	t.Parallel()

	handler, svc, items := setupWardrobeAnalysisTest(t)
	items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
	svc.EXPECT().LatestWardrobeAnalysis(mock.Anything, mock.Anything).Return(service.WardrobeAnalysisState{}, nil)

	w := httptest.NewRecorder()
	handler.Show(w, authedRequest(t, http.MethodGet, "/wardrobe/analysis", nil, uuid.Must(uuid.NewV7())))

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Empty(t, w.Header().Get("Location"))
	assert.Contains(t, w.Body.String(), "<!doctype html>")
	assert.Contains(t, w.Body.String(), "Cost per wear")
}

func TestUnitWardrobeAnalysisHandler_Analyse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		err      error
		wantCode int
		want     string
	}{
		{name: "returns the running card", wantCode: http.StatusOK, want: "Analysing your wardrobe"},
		{name: "empty wardrobe", err: service.ErrEmptyWardrobe, wantCode: http.StatusBadRequest, want: "Add some items"},
		{name: "enqueue failure", err: assert.AnError, wantCode: http.StatusInternalServerError, want: "Failed to start wardrobe analysis"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			handler, svc, _ := setupWardrobeAnalysisTest(t)
			svc.EXPECT().EnqueueWardrobeAnalysis(mock.Anything, userID).Return(tt.err)

			w := httptest.NewRecorder()
			handler.Analyse(w, authedRequest(t, http.MethodPost, "/wardrobe/analysis", nil, userID))

			assert.Equal(t, tt.wantCode, w.Code)
			assert.Contains(t, w.Body.String()+w.Header().Get("HX-Trigger"), tt.want)
		})
	}
}

func setupWardrobeAnalysisTest(t *testing.T) (*handlers.WardrobeAnalysisHandler, *mocks.MockWardrobeAnalysisService, *servicemocks.MockItemLister) {
	t.Helper()
	handler, svc, items, occasions := setupWardrobeAnalysisOccasionsTest(t)
	occasions.EXPECT().WearCounts(mock.Anything).Return(nil, nil).Maybe()
	return handler, svc, items
}

func setupWardrobeAnalysisOccasionsTest(t *testing.T) (*handlers.WardrobeAnalysisHandler, *mocks.MockWardrobeAnalysisService, *servicemocks.MockItemLister, *mocks.MockOccasionCounter) {
	t.Helper()
	svc := mocks.NewMockWardrobeAnalysisService(t)
	items := servicemocks.NewMockItemLister(t)
	occasions := mocks.NewMockOccasionCounter(t)
	return handlers.NewWardrobeAnalysisHandler(handlers.NewWardrobeAnalysisHandlerInput{
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Service:   svc,
		Items:     items,
		Occasions: occasions,
	}), svc, items, occasions
}
