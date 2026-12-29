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

type CalendarItems interface {
	ListItems(ctx context.Context) ([]service.Item, error)
}

const dayEditorClose = "day-editor-close"

type swapPickerRequest struct {
	Date string `validate:"required,datetime=2006-01-02"`
	Item string `validate:"required_without=Add,omitempty,uuid"`
	Add  string `validate:"omitempty,oneof=outer"`
}

type setEntryItemsRequest struct {
	Date    string   `json:"date" validate:"required,datetime=2006-01-02"`
	ItemIDs []string `json:"item_ids" validate:"required,min=1,max=50,dive,uuid"`
}

func (h *CalendarHandler) ShowSwap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	entryID, ok := parseEntryID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	req := swapPickerRequest{Date: q.Get("date"), Item: q.Get("item"), Add: q.Get("add")}
	if err := h.validate.Struct(req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	day, _ := time.Parse(time.DateOnly, req.Date)
	pieceID := uuid.FromStringOrNil(req.Item)

	entry, err := h.calendar.GetEntry(ctx, service.EntryRef{Day: day, ID: entryID})
	if err != nil {
		h.entryError(w, r, err)
		return
	}
	adding := req.Add != ""
	piece, ok := findItem(entry.Items, pieceID)
	if adding {
		piece = service.Item{Category: "Outerwear"}
	} else if !ok {
		response.ErrorWithToast(w, r, http.StatusNotFound, "That piece isn't in this outfit")
		return
	}

	items, err := h.items.ListItems(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items for swap", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load your wardrobe")
		return
	}
	if full, ok := findItem(items, pieceID); ok && !adding {
		piece = full
	}
	lastWorn, err := h.lastWorn.ListLastWornDates(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list last worn dates for swap", slog.Any("error", err))
	}
	precip := 0
	if forecast := h.dayForecast(ctx, day); forecast != nil {
		precip = forecast.PrecipChance
	}

	candidates := service.SwapCandidates(service.SwapCandidatesInput{
		Piece: piece, Items: items, Outfit: entry.Items, LastWorn: lastWorn, PrecipChance: precip, OutdoorFirst: adding,
	})
	templ.Handler(pages.SwapPicker(pages.SwapPickerInput{
		Entry: *entry, Piece: piece, Candidates: candidates, Today: clock.Today(ctx), Adding: adding, Panel: isPanel(r), Week: isWeekView(r),
	})).ServeHTTP(w, r)
}

func (h *CalendarHandler) SetEntryItems(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	entryID, ok := parseEntryID(w, r)
	if !ok {
		return
	}
	var req setEntryItemsRequest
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
		w.Header().Set("HX-Retarget", "#swap-errors")
		w.Header().Set("HX-Reswap", "innerHTML")
		templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
		return
	}
	day, _ := time.Parse(time.DateOnly, req.Date)
	ref := service.EntryRef{Day: day, ID: entryID}

	before, err := h.calendar.GetEntry(ctx, ref)
	if err != nil {
		h.entryError(w, r, err)
		return
	}
	ids := make([]uuid.UUID, len(req.ItemIDs))
	for i, raw := range req.ItemIDs {
		ids[i] = uuid.FromStringOrNil(raw)
	}
	od, err := h.calendar.SetEntryItems(ctx, service.SetCalendarEntryItemsInput{Ref: ref, ItemIDs: ids})
	if errors.Is(err, service.ErrOutfitDayNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "That outfit or piece is gone")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to set calendar entry items", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to swap that piece")
		return
	}

	recordTaste(ctx, h.taste, swapSignals(swapSignalsInput{Before: *before, After: ids, Day: day})...)

	previous := make([]uuid.UUID, len(before.Items))
	for i, item := range before.Items {
		previous[i] = item.ID
	}
	toast := "Back to the outfit's own pieces"
	if od.Swapped {
		toast = "Swapped a piece for today"
	}
	undo := components.ToastAction{Label: "Undo", PutURL: pages.SwapItemsURL(entryID), Vals: pages.SwapVals(day, previous)}
	if isPanel(r) {
		undo.PutURL = pages.PanelSwapItemsURL(entryID, isWeekView(r))
		h.renderPanelSwap(w, r, day, components.ToastWithAction(toast, components.ToastSuccess, undo))
		return
	}
	w.Header().Set("HX-Trigger", fmt.Sprintf("%s, %s", calendarDayChanged, dayEditorClose))
	response.SuccessWithToastAction(w, r, toast, undo)
}

func (h *CalendarHandler) renderPanelSwap(w http.ResponseWriter, r *http.Request, day time.Time, toast templ.Component) {
	ctx := r.Context()
	entries, err := h.calendar.GetEntries(ctx, day)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to reload calendar entries after swap", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to reload day")
		return
	}
	week := isWeekView(r)
	pane, ok := h.completeDayPane(w, r, pages.DayPaneInput{Day: day, Cutoff: h.cutoff(ctx, ""), Week: week, Panel: true, Entries: entries})
	if !ok {
		return
	}
	cell := pages.DayCellInput{Day: day, Today: clock.Today(ctx), InMonth: true, OOB: true, Week: week, Trip: pane.Trip, Entries: entries}
	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(templ.Join(pages.DayEditorOOB(pane), pages.DayCell(cell), toast)).ServeHTTP(w, r)
}

func (h *CalendarHandler) entryError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, service.ErrOutfitDayNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "No outfit on this day")
		return
	}
	h.logger.ErrorContext(r.Context(), "failed to load calendar entry", slog.Any("error", err))
	response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load day")
}

func parseEntryID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.FromString(r.PathValue("entry"))
	if err != nil || id == uuid.Nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid calendar outfit")
		return uuid.Nil, false
	}
	return id, true
}

func findItem(items []service.Item, id uuid.UUID) (service.Item, bool) {
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
	}
	return service.Item{}, false
}
