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
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type QuickCalendar interface {
	GetEntries(ctx context.Context, day time.Time) ([]service.OutfitDay, error)
	ListRange(ctx context.Context, from, to time.Time) ([]service.OutfitDay, error)
	WearToday(ctx context.Context, in service.WearTodayInput) (service.WearTodayResult, error)
	UnlogEntry(ctx context.Context, ref service.EntryRef) (service.UnlogOutcome, error)
}

type QuickOutfits interface {
	ListNotWornLately(ctx context.Context, in service.NotWornLatelyInput) ([]service.Outfit, error)
}

const (
	quickAgainLimit    = 3
	quickRecentDays    = 60
	quickAltCandidates = 20
	quickQueueMaxAge   = 7 * 24 * time.Hour
)

var (
	errQueuedTooOld      = errors.New("queued quick log is too old")
	errNilIdempotencyKey = errors.New("idempotency key is the nil UUID")
)

type quickWearRequest struct {
	OutfitID string `json:"outfit_id" validate:"required,uuid"`
}

type quickUndoRequest struct {
	EntryID string `json:"entry_id" validate:"required,uuid"`
	Date    string `json:"date" validate:"required,datetime=2006-01-02"`
}

type QuickHandler struct {
	logger   *slog.Logger
	calendar QuickCalendar
	outfits  QuickOutfits
	weather  service.TodayWeather
	validate *validator.Validate
	now      func() time.Time
}

type NewQuickHandlerInput struct {
	Logger   *slog.Logger
	Calendar QuickCalendar
	Outfits  QuickOutfits
	Weather  service.TodayWeather
	Validate *validator.Validate
	Now      func() time.Time
}

func NewQuickHandler(input NewQuickHandlerInput) *QuickHandler {
	now := input.Now
	if now == nil {
		now = time.Now
	}
	return &QuickHandler{
		logger:   input.Logger,
		calendar: input.Calendar,
		outfits:  input.Outfits,
		weather:  input.Weather,
		validate: input.Validate,
		now:      now,
	}
}

func (h *QuickHandler) today(ctx context.Context) time.Time {
	return clock.TodayAt(h.now(), clock.Location(ctx))
}

func (h *QuickHandler) ShowQuick(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	view, err := h.view(ctx, h.today(ctx))
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to load quick log", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	templ.Handler(pages.Quick(view)).ServeHTTP(w, r)
}

func (h *QuickHandler) Wear(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req quickWearRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if !h.valid(w, r, req) {
		return
	}

	key, err := idempotencyKey(r)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	queuedAt := ""
	if key != uuid.Nil {
		queuedAt = r.Header.Get("X-Queued-At")
	}
	today, err := h.wearDay(ctx, queuedAt)
	switch {
	case errors.Is(err, errQueuedTooOld):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Too old to log")
		return
	case err != nil:
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	result, err := h.calendar.WearToday(ctx, service.WearTodayInput{Day: today, OutfitID: uuid.FromStringOrNil(req.OutfitID), Key: key})
	switch {
	case errors.Is(err, service.ErrRequestReplayed):
		h.replayed(w, r, today)
		return
	case errors.Is(err, service.ErrAlreadyWorn):
		view := pages.QuickView{Today: today, Logged: &pages.QuickLogged{Entry: result.Entry}}
		templ.Handler(templ.Join(pages.QuickPanel(view), components.Toast("Already logged today", components.ToastWarning))).ServeHTTP(w, r)
		return
	case errors.Is(err, service.ErrOutfitNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to log outfit worn today", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to log outfit")
		return
	}

	w.Header().Set("HX-Trigger", calendarDayChanged)
	view := pages.QuickView{Today: today, Logged: &pages.QuickLogged{Entry: result.Entry, Undo: true}}
	templ.Handler(pages.QuickPanel(view)).ServeHTTP(w, r)
}

func (h *QuickHandler) Queued(w http.ResponseWriter, r *http.Request) {
	templ.Handler(pages.QuickQueued()).ServeHTTP(w, r)
}

func idempotencyKey(r *http.Request) (uuid.UUID, error) {
	raw := r.Header.Get("Idempotency-Key")
	if raw == "" {
		return uuid.Nil, nil
	}
	key, err := uuid.FromString(raw)
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to parse idempotency key: %w", err)
	}
	if key == uuid.Nil {
		return uuid.Nil, errNilIdempotencyKey
	}
	return key, nil
}

