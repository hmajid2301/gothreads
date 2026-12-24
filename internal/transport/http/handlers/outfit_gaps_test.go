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

	"gothreads/internal/service"
	"gothreads/internal/service/outfitformula"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitOutfitGapsHandler(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	scope := service.GapScope{UserID: userID}
	rows := make([]service.Gap, 7)
	for i := range rows {
		rows[i] = service.Gap{
			Key: "shoes::smart", Slot: outfitformula.SlotShoes, Formality: "smart", NewOutfits: 10 - i, Name: "Smart shoes",
		}
	}
	rows[0] = service.Gap{
		Key: "bottom:Navy:smart_casual", Slot: outfitformula.SlotBottom, Swatch: "Navy", Formality: "smart_casual",
		NewOutfits: 14, AlsoIn: []string{"Grey", "Blue"}, WantedIn: []string{"Grey"}, Name: "Navy bottoms · smart casual",
	}
	wanted := rows[0]
	wanted.Wanted = true
	rankedAt := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		name         string
		method       string
		target       string
		body         string
		setup        func(*mocks.MockOutfitGapsService, *mocks.MockAIAvailability)
		wantStatus   int
		wantRetarget string
		wantInBody   []string
		wantNotBody  []string
	}{
		{
			name: "renders rows, chips and the rank button", method: http.MethodGet, target: "/gaps",
			setup: func(svc *mocks.MockOutfitGapsService, ai *mocks.MockAIAvailability) {
				svc.EXPECT().Gaps(mock.Anything, scope).Return(service.GapsResult{Gaps: rows}, nil).Once()
				ai.EXPECT().IsAvailable(mock.Anything).Return(true).Once()
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				`id="gaps-section"`, "Navy bottoms · smart casual", "+14 outfits", "bg-secondary text-ink", "Also works in",
				"Grey ✓", `aria-label="Add Blue bottoms · smart casual to your wishlist"`, "Rank with AI", "Show more (2)",
				`x-show="more" x-cloak`, `hx-post="/gaps/wishlist"`,
			},
			wantNotBody: []string{`hx-trigger="every 2s"`},
		},
		{
			name: "hides AI controls when AI is down", method: http.MethodGet, target: "/gaps",
			setup: func(svc *mocks.MockOutfitGapsService, ai *mocks.MockAIAvailability) {
				svc.EXPECT().Gaps(mock.Anything, scope).Return(service.GapsResult{Gaps: rows[:3]}, nil).Once()
				ai.EXPECT().IsAvailable(mock.Anything).Return(false).Once()
			},
			wantStatus:  http.StatusOK,
			wantNotBody: []string{"Rank with AI", "Show more"},
		},
		{
			name: "empty state", method: http.MethodGet, target: "/gaps",
			setup: func(svc *mocks.MockOutfitGapsService, ai *mocks.MockAIAvailability) {
				svc.EXPECT().Gaps(mock.Anything, scope).Return(service.GapsResult{}, nil).Once()
				ai.EXPECT().IsAvailable(mock.Anything).Return(true).Once()
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Nothing missing: every core slot is covered."},
		},
		{
			name: "stale ranking offers a re-rank", method: http.MethodGet, target: "/gaps",
			setup: func(svc *mocks.MockOutfitGapsService, ai *mocks.MockAIAvailability) {
				svc.EXPECT().Gaps(mock.Anything, scope).Return(service.GapsResult{Gaps: rows, Ranking: service.GapRankingState{Stale: true, RankedAt: &rankedAt}}, nil).Once()
				ai.EXPECT().IsAvailable(mock.Anything).Return(true).Once()
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"AI ranking is out of date", "Re-rank"},
		},
		{
			name: "rank enqueues and polls while running", method: http.MethodPost, target: "/gaps/rank", body: `{}`,
			setup: func(svc *mocks.MockOutfitGapsService, _ *mocks.MockAIAvailability) {
				svc.EXPECT().EnqueueRanking(mock.Anything, scope).Return(nil).Once()
				svc.EXPECT().Gaps(mock.Anything, scope).Return(service.GapsResult{Gaps: rows, Ranking: service.GapRankingState{Running: true}}, nil).Once()
			},
			wantStatus:  http.StatusOK,
			wantInBody:  []string{"Ranking…", `hx-get="/gaps"`, `hx-trigger="every 2s"`},
			wantNotBody: []string{"Rank with AI"},
		},
		{
			name: "rank failure", method: http.MethodPost, target: "/gaps/rank", body: `{}`,
			setup: func(svc *mocks.MockOutfitGapsService, _ *mocks.MockAIAvailability) {
				svc.EXPECT().EnqueueRanking(mock.Anything, scope).Return(assert.AnError).Once()
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Couldn’t start the AI ranking"},
		},
		{
			name: "add to wishlist recomputes server-side and returns the row", method: http.MethodPost, target: "/gaps/wishlist",
			body: `{"key":"bottom:Navy:smart_casual","swatch":"","new_outfits":999}`,
			setup: func(svc *mocks.MockOutfitGapsService, _ *mocks.MockAIAvailability) {
				svc.EXPECT().AddGapToWishlist(mock.Anything, service.AddGapInput{UserID: userID, Key: "bottom:Navy:smart_casual"}).
					Return(service.AddGapResult{NewOutfits: 14}, nil).Once()
				svc.EXPECT().Gaps(mock.Anything, scope).Return(service.GapsResult{Gaps: []service.Gap{wanted}}, nil).Once()
			},
			wantStatus:  http.StatusOK,
			wantInBody:  []string{`data-gap-row="gap-bottoms-smart_casual"`, "On your wishlist ✓", "Added to your wishlist", `id="toast-container" hx-swap-oob="true"`},
			wantNotBody: []string{"999", `<div id="gaps-section"`},
		},
		{
			name: "add a chip swatch", method: http.MethodPost, target: "/gaps/wishlist",
			body: `{"key":"bottom:Navy:smart_casual","swatch":"Light blue"}`,
			setup: func(svc *mocks.MockOutfitGapsService, _ *mocks.MockAIAvailability) {
				svc.EXPECT().AddGapToWishlist(mock.Anything, service.AddGapInput{UserID: userID, Key: "bottom:Navy:smart_casual", Swatch: "Light blue"}).
					Return(service.AddGapResult{}, nil).Once()
				svc.EXPECT().Gaps(mock.Anything, scope).Return(service.GapsResult{Gaps: rows}, nil).Once()
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Added to your wishlist"},
		},
		{
			name: "malformed key", method: http.MethodPost, target: "/gaps/wishlist", body: `{"key":"layer:Navy:casual"}`,
			wantStatus: http.StatusBadRequest, wantRetarget: "#gaps-errors", wantInBody: []string{"Invalid value for key."},
		},
		{
			name: "missing key", method: http.MethodPost, target: "/gaps/wishlist", body: `{"swatch":"Navy"}`,
			wantStatus: http.StatusBadRequest, wantRetarget: "#gaps-errors", wantInBody: []string{"Invalid value for key."},
		},
		{
			name: "unknown swatch", method: http.MethodPost, target: "/gaps/wishlist", body: `{"key":"top:Navy:casual","swatch":"Teal"}`,
			wantStatus: http.StatusBadRequest, wantRetarget: "#gaps-errors", wantInBody: []string{"Invalid value for swatch."},
		},
		{
			name: "swatch the key can't take", method: http.MethodPost, target: "/gaps/wishlist", body: `{"key":"shoes::smart","swatch":"Navy"}`,
			setup: func(svc *mocks.MockOutfitGapsService, _ *mocks.MockAIAvailability) {
				svc.EXPECT().AddGapToWishlist(mock.Anything, mock.Anything).Return(service.AddGapResult{}, service.ErrInvalidGap).Once()
			},
			wantStatus: http.StatusBadRequest, wantInBody: []string{"That gap doesn’t exist."},
		},
		{name: "bad json", method: http.MethodPost, target: "/gaps/wishlist", body: `{`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid request"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockOutfitGapsService(t)
			ai := mocks.NewMockAIAvailability(t)
			if tt.setup != nil {
				tt.setup(svc, ai)
			}
			handler := handlers.NewOutfitGapsHandler(handlers.NewOutfitGapsHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Gaps: svc, AI: ai, Validate: httptransport.NewRequestValidator(),
			})
			var body io.Reader
			if tt.body != "" {
				body = strings.NewReader(tt.body)
			}
			req := authedRequest(t, tt.method, tt.target, body, userID)
			w := httptest.NewRecorder()

			switch tt.target {
			case "/gaps":
				handler.Show(w, req)
			case "/gaps/rank":
				handler.Rank(w, req)
			case "/gaps/wishlist":
				handler.AddToWishlist(w, req)
			}

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantRetarget, w.Header().Get("HX-Retarget"))
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}
