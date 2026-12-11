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

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type CalendarService interface {
	ListRange(ctx context.Context, from, to time.Time) ([]service.OutfitDay, error)
	GetDay(ctx context.Context, day time.Time) (*service.OutfitDay, error)
	SetOutfitDay(ctx context.Context, day, today time.Time, outfitID uuid.UUID) (service.OutfitDay, error)
	ConfirmOutfitDay(ctx context.Context, day, today time.Time) (service.OutfitDay, error)
	ClearOutfitDay(ctx context.Context, day time.Time) error
	SetOutfitDayPhoto(ctx context.Context, userID uuid.UUID, day time.Time, imageData []byte) error
	ClearOutfitDayPhoto(ctx context.Context, day time.Time) error
}

const calendarDayChanged = "calendar-day-changed"

const forecastWindowDays = 7

const maxForecastRangeDays = 42

const (
	recentOutfitDays  = 30
	recentOutfitLimit = 5
)

type CalendarForecaster interface {
	Forecast(ctx context.Context) (map[string]service.Weather, error)
}

type setOutfitDayRequest struct {
	OutfitID string `json:"outfit_id" validate:"required,uuid"`
}

type CalendarHandler struct {
	logger   *slog.Logger
	calendar CalendarService
	outfits  OutfitLister
	weather  CalendarForecaster
	validate *validator.Validate
}

type NewCalendarHandlerInput struct {
	Logger   *slog.Logger
	Calendar CalendarService
	Outfits  OutfitLister
	Weather  CalendarForecaster
}

func NewCalendarHandler(input NewCalendarHandlerInput) *CalendarHandler {
	return &CalendarHandler{
		logger:   input.Logger,
		calendar: input.Calendar,
		outfits:  input.Outfits,
		weather:  input.Weather,
		validate: validator.New(),
	}
}

func (h *CalendarHandler) ShowCalendar(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	today := h.today()

	view := pages.CalendarView{Today: today, Week: r.URL.Query().Get("view") == "week"}
	if view.Week {
		day, err := parseOptionalDate(r.URL.Query().Get("date"), today)
		if err != nil {
			http.Error(w, "Invalid date", http.StatusBadRequest)
			return
		}
		view.Anchor = day
		view.Grid = pages.WeekGrid(day)
	} else {
		month, ok := h.parseMonth(w, r, today)
		if !ok {
			return
		}
		view.Anchor = month
		view.Grid = pages.MonthGrid(month)
	}

	days, err := h.calendar.ListRange(ctx, view.Grid[0], view.Grid[len(view.Grid)-1])
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list calendar days", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	view.Days = days

	templ.Handler(pages.Calendar(view)).ServeHTTP(w, r)
}

func (h *CalendarHandler) EditDay(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	day, ok := h.parseDay(w, r)
	if !ok {
		return
	}

	current, err := h.calendar.GetDay(ctx, day)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get calendar day", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load day")
		return
	}
	outfits, err := h.outfits.ListOutfits(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list outfits", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load outfits")
		return
	}

	templ.Handler(pages.DayEditor(pages.DayEditorInput{
		Week:       isWeekView(r),
		Day:        day,
		WornCutoff: h.wornCutoff(),
		Outfits:    outfits,
		Current:    current,
		Forecast:   h.dayForecast(ctx, day),
		Recent:     h.recentOutfits(ctx),
	})).ServeHTTP(w, r)
}

func (h *CalendarHandler) recentOutfits(ctx context.Context) []service.Outfit {
	today := h.today()
	days, err := h.calendar.ListRange(ctx, today.AddDate(0, 0, -recentOutfitDays), today)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list recent outfit days", slog.Any("error", err))
		return nil
	}
	return recentOutfits(days, recentOutfitLimit)
}

func recentOutfits(days []service.OutfitDay, limit int) []service.Outfit {
	seen := make(map[uuid.UUID]bool, limit)
	var out []service.Outfit
	for i := len(days) - 1; i >= 0 && len(out) < limit; i-- {
		d := days[i]
		if seen[d.OutfitID] {
			continue
		}
		seen[d.OutfitID] = true
		out = append(out, service.Outfit{ID: d.OutfitID, Name: d.OutfitName})
	}
	return out
}

func (h *CalendarHandler) ShowForecast(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	from, to, ok := h.parseForecastRange(w, r)
	if !ok {
		return
	}

	days, err := h.calendar.ListRange(ctx, from, to)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list calendar days for forecast", slog.Any("error", err))
		return
	}
	forecast, err := h.weather.Forecast(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get calendar forecast", slog.Any("error", err))
		return
	}

	templ.Handler(pages.ForecastBadges(days, forecast)).ServeHTTP(w, r)
}

