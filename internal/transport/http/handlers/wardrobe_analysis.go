package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/pages"
)

type WardrobeAnalysisService interface {
	LatestWardrobeAnalysis(ctx context.Context, userID uuid.UUID) (service.WardrobeAnalysisState, error)
	EnqueueWardrobeAnalysis(ctx context.Context, userID uuid.UUID) error
}

type OccasionCounter interface {
	WearCounts(ctx context.Context, from time.Time) ([]service.OccasionCount, error)
}

type WardrobeAnalysisHandler struct {
	logger  *slog.Logger
	service WardrobeAnalysisService
}

type NewWardrobeAnalysisHandlerInput struct {
	Logger  *slog.Logger
	Service WardrobeAnalysisService
}

func NewWardrobeAnalysisHandler(input NewWardrobeAnalysisHandlerInput) *WardrobeAnalysisHandler {
	return &WardrobeAnalysisHandler{logger: input.Logger, service: input.Service}
}

func (h *WardrobeAnalysisHandler) Analyse(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	if err := h.service.EnqueueWardrobeAnalysis(ctx, user.UserID); err != nil {
		if errors.Is(err, service.ErrEmptyWardrobe) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Add some items before analysing your wardrobe")
			return
		}
		h.logger.ErrorContext(ctx, "failed to start wardrobe analysis", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to start wardrobe analysis")
		return
	}

	templ.Handler(pages.WardrobeAnalysis(service.WardrobeAnalysisState{Status: service.WardrobeAnalysisRunning})).ServeHTTP(w, r)
}
