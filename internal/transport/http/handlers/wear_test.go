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
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitWearHandler_LogWear(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	today := time.Now().Format(time.DateOnly)
	wantInput := func(in service.CreateWearEventInput) bool {
		return in.ItemID == itemID && in.Source == service.WearSourceManual && in.WornOn.Format(time.DateOnly) == today
	}

	tests := []struct {
		name       string
		itemID     string
		body       string
		setupMock  func(*mocks.MockWearService)
		wantStatus int
		wantInBody []string
	}{
		{
			name:   "logs wear and swaps count",
			itemID: itemID.String(),
			body:   `{"worn_on":"` + today + `"}`,
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().LogWear(mock.Anything, mock.MatchedBy(wantInput)).Return(service.WearEvent{WearCount: 3}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="wear-count"`, `hx-swap-oob="true"`, "3 times", "Logged wear #3", "toast-container"},
		},
		{
			name:   "item not found",
			itemID: itemID.String(),
			body:   `{"worn_on":"` + today + `"}`,
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().LogWear(mock.Anything, mock.Anything).Return(service.WearEvent{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Item not found"},
		},
		{
			name:   "service error",
			itemID: itemID.String(),
			body:   `{"worn_on":"` + today + `"}`,
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().LogWear(mock.Anything, mock.Anything).Return(service.WearEvent{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to log wear"},
		},
		{name: "invalid item id", itemID: "nope", body: `{"worn_on":"` + today + `"}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid item ID"}},
		{name: "invalid json", itemID: itemID.String(), body: `{`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid request"}},
		{name: "missing date", itemID: itemID.String(), body: `{}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"toast-container"}},
		{name: "malformed date", itemID: itemID.String(), body: `{"worn_on":"06/12/2026"}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"toast-container"}},
		{
			name:       "future date",
			itemID:     itemID.String(),
			body:       `{"worn_on":"` + time.Now().AddDate(0, 0, 3).Format(time.DateOnly) + `"}`,
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"in the future"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockWearService(t)
			if tt.setupMock != nil {
				tt.setupMock(svc)
			}
			handler := handlers.NewWearHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)

			req := authedRequest(t, http.MethodPost, "/items/"+tt.itemID+"/wear", strings.NewReader(tt.body), uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.itemID)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			handler.LogWear(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}
