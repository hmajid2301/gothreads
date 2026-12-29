package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

const (
	plannedOnField    = "planned_on"
	calendarViewField = "calendar_view"
)

const outfitPlanHorizonDays = 90

type movePlanRequest struct {
	EntryID string `json:"entry_id" validate:"required,uuid"`
	From    string `json:"from" validate:"required,datetime=2006-01-02"`
	Date    string `json:"date" validate:"required,datetime=2006-01-02"`
}

func (h *OutfitHandler) outfitEntries(ctx context.Context, outfitID uuid.UUID, today time.Time) []service.OutfitDay {
	if h.planner == nil {
		return nil
	}
	entries, err := h.planner.ListRange(ctx, today, today.AddDate(0, 0, outfitPlanHorizonDays))
	if err != nil {
		h.logger.WarnContext(ctx, "failed to list calendar entries for outfit", slog.Any("error", err))
		return nil
	}
	return slices.DeleteFunc(entries, func(e service.OutfitDay) bool { return e.OutfitID != outfitID })
}

func (h *OutfitHandler) MovePlan(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	outfitID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return
	}
	var req movePlanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		var invalid validator.ValidationErrors
		if !errors.As(err, &invalid) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return
		}
		w.Header().Set("HX-Retarget", "#outfit-plan-errors")
		w.Header().Set("HX-Reswap", "innerHTML")
		templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
		return
	}
	from, _ := time.Parse(time.DateOnly, req.From)
	day, _ := time.Parse(time.DateOnly, req.Date)
	today := clock.Today(ctx)
	if day.Before(today) {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Move it to today or later")
		return
	}
	ref := service.EntryRef{Day: from, ID: uuid.FromStringOrNil(req.EntryID)}

	if ok, err := h.outfitOnDay(ctx, outfitID, ref); err != nil || !ok {
		h.movePlanFailed(w, r, err, http.StatusNotFound, "No plan for this outfit on that day")
		return
	}
	taken, err := h.outfitOnDay(ctx, outfitID, service.EntryRef{Day: day})
	if err != nil {
		h.movePlanFailed(w, r, err, http.StatusInternalServerError, "")
		return
	}
	if taken {
		w.Header().Set("HX-Reswap", "none")
		response.WarningWithToast(w, r, "Already on this day")
		return
	}

	od, err := h.planner.SetEntry(ctx, service.CalendarSetEntryInput{Ref: service.EntryRef{Day: day}, Today: today, OutfitID: outfitID, Append: true})
	if err != nil {
		h.movePlanFailed(w, r, err, http.StatusInternalServerError, "")
		return
	}
	if err := h.planner.ClearEntry(ctx, ref); err != nil {
		h.logger.ErrorContext(ctx, "failed to clear the old plan after a move", slog.Any("error", err))
	}

	toast := fmt.Sprintf("Moved to %s", day.Format("Mon 2 Jan"))
	if od.Status == service.OutfitDayWorn {
		toast = setDayToast(od)
	}
	w.Header().Set("HX-Trigger", calendarDayChanged)
	response.SuccessWithToast(w, r, toast)
}

func (h *OutfitHandler) outfitOnDay(ctx context.Context, outfitID uuid.UUID, ref service.EntryRef) (bool, error) {
	entries, err := h.planner.ListRange(ctx, ref.Day, ref.Day)
	if err != nil {
		return false, fmt.Errorf("failed to list calendar entries: %w", err)
	}
	return slices.ContainsFunc(entries, func(e service.OutfitDay) bool {
		return e.OutfitID == outfitID && (ref.ID == uuid.Nil || e.ID == ref.ID)
	}), nil
}

