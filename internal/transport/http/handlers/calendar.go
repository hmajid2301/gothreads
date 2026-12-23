package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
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
	SetDayOccasions(ctx context.Context, day time.Time, occasionIDs []uuid.UUID) (service.OutfitDay, error)
	SetDayItems(ctx context.Context, day time.Time, itemIDs []uuid.UUID) (service.OutfitDay, error)
	GetEntries(ctx context.Context, day time.Time) ([]service.OutfitDay, error)
	GetEntry(ctx context.Context, ref service.EntryRef) (*service.OutfitDay, error)
	SetEntry(ctx context.Context, in service.CalendarSetEntryInput) (service.OutfitDay, error)
	ConfirmEntry(ctx context.Context, in service.ConfirmEntryInput) (service.OutfitDay, error)
	ClearEntry(ctx context.Context, ref service.EntryRef) error
	SetEntryItems(ctx context.Context, in service.SetCalendarEntryItemsInput) (service.OutfitDay, error)
	SetEntryOccasions(ctx context.Context, in service.SetCalendarEntryOccasionsInput) (service.OutfitDay, error)
	SetEntryPhoto(ctx context.Context, in service.UploadCalendarEntryPhotoInput) error
	ClearEntryPhoto(ctx context.Context, ref service.EntryRef) error
}

type CalendarOutfits interface {
	ListOutfits(ctx context.Context) ([]service.Outfit, error)
	SuggestForDay(ctx context.Context, day time.Time, precipChance int, limit int) ([]service.OutfitSuggestion, error)
	ListNotWornLately(ctx context.Context, cutoff time.Time, season string, limit int) ([]service.Outfit, error)
	GetOutfit(ctx context.Context, outfitID uuid.UUID) (service.Outfit, error)
	CreateOutfit(ctx context.Context, userID uuid.UUID, input service.CreateOutfitInput) (service.Outfit, error)
	ListItemsForBuilder(ctx context.Context) ([]service.Item, error)
}

type CalendarOccasions interface {
	Active(ctx context.Context) ([]service.Occasion, error)
	Ensure(ctx context.Context, name string) (service.Occasion, error)
}

const calendarDayChanged = "calendar-day-changed"

const forecastWindowDays = 7

const maxForecastRangeDays = 42

const fillDaysAhead = 6

type CalendarForecaster interface {
	Forecast(ctx context.Context) (map[string]service.Weather, error)
	Today(ctx context.Context) (service.WeatherReport, error)
}

type setOutfitDayRequest struct {
	OutfitID string  `json:"outfit_id" validate:"required,uuid"`
	Label    *string `json:"label" validate:"omitempty,max=40"`
	Today    string  `json:"today"`
}

type localTodayRequest struct {
	Today string `json:"today"`
}

type setDayOccasionsRequest struct {
	OccasionIDs []string `json:"occasion_ids" validate:"dive,uuid"`
}

type setDayItemsRequest struct {
	ItemIDs []string `json:"item_ids" validate:"required,min=1,dive,uuid"`
}

type CalendarHandler struct {
	logger    *slog.Logger
	calendar  CalendarService
	outfits   CalendarOutfits
	weather   CalendarForecaster
	occasions CalendarOccasions
	trips     CalendarTrips
	validate  *validator.Validate
}

type NewCalendarHandlerInput struct {
	Logger    *slog.Logger
	Calendar  CalendarService
	Outfits   CalendarOutfits
	Weather   CalendarForecaster
	Occasions CalendarOccasions
	Trips     CalendarTrips
	Validate  *validator.Validate
}

func NewCalendarHandler(input NewCalendarHandlerInput) *CalendarHandler {
	return &CalendarHandler{
		logger:    input.Logger,
		calendar:  input.Calendar,
		outfits:   input.Outfits,
		weather:   input.Weather,
		occasions: input.Occasions,
		trips:     input.Trips,
		validate:  input.Validate,
	}
}

