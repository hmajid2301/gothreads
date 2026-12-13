package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/views/pages"
)

type TripWardrobe interface {
	ListItemsForBuilder(context.Context) ([]service.Item, error)
	ListOutfits(context.Context) ([]service.Outfit, error)
}

type TripHandler struct {
	logger   *slog.Logger
	trips    *service.TripService
	wardrobe TripWardrobe
}

func NewTripHandler(logger *slog.Logger, trips *service.TripService, wardrobe TripWardrobe) *TripHandler {
	return &TripHandler{logger: logger, trips: trips, wardrobe: wardrobe}
}

func (h *TripHandler) List(w http.ResponseWriter, r *http.Request) {
	h.renderList(w, r, 200, "", url.Values{"bag": {string(service.TripBagCarryOn)}})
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
	h.renderList(w, r, status, message, r.PostForm)
}

func (h *TripHandler) Show(w http.ResponseWriter, r *http.Request) {
	trip, ok := h.loadTrip(w, r)
	if ok {
		q := r.URL.Query()
		season, ok := service.ParseSeason(q.Get("season"))
		if !ok {
			season = ""
		}
		pick := service.OutfitFilter{Favourite: q.Get("fav") == "1", Season: season}
		h.renderTrip(w, r, 200, pages.TripView{Trip: trip, EditDay: q.Get("day"), Pick: pick})
	}
}

func (h *TripHandler) EnqueueDraft(w http.ResponseWriter, r *http.Request) {
	trip, ok := h.loadTrip(w, r)
	if !ok {
		return
	}
	job, err := h.trips.EnqueueDraft(r.Context(), tripUser(r), trip.ID)
	if err != nil {
		h.renderTrip(w, r, http.StatusServiceUnavailable, pages.TripView{Trip: trip, Notice: "Could not queue an AI draft. Try again or keep planning manually."})
		return
	}
	tripRedirect(w, r, pages.TripDraftURL(trip.ID, job, false))
}

func (h *TripHandler) Draft(w http.ResponseWriter, r *http.Request) {
	trip, ok := h.loadTrip(w, r)
	if !ok {
		return
	}
	job, err := uuid.FromString(r.PathValue("jobID"))
	if err != nil || job == uuid.Nil {
		http.NotFound(w, r)
		return
	}
	view, err := h.draftView(r, trip, job, r.URL.Query().Get("replace") == "yes")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Target") == "trip-draft" {
		templ.Handler(pages.TripDraftPanel(view)).ServeHTTP(w, r)
		return
	}
	h.renderTrip(w, r, http.StatusOK, view)
}

