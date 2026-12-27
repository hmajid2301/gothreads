package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/a-h/templ"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/views/pages"
)

type InsightsPager interface {
	Overview(ctx context.Context, r service.InsightsRange) (service.InsightsOverview, error)
	Year(ctx context.Context, year int) (service.YearReview, error)
}

type InsightsHandler struct {
	logger    *slog.Logger
	insights  InsightsPager
	analysis  WardrobeAnalysisService
	occasions OccasionCounter
	inbox     InsightsInbox
	states    InsightStates
}

type NewInsightsHandlerInput struct {
	Logger    *slog.Logger
	Insights  InsightsPager
	Analysis  WardrobeAnalysisService
	Occasions OccasionCounter
	Inbox     InsightsInbox
	States    InsightStates
}

func NewInsightsHandler(in NewInsightsHandlerInput) *InsightsHandler {
	return &InsightsHandler{
		logger: in.Logger, insights: in.Insights, analysis: in.Analysis, occasions: in.Occasions, inbox: in.Inbox, states: in.States,
	}
}

func (h *InsightsHandler) Show(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	overview, err := h.insights.Overview(ctx, service.ParseInsightsRange(r.URL.Query().Get("range")))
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

	if overview.InboxErr != nil {
		h.logger.ErrorContext(ctx, "failed to load insight inbox", slog.Any("error", overview.InboxErr))
	}

	insights := overview.Insights
	occasions, err := h.occasions.WearCounts(ctx, insights.Since)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to load occasion wear counts", slog.Any("error", err))
	}

	templ.Handler(pages.Insights(pages.InsightsView{Insights: insights, Inbox: overview.Inbox, Occasions: occasions, Analysis: analysis})).ServeHTTP(w, r)
}

func (h *InsightsHandler) Year(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	year, ok := reviewYear(r.PathValue("year"))
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		templ.Handler(pages.NotFound()).ServeHTTP(w, r)
		return
	}

	review, err := h.insights.Year(ctx, year)
	if errors.Is(err, service.ErrNotFound) {
		w.WriteHeader(http.StatusNotFound)
		templ.Handler(pages.NotFound()).ServeHTTP(w, r)
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to load the yearly review", slog.Int("year", year), slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	if review.WeatherErr != nil {
		h.logger.ErrorContext(ctx, "failed to load the yearly weather", slog.Int("year", year), slog.Any("error", review.WeatherErr))
	}
	templ.Handler(pages.InsightsYear(review)).ServeHTTP(w, r)
}

func reviewYear(raw string) (int, bool) {
	const digits = 4
	if len(raw) != digits {
		return 0, false
	}
	for _, c := range raw {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	year, err := strconv.Atoi(raw)
	return year, err == nil
}

func RedirectToInsights(w http.ResponseWriter, r *http.Request) {
	target := "/insights"
	if r.URL.RawQuery != "" {
		target = fmt.Sprintf("%s?%s", target, r.URL.RawQuery)
	}
	http.Redirect(w, r, target, http.StatusMovedPermanently)
}