func (h *CalendarHandler) ShowCalendar(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	today := h.today()

	view := pages.CalendarView{Today: today, Week: r.URL.Query().Get("view") == "week", PanelURL: "/calendar/panel"}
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
	view.Trips = h.tripSpans(ctx, view.Grid[0], view.Grid[len(view.Grid)-1])

	templ.Handler(pages.Calendar(view)).ServeHTTP(w, r)
}

func (h *CalendarHandler) EditDay(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	day, ok := h.parseDay(w, r)
	if !ok {
		return
	}

	entries, err := h.calendar.GetEntries(ctx, day)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get calendar day", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load day")
		return
	}
	query := r.URL.Query()
	in := pages.DayEditorInput{Day: day, WornCutoff: h.cutoff(query.Get("today")), Week: isWeekView(r), Entries: entries, Adding: query.Get("add") == "1"}
	in.Modern = len(entries) > 1 || (query.Get("entries") == "1" && len(entries) > 0)
	in.Current = currentCalendarEntry(entries, uuid.FromStringOrNil(query.Get("entry")))
	if in.Adding {
		in.Current = nil
	}
	if in, ok := h.completeDayEditor(w, r, in); ok {
		templ.Handler(pages.DayEditor(in)).ServeHTTP(w, r)
	}
}

func (h *CalendarHandler) completeDayEditor(w http.ResponseWriter, r *http.Request, in pages.DayEditorInput) (pages.DayEditorInput, bool) {
	ctx := r.Context()
	day, current := in.Day, in.Current
	outfits, err := h.outfits.ListOutfits(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list outfits", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load outfits")
		return in, false
	}
	outfits = slices.DeleteFunc(outfits, func(o service.Outfit) bool { return o.Archived })

	var items []service.Item
	if current != nil {
		if items, err = h.outfits.ListItemsForBuilder(ctx); err != nil {
			h.logger.ErrorContext(ctx, "failed to list items for swaps", slog.Any("error", err))
		}
	}

	forecast := h.dayForecast(ctx, day)
	precip := 0
	if forecast != nil {
		precip = forecast.PrecipChance
	}
	suggestions, err := h.outfits.SuggestForDay(ctx, day, precip, 3)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to suggest outfits for day", slog.Any("error", err))
	}

	var occasions []service.Occasion
	if current != nil {
		occasions = h.pickerOccasions(ctx, current.Occasions)
	}

	in.Trip, in.Occasions, in.Items = h.tripOn(ctx, day), occasions, items
	in.Outfits, in.Forecast, in.Suggestions = outfits, forecast, suggestions
	return in, true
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

func (h *CalendarHandler) ShowPanel(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	today := h.today()

	days, err := h.calendar.ListRange(ctx, today, today.AddDate(0, 0, fillDaysAhead))
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list calendar days for panel", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	forecast, err := h.weather.Forecast(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get calendar forecast for panel", slog.Any("error", err))
		forecast = nil
	}

	notWorn, err := h.outfits.ListNotWornLately(ctx, today.AddDate(0, 0, -service.NotWornDays), h.currentSeason(ctx), fillDaysAhead)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list outfits not worn lately for panel", slog.Any("error", err))
		notWorn = nil
	}

	templ.Handler(pages.CalendarPanel(pages.CalendarPanelInput{
		Today:    today,
		Days:     days,
		Forecast: forecast,
		Fill:     h.emptyDaysAhead(today, days) > 0 && len(notWorn) > 0,
	})).ServeHTTP(w, r)
}