func (h *OutfitHandler) movePlanFailed(w http.ResponseWriter, r *http.Request, err error, status int, msg string) {
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to move outfit plan", slog.Any("error", err))
		status, msg = http.StatusInternalServerError, "Failed to move the plan"
	}
	response.ErrorWithToast(w, r, status, msg)
}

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
	message := flash.Message{Kind: flash.OutfitReused}
	if day, ok := parsePlanDay(r.PostFormValue(plannedOnField)); ok && h.planner != nil {
		entry, err := h.planner.SetEntry(ctx, service.CalendarSetEntryInput{
			Ref:      service.EntryRef{Day: day},
			Today:    clock.Today(ctx),
			OutfitID: outfit.ID,
			Append:   true,
		})
		if view := r.PostFormValue(calendarViewField); view != "" {
			h.finishInCalendar(w, r, calendarBuild{outfit: outfit, day: day, week: view == "week", entry: entry, err: err})
			return
		}
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to add outfit to calendar", slog.Any("error", err), slog.String("outfit_id", outfit.ID.String()))
			if !outfit.Reused {
				w.Header().Set("HX-Redirect", redirect)
				response.WarningWithToast(w, r, fmt.Sprintf("%s outfit created, but it couldn't be added to %s", outfit.Name, day.Format("Mon 2 Jan")))
				return
			}
			message.Kind = flash.OutfitReusedPlanFailed
		} else {
			redirect = fmt.Sprintf("/calendar?month=%s", day.Format("2006-01"))
			toast = fmt.Sprintf("%s outfit created and added to %s!", outfit.Name, day.Format("Mon 2 Jan"))
			message = flash.Message{Kind: flash.OutfitReusedPlanned, IDs: []uuid.UUID{outfit.ID}}
		}
	}
	w.Header().Set("HX-Redirect", redirect)
	if outfit.Reused {
		if err := flash.Set(w, r, message); err != nil {
			h.logger.WarnContext(ctx, "failed to set outfit reuse flash", slog.Any("error", err))
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	response.SuccessWithToast(w, r, toast)
}

type calendarBuild struct {
	outfit service.Outfit
	day    time.Time
	week   bool
	entry  service.OutfitDay
	err    error
}

func (b calendarBuild) toast() string {
	day := b.day.Format("Mon 2 Jan")
	worn := b.entry.Status == service.OutfitDayWorn
	switch {
	case b.outfit.Reused && worn:
		return fmt.Sprintf("You already had %s, so it's logged as worn on %s", b.outfit.Name, day)
	case b.outfit.Reused:
		return fmt.Sprintf("You already had %s, so it's planned for %s", b.outfit.Name, day)
	case worn:
		return fmt.Sprintf("Saved %s to Outfits and logged it as worn on %s", b.outfit.Name, day)
	default:
		return fmt.Sprintf("Saved %s to Outfits and planned it for %s", b.outfit.Name, day)
	}
}

func (h *OutfitHandler) finishInCalendar(w http.ResponseWriter, r *http.Request, build calendarBuild) {
	ctx := r.Context()
	if build.err != nil {
		h.logger.ErrorContext(ctx, "failed to add outfit to calendar", slog.Any("error", build.err), slog.String("outfit_id", build.outfit.ID.String()))
		setTrigger(ctx, w, triggerInput{header: "HX-Trigger-After-Settle", events: map[string]any{"builder-modal-close": true}})
		response.WarningWithToast(w, r, fmt.Sprintf("%s outfit created, but it couldn't be added to %s", build.outfit.Name, build.day.Format("Mon 2 Jan")))
		return
	}
	// Closing the modal detaches the form, so the calendar events go first, before the swap.
	setTrigger(ctx, w, triggerInput{header: "HX-Trigger", events: map[string]any{calendarDayChanged: true, calendarOutfitBuilt: true}})
	setTrigger(ctx, w, triggerInput{header: "HX-Trigger-After-Settle", events: map[string]any{
		"builder-modal-saved": map[string]string{"day": build.day.Format(time.DateOnly)},
	}})
	undo := components.ToastAction{Label: "Undo", DeleteURL: pages.UndoEntryURL(build.day, build.week, build.entry.ID, "")}
	response.SuccessWithToastAction(w, r, build.toast(), undo)
}

type triggerInput struct {
	header string
	events map[string]any
}

func setTrigger(ctx context.Context, w http.ResponseWriter, in triggerInput) {
	raw, err := json.Marshal(in.events)
	if err != nil {
		slog.ErrorContext(ctx, "failed to encode htmx events", slog.Any("error", err))
		return
	}
	w.Header().Set(in.header, string(raw))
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
