package handlers_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitFormalityHandler_Review(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	suit := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Check Suit", Category: "Outerwear", OuterwearType: "Suit"}
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Grey Tee", Category: "Tops"}

	tests := []struct {
		name    string
		review  service.FormalityReview
		want    []string
		missing []string
	}{
		{
			name:    "start state",
			review:  service.FormalityReview{Missing: 12},
			want:    []string{"Formality suggestions", "12 items have no formality yet.", `hx-post="/items/formality/backfill"`, "Suggest with AI"},
			missing: []string{"sse-connect"},
		},
		{
			name:    "nothing missing",
			review:  service.FormalityReview{},
			want:    []string{"Every item has a formality, or you've reviewed it."},
			missing: []string{"/items/formality/backfill"},
		},
		{
			name:   "failed",
			review: service.FormalityReview{State: service.FormalityBackfillState{Status: service.FormalityBackfillFailed, Message: "AI is down"}, Missing: 4},
			want:   []string{"AI is down", "Suggest with AI"},
		},
		{
			name:   "running",
			review: service.FormalityReview{State: service.FormalityBackfillState{Status: service.FormalityBackfillRunning}, Missing: 12},
			want:   []string{`sse-connect="/items/formality/events"`, "Suggesting formality for 12 items…"},
		},
		{
			name: "done",
			review: service.FormalityReview{
				State: service.FormalityBackfillState{Status: service.FormalityBackfillDone},
				Rows:  []service.FormalityReviewRow{{Item: suit, Suggested: "smart"}, {Item: tee}},
			},
			want: []string{
				"Review 2 suggestions", `hx-post="/items/formality/accept"`, "Navy Check Suit", "Outerwear · Suit",
				"pick: &#39;smart&#39;", `name="row-` + suit.ID.String() + `"`, `name="item_ids" value="` + tee.ID.String() + `"`,
				`name="formalities" :value="pick"`, "AI wasn't sure about these", "Run again", "Cancel",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupFormalityHandler(t)
			svc.EXPECT().Review(mock.Anything, userID).Return(tt.review, nil)
			w := httptest.NewRecorder()

			handler.Review(w, authedRequest(t, http.MethodGet, "/items/formality", nil, userID))

			require.Equal(t, http.StatusOK, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitFormalityHandler_Start(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		enqueueErr error
		wantStatus int
		want       string
	}{
		{name: "returns the running card", wantStatus: http.StatusOK, want: "Suggesting formality for 5 items…"},
		{name: "nothing to backfill", enqueueErr: service.ErrNothingToBackfill, wantStatus: http.StatusBadRequest, want: "Every item already has a formality"},
		{name: "unexpected error", enqueueErr: assert.AnError, wantStatus: http.StatusInternalServerError, want: "Failed to start formality suggestions"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupFormalityHandler(t)
			svc.EXPECT().Enqueue(mock.Anything, userID).Return(tt.enqueueErr)
			if tt.enqueueErr == nil {
				svc.EXPECT().MissingFormalityCount(mock.Anything).Return(5, nil)
			}
			w := httptest.NewRecorder()

			handler.Start(w, authedRequest(t, http.MethodPost, "/items/formality/backfill", nil, userID))

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.want)
		})
	}
}

func TestUnitFormalityHandler_Accept(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		body       string
		setup      func(*mocks.MockFormalityBackfillService)
		wantStatus int
		want       string
		wantFlash  *flash.Message
	}{
		{
			name: "saves every row and flashes the count",
			body: `{"item_ids":["` + a.String() + `","` + b.String() + `"],"formalities":["smart",""],"row-x":"smart"}`,
			setup: func(m *mocks.MockFormalityBackfillService) {
				m.EXPECT().Accept(mock.Anything, service.AcceptFormalityInput{Choices: []service.FormalitySuggestion{
					{ItemID: a, Formality: "smart"}, {ItemID: b},
				}}).Return(1, nil)
			},
			wantStatus: http.StatusOK,
			wantFlash:  &flash.Message{Kind: flash.FormalitySaved, N: 1},
		},
		{
			name: "a single row arrives as strings",
			body: `{"item_ids":"` + a.String() + `","formalities":""}`,
			setup: func(m *mocks.MockFormalityBackfillService) {
				m.EXPECT().Accept(mock.Anything, service.AcceptFormalityInput{Choices: []service.FormalitySuggestion{{ItemID: a}}}).Return(0, nil)
			},
			wantStatus: http.StatusOK,
			wantFlash:  &flash.Message{Kind: flash.FormalitySaved},
		},
		{name: "bad uuid", body: `{"item_ids":"nope","formalities":"smart"}`, wantStatus: http.StatusBadRequest, want: `role="alert"`},
		{name: "bad value", body: `{"item_ids":"` + a.String() + `","formalities":"gym"}`, wantStatus: http.StatusBadRequest, want: `role="alert"`},
		{name: "empty list", body: `{"item_ids":[],"formalities":[]}`, wantStatus: http.StatusBadRequest, want: `role="alert"`},
		{
			name:       "lists of different lengths",
			body:       `{"item_ids":["` + a.String() + `","` + b.String() + `"],"formalities":"smart"}`,
			wantStatus: http.StatusBadRequest, want: "Invalid request",
		},
		{
			name: "service failure",
			body: `{"item_ids":"` + a.String() + `","formalities":"smart"}`,
			setup: func(m *mocks.MockFormalityBackfillService) {
				m.EXPECT().Accept(mock.Anything, mock.Anything).Return(0, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError, want: "Failed to save formality",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupFormalityHandler(t)
			if tt.setup != nil {
				tt.setup(svc)
			}
			req := authedRequest(t, http.MethodPost, "/items/formality/accept", strings.NewReader(tt.body), userID)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			handler.Accept(w, req)

			require.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.want)
			if tt.wantFlash == nil {
				assert.Empty(t, w.Result().Cookies())
				return
			}
			assert.Equal(t, "/wardrobe", w.Header().Get("HX-Redirect"))
			cookies := w.Result().Cookies()
			require.Len(t, cookies, 1)
			got, err := flash.Decode(cookies[0].Value)
			require.NoError(t, err)
			assert.Equal(t, *tt.wantFlash, got)
		})
	}
}

func setupFormalityHandler(t *testing.T) (*handlers.FormalityHandler, *mocks.MockFormalityBackfillService) {
	t.Helper()

	svc := mocks.NewMockFormalityBackfillService(t)
	return handlers.NewFormalityHandler(handlers.NewFormalityHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Service:  svc,
		Validate: httptransport.NewRequestValidator(),
	}), svc
}
