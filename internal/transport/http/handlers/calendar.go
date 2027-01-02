package handlers

import (
	"context"
	"maps"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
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
	ReplaceOutfitDay(ctx context.Context, day, today time.Time, outfitID uuid.UUID) (service.OutfitDay, error)
	ConfirmOutfitDay(ctx context.Context, day, today time.Time) (service.OutfitDay, error)
	ClearOutfitDay(ctx context.Context, day time.Time) error
	GetEntries(ctx context.Context, day time.Time) ([]service.OutfitDay, error)
	SetEntry(ctx context.Context, in service.CalendarSetEntryInput) (service.OutfitDay, error)
	ConfirmEntry(ctx context.Context, in service.ConfirmEntryInput) (service.OutfitDay, error)
	ClearEntry(ctx context.Context, ref service.EntryRef) error
	UnlogEntry(ctx context.Context, ref service.EntryRef) (service.UnlogOutcome, error)
	SetEntryOccasions(ctx context.Context, in service.SetCalendarEntryOccasionsInput) (service.OutfitDay, error)
	GetEntry(ctx context.Context, ref service.EntryRef) (*service.OutfitDay, error)
	SetEntryPieces(ctx context.Context, in service.SetEntryPiecesInput) (service.OutfitDay, error)
	PastPlans(ctx context.Context, today time.Time) ([]service.OutfitDay, error)
	MakeMain(ctx context.Context, ref service.EntryRef) error
	AddPieces(ctx context.Context, in service.AddPiecesInput) (service.OutfitDay, error)
}

type CalendarOutfits interface {
	BrowseOutfits(ctx context.Context, filter service.OutfitFilter) (service.OutfitBrowse, error)
	SuggestForDay(ctx context.Context, day time.Time, precipChance int, limit int) ([]service.OutfitSuggestion, error)
	NextSavedForDay(ctx context.Context, in service.NextSavedForDayInput) (service.Outfit, error)
	WeekTries(ctx context.Context, in service.WeekTriesInput) (map[string]service.OutfitSuggestion, error)
	ListNotWornLately(ctx context.Context, in service.NotWornLatelyInput) ([]service.Outfit, error)
	SaveOutfit(ctx context.Context, in service.SaveOutfitInput) (service.Outfit, error)
}

type CalendarRepairs interface {
	ListRepairs(ctx context.Context, filter service.RepairFilter) ([]service.Repair, error)
}

type CalendarOccasions interface {
	Active(ctx context.Context) ([]service.Occasion, error)
	Ensure(ctx context.Context, name string) (service.Occasion, error)
}

const (
	calendarDayChanged       = "calendar-day-changed"
	calendarDaysFilled       = "calendar-days-filled"
	calendarPlanAheadChanged = "calendar-plan-ahead-changed"
)

const forecastWindowDays = 7

const maxForecastRangeDays = 42

type CalendarForecaster interface {
	Forecast(ctx context.Context) (map[string]service.Weather, error)
	Today(ctx context.Context) (service.WeatherReport, error)
	ForecastAt(ctx context.Context, lat, lon float64) (map[string]service.Weather, error)
}

type setOutfitDayRequest struct {
	OutfitID string `json:"outfit_id" validate:"required,uuid"`
	Today    string `json:"today"`
	Source   string `json:"source" validate:"omitempty,oneof=alternative"`
	Replace  bool   `json:"replace"`
}

type localTodayRequest struct {
	Today string `json:"today"`
}

type setDayOccasionsRequest struct {
	OccasionIDs []string `json:"occasion_ids" validate:"dive,uuid"`
}

type CalendarHandler struct {
	logger      *slog.Logger
	calendar    CalendarService
	outfits     CalendarOutfits
	weather     CalendarForecaster
	occasions   CalendarOccasions
	trips       CalendarTrips
	items       CalendarItems
	lastWorn    LastWornLister
	repairs     CalendarRepairs
	collections CollectionLister
	taste       TasteRecorder
	validate    *validator.Validate
}

