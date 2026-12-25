package handlers

import (
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func tripActionDate(r *http.Request, trip service.Trip) (time.Time, error) {
	date, err := time.Parse(time.DateOnly, r.PathValue("date"))
	if err != nil || date.Before(trip.Settings.Depart) || date.After(trip.Settings.Return) {
		return time.Time{}, service.ErrInvalidTripDay
	}
	return date, nil
}

func (h *TripHandler) DayPicker(w http.ResponseWriter, r *http.Request) {
	trip, ok := h.loadTrip(w, r)
	if !ok {
		return
	}
	date, err := tripActionDate(r, trip)
	if err != nil {
		h.fail(w, r, service.ErrNotFound)
		return
	}
	outfits, err := h.wardrobe.ListOutfits(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	q := r.URL.Query()
	picker := pages.TripPicker{Trip: trip, Date: date, Weather: q.Get("weather") == "1" || !q.Has("filters"), Bag: q.Get("bag") == "1", Favourite: q.Get("fav") == "1", New: q.Get("new") == "1"}
	weather, hasWeather := h.tripForecast(r.Context(), trip, clock.Today(r.Context()))[date.Format(time.DateOnly)]
	season := ""
	if picker.Weather && hasWeather {
		switch {
		case weather.TempMax <= 12:
			season = "winter"
		case weather.TempMax >= 24:
			season = "summer"
		default:
			latitude := 0.0
			if trip.Settings.Location != nil {
				latitude = trip.Settings.Location.Latitude
			}
			season = service.CurrentSeason(date, latitude)
		}
	}
	picker.Options = tripPickerOptions(picker, outfits, season)
	templ.Handler(pages.TripDayPicker(picker)).ServeHTTP(w, r)
}

func tripPickerOptions(p pages.TripPicker, outfits []service.Outfit, season string) []pages.TripPickerOption {
	bag := make(map[uuid.UUID]bool, len(p.Trip.Pieces))
	for _, piece := range p.Trip.Pieces {
		bag[piece.Item.ID] = true
	}
	var options []pages.TripPickerOption
	for _, outfit := range outfits {
		if outfit.IsDraft || outfit.Archived || len(outfit.Items) == 0 || p.Favourite && !outfit.Favourite || season != "" && !service.MatchesSeason(outfit.Seasons, season) {
			continue
		}
		if p.New && slices.ContainsFunc(p.Trip.Days, func(day service.TripDay) bool { return day.OutfitID == outfit.ID }) {
			continue
		}
		option := pages.TripPickerOption{Outfit: outfit}
		for _, item := range outfit.Items {
			if bag[item.ID] {
				option.InBag++
			}
			option.DueWash = option.DueWash || item.Laundry.Threshold > 0 && item.Laundry.WearsSinceWash >= item.Laundry.Threshold
		}
		if !p.Bag || option.InBag*2 >= len(outfit.Items) {
			options = append(options, option)
		}
	}
	return options
}

func (h *TripHandler) PickDayOutfit(w http.ResponseWriter, r *http.Request) {
	h.edit(w, r, "pick", func(trip service.Trip) (service.Trip, string, error) {
		date, err := tripActionDate(r, trip)
		if err != nil {
			return service.Trip{}, "", err
		}
		version, err := tripVersion(r.PostForm)
		if err != nil {
			return service.Trip{}, "", err
		}
		outfit, err := tripItemID(r.PostForm.Get("outfit_id"))
		if err != nil {
			return service.Trip{}, "", err
		}
		updated, err := h.trips.SetLookFromOutfit(r.Context(), service.SetTripOutfitInput{
			TripPlanEdit: service.TripPlanEdit{Owner: tripUser(r), TripID: trip.ID, ExpectedVersion: version}, Day: date, Today: clock.Today(r.Context()), OutfitID: outfit,
		})
		return updated, "Outfit planned on your calendar", err
	})
}

func (h *TripHandler) ClearDay(w http.ResponseWriter, r *http.Request) {
	h.edit(w, r, "clear", func(trip service.Trip) (service.Trip, string, error) {
		date, err := tripActionDate(r, trip)
		if err != nil {
			return service.Trip{}, "", err
		}
		version, err := tripVersion(r.PostForm)
		if err != nil {
			return service.Trip{}, "", err
		}
		updated, err := h.trips.ClearTripDay(r.Context(), service.ClearTripDayInput{TripPlanEdit: service.TripPlanEdit{Owner: tripUser(r), TripID: trip.ID, ExpectedVersion: version}, Day: date})
		return updated, "Day cleared", err
	})
}

func (h *TripHandler) ConfirmSheet(w http.ResponseWriter, r *http.Request) {
	trip, ok := h.loadTrip(w, r)
	if !ok {
		return
	}
	plans, err := h.trips.PreviewConfirm(r.Context(), tripUser(r), trip.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if date := r.URL.Query().Get("day"); date != "" {
		plans = slices.DeleteFunc(plans, func(p service.TripConfirmPlan) bool { return p.Date.Format(time.DateOnly) != date })
	}
	templ.Handler(pages.TripConfirmSheet(trip, plans)).ServeHTTP(w, r)
}

func (h *TripHandler) ConfirmTripDays(w http.ResponseWriter, r *http.Request) {
	h.edit(w, r, "confirm", func(trip service.Trip) (service.Trip, string, error) {
		version, err := tripVersion(r.PostForm)
		if err != nil {
			return service.Trip{}, "", err
		}
		input := service.ConfirmTripDaysInput{TripPlanEdit: service.TripPlanEdit{Owner: tripUser(r), TripID: trip.ID, ExpectedVersion: version}, Today: clock.Today(r.Context())}
		if len(r.PostForm["days[]"]) > 14 {
			return service.Trip{}, "", service.ErrInvalidTripDay
		}
		for _, raw := range r.PostForm["days[]"] {
			date, err := time.Parse(time.DateOnly, raw)
			if err != nil {
				return service.Trip{}, "", service.ErrInvalidTripDay
			}
			day := service.ConfirmTripDay{Date: date, Name: strings.TrimSpace(r.PostForm.Get("name_" + raw))}
			if utf8.RuneCountInString(day.Name) > 255 {
				return service.Trip{}, "", tripFormProblem("Keep outfit names to 255 characters or fewer.")
			}
			if id := r.PostForm.Get("outfit_" + raw); id != "" {
				day.OutfitID, err = tripItemID(id)
				if err != nil {
					return service.Trip{}, "", err
				}
			}
			input.Days = append(input.Days, day)
		}
		updated, err := h.trips.ConfirmDays(r.Context(), input)
		return updated, "Looks confirmed on your calendar", err
	})
}