// A replayed offline log carries the time of the tap, so it lands on that day in the timezone of the replay.
func (h *QuickHandler) wearDay(ctx context.Context, queuedAt string) (time.Time, error) {
	at := h.now()
	if queuedAt != "" {
		queued, err := time.Parse(time.RFC3339Nano, queuedAt)
		if err != nil {
			return time.Time{}, fmt.Errorf("failed to parse queued time: %w", err)
		}
		if queued.Before(at.Add(-quickQueueMaxAge)) {
			return time.Time{}, errQueuedTooOld
		}
		if queued.Before(at) {
			at = queued
		}
	}
	return clock.TodayAt(at, clock.Location(ctx)), nil
}

func (h *QuickHandler) replayed(w http.ResponseWriter, r *http.Request, day time.Time) {
	view, err := h.view(r.Context(), day)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to load quick log after replay", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to reload")
		return
	}
	templ.Handler(templ.Join(pages.QuickPanel(view), components.Toast("Already logged", components.ToastWarning))).ServeHTTP(w, r)
}

func (h *QuickHandler) Undo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req quickUndoRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if !h.valid(w, r, req) {
		return
	}

	day, _ := time.Parse(time.DateOnly, req.Date)
	ref := service.EntryRef{Day: day, ID: uuid.FromStringOrNil(req.EntryID)}
	outcome, err := h.calendar.UnlogEntry(ctx, ref)
	switch {
	case errors.Is(err, service.ErrOutfitDayNotFound), errors.Is(err, service.ErrOutfitDayNotWorn):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Nothing to undo")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to undo quick log", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to undo")
		return
	}

	view, err := h.view(ctx, h.today(ctx))
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to reload quick log", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to reload")
		return
	}
	w.Header().Set("HX-Trigger", calendarDayChanged)
	toast := "Undone"
	if outcome == service.UnlogBackToPlanned {
		toast = "Back to planned"
	}
	templ.Handler(templ.Join(pages.QuickPanel(view), components.Toast(toast, components.ToastSuccess))).ServeHTTP(w, r)
}

func (h *QuickHandler) valid(w http.ResponseWriter, r *http.Request, req any) bool {
	err := h.validate.Struct(req)
	if err == nil {
		return true
	}
	var invalid validator.ValidationErrors
	if !errors.As(err, &invalid) {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return false
	}
	w.Header().Set("HX-Retarget", "#quick-errors")
	w.Header().Set("HX-Reswap", "innerHTML")
	templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
	return false
}

func (h *QuickHandler) view(ctx context.Context, today time.Time) (pages.QuickView, error) {
	entries, err := h.calendar.GetEntries(ctx, today)
	if err != nil {
		return pages.QuickView{}, fmt.Errorf("failed to load today's outfits: %w", err)
	}
	view := pages.QuickView{Today: today}
	var shown []uuid.UUID
	for _, entry := range entries {
		shown = append(shown, entry.OutfitID)
		switch {
		case entry.Status == service.OutfitDayWorn:
			view.Worn = append(view.Worn, entry)
		case view.Planned == nil:
			view.Planned = &entry
		}
	}

	if alt := h.alternative(ctx, today, shown); alt != nil {
		view.Alternative = alt
		shown = append(shown, alt.Outfit.ID)
	}

	recent, err := h.calendar.ListRange(ctx, today.AddDate(0, 0, -quickRecentDays), today.AddDate(0, 0, -1))
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list recent outfits", slog.Any("error", err))
	}
	view.Again = service.QuickAgain(service.QuickAgainInput{Days: recent, Exclude: shown, Limit: quickAgainLimit})
	return view, nil
}

// Mirrors Home's top alternative so both pages suggest the same outfit.
func (h *QuickHandler) alternative(ctx context.Context, today time.Time, exclude []uuid.UUID) *service.HomeAlternative {
	report, err := h.weather.Today(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get today's weather", slog.Any("error", err))
	}
	season, precip := "", 0
	if report.Location != nil {
		season = service.CurrentSeason(today, report.Location.Latitude)
	}
	if report.Weather != nil {
		precip = report.Weather.PrecipChance
	}
	notWorn, err := h.outfits.ListNotWornLately(ctx, service.NotWornLatelyInput{
		Cutoff: today.AddDate(0, 0, -service.NotWornDays), Season: season, Limit: quickAltCandidates, Day: today,
	})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list outfits not worn lately", slog.Any("error", err))
		return nil
	}
	for _, alt := range service.HomeAlternatives(notWorn, today, precip, len(notWorn)) {
		if !slices.Contains(exclude, alt.Outfit.ID) {
			return &alt
		}
	}
	return nil
}