type NewCalendarHandlerInput struct {
	Logger      *slog.Logger
	Calendar    CalendarService
	Outfits     CalendarOutfits
	Weather     CalendarForecaster
	Occasions   CalendarOccasions
	Trips       CalendarTrips
	Items       CalendarItems
	LastWorn    LastWornLister
	Repairs     CalendarRepairs
	Collections CollectionLister
	Taste       TasteRecorder
	Validate    *validator.Validate
}

func NewCalendarHandler(input NewCalendarHandlerInput) *CalendarHandler {
	return &CalendarHandler{
		logger:      input.Logger,
		calendar:    input.Calendar,
		outfits:     input.Outfits,
		weather:     input.Weather,
		occasions:   input.Occasions,
		trips:       input.Trips,
		items:       input.Items,
		lastWorn:    input.LastWorn,
		repairs:     input.Repairs,
		collections: input.Collections,
		taste:       input.Taste,
		validate:    input.Validate,
	}
}

func (h *CalendarHandler) ShowCalendar(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if to, ok := weekURL(r.URL.Query(), clock.Today(ctx)); ok {
		http.Redirect(w, r, to, http.StatusMovedPermanently)
		return
	}
	view, ok := h.calendarView(w, r)
	if !ok {
		return
	}
	view.Trips = h.tripSpans(ctx, view.Grid[0], view.Grid[len(view.Grid)-1])
	railOnly := r.Header.Get("HX-Target") == "calendar-grid"
	forecast := h.viewForecast(ctx, viewForecastInput{View: view, Tries: len(view.FillDates()) > 0})
	view.Tries = h.weekTries(ctx, weekTriesInput{View: view, Forecast: forecast})
	if railOnly {
		templ.Handler(pages.CalendarRailPreviews(view)).ServeHTTP(w, r)
		return
	}
	view.Month = h.calendarMonth(ctx, pages.CalendarMonthInput{Month: firstOfMonth(view.Selected), Week: view.Grid[0], Today: view.Today, Selected: view.Selected})
	view.ComingUp = h.comingUp(ctx, view)
	templ.Handler(pages.Calendar(view)).ServeHTTP(w, r)
}

func (h *CalendarHandler) ShowMonth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	today := clock.Today(ctx)
	month, ok := h.parseMonth(w, r, firstOfMonth(today))
	if !ok {
		return
	}
	week, err := parseOptionalDate(r.URL.Query().Get("week"), today)
	if err != nil {
		http.Error(w, "Invalid date", http.StatusBadRequest)
		return
	}
	in := pages.CalendarMonthInput{Month: month, Week: pages.WeekGrid(week)[0], Today: today}
	if day, err := time.Parse(time.DateOnly, r.URL.Query().Get("day")); err == nil {
		in.Selected = day
	}
	in = h.calendarMonth(ctx, in)
	templ.Handler(pages.CalendarMonth(in)).ServeHTTP(w, r)
}

func (h *CalendarHandler) calendarMonth(ctx context.Context, in pages.CalendarMonthInput) pages.CalendarMonthInput {
	grid := pages.MonthGrid(in.Month)
	days, err := h.calendar.ListRange(ctx, grid[0], grid[len(grid)-1])
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list calendar days for the small month", slog.Any("error", err))
	}
	in.Days = days
	return in
}

// weekURL maps links from before the calendar was week-only onto the week they point into.
func weekURL(q url.Values, today time.Time) (string, bool) {
	if !q.Has("view") && !q.Has("month") {
		return "", false
	}
	week := url.Values{}
	for _, key := range []string{"date", "day"} {
		if v := q.Get(key); v != "" {
			week.Set(key, v)
		}
	}
	if month, err := time.Parse("2006-01", q.Get("month")); err == nil && len(week) == 0 && !month.Equal(firstOfMonth(today)) {
		week.Set("date", month.Format(time.DateOnly))
	}
	if len(week) == 0 {
		return "/calendar", true
	}
	return fmt.Sprintf("/calendar?%s", week.Encode()), true
}