func (h *CalendarHandler) FillEmptyDays(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	today := h.today()

	days, err := h.calendar.ListRange(ctx, today.AddDate(0, 0, 1), today.AddDate(0, 0, fillDaysAhead))
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list calendar days to fill", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to fill empty days")
		return
	}
	empty := h.emptyDaysAhead(today, days)
	if empty == 0 {
		response.WarningWithToast(w, r, "No empty days to fill")
		return
	}

	notWorn, err := h.outfits.ListNotWornLately(ctx, today.AddDate(0, 0, -service.NotWornDays), h.currentSeason(ctx), empty)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list outfits to fill days", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to fill empty days")
		return
	}
	if len(notWorn) == 0 {
		response.WarningWithToast(w, r, "No outfits to fill with")
		return
	}

	filled := 0
	for i := 1; i <= fillDaysAhead && filled < len(notWorn); i++ {
		d := today.AddDate(0, 0, i)
		if h.isPlanned(days, d) {
			continue
		}
		if _, err := h.calendar.SetOutfitDay(ctx, d, today, notWorn[filled].ID); err != nil {
			h.logger.ErrorContext(ctx, "failed to fill calendar day", slog.Any("error", err))
			continue
		}
		filled++
	}

	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(components.Toast(fmt.Sprintf("Planned %d empty days", filled), components.ToastSuccess)).ServeHTTP(w, r)
}

func (h *CalendarHandler) emptyDaysAhead(today time.Time, days []service.OutfitDay) int {
	taken := map[string]bool{}
	for _, d := range days {
		taken[d.Day.Format(time.DateOnly)] = true
	}
	empty := 0
	for i := 1; i <= fillDaysAhead; i++ {
		if !taken[today.AddDate(0, 0, i).Format(time.DateOnly)] {
			empty++
		}
	}
	return empty
}

func (h *CalendarHandler) isPlanned(days []service.OutfitDay, day time.Time) bool {
	for _, d := range days {
		if d.Day.Format(time.DateOnly) == day.Format(time.DateOnly) {
			return true
		}
	}
	return false
}

func (h *CalendarHandler) currentSeason(ctx context.Context) string {
	report, err := h.weather.Today(ctx)
	if err != nil || report.Location == nil {
		return ""
	}
	return service.CurrentSeason(h.today(), report.Location.Latitude)
}

