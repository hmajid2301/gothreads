package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
)

type HomeTrips interface {
	WashPrompt(ctx context.Context, owner uuid.UUID, today time.Time) (*service.TripWashPrompt, error)
}

type CalendarTrips interface {
	Spans(ctx context.Context, owner uuid.UUID, from, to time.Time) ([]service.TripSpan, error)
	Get(ctx context.Context, owner, tripID uuid.UUID) (service.Trip, error)
}

func (h *TripHandler) WashPrompt(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil || id == uuid.Nil {
		http.NotFound(w, r)
		return
	}
	owner := tripUser(r)
	message := ""
	switch r.PathValue("action") {
	case "wash":
		prompt, err := h.trips.WashPrompt(ctx, owner, clock.Today(ctx))
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if prompt == nil || prompt.TripID != id {
			http.NotFound(w, r)
			return
		}
		res, err := h.washer.BulkUpdate(ctx, service.BulkItemsInput{Action: service.BulkWashed, IDs: prompt.ItemIDs})
		if err != nil {
			h.fail(w, r, err)
			return
		}
		message = service.BulkWashed.Done(res.Count)
	case "dismiss":
	default:
		http.NotFound(w, r)
		return
	}
	if err := h.trips.DismissWashPrompt(ctx, owner, id); err != nil {
		h.fail(w, r, err)
		return
	}
	if message != "" {
		response.SuccessWithToast(w, r, message)
	}
}