type viewForecastInput struct {
	View  pages.CalendarView
	Tries bool
}

type weekTriesInput struct {
	View     pages.CalendarView
	Forecast map[string]service.Weather
}

func (h *CalendarHandler) viewForecast(ctx context.Context, in viewForecastInput) map[string]service.Weather {
	if !in.Tries {
		return nil
	}
	forecast, err := h.weather.Forecast(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get the forecast for the calendar", slog.Any("error", err))
		return nil
	}
	return forecast
}

func (h *CalendarHandler) weekTries(ctx context.Context, in weekTriesInput) map[string]service.OutfitSuggestion {
	view := in.View
	if len(view.FillDates()) == 0 {
		return nil
	}
	before := view.Grid[0].AddDate(0, 0, -1)
	earlier, err := h.calendar.ListRange(ctx, before, before)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list the day before the week for tries", slog.Any("error", err))
	}
	tries, err := h.outfits.WeekTries(ctx, service.WeekTriesInput{
		Days: view.Grid, Today: view.Today, Entries: append(earlier, view.Days...), Forecast: in.Forecast,
	})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to suggest outfits for the week", slog.Any("error", err))
	}
	return tries
}

func (h *CalendarHandler) ShowSummary(w http.ResponseWriter, r *http.Request) {
	view, ok := h.calendarView(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if overlapsUpcoming(view) && len(view.FillDates()) > 0 {
		forecast := h.viewForecast(ctx, viewForecastInput{View: view, Tries: true})
		view.Tries = h.weekTries(ctx, weekTriesInput{View: view, Forecast: forecast})
	}
	view.ComingUp = h.comingUp(ctx, view)
	templ.Handler(pages.CalendarSummary(view)).ServeHTTP(w, r)
}

func (h *CalendarHandler) comingUp(ctx context.Context, view pages.CalendarView) pages.CalendarComingUpInput {
	in := pages.CalendarComingUpInput{Today: view.Today}
	horizon := view.Today.AddDate(0, 0, service.ForecastDays-1)
	in.Trips = h.tripSpans(ctx, view.Today, horizon)
	days, err := h.calendar.ListRange(ctx, view.Today, horizon)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list upcoming calendar days", slog.Any("error", err))
		in.Unavailable = true
		return in
	}
	in.Days = days
	in.Forecast = h.upcomingForecast(ctx, in.Trips, view.Today)
	return in
}

// Trip days show the destination's weather rather than home's.
func (h *CalendarHandler) upcomingForecast(ctx context.Context, trips []service.TripSpan, today time.Time) map[string]service.Weather {
	forecast, err := h.weather.Forecast(ctx)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to get the forecast for coming up", slog.Any("error", err))
	}
	out := maps.Clone(forecast)
	if out == nil {
		out = map[string]service.Weather{}
	}
	horizon := today.AddDate(0, 0, service.ForecastDays-1)
	i := slices.IndexFunc(trips, func(s service.TripSpan) bool {
		return !s.Return.Before(today) && !s.Depart.After(horizon)
	})
	if i < 0 {
		return out
	}
	trip, err := h.trips.Get(ctx, auth.GetFromContext(ctx).UserID, trips[i].ID)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to load the trip for coming up", slog.Any("error", err))
		return out
	}
	for day, w := range destinationForecast(ctx, destinationForecastInput{Weather: h.weather, Logger: h.logger, Trip: trip, Today: today}) {
		out[day] = w
	}
	return out
}

func overlapsUpcoming(view pages.CalendarView) bool {
	horizon := view.Today.AddDate(0, 0, service.ForecastDays-1)
	return !view.Grid[len(view.Grid)-1].Before(view.Today) && !view.Grid[0].After(horizon)
}

