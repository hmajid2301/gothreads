package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type TripBuilderOutfits interface {
	ListItemsForBuilder(context.Context) ([]service.Item, error)
	GetOutfit(ctx context.Context, outfitID uuid.UUID) (service.Outfit, error)
	EnqueueSuggestOutfit(ctx context.Context, userID uuid.UUID, req service.SuggestOutfitRequest) (uuid.UUID, error)
}

type tripBuilderRequest struct {
	Name        string   `json:"name" validate:"max=255"`
	Description string   `json:"description" validate:"max=1000"`
	Tags        []string `json:"tags" validate:"max=8,dive,max=24"`
	Seasons     []string `json:"seasons" validate:"max=4,dive,oneof=spring summer autumn winter"`
	ItemIDs     []string `json:"item_ids" validate:"max=40,dive,required,uuid"`
	EditOutfit  string   `json:"edit_outfit_id" validate:"omitempty,uuid"`
}

func (h *TripHandler) Build(w http.ResponseWriter, r *http.Request) {
	trip, day, ok := h.builderDay(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	draftID, err := h.trips.BuilderDraft(ctx, service.TripBuilderDay{Owner: tripUser(r), TripID: trip.ID, Day: day})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items, err := h.outfits.ListItemsForBuilder(ctx)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	input := pages.OutfitBuilderInput{Items: items, Trip: h.builderTrip(ctx, trip, day, items)}
	current := tripDayOn(trip, day)
	switch {
	case draftID != uuid.Nil:
		input.Outfit, input.Draft, err = h.loadBuilderOutfit(ctx, draftID)
	case current.OutfitID != uuid.Nil:
		input.Outfit, _, err = h.loadBuilderOutfit(ctx, current.OutfitID)
	case current.Proposed:
		input.Outfit = &service.Outfit{Name: current.Title, Items: itemsByID(items, current.ItemIDs)}
		input.Draft = true
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	templ.Handler(pages.OutfitBuilder(input)).ServeHTTP(w, r)
}

func (h *TripHandler) SaveDraft(w http.ResponseWriter, r *http.Request) {
	trip, day, ok := h.builderDay(w, r)
	if !ok {
		return
	}
	input, ok := h.decodeBuilder(w, r)
	if !ok {
		return
	}
	input.TripPlanEdit = service.TripPlanEdit{Owner: tripUser(r), TripID: trip.ID}
	input.Day = day
	id, err := h.trips.SaveBuilderDraft(r.Context(), input)
	if err != nil {
		h.builderError(w, r, err)
		return
	}
	view := pages.BuilderTrip{TripID: trip.ID, Day: day}
	templ.Handler(pages.TripDraftSaved(view, id.String())).ServeHTTP(w, r)
}

func (h *TripHandler) SaveBuild(w http.ResponseWriter, r *http.Request) {
	trip, day, ok := h.builderDay(w, r)
	if !ok {
		return
	}
	input, ok := h.decodeBuilder(w, r)
	if !ok {
		return
	}
	version, err := tripVersion(r.PostForm)
	if err != nil || len(input.Outfit.ItemIDs) == 0 {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick at least one item")
		return
	}
	input.TripPlanEdit = service.TripPlanEdit{Owner: tripUser(r), TripID: trip.ID, ExpectedVersion: version}
	input.Day, input.Today = day, clock.Today(r.Context())
	updated, err := h.trips.SaveBuilderLook(r.Context(), input)
	if err != nil {
		h.builderError(w, r, err)
		return
	}
	name := input.Outfit.Name
	if len(updated.ReusedOutfits) != 0 {
		match := updated.ReusedOutfits[0]
		name = match.Name
		if err := flash.Set(w, r, flash.Message{Kind: flash.OutfitReusedPlanned, IDs: []uuid.UUID{match.ID}}); err != nil {
			h.logger.WarnContext(r.Context(), "failed to set trip outfit reuse toast", slog.Any("error", err))
		}
	}
	if name == "" {
		name = "Outfit"
	}
	status := url.Values{"status": {fmt.Sprintf("%s planned for %s", name, day.Format("Mon 2"))}}
	redirect := fmt.Sprintf("%s?%s#%s", pages.TripURL(trip.ID), status.Encode(), pages.TripDayAnchor(day))
	if next, ok := tripBuilderReturnTo(trip, r.PostForm.Get("return_to")); ok {
		redirect = next
	}
	w.Header().Set("HX-Redirect", redirect)
}

func (h *TripHandler) Suggest(w http.ResponseWriter, r *http.Request) {
	trip, day, ok := h.builderDay(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	form := struct {
		Brief    string   `json:"brief" validate:"max=300"`
		Category string   `json:"category" validate:"omitempty,max=40"`
		Keep     []string `json:"keep_item_ids" validate:"max=20,dive,uuid"`
		Tags     []string `json:"tags" validate:"max=8,dive,max=24"`
	}{Brief: strings.TrimSpace(r.PostForm.Get("brief")), Category: r.PostForm.Get("category"), Keep: nonEmpty(r.PostForm["keep_item_ids"]), Tags: formTags(r.PostForm["tags"])}
	if err := h.validate.Struct(form); err != nil {
		var invalid validator.ValidationErrors
		if errors.As(err, &invalid) {
			w.Header().Set("HX-Retarget", "#outfit-suggestion-errors")
			w.Header().Set("HX-Reswap", "innerHTML")
			templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	weather := ""
	if forecast, ok := h.tripForecast(r.Context(), trip, clock.Today(r.Context()))[day.Format(time.DateOnly)]; ok {
		weather = fmt.Sprintf("%s on %s: %s", trip.Settings.Destination, day.Format("Mon 2 Jan"), forecast.Summary())
	}
	req := service.SuggestOutfitRequest{
		Tags: form.Tags, Category: form.Category, Brief: form.Brief, Weather: weather, Day: day,
		Context: fmt.Sprintf("Trip to %s on %s. Prefer items already packed for the trip.", trip.Settings.Destination, day.Format("Mon 2 Jan")),
	}
	for _, id := range form.Keep {
		req.KeepItemIDs = append(req.KeepItemIDs, uuid.FromStringOrNil(id))
	}
	if r.PostForm.Get("bag_only") == "1" {
		req.OnlyItemIDs = []uuid.UUID{}
		for _, piece := range trip.Pieces {
			req.OnlyItemIDs = append(req.OnlyItemIDs, piece.Item.ID)
		}
	}
	jobID, err := h.outfits.EnqueueSuggestOutfit(r.Context(), tripUser(r), req)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to enqueue trip outfit suggestion", "error", err)
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to start AI suggestion")
		return
	}
	suggestionStarted(w, r, jobID)
}

func (h *TripHandler) builderDay(w http.ResponseWriter, r *http.Request) (service.Trip, time.Time, bool) {
	trip, ok := h.loadTrip(w, r)
	if !ok {
		return service.Trip{}, time.Time{}, false
	}
	day, err := tripActionDate(r, trip)
	if err != nil {
		h.fail(w, r, service.ErrNotFound)
		return service.Trip{}, time.Time{}, false
	}
	return trip, day, true
}

func (h *TripHandler) decodeBuilder(w http.ResponseWriter, r *http.Request) (service.TripBuilderSaveInput, bool) {
	if !readTripForm(w, r) {
		return service.TripBuilderSaveInput{}, false
	}
	req := tripBuilderRequest{
		Name: strings.TrimSpace(r.PostForm.Get("name")), Description: r.PostForm.Get("description"),
		Tags: formTags(r.PostForm["tags"]), Seasons: r.PostForm["seasons"], ItemIDs: nonEmpty(r.PostForm["item_ids"]),
		EditOutfit: r.PostForm.Get("edit_outfit_id"),
	}
	if err := h.validate.Struct(req); err != nil {
		var invalid validator.ValidationErrors
		if errors.As(err, &invalid) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(invalid))
		} else {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		}
		return service.TripBuilderSaveInput{}, false
	}
	input := service.TripBuilderSaveInput{
		EditOutfitID: uuid.FromStringOrNil(req.EditOutfit),
		Outfit:       service.CreateOutfitInput{Name: req.Name, Description: req.Description, Tags: req.Tags, Seasons: req.Seasons},
	}
	for _, id := range req.ItemIDs {
		input.Outfit.ItemIDs = append(input.Outfit.ItemIDs, uuid.FromStringOrNil(id))
	}
	return input, true
}

func (h *TripHandler) builderError(w http.ResponseWriter, r *http.Request, err error) {
	status, message := h.formError(r, err)
	if errors.Is(err, service.ErrTripDayConfirmed) {
		status, message = http.StatusConflict, "This day was planned meanwhile. Reload to edit it."
	}
	if errors.Is(err, service.ErrInvalidOutfit) {
		status, message = http.StatusBadRequest, "Invalid outfit data"
	}
	response.ErrorWithToast(w, r, status, message)
}

func (h *TripHandler) loadBuilderOutfit(ctx context.Context, id uuid.UUID) (*service.Outfit, bool, error) {
	outfit, err := h.outfits.GetOutfit(ctx, id)
	if errors.Is(err, service.ErrOutfitNotFound) {
		return nil, false, service.ErrNotFound
	}
	if err != nil {
		return nil, false, err
	}
	return &outfit, outfit.IsDraft, nil
}

func (h *TripHandler) builderTrip(ctx context.Context, trip service.Trip, day time.Time, items []service.Item) *pages.BuilderTrip {
	view := &pages.BuilderTrip{
		TripID: trip.ID, Destination: trip.Settings.Destination, Day: day, Version: trip.PlanVersion,
		Days: pages.TripDays(trip), WearForecast: tripWearForecast(ctx, trip, day, items),
	}
	packing := service.BuildPacking(trip)
	view.ShoeCap, view.BagShoes = packing.ShoeCap, packing.Shoes
	for _, piece := range trip.Pieces {
		view.BagItemIDs = append(view.BagItemIDs, piece.Item.ID)
	}
	if forecast, ok := h.tripForecast(ctx, trip, clock.Today(ctx))[day.Format(time.DateOnly)]; ok {
		view.Weather = &forecast
	}
	return view
}

func tripWearForecast(ctx context.Context, trip service.Trip, day time.Time, items []service.Item) map[uuid.UUID]int {
	today := clock.Today(ctx)
	wears := make(map[uuid.UUID]int, len(items))
	for _, item := range items {
		wears[item.ID] = item.Laundry.WearsSinceWash + 1
		if !day.After(today) {
			wears[item.ID] = item.Laundry.WearsSinceWash
		}
	}
	for _, planned := range trip.Days {
		if planned.Date.After(today) && planned.Date.Before(day) {
			for _, id := range planned.ItemIDs {
				if _, ok := wears[id]; ok {
					wears[id]++
				}
			}
		}
	}
	return wears
}

func tripBuilderReturnTo(trip service.Trip, raw string) (string, bool) {
	if next, ok := safeReturnTo(raw); ok {
		return next, true
	}
	u, segments, ok := parseLocalPath(raw)
	if !ok || u.RawQuery != "" || u.ForceQuery {
		return "", false
	}
	if len(segments) == 1 && segments[0] == "trips" {
		return u.Path, true
	}
	if len(segments) < 2 || segments[0] != "trips" || segments[1] != trip.ID.String() {
		return "", false
	}
	if len(segments) == 2 {
		return u.Path, true
	}
	if len(segments) == 5 && segments[2] == "days" && segments[4] == "build" {
		if _, err := time.Parse(time.DateOnly, segments[3]); err == nil {
			return u.Path, true
		}
	}
	return "", false
}

func tripDayOn(trip service.Trip, day time.Time) service.TripDay {
	for _, d := range trip.Days {
		if d.Date.Equal(day) {
			return d
		}
	}
	return service.TripDay{Date: day}
}

func itemsByID(items []service.Item, ids []uuid.UUID) []service.Item {
	var out []service.Item
	for _, id := range ids {
		for _, item := range items {
			if item.ID == id {
				out = append(out, item)
			}
		}
	}
	return out
}
