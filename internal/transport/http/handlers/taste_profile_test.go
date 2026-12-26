package handlers_test

import (
	"errors"
	"fmt"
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

	"gothreads/internal/config"
	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitTasteHandler(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	refreshed := time.Date(2026, 12, 20, 3, 30, 0, 0, time.UTC)
	profile := service.TastePage{Profile: service.TasteProfile{
		Summary: "- You lean towards navy\n- You skip loafers", SignalCount: 42, GeneratedAt: &refreshed,
	}}
	pending := service.TastePage{Profile: service.TasteProfile{Summary: "- My own note", PendingSummary: "- You skip suits\n- You pick chinos", EditedAt: &refreshed}}
	running := service.TastePage{Refresh: service.TasteRefreshState{Running: true, StartedAt: refreshed}}
	failed := service.TastePage{Refresh: service.TasteRefreshState{Failed: "Not enough to go on yet."}}
	errBoom := errors.New("boom")

	tests := []struct {
		name       string
		method     string
		target     string
		body       string
		aiOff      bool
		setup      func(m *mocks.MockTasteProfiles)
		wantStatus int
		wantInBody []string
		wantNot    []string
		wantHeader map[string]string
	}{
		{
			name: "page shows notes, refresh and forget", method: http.MethodGet, target: "/taste",
			setup:      func(m *mocks.MockTasteProfiles) { m.EXPECT().Page(mock.Anything, userID).Return(profile, nil).Once() },
			wantStatus: http.StatusOK,
			wantInBody: []string{
				"Your taste", "- You lean towards navy\n- You skip loafers</textarea>", "Built from 42 signals · refreshed 20 Dec",
				`hx-put="/taste/summary"`, "Refresh now", `hx-post="/taste/refresh"`, `hx-delete="/taste"`, "hx-confirm=", "What threads sends",
			},
			wantNot: []string{"threads noticed something new", `hx-trigger="every 2s"`},
		},
		{
			name: "page shows a pending summary to accept or dismiss", method: http.MethodGet, target: "/taste",
			setup:      func(m *mocks.MockTasteProfiles) { m.EXPECT().Page(mock.Anything, userID).Return(pending, nil).Once() },
			wantStatus: http.StatusOK,
			wantInBody: []string{"threads noticed something new", "<li>You skip suits</li>", "<li>You pick chinos</li>", `hx-post="/taste/pending/accept"`, `hx-post="/taste/pending/dismiss"`, "- My own note</textarea>", "Written by you"},
		},
		{
			name: "page error", method: http.MethodGet, target: "/taste",
			setup:      func(m *mocks.MockTasteProfiles) { m.EXPECT().Page(mock.Anything, userID).Return(service.TastePage{}, errBoom).Once() },
			wantStatus: http.StatusInternalServerError,
		},
		{
			name: "refresh queues and polls", method: http.MethodPost, target: "/taste/refresh",
			setup: func(m *mocks.MockTasteProfiles) {
				m.EXPECT().EnqueueRefresh(mock.Anything, userID).Return(nil).Once()
				m.EXPECT().Page(mock.Anything, userID).Return(running, nil).Once()
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="taste-refresh"`, `hx-get="/taste/refresh"`, `hx-trigger="every 2s"`, "Refreshing…"},
			wantNot:    []string{`id="taste-profile"`},
		},
		{
			name: "refresh without signals", method: http.MethodPost, target: "/taste/refresh",
			setup: func(m *mocks.MockTasteProfiles) {
				m.EXPECT().EnqueueRefresh(mock.Anything, userID).Return(service.ErrTasteNotEnoughSignals).Once()
			},
			wantStatus: http.StatusUnprocessableEntity,
			wantInBody: []string{"Not enough to go on yet"},
		},
		{
			name: "refresh with AI off", method: http.MethodPost, target: "/taste/refresh", aiOff: true,
			setup:      func(*mocks.MockTasteProfiles) {},
			wantStatus: http.StatusServiceUnavailable,
			wantInBody: []string{"Set up AI in Settings"},
		},
		{
			name: "status while running keeps polling", method: http.MethodGet, target: "/taste/refresh",
			setup:      func(m *mocks.MockTasteProfiles) { m.EXPECT().Page(mock.Anything, userID).Return(running, nil).Once() },
			wantStatus: http.StatusOK,
			wantInBody: []string{`hx-trigger="every 2s"`},
			wantNot:    []string{`id="taste-profile"`},
		},
		{
			name: "status when done swaps the notes in", method: http.MethodGet, target: "/taste/refresh",
			setup:      func(m *mocks.MockTasteProfiles) { m.EXPECT().Page(mock.Anything, userID).Return(profile, nil).Once() },
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="taste-summary" hx-swap-oob="true"`, "- You lean towards navy", "Taste notes refreshed"},
			wantNot:    []string{`hx-trigger="every 2s"`, `id="taste-profile"`},
		},
		{
			name: "status when done keeps edited notes as typed", method: http.MethodGet, target: "/taste/refresh",
			setup:      func(m *mocks.MockTasteProfiles) { m.EXPECT().Page(mock.Anything, userID).Return(pending, nil).Once() },
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="taste-pending" hx-swap-oob="true"`, "<li>You skip suits</li>", "Taste notes refreshed"},
			wantNot:    []string{`id="taste-summary"`, "- My own note"},
		},
		{
			name: "status when failed shows why", method: http.MethodGet, target: "/taste/refresh",
			setup:      func(m *mocks.MockTasteProfiles) { m.EXPECT().Page(mock.Anything, userID).Return(failed, nil).Once() },
			wantStatus: http.StatusOK,
			wantInBody: []string{"Not enough to go on yet.", "Try again"},
			wantNot:    []string{"Taste notes refreshed"},
		},
		{
			name: "save summary", method: http.MethodPut, target: "/taste/summary", body: `{"summary":"- You like navy"}`,
			setup: func(m *mocks.MockTasteProfiles) {
				m.EXPECT().SaveSummary(mock.Anything, "- You like navy").Return(service.TasteProfile{}, nil).Once()
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Saved ✓"},
		},
		{
			name: "save summary too long", method: http.MethodPut, target: "/taste/summary", body: fmt.Sprintf(`{"summary":%q}`, strings.Repeat("x", 1501)),
			setup:      func(*mocks.MockTasteProfiles) {},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{`role="alert"`, "Use at most 1500 characters."},
			wantHeader: map[string]string{"HX-Retarget": "#taste-summary-status", "HX-Reswap": "innerHTML"},
		},
		{
			name: "save summary bad json", method: http.MethodPut, target: "/taste/summary", body: `{`,
			setup:      func(*mocks.MockTasteProfiles) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "save summary failure", method: http.MethodPut, target: "/taste/summary", body: `{"summary":"x"}`,
			setup: func(m *mocks.MockTasteProfiles) {
				m.EXPECT().SaveSummary(mock.Anything, "x").Return(service.TasteProfile{}, errBoom).Once()
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to save your taste notes"},
		},
		{
			name: "accept pending", method: http.MethodPost, target: "/taste/pending/accept",
			setup: func(m *mocks.MockTasteProfiles) {
				m.EXPECT().AcceptPending(mock.Anything).Return(nil).Once()
				m.EXPECT().Page(mock.Anything, userID).Return(profile, nil).Once()
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="taste-profile"`, "Taste notes updated"},
			wantNot:    []string{"hx-swap-oob=\"true\" class=\"mt-6"},
		},
		{
			name: "dismiss pending", method: http.MethodPost, target: "/taste/pending/dismiss",
			setup: func(m *mocks.MockTasteProfiles) {
				m.EXPECT().DismissPending(mock.Anything).Return(nil).Once()
				m.EXPECT().Page(mock.Anything, userID).Return(profile, nil).Once()
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Kept your notes"},
		},
		{
			name: "forget", method: http.MethodDelete, target: "/taste",
			setup: func(m *mocks.MockTasteProfiles) {
				m.EXPECT().Forget(mock.Anything).Return(nil).Once()
				m.EXPECT().Page(mock.Anything, userID).Return(service.TastePage{}, nil).Once()
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Taste forgotten", "></textarea>", `id="taste-refresh" hx-swap-oob="true"`},
			wantNot:    []string{`role="alert"`, `hx-trigger="every 2s"`},
		},
		{
			name: "forget failure", method: http.MethodDelete, target: "/taste",
			setup:      func(m *mocks.MockTasteProfiles) { m.EXPECT().Forget(mock.Anything).Return(errBoom).Once() },
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Couldn’t forget your taste"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := mocks.NewMockTasteProfiles(t)
			tt.setup(m)
			h := handlers.NewTasteHandler(handlers.NewTasteHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Taste: m, Validate: httptransport.NewRequestValidator(),
			})
			req := authedRequest(t, tt.method, tt.target, strings.NewReader(tt.body), userID)
			if tt.aiOff {
				req = req.WithContext(config.WithoutAI(req.Context()))
			}
			rec := httptest.NewRecorder()

			tasteRoute(h, tt.method, tt.target)(rec, req)

			assert.Equal(t, tt.wantStatus, rec.Code)
			body := rec.Body.String()
			for _, s := range tt.wantInBody {
				assert.Contains(t, body, s)
			}
			for _, s := range tt.wantNot {
				assert.NotContains(t, body, s)
			}
			for k, v := range tt.wantHeader {
				assert.Equal(t, v, rec.Header().Get(k))
			}
		})
	}
}

func tasteRoute(h *handlers.TasteHandler, method, target string) http.HandlerFunc {
	routes := map[string]http.HandlerFunc{
		"GET /taste":                 h.Show,
		"GET /taste/refresh":         h.RefreshStatus,
		"POST /taste/refresh":        h.Refresh,
		"PUT /taste/summary":         h.SaveSummary,
		"POST /taste/pending/accept":  h.AcceptPending,
		"POST /taste/pending/dismiss": h.DismissPending,
		"DELETE /taste":              h.Forget,
	}
	return routes[fmt.Sprintf("%s %s", method, target)]
}