func (h *CalendarHandler) calendarView(w http.ResponseWriter, r *http.Request) (pages.CalendarView, bool) {
	ctx := r.Context()
	today := clock.Today(ctx)

	view := pages.CalendarView{Today: today}
	picked, err := parseOptionalDate(r.URL.Query().Get("day"), time.Time{})
	if err != nil {
		http.Error(w, "Invalid date", http.StatusBadRequest)
		return view, false
	}
	fallback := today
	if !picked.IsZero() {
		fallback = picked
	}
	anchor, err := parseOptionalDate(r.URL.Query().Get("date"), fallback)
	if err != nil {
		http.Error(w, "Invalid date", http.StatusBadRequest)
		return view, false
	}
	view.Anchor = anchor
	view.Grid = pages.WeekGrid(anchor)
	view.Selected = selectedDay(view.Grid, picked, today)

	days, err := h.calendar.ListRange(ctx, view.Grid[0], view.Grid[len(view.Grid)-1])
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list calendar days", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return view, false
	}
	view.Days = days
	return view, true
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
	in := pages.DayPaneInput{Day: day, Cutoff: h.cutoff(r.Context(), r.URL.Query().Get("today")), Week: isWeekView(r), Panel: isPanel(r), Entries: entries}
	if in, ok := h.completeDayPane(w, r, in); ok {
		templ.Handler(pages.DayPane(in)).ServeHTTP(w, r)
	}
}

func (h *CalendarHandler) completeDayPane(w http.ResponseWriter, r *http.Request, in pages.DayPaneInput) (pages.DayPaneInput, bool) {
	ctx := r.Context()
	in, err := h.dayPicker(ctx, r.URL.Query(), in)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to browse outfits for the day pane", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load outfits")
		return in, false
	}

	forecast := h.dayForecast(ctx, in.Day)
	precip := 0
	if forecast != nil {
		precip = forecast.PrecipChance
	}
	suggestions, err := h.outfits.SuggestForDay(ctx, in.Day, precip, 3)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to suggest outfits for day", slog.Any("error", err))
	}

	var selected []service.Occasion
	for _, e := range in.Entries {
		selected = append(selected, e.Occasions...)
	}
	in.Trip, in.Occasions = h.tripOn(ctx, in.Day), h.pickerOccasions(ctx, selected)
	in.Forecast, in.Suggestions = forecast, suggestions
	in.Conflicts = h.dayConflicts(ctx, in, precip)
	in.LastNight = h.lastNight(ctx, in.Day)
	return in, true
}

func (h *CalendarHandler) lastNight(ctx context.Context, day time.Time) *service.OutfitDay {
	before := day.AddDate(0, 0, -1)
	entries, err := h.calendar.ListRange(ctx, before, before)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to list last night's outfit", slog.Any("error", err))
		return nil
	}
	for i := range entries {
		if !entries[i].Main && entries[i].Indoors() {
			return &entries[i]
		}
	}
	return nil
}

func (h *CalendarHandler) earlierDays(ctx context.Context, day time.Time) []service.OutfitDay {
	earlier, err := h.calendar.ListRange(ctx, day.AddDate(0, 0, -service.DayWarningLookbackDays), day.AddDate(0, 0, -1))
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list earlier days for day warnings", slog.Any("error", err))
	}
	return earlier
}

func (h *CalendarHandler) dayConflicts(ctx context.Context, in pages.DayPaneInput, precip int) []pages.DayConflict {
	if in.Day.Before(in.Cutoff) || !anyPlanned(in.Entries) {
		return nil
	}
	conflicts := pages.DayConflicts(service.DayWarningsInput{
		Entries: in.Entries, Day: in.Day, Today: in.Cutoff, Forecast: in.Forecast, Earlier: h.earlierDays(ctx, in.Day),
	})
	if len(conflicts) == 0 {
		return nil
	}
	items, err := h.items.ListItems(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items for day conflicts", slog.Any("error", err))
	}
	lastWorn, err := h.lastWorn.ListLastWornDates(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list last worn dates for day conflicts", slog.Any("error", err))
	}
	shops := h.repairShops(ctx)
	for i, c := range conflicts {
		conflicts[i].Shop = shops[c.Item.ID]
		piece := c.Item
		if c.Kind == service.WarnCold {
			piece = service.Item{Category: "Outerwear"}
		} else if full, ok := findItem(items, piece.ID); ok {
			piece = full
		}
		swaps := service.SwapCandidates(service.SwapCandidatesInput{
			Piece: piece, Items: items, Outfit: c.Entry.Items, LastWorn: lastWorn, PrecipChance: precip, OutdoorFirst: c.Kind == service.WarnCold,
		})
		if len(swaps) > 0 {
			conflicts[i].Swap = &swaps[0].Item
		}
	}
	return conflicts
}

