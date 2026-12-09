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
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type CalendarService interface {
	ListMonth(ctx context.Context, month time.Time) ([]service.OutfitDay, error)
	GetDay(ctx context.Context, day time.Time) (*service.OutfitDay, error)
	SetOutfitDay(ctx context.Context, day, today time.Time, outfitID uuid.UUID) (service.OutfitDay, error)
	ConfirmOutfitDay(ctx context.Context, day, today time.Time) (service.OutfitDay, error)
	ClearOutfitDay(ctx context.Context, day time.Time) error
}

// calendarDayChanged tells the calendar page to reload its forecast badges.
const calendarDayChanged = "calendar-day-changed"

// forecastWindowDays is how many days ahead the weather forecast reaches.
const forecastWindowDays = 7

// CalendarForecaster gives the coming week's weather keyed by date; empty when
// no location is saved or the forecast is unavailable.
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

	month, ok := h.parseMonth(w, r, today)
	if !ok {
		return
	}

	days, err := h.calendar.ListMonth(ctx, month)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list calendar month", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	templ.Handler(pages.Calendar(month, today, days)).ServeHTTP(w, r)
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
		Day:        day,
		WornCutoff: h.wornCutoff(),
		Outfits:    outfits,
		Current:    current,
		Forecast:   h.dayForecast(ctx, day),
	})).ServeHTTP(w, r)
}

// ShowForecast renders forecast badges for the month's planned days inside the
// forecast window, as out-of-band swaps into their cells. It always responds
// 200: a missing location or failed forecast just means no badges.
func (h *CalendarHandler) ShowForecast(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	month, ok := h.parseMonth(w, r, h.today())
	if !ok {
		return
	}

	days, err := h.calendar.ListMonth(ctx, month)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list calendar month for forecast", slog.Any("error", err))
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
		pages.DayCell(day, h.today(), &od, true, true),
		components.Toast(setDayToast(od), components.ToastSuccess),
	)).ServeHTTP(w, r)
}

// ConfirmDay is "Wore it": it turns a planned day into a worn one and logs its wears.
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
		pages.DayCell(day, h.today(), &od, true, true),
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
		pages.DayCell(day, h.today(), nil, true, true),
		components.Toast("Day cleared", components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func setDayToast(od service.OutfitDay) string {
	if od.Status == service.OutfitDayPlanned {
		return fmt.Sprintf("Planned %s", od.OutfitName)
	}
	return fmt.Sprintf("Logged %s as worn", od.OutfitName)
}

// dayForecast is the forecast for day, or nil when the day is outside the
// forecast window or the forecast can't be had.
func (h *CalendarHandler) dayForecast(ctx context.Context, day time.Time) *service.Weather {
	// The forecast covers a week from the location's local today, which is
	// within a day of the server's UTC today.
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

func (h *CalendarHandler) parseDay(w http.ResponseWriter, r *http.Request) (time.Time, bool) {
	day, err := time.Parse(time.DateOnly, r.PathValue("date"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid date")
		return time.Time{}, false
	}
	return day, true
}

// wornCutoff is the last day an outfit counts as worn; later days are planned.
// One day of slack (like logging a wear) lets users ahead of the server's
// timezone log their today as worn.
func (h *CalendarHandler) wornCutoff() time.Time {
	return h.today().AddDate(0, 0, 1)
}

// today is the server's current date at UTC midnight, matching how dates are stored.
func (h *CalendarHandler) today() time.Time {
	y, m, d := time.Now().UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