func (h *CalendarHandler) SetDay(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ref, ok := h.parseEntry(w, r)
	if !ok {
		return
	}

	var req setOutfitDayRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		var invalid validator.ValidationErrors
		if errors.As(err, &invalid) && slices.ContainsFunc(invalid, func(e validator.FieldError) bool { return e.Field() == "label" }) {
			w.Header().Set("HX-Retarget", "#day-entry-errors")
			w.Header().Set("HX-Reswap", "innerHTML")
			templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick an outfit")
		return
	}

	cutoff := h.cutoff(req.Today)
	var od service.OutfitDay
	var err error
	entryWrite := ref.ID != uuid.Nil || r.Method == http.MethodPost
	if entryWrite {
		if req.Label != nil {
			label := strings.TrimSpace(*req.Label)
			req.Label = &label
		}
		od, err = h.calendar.SetEntry(ctx, service.CalendarSetEntryInput{Ref: ref, Today: cutoff, OutfitID: uuid.FromStringOrNil(req.OutfitID), Label: req.Label, Append: r.Method == http.MethodPost})
	} else {
		od, err = h.calendar.SetOutfitDay(ctx, ref.Day, cutoff, uuid.FromStringOrNil(req.OutfitID))
	}
	if err != nil {
		switch {
		case errors.Is(err, service.ErrOutfitNotFound), errors.Is(err, service.ErrOutfitDayNotFound):
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
		default:
			h.logger.ErrorContext(ctx, "failed to set calendar day", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save day")
		}
		return
	}

	if entryWrite {
		h.renderEntryChange(w, r, entryChange{day: ref.Day, cutoff: cutoff, toast: setDayToast(od), entry: od.ID})
		return
	}
	day := ref.Day
	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(templ.Join(
		pages.DayCell(pages.DayCellInput{Day: day, Today: h.today(), OutfitDay: &od, InMonth: true, OOB: true, Week: isWeekView(r), Trip: h.tripOn(ctx, day)}),
		components.Toast(setDayToast(od), components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *CalendarHandler) ConfirmDay(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ref, ok := h.parseEntry(w, r)
	if !ok {
		return
	}

	var local localTodayRequest
	if err := json.NewDecoder(r.Body).Decode(&local); err != nil && !errors.Is(err, io.EOF) {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	cutoff := h.cutoff(local.Today)
	day := ref.Day
	var od service.OutfitDay
	var err error
	if ref.ID == uuid.Nil {
		od, err = h.calendar.ConfirmOutfitDay(ctx, day, cutoff)
	} else {
		od, err = h.calendar.ConfirmEntry(ctx, service.ConfirmEntryInput{Ref: ref, Today: cutoff})
	}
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

	if ref.ID != uuid.Nil {
		h.renderEntryChange(w, r, entryChange{day: ref.Day, cutoff: cutoff, toast: setDayToast(od), entry: ref.ID})
		return
	}
	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(templ.Join(
		pages.DayCell(pages.DayCellInput{Day: day, Today: h.today(), OutfitDay: &od, InMonth: true, OOB: true, Week: isWeekView(r), Trip: h.tripOn(ctx, day)}),
		components.Toast(setDayToast(od), components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *CalendarHandler) SetDayItems(w http.ResponseWriter, r *http.Request) {
	ref, ok := h.parseEntry(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	req := setDayItemsRequest{ItemIDs: nonEmpty(r.PostForm["item_ids"])}
	if err := h.validate.Struct(req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Keep at least one item")
		return
	}
	ids := make([]uuid.UUID, len(req.ItemIDs))
	for i, id := range req.ItemIDs {
		ids[i] = uuid.FromStringOrNil(id)
	}
	h.saveDayItems(w, r, service.SetCalendarEntryItemsInput{Ref: ref, ItemIDs: ids})
}

func (h *CalendarHandler) ResetDayItems(w http.ResponseWriter, r *http.Request) {
	ref, ok := h.parseEntry(w, r)
	if !ok {
		return
	}
	h.saveDayItems(w, r, service.SetCalendarEntryItemsInput{Ref: ref})
}

func (h *CalendarHandler) saveDayItems(w http.ResponseWriter, r *http.Request, in service.SetCalendarEntryItemsInput) {
	ctx := r.Context()
	day := in.Ref.Day
	var od service.OutfitDay
	var err error
	if in.Ref.ID == uuid.Nil {
		od, err = h.calendar.SetDayItems(ctx, day, in.ItemIDs)
	} else {
		od, err = h.calendar.SetEntryItems(ctx, in)
	}
	if err != nil {
		switch {
		case errors.Is(err, service.ErrOutfitDayNotFound):
			response.ErrorWithToast(w, r, http.StatusNotFound, "No outfit on this day")
		default:
			h.logger.ErrorContext(ctx, "failed to save day swaps", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save swaps")
		}
		return
	}

	if in.Ref.ID != uuid.Nil {
		h.renderEntryChange(w, r, entryChange{day: in.Ref.Day, toast: "Outfit items updated", entry: in.Ref.ID})
		return
	}
	if full, err := h.calendar.GetDay(ctx, day); err != nil {
		h.logger.ErrorContext(ctx, "failed to reload calendar day", slog.Any("error", err))
	} else if full != nil {
		od = *full
	}

	toast := fmt.Sprintf("Back to %s", od.OutfitName)
	if od.Swapped {
		toast = "Swapped for this day"
	}
	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(templ.Join(
		pages.DayCell(pages.DayCellInput{Day: day, Today: h.today(), OutfitDay: &od, InMonth: true, OOB: true, Week: isWeekView(r), Trip: h.tripOn(ctx, day)}),
		components.Toast(toast, components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *CalendarHandler) SetDayOccasions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ref, ok := h.parseEntry(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	req := setDayOccasionsRequest{OccasionIDs: nonEmpty(r.PostForm["occasion_ids"])}
	if err := h.validate.Struct(req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid occasion")
		return
	}
	ids := make([]uuid.UUID, 0, len(req.OccasionIDs)+1)
	for _, id := range req.OccasionIDs {
		ids = append(ids, uuid.FromStringOrNil(id))
	}

	var added string
	if name := r.PostForm.Get("new"); strings.TrimSpace(name) != "" {
		occasion, err := h.occasions.Ensure(ctx, name)
		if err != nil {
			if errors.Is(err, service.ErrInvalidOccasionName) {
				response.ErrorWithToast(w, r, http.StatusBadRequest, "Occasion names are 1 to 32 characters")
				return
			}
			h.logger.ErrorContext(ctx, "failed to add occasion", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to add occasion")
			return
		}
		ids = append(ids, occasion.ID)
		added = occasion.Name
	}

	day := ref.Day
	var od service.OutfitDay
	var err error
	if ref.ID == uuid.Nil {
		od, err = h.calendar.SetDayOccasions(ctx, day, ids)
	} else {
		od, err = h.calendar.SetEntryOccasions(ctx, service.SetCalendarEntryOccasionsInput{Ref: ref, OccasionIDs: ids})
	}
	if err != nil {
		switch {
		case errors.Is(err, service.ErrOutfitDayNotFound):
			response.ErrorWithToast(w, r, http.StatusNotFound, "No outfit on this day")
		default:
			h.logger.ErrorContext(ctx, "failed to save day occasions", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save occasions")
		}
		return
	}

	if ref.ID != uuid.Nil {
		toast := "Occasions updated"
		if added != "" {
			toast = fmt.Sprintf("Added %s", added)
		}
		h.renderEntryChange(w, r, entryChange{day: ref.Day, cutoff: h.cutoff(r.PostForm.Get("today")), toast: toast, entry: ref.ID})
		return
	}
	parts := []templ.Component{
		pages.DayOccasionPicker(pages.DayOccasionPickerInput{Day: day, Week: isWeekView(r), Occasions: h.pickerOccasions(ctx, od.Occasions), Selected: od.Occasions}),
		pages.DayCell(pages.DayCellInput{Day: day, Today: h.today(), OutfitDay: &od, InMonth: true, OOB: true, Week: isWeekView(r), Trip: h.tripOn(ctx, day)}),
	}
	if added != "" {
		parts = append(parts, components.Toast(fmt.Sprintf("Added %s", added), components.ToastSuccess))
	}
	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(templ.Join(parts...)).ServeHTTP(w, r)
}

func (h *CalendarHandler) pickerOccasions(ctx context.Context, selected []service.Occasion) []service.Occasion {
	active, err := h.occasions.Active(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list occasions", slog.Any("error", err))
	}
	for _, o := range selected {
		if o.Archived {
			active = append(active, o)
		}
	}
	return active
}

func (h *CalendarHandler) SaveDayAsOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)
	ref, ok := h.parseEntry(w, r)
	if !ok {
		return
	}

	current, err := h.entryForRef(ctx, ref)
	if errors.Is(err, service.ErrOutfitDayNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "No outfit on this day")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get calendar day", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save outfit")
		return
	}
	if current == nil {
		response.ErrorWithToast(w, r, http.StatusNotFound, "No outfit on this day")
		return
	}
	if !current.Swapped {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "No swaps to save")
		return
	}

	source, err := h.outfits.GetOutfit(ctx, current.OutfitID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get day outfit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save outfit")
		return
	}
	ids := make([]uuid.UUID, len(current.Items))
	for i, item := range current.Items {
		ids[i] = item.ID
	}
	outfit, err := h.outfits.CreateOutfit(ctx, user.UserID, service.CreateOutfitInput{
		Name:    fmt.Sprintf("%s (swap)", source.Name),
		Tags:    source.Tags,
		ItemIDs: ids,
	})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to save day as outfit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save outfit")
		return
	}
	if ref.ID == uuid.Nil {
		_, err = h.calendar.SetOutfitDay(ctx, ref.Day, h.today(), outfit.ID)
	} else {
		_, err = h.calendar.SetEntry(ctx, service.CalendarSetEntryInput{Ref: ref, Today: h.today(), OutfitID: outfit.ID})
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to point day at saved outfit", slog.Any("error", err))
	}

	w.Header().Set("HX-Redirect", fmt.Sprintf("/outfits/%s", outfit.ID))
	w.WriteHeader(http.StatusOK)
}

func (h *CalendarHandler) ClearDay(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ref, ok := h.parseEntry(w, r)
	if !ok {
		return
	}

	day := ref.Day
	var err error
	if ref.ID == uuid.Nil {
		err = h.calendar.ClearOutfitDay(ctx, day)
	} else {
		err = h.calendar.ClearEntry(ctx, ref)
	}
	if errors.Is(err, service.ErrOutfitDayNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "No outfit on this day")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to clear calendar day", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to clear day")
		return
	}

	if ref.ID != uuid.Nil {
		h.renderEntryChange(w, r, entryChange{day: ref.Day, cutoff: h.cutoff(r.FormValue("today")), toast: "Outfit removed"})
		return
	}
	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(templ.Join(
		pages.DayCell(pages.DayCellInput{Day: day, Today: h.today(), InMonth: true, OOB: true, Week: isWeekView(r), Trip: h.tripOn(ctx, day)}),
		components.Toast("Day cleared", components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *CalendarHandler) SetDayPhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)
	ref, ok := h.parseEntry(w, r)
	if !ok {
		return
	}

	imageData, ok := readImageUpload(h.logger, w, r)
	if !ok {
		return
	}

	var err error
	if ref.ID == uuid.Nil {
		err = h.calendar.SetOutfitDayPhoto(ctx, user.UserID, ref.Day, imageData)
	} else {
		err = h.calendar.SetEntryPhoto(ctx, service.UploadCalendarEntryPhotoInput{Ref: ref, UserID: user.UserID, ImageData: imageData})
	}
	if err != nil {
		switch {
		case errors.Is(err, service.ErrOutfitDayNotFound):
			response.ErrorWithToast(w, r, http.StatusNotFound, "No outfit planned for this day")
		default:
			h.logger.ErrorContext(ctx, "failed to set day photo", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to upload photo")
		}
		return
	}

	if ref.ID != uuid.Nil {
		h.renderEntryChange(w, r, entryChange{day: ref.Day, toast: "Photo added", entry: ref.ID})
		return
	}
	h.renderDayPhoto(ctx, w, r, ref.Day, "Photo added")
}

func (h *CalendarHandler) ClearDayPhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ref, ok := h.parseEntry(w, r)
	if !ok {
		return
	}

	var err error
	if ref.ID == uuid.Nil {
		err = h.calendar.ClearOutfitDayPhoto(ctx, ref.Day)
	} else {
		err = h.calendar.ClearEntryPhoto(ctx, ref)
	}
	if errors.Is(err, service.ErrOutfitDayNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "No outfit on this day")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to clear day photo", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to clear photo")
		return
	}

	if ref.ID != uuid.Nil {
		h.renderEntryChange(w, r, entryChange{day: ref.Day, toast: "Photo removed", entry: ref.ID})
		return
	}
	h.renderDayPhoto(ctx, w, r, ref.Day, "Photo removed")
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
		pages.DayCell(pages.DayCellInput{Day: day, Today: h.today(), OutfitDay: od, InMonth: true, OOB: true, Week: isWeekView(r), Trip: h.tripOn(ctx, day)}),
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

func (h *CalendarHandler) today() time.Time {
	return todayUTC()
}

func todayUTC() time.Time {
	y, m, d := time.Now().UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (h *CalendarHandler) tripSpans(ctx context.Context, from, to time.Time) []service.TripSpan {
	if h.trips == nil {
		return nil
	}
	spans, err := h.trips.Spans(ctx, auth.GetFromContext(ctx).UserID, from, to)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to list trips for calendar", slog.Any("error", err))
		return nil
	}
	return spans
}

func (h *CalendarHandler) tripOn(ctx context.Context, day time.Time) *pages.CalendarTrip {
	return pages.CalendarTripOn(h.tripSpans(ctx, day, day), day)
}