func anyPlanned(entries []service.OutfitDay) bool {
	return slices.ContainsFunc(entries, func(e service.OutfitDay) bool { return e.Status == service.OutfitDayPlanned })
}

func (h *CalendarHandler) ShowWarnings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	from, to, ok := h.parseForecastRange(w, r)
	if !ok {
		return
	}
	days, err := h.calendar.ListRange(ctx, from.AddDate(0, 0, -service.DayWarningLookbackDays), to)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list calendar days for warnings", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	forecast, err := h.weather.Forecast(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get calendar forecast for warnings", slog.Any("error", err))
	}

	templ.Handler(pages.CalendarWarnings(pages.CalendarWarningsInput{
		From: from, To: to, Today: clock.Today(ctx), Days: days, Forecast: forecast,
	})).ServeHTTP(w, r)
}

func (h *CalendarHandler) repairShops(ctx context.Context) map[uuid.UUID]string {
	open := true
	repairs, err := h.repairs.ListRepairs(ctx, service.RepairFilter{Open: &open})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list open repairs for day conflicts", slog.Any("error", err))
		return nil
	}
	shops := make(map[uuid.UUID]string, len(repairs))
	for _, r := range repairs {
		if shops[r.ItemID] == "" {
			shops[r.ItemID] = r.DoneBy
		}
	}
	return shops
}

func firstOfMonth(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func selectedDay(grid []time.Time, picked, today time.Time) time.Time {
	for _, focus := range []time.Time{picked, today} {
		if slices.ContainsFunc(grid, focus.Equal) {
			return focus
		}
	}
	return grid[0]
}

func (h *CalendarHandler) ShowForecast(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	from, to, ok := h.parseForecastRange(w, r)
	if !ok {
		return
	}

	forecast, err := h.weather.Forecast(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get calendar forecast", slog.Any("error", err))
	}

	templ.Handler(pages.ForecastBadges(from, to, clock.Today(ctx), forecast)).ServeHTTP(w, r)
}

func (h *CalendarHandler) FillEmptyDays(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	view, ok := h.calendarView(w, r)
	if !ok {
		return
	}
	dates := view.FillDates()
	if len(dates) == 0 {
		response.WarningWithToast(w, r, "No empty days to fill")
		return
	}

	home := h.homeLocation(ctx)
	used := map[uuid.UUID]bool{}
	filled := make([]string, 0, len(dates))
	for _, d := range dates {
		notWorn, err := h.outfits.ListNotWornLately(ctx, service.NotWornLatelyInput{Cutoff: view.Today.AddDate(0, 0, -service.NotWornDays), Season: service.SeasonAt(d, home), Day: d})
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to list outfits to fill days", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to fill empty days")
			return
		}
		pick := slices.IndexFunc(notWorn, func(o service.Outfit) bool { return !used[o.ID] })
		if pick < 0 {
			continue
		}
		used[notWorn[pick].ID] = true
		if _, err := h.calendar.SetOutfitDay(ctx, d, view.Today, notWorn[pick].ID); err != nil {
			h.logger.ErrorContext(ctx, "failed to fill calendar day", slog.Any("error", err))
			continue
		}
		filled = append(filled, d.Format(time.DateOnly))
	}
	if len(used) == 0 {
		response.WarningWithToast(w, r, "No outfits to fill with")
		return
	}

	setTrigger(ctx, w, triggerInput{header: "HX-Trigger", events: map[string]any{
		calendarDayChanged: map[string]string{"target": "body"},
		calendarDaysFilled: map[string]any{"target": "body", "dates": filled},
	}})
	templ.Handler(components.Toast(fmt.Sprintf("Planned %d empty days", len(filled)), components.ToastSuccess)).ServeHTTP(w, r)
}

