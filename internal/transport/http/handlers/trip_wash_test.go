package handlers

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	servicemocks "gothreads/internal/service/mocks"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitTripWashPromptActions(t *testing.T) {
	owner := uuid.Must(uuid.NewV7())
	trip := uuid.Must(uuid.NewV7())
	worn := []uuid.UUID{uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())}
	prompt := &service.TripWashPrompt{TripID: trip, Destination: "Lisbon", ItemIDs: worn}

	for _, tc := range []struct {
		name       string
		action     string
		prompt     *service.TripWashPrompt
		wash       bool
		wantStatus int
		wantBody   string
	}{
		{name: "mark all washed washes the worn items and dismisses", action: "wash", prompt: prompt, wash: true, wantStatus: http.StatusOK, wantBody: "Marked washed: 2 items"},
		{name: "dismiss", action: "dismiss", wantStatus: http.StatusOK},
		{name: "wash with no prompt for this trip", action: "wash", wantStatus: http.StatusNotFound},
		{name: "wash for another trip's prompt", action: "wash", prompt: &service.TripWashPrompt{TripID: uuid.Must(uuid.NewV7())}, wantStatus: http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wash := servicemocks.NewMockTripWashStore(t)
			washer := mocks.NewMockItemBulkService(t)
			if tc.action == "wash" {
				wash.EXPECT().TripWashPrompt(mock.Anything, mock.MatchedBy(func(q service.TripWashPromptQuery) bool {
					return q.Owner == owner && q.Today.Equal(clock.TodayAt(time.Now(), time.UTC))
				})).Return(tc.prompt, nil)
			}
			if tc.wash {
				washer.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkWashed, IDs: worn}).Return(service.BulkResult{Count: 2}, nil)
			}
			if tc.wash || tc.action == "dismiss" {
				wash.EXPECT().DismissTripWashPrompt(mock.Anything, owner, trip).Return(nil)
			}
			h := NewTripHandler(NewTripHandlerInput{
				Logger: slog.Default(), Trips: service.NewTripService(servicemocks.NewMockTripStore(t)).WithWash(wash),
				Wardrobe: emptyTripWardrobe{}, Washer: washer, Validate: validator.New(),
			})
			req := httptest.NewRequest(http.MethodPost, "/trips/"+trip.String()+"/wash-prompt/"+tc.action, nil)
			req.SetPathValue("id", trip.String())
			req.SetPathValue("action", tc.action)
			req.Header.Set("HX-Request", "true")
			req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: owner, IsAuthenticated: true}))

			w := httptest.NewRecorder()
			h.WashPrompt(w, req)

			require.Equal(t, tc.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tc.wantBody)
			assert.NotContains(t, w.Body.String(), "trip-wash-prompt")
		})
	}
}