func (h *CalendarHandler) SetDay(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	day, ok := h.parseDay(w, r)
	if !ok {
		return
	}

	var req setOutfitDayRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick an outfit")
		return
	}

	od, err := h.calendar.SetOutfitDay(ctx, day, h.wornCutoff(), uuid.FromStringOrNil(req.OutfitID))
	if err != nil {
		switch {
		case errors.Is(err, service.ErrOutfitNotFound):
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
		default:
			h.logger.ErrorContext(ctx, "failed to set calendar day", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save day")
		}
		return
	}

	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(templ.Join(
		pages.DayCell(pages.DayCellInput{Day: day, Today: h.today(), OutfitDay: &od, InMonth: true, OOB: true, Week: isWeekView(r)}),
		components.Toast(setDayToast(od), components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *CalendarHandler) ConfirmDay(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	day, ok := h.parseDay(w, r)
	if !ok {
		return
	}

	od, err := h.calendar.ConfirmOutfitDay(ctx, day, h.wornCutoff())
	if err != nil {
		switch {
		case errors.Is(err, service.ErrFutureDay):
			response.ErrorWithToast(w, r, http.StatusBadRequest, "You can't have worn a future day yet")
		case errors.Is(err, service.ErrOutfitDayNotFound):
			response.ErrorWithToast(w, r, http.StatusNotFound, "No planned outfit for this day")
		default:
			h.logger.ErrorContext(ctx, "failed to confirm calendar day", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save day")
		}
		return
	}

	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(templ.Join(
		pages.DayCell(pages.DayCellInput{Day: day, Today: h.today(), OutfitDay: &od, InMonth: true, OOB: true, Week: isWeekView(r)}),
		components.Toast(setDayToast(od), components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *CalendarHandler) ClearDay(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	day, ok := h.parseDay(w, r)
	if !ok {
		return
	}

	if err := h.calendar.ClearOutfitDay(ctx, day); err != nil {
		h.logger.ErrorContext(ctx, "failed to clear calendar day", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to clear day")
		return
	}

	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(templ.Join(
		pages.DayCell(pages.DayCellInput{Day: day, Today: h.today(), InMonth: true, OOB: true, Week: isWeekView(r)}),
		components.Toast("Day cleared", components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *CalendarHandler) SetDayPhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)
	day, ok := h.parseDay(w, r)
	if !ok {
		return
	}

	imageData, ok := readImageUpload(h.logger, w, r)
	if !ok {
		return
	}

	if err := h.calendar.SetOutfitDayPhoto(ctx, user.UserID, day, imageData); err != nil {
		switch {
		case errors.Is(err, service.ErrOutfitDayNotFound):
			response.ErrorWithToast(w, r, http.StatusNotFound, "No outfit planned for this day")
		default:
			h.logger.ErrorContext(ctx, "failed to set day photo", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to upload photo")
		}
		return
	}

	h.renderDayPhoto(ctx, w, r, day, "Photo added")
}

func (h *CalendarHandler) ClearDayPhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	day, ok := h.parseDay(w, r)
	if !ok {
		return
	}

	if err := h.calendar.ClearOutfitDayPhoto(ctx, day); err != nil {
		h.logger.ErrorContext(ctx, "failed to clear day photo", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to clear photo")
		return
	}

	h.renderDayPhoto(ctx, w, r, day, "Photo removed")
}

func (h *CalendarHandler) renderDayPhoto(ctx context.Context, w http.ResponseWriter, r *http.Request, day time.Time, toast string) {
	od, err := h.calendar.GetDay(ctx, day)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to reload day photo", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to reload day")
		return
	}

	cover := ""
	if od != nil {
		cover = od.Cover
	}

	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(templ.Join(
		pages.DayCell(pages.DayCellInput{Day: day, Today: h.today(), OutfitDay: od, InMonth: true, OOB: true, Week: isWeekView(r)}),
		pages.DayPhoto(day, cover),
		components.Toast(toast, components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func setDayToast(od service.OutfitDay) string {
	if od.Status == service.OutfitDayPlanned {
		return fmt.Sprintf("Planned %s", od.OutfitName)
	}
	return fmt.Sprintf("Logged %s as worn", od.OutfitName)
}

func (h *CalendarHandler) dayForecast(ctx context.Context, day time.Time) *service.Weather {
	today := h.today()
	if day.Before(today.AddDate(0, 0, -1)) || day.After(today.AddDate(0, 0, forecastWindowDays)) {
		return nil
	}
	forecast, err := h.weather.Forecast(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get calendar forecast", slog.Any("error", err))
		return nil
	}
	if w, ok := forecast[day.Format(time.DateOnly)]; ok {
		return &w
	}
	return nil
}

func (h *CalendarHandler) parseMonth(w http.ResponseWriter, r *http.Request, fallback time.Time) (time.Time, bool) {
	m := r.URL.Query().Get("month")
	if m == "" {
		return fallback, true
	}
	month, err := time.Parse("2006-01", m)
	if err != nil {
		http.Error(w, "Invalid month", http.StatusBadRequest)
		return time.Time{}, false
	}
	return month, true
}

func (h *CalendarHandler) parseForecastRange(w http.ResponseWriter, r *http.Request) (time.Time, time.Time, bool) {
	q := r.URL.Query()
	if q.Get("from") == "" && q.Get("to") == "" {
		month, ok := h.parseMonth(w, r, h.today())
		if !ok {
			return time.Time{}, time.Time{}, false
		}
		grid := pages.MonthGrid(month)
		return grid[0], grid[len(grid)-1], true
	}

	from, errFrom := time.Parse(time.DateOnly, q.Get("from"))
	to, errTo := time.Parse(time.DateOnly, q.Get("to"))
	if errFrom != nil || errTo != nil || to.Before(from) || to.Sub(from) > maxForecastRangeDays*24*time.Hour {
		http.Error(w, "Invalid range", http.StatusBadRequest)
		return time.Time{}, time.Time{}, false
	}
	return from, to, true
}

func parseOptionalDate(value string, fallback time.Time) (time.Time, error) {
	if value == "" {
		return fallback, nil
	}
	day, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to parse date %q: %w", value, err)
	}
	return day, nil
}

func isWeekView(r *http.Request) bool {
	return r.URL.Query().Get("view") == "week"
}

func (h *CalendarHandler) parseDay(w http.ResponseWriter, r *http.Request) (time.Time, bool) {
	day, err := time.Parse(time.DateOnly, r.PathValue("date"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid date")
		return time.Time{}, false
	}
	return day, true
}

func (h *CalendarHandler) wornCutoff() time.Time {
	return h.today().AddDate(0, 0, 1)
}

func (h *CalendarHandler) today() time.Time {
	y, m, d := time.Now().UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
