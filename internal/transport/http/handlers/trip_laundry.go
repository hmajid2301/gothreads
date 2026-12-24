package handlers

import (
	"net/http"
	"slices"

	"gothreads/internal/service"
)

func (h *TripHandler) WashLaundry(w http.ResponseWriter, r *http.Request) {
	h.edit(w, r, "laundry", func(trip service.Trip) (service.Trip, string, error) {
		if len(r.PostForm["item_ids"]) == 0 {
			return service.Trip{}, "", tripFormProblem("Choose at least one item to wash.")
		}
		ids, err := tripItemIDs(r.PostForm["item_ids"])
		if err != nil {
			return service.Trip{}, "", err
		}
		for _, id := range ids {
			if !slices.ContainsFunc(trip.Pieces, func(piece service.TripPiece) bool { return piece.Item.ID == id }) {
				return service.Trip{}, "", service.ErrNotFound
			}
		}
		res, err := h.washer.BulkUpdate(r.Context(), service.BulkItemsInput{Action: service.BulkWashed, IDs: ids})
		if err != nil {
			return service.Trip{}, "", err
		}
		updated, err := h.trips.Get(r.Context(), tripUser(r), trip.ID)
		return updated, service.BulkWashed.Done(res.Count), err
	})
}

func (h *TripHandler) IgnoreLaundry(w http.ResponseWriter, r *http.Request) {
	h.edit(w, r, "laundry", func(trip service.Trip) (service.Trip, string, error) {
		version, err := tripVersion(r.PostForm)
		if err != nil {
			return service.Trip{}, "", err
		}
		id, err := tripItemID(r.PostForm.Get("item_id"))
		if err != nil {
			return service.Trip{}, "", err
		}
		updated, err := h.trips.IgnoreLaundry(r.Context(), service.TripIgnoreLaundryInput{
			TripPlanEdit: service.TripPlanEdit{Owner: tripUser(r), TripID: trip.ID, ExpectedVersion: version}, ItemID: id,
		})
		return updated, "", err
	})
}
