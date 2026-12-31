package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type TripWardrobe interface {
	ListItemsForBuilder(context.Context) ([]service.Item, error)
	ListOutfits(context.Context) ([]service.Outfit, error)
}

type TripForecaster interface {
	ForecastAt(ctx context.Context, lat, lon float64) (map[string]service.Weather, error)
}

const tripForecastDays = 16

type TripHandler struct {
	logger   *slog.Logger
	trips    *service.TripService
	wardrobe TripWardrobe
	weather  TripForecaster
	outfits  TripBuilderOutfits
	washer   ItemBulkService
	validate *validator.Validate
}

type NewTripHandlerInput struct {
	Logger   *slog.Logger
	Trips    *service.TripService
	Wardrobe TripWardrobe
	Weather  TripForecaster
	Outfits  TripBuilderOutfits
	Washer   ItemBulkService
	Validate *validator.Validate
}

func NewTripHandler(input NewTripHandlerInput) *TripHandler {
	return &TripHandler{logger: input.Logger, trips: input.Trips, wardrobe: input.Wardrobe, weather: input.Weather, outfits: input.Outfits, washer: input.Washer, validate: input.Validate}
}

func (h *TripHandler) List(w http.ResponseWriter, r *http.Request) {
	h.renderList(w, r, 200, "")
}

func (h *TripHandler) NewTrip(w http.ResponseWriter, r *http.Request) {
	templ.Handler(pages.TripNewPage(pages.TripNewView{Form: url.Values{"bag": {string(service.TripBagCarryOn)}}})).ServeHTTP(w, r)
}

func (h *TripHandler) Create(w http.ResponseWriter, r *http.Request) {
	if !readTripForm(w, r) {
		return
	}
	settings, err := tripSettings(r.PostForm)
	if err == nil {
		var trip service.Trip
		trip, err = h.trips.Create(r.Context(), tripUser(r), settings)
		if err == nil {
			tripRedirect(w, r, pages.TripURL(trip.ID))
			return
		}
	}
	status, message := h.formError(r, err)
	templ.Handler(pages.TripNewPage(pages.TripNewView{Form: r.PostForm, Notice: message}), templ.WithStatus(status)).ServeHTTP(w, r)
}

func (h *TripHandler) Show(w http.ResponseWriter, r *http.Request) {
	trip, ok := h.loadTrip(w, r)
	if ok {
		h.renderTrip(w, r, http.StatusOK, tripShowView(trip, r.URL.Query()))
	}
}

func tripShowView(trip service.Trip, q url.Values) pages.TripView {
	status := q.Get("status")
	if utf8.RuneCountInString(status) > 200 {
		status = ""
	}
	fillID, _ := uuid.FromString(q.Get("fill"))
	packingView := "bag"
	if q.Get("view") == "day" {
		packingView = "day"
	}
	extra := q.Get("extra")
	if !slices.Contains(service.ItemCategories, extra) {
		extra = ""
	}
	return pages.TripView{
		Trip: trip, Status: status, FillID: fillID, Mode: q.Get("mode"), PackingView: packingView, ExtraCategory: extra,
	}
}

func (h *TripHandler) Fill(w http.ResponseWriter, r *http.Request) {
	trip, ok := h.loadTrip(w, r)
	if !ok {
		return
	}
	job, err := h.trips.EnqueueDraft(r.Context(), tripUser(r), trip.ID)
	if err != nil {
		view := pages.TripView{Trip: trip, FillNotice: "Could not start the AI fill. Try again or keep planning manually."}
		if r.Header.Get("HX-Request") == "true" {
			templ.Handler(pages.TripFillArea(view)).ServeHTTP(w, r)
			return
		}
		h.renderTrip(w, r, http.StatusServiceUnavailable, view)
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		templ.Handler(pages.TripFillArea(pages.TripView{Trip: trip, FillID: job})).ServeHTTP(w, r)
		return
	}
	tripRedirect(w, r, fmt.Sprintf("%s?fill=%s", pages.TripURL(trip.ID), job))
}

