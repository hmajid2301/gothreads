package handlers_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofrs/uuid/v5"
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
