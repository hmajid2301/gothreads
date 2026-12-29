package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

func (h *CalendarHandler) parseEntry(w http.ResponseWriter, r *http.Request) (service.EntryRef, bool) {
	day, ok := h.parseDay(w, r)
	ref := service.EntryRef{Day: day}
	if raw := r.PathValue("entry"); ok && raw != "" {
		id, err := uuid.FromString(raw)
		if err != nil || id == uuid.Nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid calendar outfit")
			return ref, false
		}
		ref.ID = id
	}
	return ref, ok
}

type entryChange struct {
	day    time.Time
	cutoff time.Time
	toast  string
	undo   *components.ToastAction
}

func isUndo(r *http.Request) bool {
	return r.URL.Query().Get("undo") == "1"
}

func (h *CalendarHandler) renderEntryChange(w http.ResponseWriter, r *http.Request, change entryChange) {
	ctx := r.Context()
	entries, err := h.calendar.GetEntries(ctx, change.day)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to reload calendar entries", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to reload day")
		return
	}
	week := isWeekView(r)
	pane, ok := h.completeDayPane(w, r, pages.DayPaneInput{Day: change.day, Cutoff: change.cutoff, Week: week, Panel: isPanel(r), Entries: entries})
	if !ok {
		return
	}
	cell := pages.DayCellInput{Day: change.day, Today: clock.Today(ctx), InMonth: true, OOB: true, Week: week, Trip: pane.Trip, Entries: entries}
	// An undo comes from the toast, which swaps nothing itself, so the drawer is refreshed out of band.
	paneView := pages.DayPane(pane)
	if isUndo(r) {
		paneView = pages.DayEditorOOB(pane)
	}
	toast := components.Toast(change.toast, components.ToastSuccess)
	if change.undo != nil {
		toast = components.ToastWithAction(change.toast, components.ToastSuccess, *change.undo)
	}
	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(templ.Join(paneView, pages.DayCell(cell), toast)).ServeHTTP(w, r)
}

func undoAction(url string) *components.ToastAction {
	return &components.ToastAction{Label: "Undo", DeleteURL: url}
}

type addEntriesRequest struct {
	Date      string   `json:"date" validate:"required,datetime=2006-01-02"`
	OutfitIDs []string `json:"outfit_ids" validate:"required,min=1,max=20,dive,uuid"`
	Today     string   `json:"today"`
}

func (h *CalendarHandler) AddEntries(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req addEntriesRequest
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
		w.Header().Set("HX-Retarget", "#day-pane-errors")
		w.Header().Set("HX-Reswap", "innerHTML")
		templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
		return
	}
	day, _ := time.Parse(time.DateOnly, req.Date)
	cutoff := h.cutoff(r.Context(), req.Today)

	entries, err := h.calendar.GetEntries(ctx, day)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to load calendar day", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save day")
		return
	}
	before := make(map[uuid.UUID]bool, len(entries))
	for _, e := range entries {
		before[e.OutfitID] = true
	}
	seen := make(map[uuid.UUID]bool, len(req.OutfitIDs))

	var added []service.OutfitDay
	skipped := 0
	for _, raw := range req.OutfitIDs {
		id := uuid.FromStringOrNil(raw)
		if before[id] && !seen[id] {
			skipped++
		}
		if before[id] || seen[id] {
			seen[id] = true
			continue
		}
		seen[id] = true
		od, err := h.calendar.SetEntry(ctx, service.CalendarSetEntryInput{Ref: service.EntryRef{Day: day}, Today: cutoff, OutfitID: id, Append: true})
		if errors.Is(err, service.ErrOutfitNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
			return
		}
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to add calendar entry", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save day")
			return
		}
		added = append(added, od)
	}

	if len(added) == 0 {
		w.Header().Set("HX-Reswap", "none")
		response.WarningWithToast(w, r, "Already on this day")
		return
	}
	change := entryChange{day: day, cutoff: cutoff, toast: addEntriesToast(added, skipped)}
	if len(added) == 1 {
		change.undo = undoAction(pages.UndoEntryURL(day, isWeekView(r), added[0].ID, ""))
	}
	h.renderEntryChange(w, r, change)
}

func addEntriesToast(added []service.OutfitDay, skipped int) string {
	toast := setDayToast(added[0])
	if len(added) > 1 {
		toast = fmt.Sprintf("Logged %d outfits as worn", len(added))
		if added[0].Status == service.OutfitDayPlanned {
			toast = fmt.Sprintf("Planned %d outfits", len(added))
		}
	}
	if skipped > 0 {
		toast = fmt.Sprintf("%s · %d already on this day", toast, skipped)
	}
	return toast
}

func (h *CalendarHandler) cutoff(ctx context.Context, local string) time.Time {
	today := clock.Today(ctx)
	day, err := time.Parse(time.DateOnly, local)
	if err != nil || day.Before(today.AddDate(0, 0, -1)) || day.After(today.AddDate(0, 0, 1)) {
		return today
	}
	return day
}
