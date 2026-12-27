package handlers_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/config"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitAIActionsOff(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, tt := range []struct {
		name  string
		setup func(t *testing.T) http.HandlerFunc
	}{
		{"style matches", func(t *testing.T) http.HandlerFunc {
			return handlers.NewItemHandler(logger, mocks.NewMockItemService(t)).StyleMatchesIdle
		}},
		{"item fit", func(t *testing.T) http.HandlerFunc {
			fit := mocks.NewMockFitService(t)
			fit.EXPECT().ItemFitView(mock.Anything, id).Return(service.ItemFitView{Item: service.Item{ID: id}, Photos: []service.FitPhoto{{Pose: service.FitPoseFront}}}, nil).Once()
			return handlers.NewFitHandler(handlers.NewFitHandlerInput{Logger: logger, Service: fit}).Partial
		}},
		{"outfit rating", func(t *testing.T) http.HandlerFunc {
			outfits := mocks.NewMockOutfitService(t)
			outfits.EXPECT().GetOutfit(mock.Anything, id).Return(service.Outfit{Items: []service.Item{{ID: id}}}, nil).Once()
			outfits.EXPECT().OutfitRatingState(mock.Anything, id, id).Return(service.OutfitRatingState{}, nil).Once()
			return handlers.NewOutfitHandler(logger, outfits).ShowRating
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			handle := tt.setup(t)
			r := authedRequest(t, http.MethodGet, "/", nil, id)
			r.SetPathValue("id", id.String())
			w := httptest.NewRecorder()

			handle(w, r.WithContext(config.WithoutAI(r.Context())))

			require.Equal(t, http.StatusOK, w.Code)
			require.Contains(t, w.Body.String(), `disabled`)
			require.Contains(t, w.Body.String(), `Set up AI in Settings`)
		})
	}
}

func TestUnitCancelSuggestion(t *testing.T) {
	t.Parallel()

	userID, jobID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	tests := []struct {
		name        string
		form        url.Values
		dismissErr  error
		wantDismiss bool
		wantStatus  int
		wantBody    string
		wantRetarget   string
	}{
		{name: "dismisses the running suggestion", form: url.Values{"job_id": {jobID.String()}}, wantDismiss: true, wantStatus: http.StatusOK, wantBody: "AI suggestion cancelled"},
		{name: "missing job id", form: url.Values{}, wantStatus: http.StatusBadRequest, wantRetarget: "#outfit-suggestion-errors"},
		{name: "malformed job id", form: url.Values{"job_id": {"nope"}}, wantStatus: http.StatusBadRequest, wantRetarget: "#outfit-suggestion-errors"},
		{name: "unknown job", form: url.Values{"job_id": {jobID.String()}}, dismissErr: service.ErrNotFound, wantDismiss: true, wantStatus: http.StatusNotFound, wantBody: "AI suggestion not found"},
		{name: "store failure", form: url.Values{"job_id": {jobID.String()}}, dismissErr: assert.AnError, wantDismiss: true, wantStatus: http.StatusInternalServerError, wantBody: "Couldn’t cancel the AI suggestion. Try again."},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got []service.DismissAIJobInput
			handle := handlers.CancelSuggestion(handlers.CancelSuggestionInput{
				Dismiss: func(_ context.Context, in service.DismissAIJobInput) error {
					got = append(got, in)
					return tt.dismissErr
				},
				Validate: validator.New(),
			})
			r := authedRequest(t, http.MethodPost, "/outfits/suggest/cancel", strings.NewReader(tt.form.Encode()), userID)
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()

			handle(w, r)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantBody)
			assert.Equal(t, tt.wantRetarget, w.Header().Get("HX-Retarget"))
			if !tt.wantDismiss {
				assert.Empty(t, got)
				return
			}
			assert.Equal(t, []service.DismissAIJobInput{{ID: jobID, UserID: userID, Kind: service.OutfitSuggestJobKind}}, got)
		})
	}
}
