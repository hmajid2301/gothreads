package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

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

func (h *CalendarHandler) entryForRef(ctx context.Context, ref service.EntryRef) (*service.OutfitDay, error) {
	if ref.ID == uuid.Nil {
		return h.calendar.GetDay(ctx, ref.Day)
	}
	return h.calendar.GetEntry(ctx, ref)
}

type entryChange struct {
	day   time.Time
	entry uuid.UUID
	toast string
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
	editor, ok := h.completeDayEditor(w, r, pages.DayEditorInput{Day: change.day, Week: week, Modern: true, Entries: entries, Current: currentCalendarEntry(entries, change.entry)})
	if !ok {
		return
	}
	in := pages.DayCellInput{Day: change.day, Today: h.today(), InMonth: true, OOB: true, Week: week, Trip: editor.Trip, Entries: entries}
	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(templ.Join(pages.DayCell(in), pages.DayEditorRefresh(editor), components.Toast(change.toast, components.ToastSuccess))).ServeHTTP(w, r)
}

func currentCalendarEntry(entries []service.OutfitDay, id uuid.UUID) *service.OutfitDay {
	for i := range entries {
		if id == uuid.Nil || entries[i].ID == id {
			return &entries[i]
		}
	}
	return nil
}
