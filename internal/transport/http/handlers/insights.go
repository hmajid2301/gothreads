package handlers

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/views/pages"
)

type InsightsPager interface {
	Page(ctx context.Context, r service.InsightsRange) (service.Insights, error)
}

type InsightsHandler struct {
	logger    *slog.Logger
	insights  InsightsPager
	analysis  WardrobeAnalysisService
	occasions OccasionCounter
}

type NewInsightsHandlerInput struct {
	Logger    *slog.Logger
	Insights  InsightsPager
	Analysis  WardrobeAnalysisService
	Occasions OccasionCounter
}

func NewInsightsHandler(in NewInsightsHandlerInput) *InsightsHandler {
	return &InsightsHandler{logger: in.Logger, insights: in.Insights, analysis: in.Analysis, occasions: in.Occasions}
}

func (h *InsightsHandler) Show(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	insights, err := h.insights.Page(ctx, service.ParseInsightsRange(r.URL.Query().Get("range")))
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to load insights", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	analysis, err := h.analysis.LatestWardrobeAnalysis(ctx, user.UserID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to load wardrobe analysis", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	occasions, err := h.occasions.WearCounts(ctx, insights.Since)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to load occasion wear counts", slog.Any("error", err))
	}

	templ.Handler(pages.Insights(pages.InsightsView{Insights: insights, Occasions: occasions, Analysis: analysis})).ServeHTTP(w, r)
}

func RedirectToInsights(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/insights", http.StatusMovedPermanently)
}