func (h *TripHandler) ApplyDraft(w http.ResponseWriter, r *http.Request) {
	trip, ok := h.loadTrip(w, r)
	if !ok || !readTripForm(w, r) {
		return
	}
	job, err := uuid.FromString(r.PathValue("jobID"))
	if err != nil || job == uuid.Nil {
		http.NotFound(w, r)
		return
	}
	replace := r.PostForm.Get("replace") == "yes"
	_, err = h.trips.ApplyDraft(r.Context(), tripUser(r), trip.ID, job, replace)
	if err == nil {
		tripRedirect(w, r, pages.TripURL(trip.ID))
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	trip, ok = h.loadTrip(w, r)
	if !ok {
		return
	}
	view, loadErr := h.draftView(r, trip, job, replace)
	if loadErr != nil {
		h.fail(w, r, loadErr)
		return
	}
	if view.DraftNotice == "" {
		view.DraftNotice = "Could not apply this draft. Review the current plan and try again."
	}
	w.Header().Set("HX-Replace-Url", pages.TripDraftURL(trip.ID, job, replace))
	h.renderTrip(w, r, http.StatusConflict, view)
}

func (h *TripHandler) draftView(r *http.Request, trip service.Trip, job uuid.UUID, replace bool) (pages.TripView, error) {
	view := pages.TripView{Trip: trip, DraftID: job, ReplaceOccupied: replace}
	draft, err := h.trips.GetDraft(r.Context(), tripUser(r), trip.ID, job, replace)
	switch {
	case err == nil:
		view.Draft = draft
	case errors.Is(err, service.ErrNotFound):
		return pages.TripView{}, err
	case errors.Is(err, service.ErrTripConflict):
		view.DraftNotice = "This trip or wardrobe changed. Generate a new draft for the current plan."
	default:
		view.DraftNotice = "Could not load this draft. Try generating a new one."
	}
	return view, nil
}

func (h *TripHandler) Settings(w http.ResponseWriter, r *http.Request) {
	h.edit(w, r, "settings", func(trip service.Trip) (service.Trip, error) {
		settings, err := tripSettings(r.PostForm)
		if err != nil {
			return service.Trip{}, err
		}
		version, err := tripVersion(r.PostForm)
		if err != nil {
			return service.Trip{}, err
		}
		return h.trips.UpdateSettings(r.Context(), tripUser(r), trip.ID, version, settings, r.PostForm.Get("confirm_drop") == "yes")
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
	h.edit(w, r, "look", func(trip service.Trip) (service.Trip, error) {
		form := r.PostForm
		version, err := tripVersion(form)
		if err != nil {
			return service.Trip{}, err
		}
		day, err := time.Parse(time.DateOnly, form.Get("day"))
		if err != nil {
			return service.Trip{}, service.ErrInvalidTripDay
		}
		if form.Get("action") == "copy" {
			id, err := tripItemID(form.Get("outfit_id"))
			if err != nil {
				return service.Trip{}, err
			}
			return h.trips.SetLookFromOutfit(r.Context(), tripUser(r), trip.ID, version, day, id)
		}
		var ids []uuid.UUID
		if form.Get("action") != "clear" {
			for _, value := range form["item_ids"] {
				id, err := tripItemID(value)
				if err != nil {
					return service.Trip{}, err
				}
				ids = append(ids, id)
			}
			if len(ids) == 0 {
				return service.Trip{}, tripFormProblem("Choose at least one wardrobe piece, or use Clear look.")
			}
		}
		return h.trips.SetLook(r.Context(), tripUser(r), trip.ID, version, day, strings.TrimSpace(form.Get("title")), ids)
	})
}

func (h *TripHandler) Move(w http.ResponseWriter, r *http.Request) {
	h.edit(w, r, "move", func(trip service.Trip) (service.Trip, error) {
		form := r.PostForm
		version, err := tripVersion(form)
		if err != nil {
			return service.Trip{}, err
		}
		from, fromErr := time.Parse(time.DateOnly, form.Get("day"))
		to, toErr := time.Parse(time.DateOnly, form.Get("to"))
		if fromErr != nil || toErr != nil || from.Equal(to) {
			return service.Trip{}, tripFormProblem("Choose a different trip date to move this look to.")
		}
		return h.trips.MoveLook(r.Context(), tripUser(r), trip.ID, version, from, to)
	})
}

func (h *TripHandler) Extra(w http.ResponseWriter, r *http.Request) {
	h.edit(w, r, "extra", func(trip service.Trip) (service.Trip, error) {
		version, err := tripVersion(r.PostForm)
		if err != nil {
			return service.Trip{}, err
		}
		id, err := tripItemID(r.PostForm.Get("item_id"))
		if err != nil {
			return service.Trip{}, err
		}
		return h.trips.SetExtra(r.Context(), tripUser(r), trip.ID, version, id, r.PostForm.Get("remove") != "yes")
	})
}

func (h *TripHandler) Packing(w http.ResponseWriter, r *http.Request) {
	h.edit(w, r, "packing", func(trip service.Trip) (service.Trip, error) {
		form := r.PostForm
		id, err := tripItemID(form.Get("item_id"))
		if err != nil {
			return service.Trip{}, err
		}
		for _, piece := range trip.Pieces {
			if piece.Item.ID != id {
				continue
			}
			switch form.Get("action") {
			case "wear":
				return h.trips.SetPacking(r.Context(), tripUser(r), trip.ID, id, true, false)
			case "pack":
				return h.trips.SetPacking(r.Context(), tripUser(r), trip.ID, id, false, false)
			default:
				return h.trips.SetPacked(r.Context(), service.SetTripPackedInput{
					Owner: tripUser(r), TripID: trip.ID, ItemID: id, Packed: form.Get("packed") == "yes",
				})
			}
		}
		return service.Trip{}, service.ErrNotFound
	})
}

func (h *TripHandler) edit(w http.ResponseWriter, r *http.Request, action string, apply func(service.Trip) (service.Trip, error)) {
	current, ok := h.loadTrip(w, r)
	if !ok || !readTripForm(w, r) {
		return
	}
	if action == "settings" && r.PostForm.Get("edit_settings") == "yes" {
		h.renderTrip(w, r, 200, pages.TripView{Trip: current, Action: action, Form: r.PostForm})
		return
	}
	trip, err := apply(current)
	if err == nil {
		view := pages.TripView{Trip: trip}
		path := pages.TripURL(trip.ID)
		if action == "packing" {
			if job, parseErr := uuid.FromString(r.URL.Query().Get("draft")); parseErr == nil && job != uuid.Nil {
				replace := r.URL.Query().Get("replace") == "yes"
				if draft, draftErr := h.draftView(r, trip, job, replace); draftErr == nil {
					view = draft
					path = pages.TripDraftURL(trip.ID, job, replace)
				}
			}
		}
		if r.Header.Get("HX-Request") == "true" {
			w.Header().Set("HX-Replace-Url", path)
			h.renderTrip(w, r, 200, view)
		} else {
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
	view := pages.TripView{Trip: current, Action: action, Form: r.PostForm, Notice: message, ConfirmDrop: confirmDrop}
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

func (h *TripHandler) renderList(w http.ResponseWriter, r *http.Request, status int, notice string, form url.Values) {
	trips, err := h.trips.List(r.Context(), tripUser(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	view := pages.TripListView{Trips: trips, Form: form, Notice: notice}
	page := pages.TripList(view)
	if r.Header.Get("HX-Request") == "true" && r.Method == http.MethodPost {
		page = pages.TripListContent(view)
	}
	templ.Handler(page, templ.WithStatus(status)).ServeHTTP(w, r)
}

func (h *TripHandler) renderTrip(w http.ResponseWriter, r *http.Request, status int, view pages.TripView) {
	view.Packing = service.BuildPacking(view.Trip)
	var err error
	view.Items, err = h.wardrobe.ListItemsForBuilder(r.Context())
	if err == nil && (view.EditDay != "" || (view.Action == "look" && view.Form.Get("action") == "copy")) {
		view.Outfits, err = h.wardrobe.ListOutfits(r.Context())
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	page := pages.TripPage(view)
	if r.Header.Get("HX-Request") == "true" && r.Method == http.MethodPost {
		page = pages.TripWorkspace(view)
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

func (h *TripHandler) formError(r *http.Request, err error) (int, string) {
	var problem tripFormProblem
	switch {
	case errors.As(err, &problem):
		return http.StatusUnprocessableEntity, problem.Error()
	case errors.Is(err, service.ErrInvalidTripSettings):
		return http.StatusUnprocessableEntity, "Enter a destination, choose a bag, and set a trip between 1 and 14 days."
	case errors.Is(err, service.ErrInvalidTripDay):
		return http.StatusUnprocessableEntity, "Choose a date within this trip."
	case errors.Is(err, service.ErrEmptyTripOutfit):
		return http.StatusUnprocessableEntity, "That saved outfit has no pieces. Choose another outfit, or pick pieces directly."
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
	if errors.Is(err, service.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	h.logger.ErrorContext(r.Context(), "trip request failed", "error", err)
	http.Error(w, "Could not load your trip", http.StatusInternalServerError)
}