func (h *TripHandler) FillStatus(w http.ResponseWriter, r *http.Request) {
	trip, ok := h.loadTrip(w, r)
	if !ok {
		return
	}
	job, err := uuid.FromString(r.PathValue("jobID"))
	if err != nil || job == uuid.Nil {
		http.NotFound(w, r)
		return
	}
	draft, err := h.trips.GetDraft(r.Context(), tripUser(r), trip.ID, job, false)
	if errors.Is(err, service.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err == nil && draft.Status == service.JobStatusFailed {
		templ.Handler(pages.TripFillArea(pages.TripView{Trip: trip, FillNotice: "Could not fill the empty days. Try again."})).ServeHTTP(w, r)
		return
	}
	if err == nil && draft.Status != service.JobStatusCompleted {
		templ.Handler(pages.TripFillArea(pages.TripView{Trip: trip, FillID: job})).ServeHTTP(w, r)
		return
	}
	if err != nil {
		templ.Handler(pages.TripFillArea(pages.TripView{Trip: trip, FillNotice: "Could not fill the empty days. Try again."})).ServeHTTP(w, r)
		return
	}
	filled := len(draft.Changes)
	if filled == 0 {
		tripRedirect(w, r, tripStatusURL(trip.ID, "No empty days to fill"))
		return
	}
	if _, err := h.trips.ApplyDraft(r.Context(), tripUser(r), trip.ID, job, false); err != nil {
		if errors.Is(err, service.ErrNoTripDraftChanges) {
			tripRedirect(w, r, tripStatusURL(trip.ID, "No empty days to fill"))
			return
		}
		templ.Handler(pages.TripFillArea(pages.TripView{Trip: trip, FillNotice: "Could not apply the fill. Try again."})).ServeHTTP(w, r)
		return
	}
	tripRedirect(w, r, tripStatusURL(trip.ID, fmt.Sprintf("Filled %d %s%s", filled, plural(filled, "day", "days"), leftOutForFit(draft.LeftOut))))
}

const maxLeftOutNames = 3

func leftOutForFit(left []service.TripLeftOut) string {
	var fit, away []string
	for _, l := range left {
		switch {
		case l.Reason == service.TripLeftOutAway && l.AtRepair:
			away = append(away, fmt.Sprintf("%s (at repair)", l.Name))
		case l.Reason == service.TripLeftOutAway:
			away = append(away, fmt.Sprintf("%s (in the wash)", l.Name))
		default:
			fit = append(fit, fmt.Sprintf("%s (%s)", l.Name, l.Level.Label()))
		}
	}
	return leftOutNames(" · Left out for fit: ", fit) + leftOutNames(" · Left out: ", away)
}

func leftOutNames(prefix string, names []string) string {
	if len(names) == 0 {
		return ""
	}
	msg := fmt.Sprintf("%s%s", prefix, strings.Join(names[:min(len(names), maxLeftOutNames)], ", "))
	if extra := len(names) - maxLeftOutNames; extra > 0 {
		msg = fmt.Sprintf("%s and %d more", msg, extra)
	}
	return msg
}

func tripStatusURL(id uuid.UUID, status string) string {
	return fmt.Sprintf("%s?status=%s", pages.TripURL(id), url.QueryEscape(status))
}

func (h *TripHandler) Settings(w http.ResponseWriter, r *http.Request) {
	h.edit(w, r, "settings", func(trip service.Trip) (service.Trip, string, error) {
		settings, err := tripSettings(r.PostForm)
		if err != nil {
			return service.Trip{}, "", err
		}
		version, err := tripVersion(r.PostForm)
		if err != nil {
			return service.Trip{}, "", err
		}
		updated, err := h.trips.UpdateSettings(r.Context(), tripUser(r), trip.ID, version, settings, r.PostForm.Get("confirm_drop") == "yes")
		return updated, "", err
	})
}

func (h *TripHandler) Delete(w http.ResponseWriter, r *http.Request) {
	trip, ok := h.loadTrip(w, r)
	if !ok || !readTripForm(w, r) {
		return
	}
	if r.PostForm.Get("confirm_delete") != "yes" {
		h.renderTrip(w, r, 200, pages.TripView{Trip: trip, ConfirmDelete: true})
		return
	}
	if err := h.trips.Delete(r.Context(), tripUser(r), trip.ID); err != nil {
		h.fail(w, r, err)
		return
	}
	tripRedirect(w, r, "/trips")
}

func (h *TripHandler) Look(w http.ResponseWriter, r *http.Request) {
	h.edit(w, r, "look", func(trip service.Trip) (service.Trip, string, error) {
		version, err := tripVersion(r.PostForm)
		if err != nil {
			return service.Trip{}, "", err
		}
		return h.copyOutfitToDays(r, service.TripPlanEdit{Owner: tripUser(r), TripID: trip.ID, ExpectedVersion: version})
	})
}

func (h *TripHandler) copyOutfitToDays(r *http.Request, edit service.TripPlanEdit) (service.Trip, string, error) {
	form := r.PostForm
	targets := form["days"]
	if len(targets) == 0 {
		return service.Trip{}, "", tripFormProblem("Choose at least one day to copy to.")
	}
	id, err := tripItemID(form.Get("outfit_id"))
	if err != nil {
		return service.Trip{}, "", err
	}
	days := make([]time.Time, 0, len(targets))
	for _, value := range targets {
		day, err := time.Parse(time.DateOnly, value)
		if err != nil {
			return service.Trip{}, "", service.ErrInvalidTripDay
		}
		days = append(days, day)
	}
	trip, result, err := h.trips.CopyOutfitToDays(r.Context(), service.CopyOutfitToDaysInput{
		TripPlanEdit: edit, OutfitID: id, Today: clock.Today(r.Context()), Days: days,
	})
	return trip, tripBatchStatus(result, false), err
}

func (h *TripHandler) Move(w http.ResponseWriter, r *http.Request) {
	h.edit(w, r, "move", func(trip service.Trip) (service.Trip, string, error) {
		form := r.PostForm
		version, err := tripVersion(form)
		if err != nil {
			return service.Trip{}, "", err
		}
		from, fromErr := time.Parse(time.DateOnly, form.Get("day"))
		to, toErr := time.Parse(time.DateOnly, form.Get("to"))
		if fromErr != nil || toErr != nil || from.Equal(to) {
			return service.Trip{}, "", tripFormProblem("Choose a different trip date to move this look to.")
		}
		updated, err := h.trips.MoveLook(r.Context(), service.MoveTripLookInput{
			TripPlanEdit: service.TripPlanEdit{Owner: tripUser(r), TripID: trip.ID, ExpectedVersion: version},
			From:         from, To: to, Today: clock.Today(r.Context()),
		})
		return updated, "", err
	})
}

func (h *TripHandler) Extra(w http.ResponseWriter, r *http.Request) {
	h.edit(w, r, "extra", func(trip service.Trip) (service.Trip, string, error) {
		form := r.PostForm
		version, err := tripVersion(form)
		if err != nil {
			return service.Trip{}, "", err
		}
		if len(form["item_ids"]) > 0 {
			ids, err := tripItemIDs(form["item_ids"])
			if err != nil {
				return service.Trip{}, "", err
			}
			updated, err := h.trips.AddTripExtras(r.Context(), service.AddTripExtrasInput{
				TripPlanEdit: service.TripPlanEdit{Owner: tripUser(r), TripID: trip.ID, ExpectedVersion: version},
				ItemIDs:      ids, Packed: form.Get("packed") == "yes",
			})
			return updated, "", err
		}
		value := form.Get("item_id")
		if value == "" {
			return service.Trip{}, "", tripFormProblem("Choose at least one item to add.")
		}
		id, err := tripItemID(value)
		if err != nil {
			return service.Trip{}, "", err
		}
		updated, err := h.trips.SetExtra(r.Context(), tripUser(r), trip.ID, version, id, form.Get("remove") != "yes")
		return updated, "", err
	})
}

func (h *TripHandler) Packing(w http.ResponseWriter, r *http.Request) {
	h.edit(w, r, "packing", func(trip service.Trip) (service.Trip, string, error) {
		form := r.PostForm
		id, err := tripItemID(form.Get("item_id"))
		if err != nil {
			return service.Trip{}, "", err
		}
		for _, piece := range trip.Pieces {
			if piece.Item.ID != id {
				continue
			}
			var updated service.Trip
			switch form.Get("action") {
			case "wear":
				updated, err = h.trips.SetPacking(r.Context(), tripUser(r), trip.ID, id, true, false)
			case "pack":
				updated, err = h.trips.SetPacking(r.Context(), tripUser(r), trip.ID, id, false, false)
			default:
				updated, err = h.trips.SetPacked(r.Context(), service.SetTripPackedInput{
					Owner: tripUser(r), TripID: trip.ID, ItemID: id, Packed: form.Get("packed") == "yes",
				})
			}
			return updated, "", err
		}
		return service.Trip{}, "", service.ErrNotFound
	})
}

func (h *TripHandler) edit(w http.ResponseWriter, r *http.Request, action string, apply func(service.Trip) (service.Trip, string, error)) {
	current, ok := h.loadTrip(w, r)
	if !ok || !readTripForm(w, r) {
		return
	}
	if action == "settings" && r.PostForm.Get("edit_settings") == "yes" {
		h.renderTrip(w, r, 200, pages.TripView{Trip: current, Action: action, Form: r.PostForm})
		return
	}
	trip, statusNotice, err := apply(current)
	if err == nil {
		view := tripShowView(trip, r.URL.Query())
		path := pages.TripURL(trip.ID)
		params := url.Values{}
		if view.Mode == "packing" {
			params.Set("mode", "packing")
			params.Set("view", view.PackingView)
		}
		if r.Header.Get("HX-Request") != "true" && statusNotice != "" {
			params.Set("status", statusNotice)
		}
		if len(params) != 0 {
			path = fmt.Sprintf("%s?%s", path, params.Encode())
		}
		if r.Header.Get("HX-Request") == "true" {
			w.Header().Set("HX-Replace-Url", path)
			view.Status = statusNotice
			h.renderTrip(w, r, 200, view)
		} else {
			if len(trip.ReusedOutfits) != 0 {
				if err := flash.Set(w, r, flash.Message{Kind: flash.OutfitReusedPlanned, IDs: []uuid.UUID{trip.ReusedOutfits[0].ID}}); err != nil {
					h.logger.WarnContext(r.Context(), "failed to set trip outfit reuse toast", slog.Any("error", err))
				}
			}
			tripRedirect(w, r, path)
		}
		return
	}
	// Use the latest version for an explicit retry, never automatically retry a destructive confirmation.
	current, ok = h.loadTrip(w, r)
	if !ok {
		return
	}
	confirmDrop := errors.Is(err, service.ErrTripWouldDropLooks)
	if confirmDrop && r.PostForm.Get("version") != strconv.FormatInt(current.PlanVersion, 10) {
		err, confirmDrop = service.ErrTripConflict, false
	}
	status, message := h.formError(r, err)
	view := tripShowView(current, r.URL.Query())
	view.Action, view.Form, view.Notice, view.ConfirmDrop = action, r.PostForm, message, confirmDrop
	h.renderTrip(w, r, status, view)
}

func (h *TripHandler) loadTrip(w http.ResponseWriter, r *http.Request) (service.Trip, bool) {
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil || id == uuid.Nil {
		http.NotFound(w, r)
		return service.Trip{}, false
	}
	trip, err := h.trips.Get(r.Context(), tripUser(r), id)
	if err != nil {
		h.fail(w, r, err)
	}
	return trip, err == nil
}

func tripUser(r *http.Request) uuid.UUID {
	return auth.GetFromContext(r.Context()).UserID
}

func splitTrips(trips []service.Trip, today time.Time) (next *service.Trip, past []service.Trip) {
	for i := range trips {
		if trips[i].Settings.Return.Before(today) {
			past = append(past, trips[i])
			continue
		}
		if next == nil || trips[i].Settings.Depart.Before(next.Settings.Depart) {
			next = &trips[i]
		}
	}
	return next, past
}

func readTripForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid trip form", http.StatusBadRequest)
		return false
	}
	return true
}

