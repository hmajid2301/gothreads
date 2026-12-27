package handlers

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
)

func (h *CalendarHandler) SurpriseDay(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	day, ok := h.parseDay(w, r)
	if !ok {
		return
	}

	current, err := h.calendar.GetDay(ctx, day)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get calendar day", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to pick an outfit")
		return
	}
	in := service.NextSavedForDayInput{Day: day}
	if current != nil {
		in.Current = current.OutfitID
	}
	if forecast := h.dayForecast(ctx, day); forecast != nil {
		in.PrecipChance = forecast.PrecipChance
	}

	next, err := h.outfits.NextSavedForDay(ctx, in)
	if errors.Is(err, service.ErrNoOtherOutfit) {
		response.WarningWithToast(w, r, "No other saved outfits to pick")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to pick next saved outfit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to pick an outfit")
		return
	}

	// A surprise is a suggestion: passing the day before as today saves it as planned.
	od, err := h.calendar.ReplaceOutfitDay(ctx, day, day.AddDate(0, 0, -1), next.ID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to set calendar day", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save day")
		return
	}

	recordTaste(ctx, h.taste, skipSuggestionSignals(skipSuggestionInput{Previous: current, Replacement: next.ID, Day: day, Source: tasteSourceSurprise})...)

	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(components.ToastWithAction(setDayToast(od), components.ToastSuccess, surpriseUndo(day, current))).ServeHTTP(w, r)
}

func surpriseUndo(day time.Time, previous *service.OutfitDay) components.ToastAction {
	url := fmt.Sprintf("/calendar/days/%s", day.Format(time.DateOnly))
	if previous == nil || previous.OutfitID == uuid.Nil {
		return components.ToastAction{Label: "Undo", DeleteURL: url}
	}
	vals := map[string]any{"outfit_id": previous.OutfitID.String(), "replace": true}
	if previous.Status == service.OutfitDayPlanned {
		// SetDay plans a day that falls after the client's "today".
		vals["today"] = day.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	return components.ToastAction{Label: "Undo", PutURL: url, Vals: vals}
}