func (h *CalendarHandler) homeLocation(ctx context.Context) *service.Location {
	report, err := h.weather.Today(ctx)
	if err != nil {
		return nil
	}
	return report.Location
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
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick an outfit")
		return
	}

	outfitID := uuid.FromStringOrNil(req.OutfitID)
	var previous *service.OutfitDay
	set := h.calendar.SetOutfitDay
	if req.Replace {
		previous = h.dayBeforeChange(ctx, ref.Day)
		set = h.calendar.ReplaceOutfitDay
	}
	od, err := set(ctx, ref.Day, h.cutoff(ctx, req.Today), outfitID)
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

	day := ref.Day
	signals := skipSuggestionSignals(skipSuggestionInput{Previous: previous, Replacement: outfitID, Day: day, Source: tasteSourceDayEditor})
	if req.Source == tasteSourceAlternative {
		signals = append(signals, service.TasteSignal{
			Kind: service.TastePickSuggestion, OutfitID: outfitID, Weight: 1, Context: tasteContext(day, tasteSourceAlternative),
		})
	}
	recordTaste(ctx, h.taste, signals...)
	cell := pages.DayCellInput{Day: day, Today: clock.Today(ctx), OutfitDay: &od, OOB: true, Trip: h.tripOn(ctx, day)}
	if entries, err := h.calendar.GetEntries(ctx, day); err == nil {
		cell.Entries = entries
	} else {
		h.logger.WarnContext(ctx, "failed to reload calendar day", slog.Any("error", err))
	}
	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(templ.Join(
		pages.DayCell(cell),
		components.Toast(setDayToast(od), components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *CalendarHandler) dayBeforeChange(ctx context.Context, day time.Time) *service.OutfitDay {
	// Only taste signals need the previous day, so a failed lookup never fails the save.
	if h.taste == nil {
		return nil
	}
	current, err := h.calendar.GetDay(ctx, day)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to load day before change for taste signals", slog.Any("error", err))
		return nil
	}
	return current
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
	cutoff := h.cutoff(r.Context(), local.Today)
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
		h.renderEntryChange(w, r, entryChange{day: ref.Day, cutoff: cutoff, toast: setDayToast(od), undo: undoAction(pages.UndoEntryURL(day, isWeekView(r), od.ID, "/worn"))})
		return
	}
	toast := components.Toast(setDayToast(od), components.ToastSuccess)
	if od.ID != uuid.Nil {
		toast = components.ToastWithAction(setDayToast(od), components.ToastSuccess, *undoAction(fmt.Sprintf("/calendar/days/%s/entries/%s/worn", day.Format(time.DateOnly), od.ID)))
	}
	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(templ.Join(
		pages.DayCell(pages.DayCellInput{Day: day, Today: clock.Today(ctx), OutfitDay: &od, OOB: true, Trip: h.tripOn(ctx, day)}),
		toast,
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

	if _, err := h.calendar.SetEntryOccasions(ctx, service.SetCalendarEntryOccasionsInput{Ref: ref, OccasionIDs: ids}); err != nil {
		switch {
		case errors.Is(err, service.ErrOutfitDayNotFound):
			response.ErrorWithToast(w, r, http.StatusNotFound, "No outfit on this day")
		default:
			h.logger.ErrorContext(ctx, "failed to save day occasions", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save occasions")
		}
		return
	}

	if added == "" {
		w.Header().Set("HX-Reswap", "none")
		h.renderDayCellUpdate(w, r, ref.Day)
		return
	}
	h.renderEntryChange(w, r, entryChange{day: ref.Day, cutoff: h.cutoff(r.Context(), r.PostForm.Get("today")), toast: fmt.Sprintf("Added %s", added)})
}

func (h *CalendarHandler) renderDayCellUpdate(w http.ResponseWriter, r *http.Request, day time.Time) {
	ctx := r.Context()
	entries, err := h.calendar.GetEntries(ctx, day)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to reload calendar entries", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to reload day")
		return
	}
	cell := pages.DayCell(pages.DayCellInput{Day: day, Today: clock.Today(ctx), OOB: true, Trip: h.tripOn(ctx, day), Entries: entries})
	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(templ.Join(cell, components.Toast("Occasions updated", components.ToastSuccess))).ServeHTTP(w, r)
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
		toast := "Outfit removed"
		if r.FormValue("skipped") == "true" {
			toast = "Removed the plan you didn't wear"
		}
		h.renderEntryChange(w, r, entryChange{day: ref.Day, cutoff: h.cutoff(r.Context(), r.FormValue("today")), toast: toast})
		return
	}
	if isPlanAhead(r) {
		h.renderPlanAheadChange(w, r, entryChange{day: day, toast: "Day cleared"})
		return
	}
	w.Header().Set("HX-Trigger", calendarDayChanged)
	templ.Handler(templ.Join(
		pages.DayCell(pages.DayCellInput{Day: day, Today: clock.Today(ctx), OOB: true, Trip: h.tripOn(ctx, day)}),
		components.Toast("Day cleared", components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *CalendarHandler) MakeMain(w http.ResponseWriter, r *http.Request) {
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

	err := h.calendar.MakeMain(ctx, ref)
	if errors.Is(err, service.ErrOutfitDayNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "No outfit on this day")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to choose the main outfit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to change the main outfit")
		return
	}
	h.renderEntryChange(w, r, entryChange{day: ref.Day, cutoff: h.cutoff(ctx, local.Today), toast: "Main outfit changed"})
}

func (h *CalendarHandler) UnlogDay(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ref, ok := h.parseEntry(w, r)
	if !ok {
		return
	}

	outcome, err := h.calendar.UnlogEntry(ctx, ref)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrOutfitDayNotFound):
			response.ErrorWithToast(w, r, http.StatusNotFound, "No outfit on this day")
		case errors.Is(err, service.ErrOutfitDayNotWorn):
			response.ErrorWithToast(w, r, http.StatusConflict, "This day isn't logged as worn")
		default:
			h.logger.ErrorContext(ctx, "failed to unlog calendar day", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to undo the log")
		}
		return
	}

	toast := "Log removed"
	if outcome == service.UnlogBackToPlanned {
		toast = "Back to planned"
	}
	if isUndo(r) {
		h.renderEntryChange(w, r, entryChange{day: ref.Day, cutoff: h.cutoff(ctx, ""), toast: toast})
		return
	}
	w.Header().Set("HX-Trigger", calendarDayChanged)
	response.SuccessWithToast(w, r, toast)
}

func setDayToast(od service.OutfitDay) string {
	if od.Status == service.OutfitDayPlanned {
		return fmt.Sprintf("Planned %s", od.OutfitName)
	}
	return fmt.Sprintf("Logged %s as worn", od.OutfitName)
}

func (h *CalendarHandler) dayForecast(ctx context.Context, day time.Time) *service.Weather {
	today := clock.Today(ctx)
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
		month, ok := h.parseMonth(w, r, clock.Today(r.Context()))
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

func isPanel(r *http.Request) bool {
	return r.URL.Query().Get("panel") == "1"
}

func isPlanAhead(r *http.Request) bool {
	return r.URL.Query().Get("plan_ahead") == "1"
}

func (h *CalendarHandler) parseDay(w http.ResponseWriter, r *http.Request) (time.Time, bool) {
	day, err := time.Parse(time.DateOnly, r.PathValue("date"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid date")
		return time.Time{}, false
	}
	return day, true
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