func tripRedirect(w http.ResponseWriter, r *http.Request, path string) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", path)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, path, http.StatusSeeOther)
}

func (h *TripHandler) renderList(w http.ResponseWriter, r *http.Request, status int, notice string) {
	trips, err := h.trips.List(r.Context(), tripUser(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	today := clock.Today(r.Context())
	next, past := splitTrips(trips, today)
	view := pages.TripListView{Next: next, Past: past, Today: today, Notice: notice}
	if next != nil {
		view.Forecast = h.tripForecast(r.Context(), *next, today)
	}
	templ.Handler(pages.TripList(view), templ.WithStatus(status)).ServeHTTP(w, r)
}

func (h *TripHandler) tripForecast(ctx context.Context, trip service.Trip, today time.Time) map[string]service.Weather {
	return destinationForecast(ctx, destinationForecastInput{Weather: h.weather, Logger: h.logger, Trip: trip, Today: today})
}

type destinationForecastInput struct {
	Weather TripForecaster
	Logger  *slog.Logger
	Trip    service.Trip
	Today   time.Time
}

func destinationForecast(ctx context.Context, in destinationForecastInput) map[string]service.Weather {
	settings := in.Trip.Settings
	loc := settings.Location
	if in.Weather == nil || loc == nil {
		return nil
	}
	if settings.Return.Before(in.Today) || !settings.Depart.Before(in.Today.AddDate(0, 0, tripForecastDays)) {
		return nil
	}
	forecast, err := in.Weather.ForecastAt(ctx, loc.Latitude, loc.Longitude)
	if err != nil {
		in.Logger.WarnContext(ctx, "trip forecast unavailable", slog.Any("error", err))
		return nil
	}
	return forecast
}

func (h *TripHandler) renderTrip(w http.ResponseWriter, r *http.Request, status int, view pages.TripView) {
	view.Packing = service.BuildPacking(view.Trip)
	view.Bag = pages.TripBag(view.Packing)
	view.Today = clock.Today(r.Context())
	var err error
	view.Items, err = h.wardrobe.ListItemsForBuilder(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	view.Forecast = h.tripForecast(r.Context(), view.Trip, view.Today)
	if view.Trip.Settings.Return.Before(view.Today) {
		prompt, err := h.trips.WashPrompt(r.Context(), tripUser(r), view.Today)
		if err != nil {
			h.logger.WarnContext(r.Context(), "trip wash prompt unavailable", slog.Any("error", err))
		} else if prompt != nil && prompt.TripID == view.Trip.ID {
			view.WashPrompt = prompt
		}
	}
	view.Laundry, err = h.trips.Laundry(r.Context(), service.TripLaundryQuery{Owner: tripUser(r), Trip: view.Trip, Today: view.Today})
	if err != nil {
		h.logger.WarnContext(r.Context(), "trip laundry forecast unavailable", slog.Any("error", err))
	}
	page := pages.TripPage(view)
	if r.Header.Get("HX-Request") == "true" && r.Method == http.MethodPost {
		page = pages.TripWorkspace(view)
		if matches := view.Trip.ReusedOutfits; len(matches) != 0 {
			msg := fmt.Sprintf("Used your existing outfit %q", matches[0].Name)
			if len(matches) > 1 {
				msg = fmt.Sprintf("Used %d existing outfits, including %q", len(matches), matches[0].Name)
			}
			page = templ.Join(page, components.ToastWithAction(msg, components.ToastSuccess, components.ToastAction{
				Label: "Open outfit", Href: fmt.Sprintf("/outfits/%s", matches[0].ID),
			}))
		}
	}
	templ.Handler(page, templ.WithStatus(status)).ServeHTTP(w, r)
}

type tripFormProblem string

func (e tripFormProblem) Error() string { return string(e) }

func tripSettings(form url.Values) (service.TripSettings, error) {
	depart, departErr := time.Parse(time.DateOnly, form.Get("depart"))
	ret, returnErr := time.Parse(time.DateOnly, form.Get("return"))
	if departErr != nil || returnErr != nil || depart.Year() < 1 || ret.Year() < 1 {
		return service.TripSettings{}, tripFormProblem("Choose valid departure and return dates.")
	}
	settings := service.TripSettings{Destination: form.Get("destination"), Depart: depart, Return: ret, Bag: service.TripBag(form.Get("bag")), Prompt: form.Get("prompt")}
	if value := strings.TrimSpace(form.Get("shoe_cap")); value != "" {
		cap, err := strconv.Atoi(value)
		if err != nil || cap <= 0 {
			return service.TripSettings{}, tripFormProblem("Enter a positive shoe-pair limit, or leave it blank for the bag suggestion.")
		}
		settings.ShoeCap = &cap
	}
	return settings, nil
}

func tripVersion(form url.Values) (int64, error) {
	version, err := strconv.ParseInt(form.Get("version"), 10, 64)
	if err != nil || version < 1 {
		return 0, service.ErrTripConflict
	}
	return version, nil
}

func tripItemID(value string) (uuid.UUID, error) {
	id, err := uuid.FromString(value)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, tripFormProblem("Choose an item or saved outfit from your wardrobe.")
	}
	return id, nil
}

func tripItemIDs(values []string) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(values))
	for _, value := range values {
		id, err := tripItemID(value)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func tripBatchStatus(r service.TripBatchResult, fill bool) string {
	if fill && r.Added == 0 && r.Skipped == 0 {
		return "No calendar outfits to bring in for these dates."
	}
	message := fmt.Sprintf("Added %d %s.", r.Added, plural(r.Added, "look", "looks"))
	if r.Skipped > 0 {
		message += fmt.Sprintf(" Skipped %d %s that already had one.", r.Skipped, plural(r.Skipped, "day", "days"))
	}
	return message
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func (h *TripHandler) formError(r *http.Request, err error) (int, string) {
	var problem tripFormProblem
	var overlap service.TripOverlapError
	switch {
	case errors.As(err, &overlap):
		return http.StatusBadRequest, fmt.Sprintf("These dates overlap your %s trip", overlap.Destination)
	case errors.As(err, &problem):
		return http.StatusUnprocessableEntity, problem.Error()
	case errors.Is(err, service.ErrInvalidTripSettings):
		return http.StatusUnprocessableEntity, "Enter a destination, choose a bag, and set a trip between 1 and 14 days."
	case errors.Is(err, service.ErrInvalidTripDay):
		return http.StatusUnprocessableEntity, "Choose a date within this trip."
	case errors.Is(err, service.ErrEmptyTripOutfit):
		return http.StatusUnprocessableEntity, "That saved outfit has no pieces. Choose another outfit, or pick pieces directly."
	case errors.Is(err, service.ErrTripDayConfirmed):
		return http.StatusConflict, "That day already has a calendar outfit. Clear it or choose a saved outfit to replace it."
	case errors.Is(err, service.ErrTripWouldDropLooks):
		return http.StatusConflict, "These dates would remove looks outside the new range. Confirm dropping looks to save them."
	case errors.Is(err, service.ErrTripConflict):
		return http.StatusConflict, "This trip changed since you opened it. Review the current plan before submitting again."
	case errors.Is(err, service.ErrNotFound):
		return http.StatusNotFound, "That look, outfit, or item is no longer available."
	default:
		h.logger.ErrorContext(r.Context(), "trip form failed", "error", err)
		return http.StatusInternalServerError, "Could not save your trip. Try again."
	}
}

func (h *TripHandler) fail(w http.ResponseWriter, r *http.Request, err error) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Reswap", "none")
	}
	if errors.Is(err, service.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	h.logger.ErrorContext(r.Context(), "trip request failed", "error", err)
	http.Error(w, "Could not load your trip", http.StatusInternalServerError)
}
