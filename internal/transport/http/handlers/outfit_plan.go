package handlers

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/pages"
)

const plannedOnField = "planned_on"

func (h *OutfitHandler) builderPlan(ctx context.Context, raw string) *pages.BuilderPlan {
	day, ok := parsePlanDay(raw)
	if !ok || h.planner == nil {
		return nil
	}
	plan := &pages.BuilderPlan{Day: day}
	if h.weather == nil {
		return plan
	}
	report, err := h.weather.Today(ctx)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to get weather location for planned outfit", slog.Any("error", err))
		return plan
	}
	if report.Location == nil {
		return plan
	}
	plan.Season = service.CurrentSeason(day, report.Location.Latitude)
	plan.Location = report.Location.Name
	forecast, err := h.weather.Forecast(ctx)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to get forecast for planned outfit", slog.Any("error", err))
		return plan
	}
	if w, ok := forecast[day.Format(time.DateOnly)]; ok {
		plan.Weather = &w
	}
	return plan
}

func parsePlanDay(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	day, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		return time.Time{}, false
	}
	return day, true
}

func (h *OutfitHandler) finishCreate(w http.ResponseWriter, r *http.Request, outfit service.Outfit) {
	ctx := r.Context()
	redirect := fmt.Sprintf("/outfits/%s", outfit.ID.String())
	toast := fmt.Sprintf("%s outfit created!", outfit.Name)
	if day, ok := parsePlanDay(r.PostFormValue(plannedOnField)); ok && h.planner != nil {
		_, err := h.planner.SetEntry(ctx, service.CalendarSetEntryInput{
			Ref:      service.EntryRef{Day: day},
			Today:    clock.Today(ctx).AddDate(0, 0, 1),
			OutfitID: outfit.ID,
			Append:   true,
		})
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to add new outfit to calendar", slog.Any("error", err), slog.String("outfit_id", outfit.ID.String()))
			w.Header().Set("HX-Redirect", redirect)
			response.WarningWithToast(w, r, fmt.Sprintf("%s outfit created, but it couldn't be added to %s", outfit.Name, day.Format("Mon 2 Jan")))
			return
		}
		redirect = fmt.Sprintf("/calendar?month=%s", day.Format("2006-01"))
		toast = fmt.Sprintf("%s outfit created and added to %s!", outfit.Name, day.Format("Mon 2 Jan"))
	}
	w.Header().Set("HX-Redirect", redirect)
	response.SuccessWithToast(w, r, toast)
}

func (h *OutfitHandler) planSuggestion(ctx context.Context, raw string, req *service.SuggestOutfitRequest) {
	plan := h.builderPlan(ctx, raw)
	if plan == nil {
		return
	}
	req.Season = plan.Season
	switch {
	case plan.Weather != nil:
		req.Weather = fmt.Sprintf("%s on %s: %s", plan.Location, plan.Day.Format("Mon 2 Jan"), plan.Weather.Summary())
	case plan.Location != "":
		req.Weather = fmt.Sprintf("No forecast yet for %s on %s", plan.Location, plan.Day.Format("Mon 2 Jan"))
	}
}
