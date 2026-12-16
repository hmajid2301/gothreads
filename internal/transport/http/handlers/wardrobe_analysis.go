package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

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
	WearCounts(ctx context.Context) ([]service.OccasionCount, error)
}

type WardrobeAnalysisHandler struct {
	logger    *slog.Logger
	service   WardrobeAnalysisService
	items     service.ItemLister
	occasions OccasionCounter
}

type NewWardrobeAnalysisHandlerInput struct {
	Logger    *slog.Logger
	Service   WardrobeAnalysisService
	Items     service.ItemLister
	Occasions OccasionCounter
}

func NewWardrobeAnalysisHandler(input NewWardrobeAnalysisHandlerInput) *WardrobeAnalysisHandler {
	return &WardrobeAnalysisHandler{logger: input.Logger, service: input.Service, items: input.Items, occasions: input.Occasions}
}

func (h *WardrobeAnalysisHandler) Show(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	items, err := h.items.ListItems(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	state, err := h.service.LatestWardrobeAnalysis(ctx, user.UserID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to load wardrobe analysis", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	occasions, err := h.occasions.WearCounts(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to load occasion wear counts", slog.Any("error", err))
	}

	view := pages.WardrobeInsightsView{
		Occasions:   occasions,
		Stats:       service.SummarizeWardrobe(items),
		CostPerWear: service.CostPerWear(items),
		DueCount:    len(service.DueForWash(items, len(items))),
		Analysis:    state,
	}
	templ.Handler(pages.WardrobeInsights(view)).ServeHTTP(w, r)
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
